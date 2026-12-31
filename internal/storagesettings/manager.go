package storagesettings

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/safari3308/audiobook/internal/audiomove"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/secretbox"
	"github.com/safari3308/audiobook/internal/storage"
	"github.com/safari3308/audiobook/internal/storage/folder"
)

const (
	gcInterval       = 24 * time.Hour
	defaultOpTimeout = 30 * time.Second
)

// DefaultRetryPauses are the growing pauses between retries when opening the Main Storage fails.
var DefaultRetryPauses = []time.Duration{
	1 * time.Second,
	2 * time.Second,
	5 * time.Second,
	15 * time.Second,
	30 * time.Second,
	60 * time.Second,
}

// Options configures a Manager.
type Options struct {
	DB          *sql.DB
	Box         *secretbox.Box
	Env         storage.Env
	DataDir     string
	Getenv      func(string) string
	Signer      *library.HMACSigner
	RequestWarn int
	RetryPauses []time.Duration
	// OpenDriver overrides storage.Open in tests.
	OpenDriver func(kind string, cfg storage.Config, env storage.Env) (storage.Driver, error)
}

// Entry describes one configured Storage together with its live runtime state.
type Entry struct {
	Record
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

// Status summarizes the overall Hosting Storage state for Admin APIs and diagnostics.
type Status struct {
	State            string   `json:"state"`
	Reason           string   `json:"reason,omitempty"`
	ReadOnly         bool     `json:"readOnly"`
	ReadOnlyReason   string   `json:"readOnlyReason,omitempty"`
	HasMasterKey     bool     `json:"hasMasterKey"`
	RemovableEnvVars []string `json:"removableEnvVars,omitempty"`
}

// Manager owns the storages table, secret encryption, one-time env import, and live Library lifecycle.
type Manager struct {
	store       *Store
	box         *secretbox.Box
	env         storage.Env
	dataDir     string
	getenv      func(string) string
	signer      *library.HMACSigner
	requestWarn int
	pauses      []time.Duration
	openDriver  func(kind string, cfg storage.Config, env storage.Env) (storage.Driver, error)

	// opMu serializes Admin mutations (Add/Update/Remove/Check).
	opMu sync.Mutex
	// openMu serializes tryOpenMain calls from openerLoop and Admin Add/Update.
	openMu sync.Mutex

	// mu guards all runtime state below. Never hold mu across slow network I/O.
	mu               sync.RWMutex
	records          []Record
	recordsGen       uint64
	mutating         bool
	openCancel       context.CancelFunc
	envRawSecrets    map[string]map[string]string
	readOnly         bool
	readOnlyReason   string
	removableEnvVars []string
	state            string
	reason           string
	entryStates      map[string]string
	entryReasons     map[string]string
	lib              *library.S3Store
	moves            *audiomove.Queue
	stopLib          context.CancelFunc
	libDone          chan struct{}
	onStateChange    func()

	// bgCtx controls the background opener loop.
	bgCtx     context.Context
	bgCancel  context.CancelFunc
	bgDone    chan struct{}
	wakeCh    chan struct{}
	started   bool
	closed    bool
	closeOnce sync.Once
}

// NewManager initializes the storages tables, loads settings from app.db, runs the one-time
// environment import when a master key is set, or enables read-only env fallback otherwise.
func NewManager(opts Options) (*Manager, error) {
	if opts.DB == nil {
		return nil, errors.New("storagesettings: database is required")
	}
	store, err := NewStore(opts.DB)
	if err != nil {
		return nil, err
	}
	getenv := opts.Getenv
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	openDrv := opts.OpenDriver
	if openDrv == nil {
		openDrv = storage.Open
	}
	pauses := opts.RetryPauses
	if len(pauses) == 0 {
		pauses = DefaultRetryPauses
	}
	warn := opts.RequestWarn
	if warn == 0 {
		if raw := strings.TrimSpace(getenv("AUDIOBOOK_S3_REQUEST_WARN")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				warn = n
			}
		}
	}

	m := &Manager{
		store:         store,
		box:           opts.Box,
		env:           opts.Env,
		dataDir:       opts.DataDir,
		getenv:        getenv,
		signer:        opts.Signer,
		requestWarn:   warn,
		pauses:        pauses,
		openDriver:    openDrv,
		envRawSecrets: map[string]map[string]string{},
		state:         library.StateStarting,
		entryStates:   map[string]string{},
		entryReasons:  map[string]string{},
		wakeCh:        make(chan struct{}, 1),
	}

	ctx := context.Background()
	records, err := store.List(ctx)
	if err != nil {
		return nil, err
	}
	imported, err := store.EnvImported(ctx)
	if err != nil {
		return nil, err
	}

	switch {
	case len(records) > 0:
		m.records = records
		m.removableEnvVars = EnvStorageVars(getenv)
	case !imported && HasEnvStorage(getenv):
		envRecs, rawSecrets, cfg, err := loadEnvRecords(getenv, opts.Box)
		if err != nil {
			return nil, err
		}
		if cfg.Kind == "fs" && opts.DataDir != "" && opts.Env.StorageRoot != "" {
			res, err := library.MigrateFSLayout(filepath.Join(opts.DataDir, "library"), opts.Env.StorageRoot, "main")
			if err != nil {
				return nil, fmt.Errorf("migrate legacy fs library: %w", err)
			}
			if res.Books > 0 || res.Removed > 0 {
				log.Printf("storage: migrated %d books from legacy fs layout (removed %d legacy folders)", res.Books, res.Removed)
			}
		}
		if opts.Box != nil {
			if _, err := store.ImportEnv(ctx, envRecs); err != nil {
				return nil, err
			}
			loaded, err := store.List(ctx)
			if err != nil {
				return nil, err
			}
			m.records = loaded
			m.removableEnvVars = EnvStorageVars(getenv)
		} else {
			m.records = envRecs
			m.envRawSecrets = rawSecrets
			m.readOnly = true
			m.readOnlyReason = "master_key_missing"
		}
	default:
		m.state = library.StateNone
	}

	m.initEntryStatesLocked()
	return m, nil
}

