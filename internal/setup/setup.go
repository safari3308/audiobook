// Package setup asks the questions of Studio's first run and of `audiobook setup`, saves the answers and
// copies the Books of the old data folder.
package setup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/safari3308/audiobook/internal/backup"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/config"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/disk"
	"github.com/safari3308/audiobook/internal/tts"
)

// ErrInterrupted says the questions were left before the end. Nothing was saved.
var ErrInterrupted = errors.New("setup was interrupted; nothing was saved")

// The environment variables whose values may be saved, on request.
const (
	envTTSURL   = "AUDIOBOOK_TTS_URL"
	envTTSToken = "AUDIOBOOK_TTS_TOKEN"
	envTTSAPI   = "AUDIOBOOK_TTS_API"
	envTTSModel = "AUDIOBOOK_TTS_MODEL"
	envDataDir  = "AUDIOBOOK_DATA_DIR"
)

// clearToken is typed to remove a saved token.
const clearToken = "-"

// Options is what the questions need from the caller.
type Options struct {
	Terminal Terminal
	// Getenv gives the environment; HOME in it names the folder of the settings.
	Getenv func(string) string
	// Addr is where Studio listens. FlagDataDir is the value of --data-dir, if any.
	Addr        string
	FlagDataDir string

	// Replaced by tests.
	CheckTTS      func(ctx context.Context, service tts.Endpoint) error
	StudioRunning func(ctx context.Context, addr string) bool
	freeSpace     func(dir string) (uint64, error)
	copied        func(temp string)
	saving        func() // runs between the copy and the save
}

// answers are the values being collected.
type answers struct {
	dataDir, ttsURL, ttsToken string
	// ttsAPI is empty when the settings are to name none, which means the Audiobook TTS API.
	ttsAPI, ttsModel string
	// signIn holds the sign-in settings to save, by setting name; a setting that is missing is removed.
	signIn map[string]string
}

func (a answers) api() string {
	if a.ttsAPI == "" {
		return tts.APIAudiobook
	}
	return a.ttsAPI
}

type session struct {
	Options
	out    io.Writer
	home   string
	saved  studiocfg.Settings
	values answers
	// token is the present token and tokenFor the address it belongs to. values.ttsToken is what will be
	// saved, which is nothing when the address is another one.
	token, tokenFor string
}

// Run asks the questions, copies the Books on the first run and saves the settings. When it returns an
// error, nothing was saved and no folder of Books changed.
func Run(ctx context.Context, o Options) error {
	if o.CheckTTS == nil {
		o.CheckTTS = CheckTTS
	}
	if o.StudioRunning == nil {
		o.StudioRunning = StudioAnswers
	}
	if o.freeSpace == nil {
		o.freeSpace = disk.Free
	}
	s := &session{Options: o, out: o.Terminal, home: config.HomeDir(o.Getenv)}
	if s.home == "" {
		return errors.New("setup needs a home folder for its settings; there is none")
	}
	path := studiocfg.SettingsPath(s.home)
	var err error
	if s.saved, err = studiocfg.ReadSettings(path); err != nil {
		return err
	}
	err = s.run(ctx, path)
	if errors.Is(err, context.Canceled) || errors.Is(err, io.EOF) {
		return ErrInterrupted
	}
	return err
}

func (s *session) run(ctx context.Context, path string) error {
	v := s.saved.Values
	s.values = answers{
		dataDir: studiocfg.ExpandHome(v[studiocfg.SettingDataDir], s.home),
		ttsURL:  v[studiocfg.SettingTTSURL],

		ttsAPI:   v[studiocfg.SettingTTSAPI],
		ttsModel: v[studiocfg.SettingTTSModel],
		signIn:   map[string]string{},
	}
	s.token = v[studiocfg.SettingTTSToken]
	if s.values.dataDir == "" {
		s.values.dataDir = studiocfg.DefaultDataDir(s.home)
	}
	if s.values.ttsURL == "" {
		s.values.ttsURL = studiocfg.DefaultTTSURL
	}
	s.tokenFor, s.values.ttsToken = s.values.ttsURL, s.token

	fmt.Fprintln(s.out, "Studio settings. Press Enter to accept the value in [brackets].")
	fromEnv, err := s.askEnvironment(ctx)
	if err != nil {
		return err
	}
	if !fromEnv[envDataDir] {
		if err := s.askDataDir(ctx); err != nil {
			return err
		}
	}
	if err := s.askTTS(ctx, fromEnv); err != nil {
		return err
	}
	if err := s.askSignIn(ctx, fromEnv); err != nil {
		return err
	}
	return s.finish(ctx, path)
}