func (m *Manager) initEntryStatesLocked() {
	mainRec, hasMain := m.findMainLocked()
	for _, rec := range m.records {
		if _, err := m.decryptRecordLocked(rec); err != nil {
			m.entryStates[rec.Name] = library.StateLocked
			m.entryReasons[rec.Name] = lockReason(err)
			continue
		}
		m.entryStates[rec.Name] = library.StateStarting
		m.entryReasons[rec.Name] = ""
	}
	if !hasMain {
		m.state = library.StateNone
		m.reason = "no storage is configured yet"
		return
	}
	if m.entryStates[mainRec.Name] == library.StateLocked {
		m.state = library.StateLocked
		m.reason = m.entryReasons[mainRec.Name]
		return
	}
	m.state = library.StateStarting
	m.reason = ""
}

// Start begins opening the Main Storage in the background with growing pauses.
func (m *Manager) Start(ctx context.Context) {
	m.mu.Lock()
	if m.started || m.closed {
		m.mu.Unlock()
		return
	}
	m.started = true
	m.bgCtx, m.bgCancel = context.WithCancel(ctx)
	m.bgDone = make(chan struct{})
	m.mu.Unlock()

	go m.openerLoop()
}

// Close stops background tasks, waits for GC and Move Audio to finish, and closes the Library.
func (m *Manager) Close() error {
	var err error
	m.closeOnce.Do(func() {
		m.mu.Lock()
		m.closed = true
		cancel := m.bgCancel
		openCancel := m.openCancel
		bgDone := m.bgDone
		m.mu.Unlock()

		if openCancel != nil {
			openCancel()
		}
		if cancel != nil {
			cancel()
		}
		if bgDone != nil {
			<-bgDone
		}
		err = m.detachLibrary()
	})
	return err
}

// SetOnStateChange registers an optional callback invoked when the overall or per-Storage
// lifecycle state transitions. Never invoked while m.mu is held.
func (m *Manager) SetOnStateChange(fn func()) {
	m.mu.Lock()
	m.onStateChange = fn
	m.mu.Unlock()
}

func (m *Manager) notifyStateChange() {
	m.mu.RLock()
	fn := m.onStateChange
	m.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

// SetMoves registers the Move Audio queue so it starts only when the Library is ready.
func (m *Manager) SetMoves(q *audiomove.Queue) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.moves = q
	if m.lib != nil && q != nil {
		m.lib.SetMoves(q)
	}
}

// Library returns a library.Storage wrapper backed by the active Library or returning 503 NotReadyError.
func (m *Manager) Library() library.Storage {
	return &managedLibrary{m: m}
}

// MoveLibrary returns an audiomove.Library wrapper forwarding to the active Library.
func (m *Manager) MoveLibrary() audiomove.Library {
	return &managedLibrary{m: m}
}

// State returns the current Library lifecycle state.
func (m *Manager) State() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state
}

// NotReadyErr returns a *library.NotReadyError describing the current non-ready state, or nil when ready.
func (m *Manager) NotReadyErr() error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.state == library.StateReady && m.lib != nil {
		return nil
	}
	return &library.NotReadyError{State: m.state, Reason: m.reason}
}

// Status returns the overall Storage status and env migration metadata.
func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var envVars []string
	if len(m.removableEnvVars) > 0 {
		envVars = append([]string(nil), m.removableEnvVars...)
	}
	return Status{
		State:            m.state,
		Reason:           m.reason,
		ReadOnly:         m.readOnly,
		ReadOnlyReason:   m.readOnlyReason,
		HasMasterKey:     m.box != nil,
		RemovableEnvVars: envVars,
	}
}

// Entries returns all configured Storage records with their live state and reason.
func (m *Manager) Entries() []Entry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Entry, len(m.records))
	for i, r := range m.records {
		cp := r.clone()
		out[i] = Entry{
			Record: cp,
			State:  m.entryStates[r.Name],
			Reason: m.entryReasons[r.Name],
		}
	}
	return out
}

// List returns copies of all configured Storage records without secrets.
func (m *Manager) List() []Record {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Record, len(m.records))
	for i, r := range m.records {
		out[i] = r.clone()
	}
	return out
}

func (m *Manager) wakeOpener() {
	select {
	case m.wakeCh <- struct{}{}:
	default:
	}
}

func (m *Manager) openerLoop() {
	defer close(m.bgDone)
	attempt := 0
	for {
		if m.bgCtx.Err() != nil {
			return
		}
		m.mu.RLock()
		state := m.state
		_, hasMain := m.findMainLocked()
		m.mu.RUnlock()

		if !hasMain || state == library.StateReady || state == library.StateLocked {
			attempt = 0
			select {
			case <-m.bgCtx.Done():
				return
			case <-m.wakeCh:
				continue
			}
		}

		opened, locked, err := m.tryOpenMain(m.bgCtx)
		if opened {
			attempt = 0
			continue
		}
		if m.bgCtx.Err() != nil {
			return
		}
		if locked {
			attempt = 0
			continue
		}
		if err != nil {
			log.Printf("storage: open main storage failed (attempt %d): %v", attempt+1, err)
		}
		pause := m.pauses[min(attempt, len(m.pauses)-1)]
		attempt++
		timer := time.NewTimer(pause)
		select {
		case <-m.bgCtx.Done():
			timer.Stop()
			return
		case <-m.wakeCh:
			timer.Stop()
			attempt = 0
		case <-timer.C:
		}
	}
}