// askEnvironment offers to save the values of the environment. The result says which became answers.
func (s *session) askEnvironment(ctx context.Context) (map[string]bool, error) {
	var names []string
	all := []string{envDataDir, envTTSURL, envTTSAPI, envTTSModel, envTTSToken}
	for _, e := range signInEnvironment() {
		all = append(all, e.Env)
	}
	for _, name := range all {
		if strings.TrimSpace(s.Getenv(name)) != "" {
			names = append(names, name)
		}
	}
	used := map[string]bool{}
	if len(names) == 0 {
		return used, nil
	}
	fmt.Fprintf(s.out, "\nThese environment variables are set: %s\n", strings.Join(names, ", "))
	yes, err := s.confirm(ctx, "Save their values in the settings?", true)
	if err != nil || !yes {
		return used, err
	}
	for _, name := range names {
		value := s.Getenv(name)
		switch name {
		case envDataDir:
			dir, err := s.folder(studiocfg.DataDirFromEnv(strings.TrimSpace(value), s.home))
			if err != nil {
				return used, fmt.Errorf("%s: %w", name, err)
			}
			s.values.dataDir = dir
		case envTTSURL:
			value = strings.TrimRight(strings.TrimSpace(value), "/")
			if err := studiocfg.ValidateTTSURL(value); err != nil {
				return used, fmt.Errorf("%s %w", name, err)
			}
			s.values.ttsURL = value
		case envTTSAPI:
			value = strings.TrimSpace(value)
			if err := studiocfg.ValidateTTSAPI(value); err != nil {
				return used, fmt.Errorf("%s %w", name, err)
			}
			s.setAPI(value)
		case envTTSModel:
			value = strings.TrimSpace(value)
			if err := studiocfg.ValidateTTSModel(value); err != nil {
				return used, fmt.Errorf("%s %w", name, err)
			}
			s.values.ttsModel = value
		case envTTSToken:
			if err := config.ValidateToken(value); err != nil {
				return used, fmt.Errorf("%s %w", name, err)
			}
			s.values.ttsToken = value
			s.token = value
		default:
			if err := s.takeSignIn(name, value); err != nil {
				return used, err
			}
		}
		used[name] = true
	}
	return used, nil
}

func (s *session) confirm(ctx context.Context, question string, def bool) (bool, error) {
	hint := "[y/N]"
	if def {
		hint = "[Y/n]"
	}
	for {
		answer, err := s.Terminal.Line(ctx, question+" "+hint+": ")
		if err != nil {
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "":
			return def, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
		fmt.Fprintln(s.out, "Type y or n.")
	}
}

// folder turns a folder into a full path and refuses what cannot be saved or is a file.
func (s *session) folder(typed string) (string, error) {
	dir, err := filepath.Abs(typed)
	if err != nil {
		return "", err
	}
	if err := studiocfg.ValidateDataDir(dir); err != nil {
		return "", fmt.Errorf("the folder %w", err)
	}
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		return "", errors.New("this is a file, not a folder")
	}
	return dir, nil
}

func (s *session) askDataDir(ctx context.Context) error {
	fmt.Fprintln(s.out)
	for {
		typed, err := s.Terminal.Line(ctx, fmt.Sprintf("Folder for the Books [%s]: ", s.values.dataDir))
		if err != nil {
			return err
		}
		if typed = strings.TrimSpace(typed); typed == "" {
			return nil
		}
		dir, err := s.folder(studiocfg.ExpandHome(typed, s.home))
		if err != nil {
			fmt.Fprintf(s.out, "%v.\n", err)
			continue
		}
		s.values.dataDir = dir
		return nil
	}
}