func (m *Manager) tryOpenMain(ctx context.Context) (opened, locked bool, err error) {
	m.openMu.Lock()
	defer m.openMu.Unlock()

	m.mu.Lock()
	if m.closed || ctx.Err() != nil || m.mutating {
		m.mu.Unlock()
		return false, false, context.Canceled
	}
	if m.state == library.StateReady && m.lib != nil {
		m.mu.Unlock()
		return true, false, nil
	}
	attemptCtx, attemptCancel := context.WithCancel(ctx)
	m.openCancel = attemptCancel
	gen := m.recordsGen
	records := make([]Record, len(m.records))
	for i, r := range m.records {
		records[i] = r.clone()
	}
	m.mu.Unlock()
	defer func() {
		attemptCancel()
		m.mu.Lock()
		m.openCancel = nil
		m.mu.Unlock()
	}()

	mainIdx := -1
	for i, r := range records {
		if r.Main {
			mainIdx = i
			break
		}
	}
	if mainIdx < 0 {
		m.mu.Lock()
		changed := false
		if !m.closed && attemptCtx.Err() == nil && !m.mutating && m.recordsGen == gen && m.lib == nil {
			changed = m.state != library.StateNone
			m.state = library.StateNone
			m.reason = "no storage is configured yet"
		}
		m.mu.Unlock()
		if changed {
			m.notifyStateChange()
		}
		return false, false, nil
	}
	mainRec := records[mainIdx]

	mainSecrets, decErr := m.decryptRecord(mainRec)
	if decErr != nil {
		reason := lockReason(decErr)
		m.mu.Lock()
		changed := false
		if !m.closed && attemptCtx.Err() == nil && !m.mutating && m.recordsGen == gen && m.lib == nil {
			changed = m.state != library.StateLocked || m.entryStates[mainRec.Name] != library.StateLocked
			m.state = library.StateLocked
			m.reason = reason
			m.entryStates[mainRec.Name] = library.StateLocked
			m.entryReasons[mainRec.Name] = reason
		}
		m.mu.Unlock()
		if changed {
			m.notifyStateChange()
		}
		return false, true, decErr
	}

	mainDrv, err := m.openDriver(mainRec.Kind, mergeConfig(mainRec.Fields, mainSecrets), m.env)
	if err != nil {
		reason := "the main storage cannot be opened"
		m.mu.Lock()
		changed := false
		if !m.closed && attemptCtx.Err() == nil && !m.mutating && m.recordsGen == gen && m.lib == nil {
			changed = m.state != library.StateUnreachable || m.entryStates[mainRec.Name] != library.StateUnreachable
			m.state = library.StateUnreachable
			m.reason = reason
			m.entryStates[mainRec.Name] = library.StateUnreachable
			m.entryReasons[mainRec.Name] = reason
		}
		m.mu.Unlock()
		if changed {
			m.notifyStateChange()
		}
		return false, false, err
	}

	opts := []library.S3Option{
		library.WithMainStorage(mainRec.Label, mainRec.LimitBytes),
		library.WithRequireUploadSigner(),
	}
	if m.signer != nil {
		opts = append(opts, library.WithUploadSigner(m.signer))
	}

	type furtherState struct {
		rec    Record
		state  string
		reason string
	}
	var furtherMeta []furtherState
	var openedDrivers []storage.Driver
	openedDrivers = append(openedDrivers, mainDrv)
	closeOpened := func() {
		for _, d := range openedDrivers {
			if c, ok := d.(io.Closer); ok {
				_ = c.Close()
			}
		}
	}

	for _, rec := range records {
		if rec.Main {
			continue
		}
		sec, derr := m.decryptRecord(rec)
		if derr != nil {
			furtherMeta = append(furtherMeta, furtherState{rec: rec, state: library.StateLocked, reason: lockReason(derr)})
			continue
		}
		drv, oerr := m.openDriver(rec.Kind, mergeConfig(rec.Fields, sec), m.env)
		if oerr != nil {
			log.Printf("storage: open %q failed: %v", rec.Name, oerr)
			furtherMeta = append(furtherMeta, furtherState{rec: rec, state: library.StateUnreachable, reason: "storage cannot be opened"})
			continue
		}
		openedDrivers = append(openedDrivers, drv)
		opts = append(opts, library.WithAudioStorage(rec.Name, drv, rec.LimitBytes))
		furtherMeta = append(furtherMeta, furtherState{rec: rec, state: library.StateReady})
	}

	if attemptCtx.Err() != nil {
		closeOpened()
		return false, false, attemptCtx.Err()
	}

	lib, err := library.NewS3StoreContext(attemptCtx, mainDrv, m.requestWarn, opts...)
	if err != nil {
		closeOpened()
		reason := "the main storage cannot be reached"
		m.mu.Lock()
		changed := false
		if !m.closed && attemptCtx.Err() == nil && !m.mutating && m.recordsGen == gen && m.lib == nil {
			changed = m.state != library.StateUnreachable || m.entryStates[mainRec.Name] != library.StateUnreachable
			m.state = library.StateUnreachable
			m.reason = reason
			m.entryStates[mainRec.Name] = library.StateUnreachable
			m.entryReasons[mainRec.Name] = reason
		}
		m.mu.Unlock()
		if changed {
			m.notifyStateChange()
		}
		return false, false, err
	}
	if !mainRec.TakesAudio {
		_ = lib.UpdateStorageMeta(library.MainStorageName(), mainRec.Label, mainRec.LimitBytes, false)
	}
	for _, fm := range furtherMeta {
		if fm.state == library.StateReady {
			_ = lib.UpdateStorageMeta(fm.rec.Name, fm.rec.Label, fm.rec.LimitBytes, fm.rec.TakesAudio)
		}
	}
	// Ensure Main always carries library.json (even for single-Storage Libraries) so FR-7 works later.
	ensuredID, eerr := lib.EnsureLibraryIDContext(attemptCtx)
	if eerr != nil {
		log.Printf("storage: ensure library id: %v", eerr)
	}

	m.mu.Lock()
	if m.closed || attemptCtx.Err() != nil || m.mutating || m.recordsGen != gen || m.lib != nil {
		m.mu.Unlock()
		_ = lib.Close()
		return false, false, context.Canceled
	}
	m.lib = lib
	if m.moves != nil {
		lib.SetMoves(m.moves)
	}
	changed := m.state != library.StateReady || m.entryStates[mainRec.Name] != library.StateReady
	m.state = library.StateReady
	m.reason = ""
	m.entryStates[mainRec.Name] = library.StateReady
	m.entryReasons[mainRec.Name] = ""
	for _, fm := range furtherMeta {
		if m.entryStates[fm.rec.Name] != fm.state {
			changed = true
		}
		m.entryStates[fm.rec.Name] = fm.state
		m.entryReasons[fm.rec.Name] = fm.reason
	}
	libCtx, stopLib := context.WithCancel(m.bgCtx)
	libDone := make(chan struct{})
	m.stopLib = stopLib
	m.libDone = libDone
	moves := m.moves
	libID := lib.LibraryID()
	if libID == "" {
		libID = ensuredID
	}
	m.mu.Unlock()

	if libID != "" {
		_ = m.store.SetLibraryID(context.Background(), libID)
	}
	if changed {
		m.notifyStateChange()
	}

	go m.runLibraryLoops(libCtx, lib, moves, libDone)
	return true, false, nil
}

func (m *Manager) runLibraryLoops(ctx context.Context, lib *library.S3Store, moves *audiomove.Queue, done chan struct{}) {
	defer close(done)
	var wg sync.WaitGroup
	wg.Go(func() {
		var gcWG sync.WaitGroup
		defer gcWG.Wait()
		t := time.NewTicker(gcInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			case <-lib.GCRequested():
			}
			gcWG.Go(func() {
				if err := lib.GC(ctx); err != nil && ctx.Err() == nil {
					log.Printf("storage: garbage collection: %v", err)
				}
			})
		}
	})
	if moves != nil {
		wg.Go(func() { moves.Run(ctx) })
	}
	wg.Wait()
}