// askTTS asks for the address, the API and the token until the service takes them or the author keeps them
// anyway.
func (s *session) askTTS(ctx context.Context, fromEnv map[string]bool) error {
	for {
		if !fromEnv[envTTSURL] {
			if err := s.askURL(ctx); err != nil {
				return err
			}
		}
		if !fromEnv[envTTSAPI] {
			if err := s.askAPI(ctx); err != nil {
				return err
			}
		}
		if s.values.api() == tts.APIOpenAI && !fromEnv[envTTSModel] {
			if err := s.askModel(ctx); err != nil {
				return err
			}
		}
		if err := s.askToken(ctx, fromEnv[envTTSToken]); err != nil {
			return err
		}
		if !tts.IsLocalAddress(s.values.ttsURL) {
			fmt.Fprintln(s.out, "This address is not on this computer or your local network: the text of your Books is sent there.")
		}
		fmt.Fprintln(s.out, "Checking the TTS service...")
		err := s.CheckTTS(ctx, tts.Endpoint{API: s.values.api(), URL: s.values.ttsURL, Token: s.values.ttsToken, Model: s.values.ttsModel})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			fmt.Fprintln(s.out, "The TTS service answered.")
			if s.values.api() == tts.APIOpenAI {
				fmt.Fprintln(s.out, "An OpenAI-compatible service lists no voices: add them in Studio, in the voice list of a Book.")
			}
			return nil
		}
		note := ""
		if errors.Is(err, ErrTokenRefused) && s.values.ttsToken == "" {
			note = " (no token was given)"
		}
		fmt.Fprintf(s.out, "Problem: %v%s.\nStudio works without the TTS service until something is narrated.\n", err, note)
		again, err := s.confirm(ctx, "Enter the address and token again? (no saves them as they are)", false)
		if err != nil || !again {
			return err
		}
		fromEnv = map[string]bool{}
	}
}

// setAPI keeps the settings free of ttsApi for someone who never chose the other one.
func (s *session) setAPI(api string) {
	if api == tts.APIAudiobook && s.saved.Values[studiocfg.SettingTTSAPI] != tts.APIAudiobook {
		api = ""
	}
	s.values.ttsAPI = api
}

func (s *session) askAPI(ctx context.Context) error {
	for {
		typed, err := s.Terminal.Line(ctx, fmt.Sprintf("API the service speaks, audiobook or openai [%s]: ", s.values.api()))
		if err != nil {
			return err
		}
		if typed = strings.ToLower(strings.TrimSpace(typed)); typed == "" {
			return nil
		}
		if err := studiocfg.ValidateTTSAPI(typed); err != nil {
			fmt.Fprintln(s.out, "Type audiobook (the Audiobook TTS API) or openai (an OpenAI-compatible one).")
			continue
		}
		s.setAPI(typed)
		return nil
	}
}

func (s *session) askModel(ctx context.Context) error {
	prompt := "Model to ask for: "
	if s.values.ttsModel != "" {
		prompt = fmt.Sprintf("Model to ask for [%s]: ", s.values.ttsModel)
	}
	for {
		typed, err := s.Terminal.Line(ctx, prompt)
		if err != nil {
			return err
		}
		if typed = strings.TrimSpace(typed); typed == "" {
			typed = s.values.ttsModel
		}
		if typed == "" {
			fmt.Fprintln(s.out, "An OpenAI-compatible service needs the name of a model.")
			continue
		}
		if err := studiocfg.ValidateTTSModel(typed); err != nil {
			fmt.Fprintf(s.out, "The model %v.\n", err)
			continue
		}
		s.values.ttsModel = typed
		return nil
	}
}

func (s *session) askURL(ctx context.Context) error {
	fmt.Fprintln(s.out)
	for {
		typed, err := s.Terminal.Line(ctx, fmt.Sprintf("TTS service address [%s]: ", s.values.ttsURL))
		if err != nil {
			return err
		}
		if typed = strings.TrimRight(strings.TrimSpace(typed), "/"); typed == "" {
			return nil
		}
		if err := studiocfg.ValidateTTSURL(typed); err != nil {
			fmt.Fprintf(s.out, "The address %v.\n", err)
			continue
		}
		s.values.ttsURL = typed
		return nil
	}
}