func (m *Manager) detachLibrary() error {
	m.mu.Lock()
	stopLib := m.stopLib
	libDone := m.libDone
	lib := m.lib
	m.stopLib = nil
	m.libDone = nil
	m.lib = nil
	m.mu.Unlock()

	if stopLib != nil {
		stopLib()
	}
	if libDone != nil {
		<-libDone
	}
	if lib != nil {
		return lib.Close()
	}
	return nil
}

// Check validates and checks Storage settings without saving them.
// existingName is empty when checking a new Storage, or the name of an existing Storage being edited.
func (m *Manager) Check(ctx context.Context, in Input, existingName string) (*ExistingLibrary, error) {
	ctx, cancel := withDefaultTimeout(ctx, defaultOpTimeout)
	defer cancel()

	m.mu.RLock()
	if m.readOnly {
		m.mu.RUnlock()
		return nil, ErrReadOnly
	}
	records := m.cloneRecordsLocked()
	lib := m.lib
	state := m.state
	m.mu.RUnlock()

	var (
		cfg            storage.Config
		kind           string
		expectedName   string
		libID          string
		isFirst        bool
		addressChanged bool
	)
	if existingName == "" {
		isFirst = len(records) == 0
		prep, err := validateNew(in, isFirst, records, m.env, m.box)
		if err != nil {
			return nil, err
		}
		cfg = prep.mergedCfg
		kind = in.Kind
		if isFirst {
			expectedName = library.MainStorageName()
		} else {
			expectedName = in.Name
			libID = m.knownLibraryID(ctx, lib, state)
		}
	} else {
		cur, ok := findRecord(records, existingName)
		if !ok {
			return nil, ErrNotFound
		}
		prep, err := validateUpdate(cur, in, records, m.env, m.box, m.decryptRecord)
		if err != nil {
			return nil, err
		}
		kind = cur.Kind
		expectedName = libName(cur)
		addressChanged = prep.addressChanged
		libID = m.knownLibraryID(ctx, lib, state)
		if prep.needsCheck {
			cfg = prep.mergedCfg
		} else {
			// Check always probes the Storage even when only metadata changed (or nothing changed).
			saved, derr := m.decryptRecord(cur)
			if derr != nil {
				return nil, fmt.Errorf("%w: saved secrets are locked; enter all secrets again", ErrInvalid)
			}
			cfg = mergeConfig(cur.Fields, saved)
			if k, ok := storage.Lookup(cur.Kind); ok {
				if err := k.Validate(cfg); err != nil {
					return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
				}
			}
			if err := validateKindFormat(cur.Kind, cur.Fields); err != nil {
				return nil, err
			}
		}
	}

	if err := m.ensureLocationExistsForChange(kind, cfg, addressChanged); err != nil {
		return nil, err
	}
	cleanupFolder := m.newFolderCleanup(existingName, kind, cfg)
	drv, err := m.openDriver(kind, cfg, m.env)
	if err != nil {
		cleanupFolder()
		return nil, &storage.CheckError{Step: storage.CheckStepConnect, Err: safeStorageErr(err)}
	}
	defer func() {
		if c, ok := drv.(io.Closer); ok {
			_ = c.Close()
		}
		cleanupFolder()
	}()
	return CheckDriver(ctx, drv, CheckOptions{
		ExpectedStorage: expectedName,
		LibraryID:       libID,
		IsFirst:         isFirst,
		IsUpdate:        existingName != "",
		AddressChanged:  addressChanged,
	})
}

func (m *Manager) newFolderCleanup(existingName, kind string, cfg storage.Config) func() {
	if existingName != "" || kind != folder.KindID {
		return func() {}
	}
	name := strings.TrimSpace(cfg["folder"])
	root := strings.TrimSpace(m.env.StorageRoot)
	if !folder.ValidName(name) || root == "" {
		return func() {}
	}
	target := filepath.Join(root, name)
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		return func() {}
	}
	return func() {
		// os.Remove only removes an empty directory, never existing data.
		_ = os.Remove(target)
	}
}

func withDefaultTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