// askToken asks for the token. A token that is there is never printed, and it is offered only for the
// address it belongs to. The token of the environment belongs to whatever address is chosen.
func (s *session) askToken(ctx context.Context, fromEnv bool) error {
	if fromEnv {
		s.tokenFor = s.values.ttsURL
		return nil
	}
	offered := ""
	prompt := "TTS token [empty]: "
	if s.token != "" {
		if studiocfg.SameAddress(s.tokenFor, s.values.ttsURL) {
			offered, prompt = s.token, "TTS token (saved, Enter keeps it, - removes it): "
		} else {
			prompt = "TTS token (the saved one belongs to another address; Enter for none): "
		}
	}
	for {
		typed, err := s.Terminal.Secret(ctx, prompt)
		if err != nil {
			return err
		}
		typed = strings.TrimSpace(typed)
		if err := config.ValidateToken(typed); err != nil {
			fmt.Fprintf(s.out, "The token %v.\n", err)
			continue
		}
		switch typed {
		case "":
			s.values.ttsToken = offered
		case clearToken:
			s.values.ttsToken, s.token = "", ""
		default:
			s.values.ttsToken, s.token, s.tokenFor = typed, typed, s.values.ttsURL
		}
		return nil
	}
}

// finish copies the Books on the first run and saves the answers. When saving fails the copy is taken back,
// so nothing is said about the copy before the settings are saved.
func (s *session) finish(ctx context.Context, path string) (err error) {
	books, from := nothingPlaced(), ""
	if !s.saved.Answered() {
		if books, from, err = s.copyOldBooks(ctx); err != nil {
			return err
		}
	}
	defer func() {
		if err != nil {
			if kept := books.undo(); kept != nil {
				fmt.Fprintf(s.out, "%v.\n", kept)
			}
		}
	}()
	if s.saving != nil {
		s.saving()
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	changes := map[string]string{
		studiocfg.SettingDataDir:  s.values.dataDir,
		studiocfg.SettingTTSURL:   s.values.ttsURL,
		studiocfg.SettingTTSToken: s.values.ttsToken,
		studiocfg.SettingTTSAPI:   s.values.ttsAPI,
		studiocfg.SettingTTSModel: s.values.ttsModel,
	}
	for _, e := range signInEnvironment() {
		changes[e.Setting] = s.values.signIn[e.Setting] // empty removes it
	}
	if err = studiocfg.UpdateSettings(path, changes); err != nil {
		return fmt.Errorf("the settings were not saved: %w", err)
	}
	if from != "" {
		fmt.Fprintf(s.out, "Copied %d Book(s), %s, and compared every file.\n", books.books, size(uint64(books.bytes)))
		fmt.Fprintf(s.out, "The old folder %s was not changed. It is no longer used.\n", from)
	}
	s.report(path)
	return nil
}

// overrideDir is the folder this start uses instead of the chosen one, and what names it.
func (s *session) overrideDir() (dir, source string) {
	if s.FlagDataDir != "" {
		return s.FlagDataDir, "--data-dir"
	}
	if value := strings.TrimSpace(s.Getenv(envDataDir)); value != "" {
		return studiocfg.DataDirFromEnv(value, s.home), envDataDir
	}
	return "", ""
}

// copyOldBooks brings the Books of ./data to the chosen folder when only ./data has some. It returns the
// old folder when it copied.
func (s *session) copyOldBooks(ctx context.Context) (*placed, string, error) {
	old, chosen := config.LegacyDataDir, s.values.dataDir
	if !book.HasBooks(old) || sameFolder(old, chosen) || sameFolder(filepath.Join(old, book.BooksDir), filepath.Join(chosen, book.BooksDir)) {
		return nothingPlaced(), "", nil
	}
	from, err := filepath.Abs(old)
	if err != nil {
		return nil, "", err
	}
	if dir, source := s.overrideDir(); dir != "" && sameFolder(dir, old) {
		fmt.Fprintf(s.out, "\n%s names %s, which stays in use, so its Books are not copied to %s.\n", source, from, chosen)
		return nothingPlaced(), "", nil
	}
	if book.HasBooks(chosen) {
		fmt.Fprintf(s.out, "\nBoth %s and %s have Books. Nothing is copied; Studio uses %s.\n", from, chosen, chosen)
		return nothingPlaced(), "", nil
	}
	if s.StudioRunning(ctx, s.Addr) {
		return nil, "", fmt.Errorf("a Studio is running on %s; stop it and start again, so its Books can be copied. Nothing was saved", s.Addr)
	}
	// Held only when a copy really happens: without one, a running Studio does not stand in the way.
	for _, dir := range []string{old, chosen} {
		release, err := holdFolder(dir)
		if err != nil {
			return nil, "", err
		}
		defer release()
	}
	if left, _ := filepath.Glob(filepath.Join(chosen, tempPrefix+"*")); len(left) > 0 {
		fmt.Fprintf(s.out, "\nAn earlier copy did not finish. When no other setup is running, delete: %s\n", strings.Join(left, ", "))
	}
	fmt.Fprintf(s.out, "\nCopying the Books from %s to %s ...\n", from, chosen)
	done, err := copier{from: from, to: chosen, freeSpace: s.freeSpace, copied: s.copied}.run(ctx)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, "", err
		}
		return nil, "", fmt.Errorf("the Books were not copied: %w. Nothing was saved", err)
	}
	return done, from, nil
}

// holdFolder locks the data folder dir while its Books are copied, when a Studio or a restore ever used it, and
// finishes a restore that was interrupted there, so that no Book is left behind. Any other folder stays as it is.
func holdFolder(dir string) (release func(), err error) {
	release = func() {}
	_, statErr := os.Lstat(filepath.Join(dir, disk.LockName))
	pending := backup.Pending(dir)
	if errors.Is(statErr, fs.ErrNotExist) && !pending {
		return release, nil
	}
	unlock, err := disk.Lock(dir)
	if errors.Is(err, disk.ErrLocked) {
		return release, fmt.Errorf("%s: %w; stop it and start again. Nothing was saved", dir, err)
	}
	if err != nil {
		if pending {
			return release, fmt.Errorf("a restore did not finish in %s: %w", dir, err)
		}
		return release, nil // a file system that cannot lock
	}
	if pending {
		if _, err := backup.Recover(dir); err != nil {
			unlock()
			return release, err
		}
	}
	return unlock, nil
}

// report says where the settings are and what wins over them.
func (s *session) report(path string) {
	if s.saved.Answered() {
		old := studiocfg.ExpandHome(s.saved.Values[studiocfg.SettingDataDir], s.home)
		if old == "" {
			old = studiocfg.DefaultDataDir(s.home)
		}
		if !sameFolder(old, s.values.dataDir) && book.HasBooks(old) {
			fmt.Fprintf(s.out, "The Books stay in %s. Nothing is copied to %s.\n", old, s.values.dataDir)
		}
	}
	fmt.Fprintf(s.out, "\nSaved the settings to %s\n", path)
	if s.FlagDataDir != "" {
		fmt.Fprintln(s.out, "--data-dir was given: it wins over the saved folder while it is used.")
	}
	for _, e := range []struct {
		name string
		same func(value string) bool
	}{
		{envDataDir, func(v string) bool {
			return sameFolder(studiocfg.DataDirFromEnv(strings.TrimSpace(v), s.home), s.values.dataDir)
		}},
		{envTTSURL, func(v string) bool { return studiocfg.SameAddress(v, s.values.ttsURL) }},
		{envTTSToken, func(v string) bool { return v == s.values.ttsToken }},
		{envTTSAPI, func(v string) bool { return strings.TrimSpace(v) == s.values.api() }},
		{envTTSModel, func(v string) bool { return strings.TrimSpace(v) == s.values.ttsModel }},
	} {
		if value := s.Getenv(e.name); strings.TrimSpace(value) != "" && !e.same(value) {
			fmt.Fprintf(s.out, "%s is set: it wins over the saved value while it is set.\n", e.name)
		}
	}
	for _, e := range config.SignInSettings {
		value := strings.TrimSpace(s.Getenv(e.Env))
		if e.Env == config.EnvPublicURL || e.Env == config.EnvOIDCIssuer {
			value = strings.TrimRight(value, "/") // as it was saved
		}
		if value != "" && (e.Setting == "" || s.values.signIn[e.Setting] != value) {
			fmt.Fprintf(s.out, "%s is set: it applies while it is set.\n", e.Env)
		}
	}
}