// Add checks and saves a new Storage, making the first one the Main Storage and activating it without restart.
// When the first Storage already holds a Library and takeOver is false, Add returns *TakeOverRequiredError.
func (m *Manager) Add(ctx context.Context, in Input, takeOver bool) (Record, error) {
	ctx, cancel := withDefaultTimeout(ctx, defaultOpTimeout)
	defer cancel()

	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.RLock()
	if m.readOnly {
		m.mu.RUnlock()
		return Record{}, ErrReadOnly
	}
	records := m.cloneRecordsLocked()
	lib := m.lib
	state := m.state
	m.mu.RUnlock()

	isFirst := len(records) == 0
	if !isFirst && (state != library.StateReady || lib == nil) {
		return Record{}, &library.NotReadyError{State: state, Reason: "the Main Storage must be ready before adding another Storage"}
	}
	prep, err := validateNew(in, isFirst, records, m.env, m.box)
	if err != nil {
		return Record{}, err
	}

	drv, err := m.openDriver(in.Kind, prep.mergedCfg, m.env)
	if err != nil {
		return Record{}, &storage.CheckError{Step: storage.CheckStepConnect, Err: safeStorageErr(err)}
	}
	closeDrv := true
	defer func() {
		if closeDrv {
			if c, ok := drv.(io.Closer); ok {
				_ = c.Close()
			}
		}
	}()

	var libID string
	expectedName := in.Name
	if isFirst {
		expectedName = library.MainStorageName()
	} else {
		libID = lib.LibraryID()
	}
	existing, err := CheckDriver(ctx, drv, CheckOptions{
		ExpectedStorage: expectedName,
		LibraryID:       libID,
		IsFirst:         isFirst,
	})
	if err != nil {
		return Record{}, err
	}
	if existing != nil && !takeOver {
		return Record{}, &TakeOverRequiredError{Existing: *existing}
	}

	sealed, err := sealAll(m.box, in.Name, prep.rawSecrets)
	if err != nil {
		return Record{}, err
	}
	pos := 0
	for _, r := range records {
		if r.Position >= pos {
			pos = r.Position + 1
		}
	}
	rec := Record{
		Name:       in.Name,
		Label:      prep.label,
		Kind:       in.Kind,
		Fields:     prep.fields,
		Secrets:    sealed,
		LimitBytes: in.LimitBytes,
		TakesAudio: in.TakesAudio,
		Main:       isFirst,
		Position:   pos,
		UpdatedAt:  time.Now().UTC(),
	}

	if !isFirst {
		if id, err := lib.EnsureLibraryIDContext(ctx); err != nil {
			return Record{}, err
		} else if id != "" {
			_ = m.store.SetLibraryID(ctx, id)
		}
		if err := m.store.Insert(ctx, rec); err != nil {
			return Record{}, err
		}
		if _, err := lib.AddStorageUndo(rec.Name, rec.Label, drv, rec.LimitBytes, rec.TakesAudio); err != nil {
			_ = m.store.Delete(ctx, rec.Name)
			return Record{}, err
		}
		closeDrv = false
		m.mu.Lock()
		m.records = append(m.records, rec.clone())
		m.recordsGen++
		openCancel := m.openCancel
		m.entryStates[rec.Name] = library.StateReady
		m.entryReasons[rec.Name] = ""
		m.mu.Unlock()
		if openCancel != nil {
			openCancel()
		}
		return rec.clone(), nil
	}

	if err := m.store.Insert(ctx, rec); err != nil {
		return Record{}, err
	}
	m.mu.Lock()
	m.records = append(m.records, rec.clone())
	m.recordsGen++
	openCancel := m.openCancel
	m.state = library.StateStarting
	m.reason = ""
	m.entryStates[rec.Name] = library.StateStarting
	m.entryReasons[rec.Name] = ""
	started := m.started
	m.mu.Unlock()
	if openCancel != nil {
		openCancel()
	}

	if started {
		if _, _, err := m.tryOpenMain(m.bgCtx); err != nil {
			log.Printf("storage: open newly added main storage failed: %v", err)
			m.wakeOpener()
		}
	}
	return rec.clone(), nil
}

// Update changes an existing Storage's settings. Label/limit/takesAudio changes skip the check.
func (m *Manager) Update(ctx context.Context, name string, in Input) (Record, error) {
	ctx, cancel := withDefaultTimeout(ctx, defaultOpTimeout)
	defer cancel()

	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.RLock()
	if m.readOnly {
		m.mu.RUnlock()
		return Record{}, ErrReadOnly
	}
	records := m.cloneRecordsLocked()
	lib := m.lib
	state := m.state
	m.mu.RUnlock()

	cur, ok := findRecord(records, name)
	if !ok {
		return Record{}, ErrNotFound
	}
	prep, err := validateUpdate(cur, in, records, m.env, m.box, m.decryptRecord)
	if err != nil {
		return Record{}, err
	}

	updated := cur.clone()
	updated.Label = prep.label
	updated.LimitBytes = in.LimitBytes
	updated.TakesAudio = in.TakesAudio
	updated.UpdatedAt = time.Now().UTC()

	if !prep.needsCheck {
		liveState, liveLib, liveEntryState := m.beginMutate(cur.Name)
		defer m.endMutate()
		if err := m.store.Update(ctx, updated); err != nil {
			return Record{}, err
		}
		if liveState == library.StateReady && liveLib != nil && liveEntryState == library.StateReady {
			_ = liveLib.UpdateStorageMeta(libName(cur), updated.Label, updated.LimitBytes, updated.TakesAudio)
		}
		m.mu.Lock()
		m.replaceRecordLocked(updated)
		m.mu.Unlock()
		return updated.clone(), nil
	}

	updated.Fields = prep.fields
	if prep.clearOldSecret {
		updated.Secrets = map[string]string{}
	}
	newSealed, err := sealAll(m.box, cur.Name, prep.rawSecrets)
	if err != nil {
		return Record{}, err
	}
	for k, v := range newSealed {
		updated.Secrets[k] = v
	}

	if err := m.ensureLocationExistsForChange(cur.Kind, prep.mergedCfg, prep.addressChanged); err != nil {
		return Record{}, err
	}
	drv, err := m.openDriver(cur.Kind, prep.mergedCfg, m.env)
	if err != nil {
		return Record{}, &storage.CheckError{Step: storage.CheckStepConnect, Err: safeStorageErr(err)}
	}
	closeDrv := true
	defer func() {
		if closeDrv {
			if c, ok := drv.(io.Closer); ok {
				_ = c.Close()
			}
		}
	}()

	libID := m.knownLibraryID(ctx, lib, state)
	if _, err := CheckDriver(ctx, drv, CheckOptions{
		ExpectedStorage: libName(cur),
		LibraryID:       libID,
		IsFirst:         false,
		IsUpdate:        true,
		AddressChanged:  prep.addressChanged,
	}); err != nil {
		return Record{}, err
	}

	// Block openerLoop from attaching a stale S3Store while we mutate liveLib and app.db.
	liveState, liveLib, liveEntryState := m.beginMutate(cur.Name)
	mutatingHeld := true
	defer func() {
		if mutatingHeld {
			m.endMutate()
		}
	}()

	var rollback func()
	if liveState == library.StateReady && liveLib != nil {
		if liveEntryState == library.StateReady {
			undo, err := liveLib.ReplaceStorageUndo(libName(cur), updated.Label, drv, updated.LimitBytes, updated.TakesAudio)
			if err != nil {
				return Record{}, err
			}
			closeDrv = false
			rollback = undo
		} else if !cur.Main {
			undo, err := liveLib.AddStorageUndo(cur.Name, updated.Label, drv, updated.LimitBytes, updated.TakesAudio)
			if err != nil {
				return Record{}, err
			}
			closeDrv = false
			rollback = undo
		}
	}

	if err := m.store.Update(ctx, updated); err != nil {
		if rollback != nil {
			// Rollback defers driver close via oldDrivers so active readers never hit a closed driver.
			rollback()
		}
		return Record{}, err
	}
	if !cur.Main && liveState == library.StateReady && liveLib != nil {
		if id := liveLib.LibraryID(); id != "" {
			_ = m.store.SetLibraryID(ctx, id)
		}
	}

	m.mu.Lock()
	m.replaceRecordLocked(updated)
	if !cur.Main {
		if m.state == library.StateReady && m.lib != nil {
			m.entryStates[cur.Name] = library.StateReady
			m.entryReasons[cur.Name] = ""
		} else {
			m.entryStates[cur.Name] = library.StateStarting
			m.entryReasons[cur.Name] = ""
		}
	}
	reopenMain := cur.Main && m.lib == nil
	wakeFurther := !reopenMain && m.lib == nil && !m.closed
	started := m.started
	if reopenMain {
		m.state = library.StateStarting
		m.reason = ""
		m.entryStates[cur.Name] = library.StateStarting
		m.entryReasons[cur.Name] = ""
	}
	m.mutating = false
	mutatingHeld = false
	m.mu.Unlock()

	if reopenMain && started {
		if _, _, err := m.tryOpenMain(m.bgCtx); err != nil {
			log.Printf("storage: reopen main storage after update failed: %v", err)
			m.wakeOpener()
		}
	} else if wakeFurther && started {
		m.wakeOpener()
	}
	return updated.clone(), nil
}

// Remove deletes a Storage row when no Book, retired file, pending removal, plan, hold, move, or
// active delete uses it. It never deletes any files inside the Storage.
func (m *Manager) Remove(ctx context.Context, name string) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.RLock()
	if m.readOnly {
		m.mu.RUnlock()
		return ErrReadOnly
	}
	records := m.cloneRecordsLocked()
	lib := m.lib
	state := m.state
	entryState := m.entryStates[name]
	m.mu.RUnlock()

	cur, ok := findRecord(records, name)
	if !ok {
		return ErrNotFound
	}
	if state != library.StateReady || lib == nil {
		return &library.NotReadyError{State: state, Reason: "the Main Storage must be ready before removing a Storage"}
	}
	if cur.Main && len(records) > 1 {
		return &library.StorageInUseError{Storage: cur.Label, Reasons: []string{"other Storages are still configured"}}
	}
	var undo func()
	if entryState == library.StateReady {
		if cur.Main {
			cancel, err := lib.BeginRemoveMain()
			if err != nil {
				return err
			}
			undo = cancel
		} else {
			rb, err := lib.RemoveStorageUndo(cur.Name)
			if err != nil {
				return err
			}
			undo = rb
		}
	} else if !cur.Main {
		if reasons := lib.StorageUsage(cur.Name); len(reasons) > 0 {
			return &library.StorageInUseError{Storage: cur.Label, Reasons: reasons}
		}
	}
	if err := m.store.Delete(ctx, name); err != nil {
		if undo != nil {
			undo()
		}
		return err
	}

	if cur.Main {
		_ = m.store.SetLibraryID(ctx, "")
	}
	m.mu.Lock()
	next := make([]Record, 0, len(m.records)-1)
	for _, r := range m.records {
		if r.Name != name {
			next = append(next, r)
		}
	}
	m.records = next
	m.recordsGen++
	openCancel := m.openCancel
	delete(m.entryStates, name)
	delete(m.entryReasons, name)
	if cur.Main {
		m.state = library.StateNone
		m.reason = "no storage is configured yet"
	}
	m.mu.Unlock()
	if openCancel != nil {
		openCancel()
	}
	if cur.Main {
		_ = m.detachLibrary()
	}
	return nil
}

func (m *Manager) beginMutate(name string) (state string, lib *library.S3Store, entryState string) {
	m.mu.Lock()
	m.mutating = true
	m.recordsGen++
	openCancel := m.openCancel
	state = m.state
	lib = m.lib
	entryState = m.entryStates[name]
	m.mu.Unlock()
	if openCancel != nil {
		openCancel()
	}
	return state, lib, entryState
}

func (m *Manager) endMutate() {
	m.mu.Lock()
	m.mutating = false
	needWake := m.lib == nil && !m.closed
	m.mu.Unlock()
	if needWake {
		m.wakeOpener()
	}
}

func (m *Manager) knownLibraryID(ctx context.Context, lib *library.S3Store, state string) string {
	if state == library.StateReady && lib != nil {
		if id := lib.LibraryID(); id != "" {
			return id
		}
	}
	id, err := m.store.LibraryID(ctx)
	if err != nil {
		return ""
	}
	return id
}

// ensureLocationExistsForChange refuses a folder Storage location change when the target directory
// does not exist, preventing folder.New from creating an empty directory before FR-7 ownership fails.
func (m *Manager) ensureLocationExistsForChange(kind string, cfg storage.Config, addressChanged bool) error {
	if !addressChanged || kind != folder.KindID {
		return nil
	}
	name := strings.TrimSpace(cfg["folder"])
	if !folder.ValidName(name) || strings.TrimSpace(m.env.StorageRoot) == "" {
		return nil
	}
	if _, err := os.Stat(filepath.Join(m.env.StorageRoot, name)); errors.Is(err, os.ErrNotExist) {
		return &storage.CheckError{Step: CheckStepOwnership, Err: errors.New("the new location does not carry this library's id and storage name")}
	}
	return nil
}

func (m *Manager) decryptRecord(rec Record) (map[string]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.decryptRecordLocked(rec)
}

func (m *Manager) decryptRecordLocked(rec Record) (map[string]string, error) {
	if raw, ok := m.envRawSecrets[rec.Name]; ok {
		out := make(map[string]string, len(raw))
		for k, v := range raw {
			out[k] = v
		}
		return out, nil
	}
	if len(rec.Secrets) == 0 {
		return map[string]string{}, nil
	}
	if m.box == nil {
		return nil, errors.New("master key is missing")
	}
	out := make(map[string]string, len(rec.Secrets))
	for field, encoded := range rec.Secrets {
		sealed, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, secretbox.ErrDamaged
		}
		pt, err := m.box.Open(rec.Name, field, sealed)
		if err != nil {
			return nil, err
		}
		out[field] = pt
	}
	return out, nil
}

func (m *Manager) cloneRecordsLocked() []Record {
	out := make([]Record, len(m.records))
	for i, r := range m.records {
		out[i] = r.clone()
	}
	return out
}

func (m *Manager) replaceRecordLocked(updated Record) {
	for i, r := range m.records {
		if r.Name == updated.Name {
			m.records[i] = updated.clone()
			return
		}
	}
}

func (m *Manager) findMainLocked() (Record, bool) {
	for _, r := range m.records {
		if r.Main {
			return r, true
		}
	}
	return Record{}, false
}

func findRecord(records []Record, name string) (Record, bool) {
	for _, r := range records {
		if r.Name == name {
			return r, true
		}
	}
	return Record{}, false
}

func libName(rec Record) string {
	if rec.Main {
		return library.MainStorageName()
	}
	return rec.Name
}

func lockReason(err error) string {
	switch {
	case errors.Is(err, secretbox.ErrWrongKey):
		return "locked: wrong master key"
	case errors.Is(err, secretbox.ErrDamaged):
		return "locked: encrypted secrets are damaged"
	default:
		return "locked: master key is required"
	}
}
