package hosting

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"mime"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/server/web"
	"github.com/safari3308/audiobook/internal/storage"
	"github.com/safari3308/audiobook/internal/storagesettings"
)

// StorageAdmin manages Hosting Storage settings persisted in app.db (spec 039).
type StorageAdmin interface {
	Status() storagesettings.Status
	Entries() []storagesettings.Entry
	Check(ctx context.Context, in storagesettings.Input, existingName string) (*storagesettings.ExistingLibrary, error)
	Add(ctx context.Context, in storagesettings.Input, takeOver bool) (storagesettings.Record, error)
	Update(ctx context.Context, name string, in storagesettings.Input) (storagesettings.Record, error)
	Remove(ctx context.Context, name string) error
}

const (
	maxStorageBody        = 16 << 10
	storageAdminOpTimeout = 30 * time.Second
)

type adminStorageView struct {
	Name          string            `json:"name"`
	Label         string            `json:"label"`
	Kind          string            `json:"kind,omitempty"`
	Main          bool              `json:"main"`
	State         string            `json:"state,omitempty"`
	Reason        string            `json:"reason,omitempty"`
	Reachable     bool              `json:"reachable"`
	Configured    bool              `json:"configured"`
	Counted       bool              `json:"counted"`
	UsedBytes     *int64            `json:"usedBytes"`
	FreeBytes     *int64            `json:"freeBytes,omitempty"`
	LimitBytes    int64             `json:"limitBytes"`
	FreeingBytes  int64             `json:"freeingBytes"`
	RetiringBytes int64             `json:"retiringBytes"`
	RetiringUntil *time.Time        `json:"retiringUntil,omitempty"`
	TakesAudio    bool              `json:"takesAudio"`
	Fields        map[string]string `json:"fields,omitempty"`
	HasSecrets    map[string]bool   `json:"hasSecrets,omitempty"`
}

type storageRequest struct {
	ExistingName string            `json:"existingName,omitempty"`
	Name         string            `json:"name"`
	Label        string            `json:"label"`
	Kind         string            `json:"kind"`
	Fields       map[string]string `json:"fields"`
	Secrets      map[string]string `json:"secrets,omitempty"`
	LimitBytes   int64             `json:"limitBytes"`
	TakesAudio   bool              `json:"takesAudio"`
	TakeOver     bool              `json:"takeOver,omitempty"`
}

func (r storageRequest) toInput() storagesettings.Input {
	return storagesettings.Input{
		Name:       r.Name,
		Label:      r.Label,
		Kind:       r.Kind,
		Fields:     r.Fields,
		Secrets:    r.Secrets,
		LimitBytes: r.LimitBytes,
		TakesAudio: r.TakesAudio,
	}
}

// registerHostingStorageAdmin adds the Admin routes for managing Storages and listing kinds (spec 039).
func registerHostingStorageAdmin(mux *http.ServeMux, sa StorageAdmin, lib library.Storage, admin adminFunc, events *AdminEvents) {
	h := &hostingStorageAdmin{sa: sa, lib: lib, events: events}
	route := func(pattern string, fn func(http.ResponseWriter, *http.Request, string)) {
		mux.HandleFunc(pattern, admin(func(w http.ResponseWriter, r *http.Request, name string) {
			w.Header().Set("Cache-Control", "no-store")
			fn(w, r, name)
		}))
	}
	route("GET "+adminBase+"/storage-kinds", h.kinds)
	route("GET "+adminBase+"/storages", h.list)
	route("POST "+adminBase+"/storages/check", h.check)
	route("POST "+adminBase+"/storages", h.add)
	route("PUT "+adminBase+"/storages/{name}", h.update)
	route("DELETE "+adminBase+"/storages/{name}", h.remove)
}

type hostingStorageAdmin struct {
	sa     StorageAdmin
	lib    library.Storage
	events *AdminEvents
}

func (h *hostingStorageAdmin) kinds(w http.ResponseWriter, _ *http.Request, _ string) {
	web.WriteJSON(w, http.StatusOK, map[string]any{"kinds": storage.Kinds()})
}

func (h *hostingStorageAdmin) list(w http.ResponseWriter, r *http.Request, _ string) {
	status := h.sa.Status()
	entries := h.sa.Entries()

	liveByName := map[string]library.AdminStorage{}
	var unconfigured []library.AdminStorage
	if status.State == library.StateReady && h.lib != nil {
		entryNames := make(map[string]bool, len(entries))
		for _, e := range entries {
			entryNames[e.Name] = true
		}
		for _, as := range h.lib.AdminStorages(r.Context()) {
			key := as.Name
			if as.Main {
				for _, e := range entries {
					if e.Main {
						key = e.Name
						break
					}
				}
			}
			if !as.Configured && !entryNames[key] {
				unconfigured = append(unconfigured, as)
				continue
			}
			liveByName[key] = as
		}
	}

	out := make([]adminStorageView, 0, len(entries)+len(unconfigured))
	for _, e := range entries {
		view := adminStorageView{
			Name:       e.Name,
			Label:      e.Label,
			Kind:       e.Kind,
			Main:       e.Main,
			State:      e.State,
			Reason:     e.Reason,
			Configured: true,
			TakesAudio: e.TakesAudio,
			LimitBytes: e.LimitBytes,
			Fields:     e.Fields,
			HasSecrets: e.HasSecrets,
		}
		if as, ok := liveByName[e.Name]; ok {
			view.Reachable = as.Reachable
			view.Counted = as.Counted
			view.UsedBytes = as.UsedBytes
			view.FreeBytes = as.FreeBytes
			view.FreeingBytes = as.FreeingBytes
			view.RetiringBytes = as.RetiringBytes
			view.RetiringUntil = as.RetiringUntil
			if view.State == library.StateReady && !as.Reachable {
				view.State = library.StateUnreachable
				view.Reason = "storage cannot be reached or used right now"
			}
		}
		out = append(out, view)
	}
	for _, as := range unconfigured {
		out = append(out, adminStorageView{
			Name:          as.Name,
			Label:         as.Label,
			Main:          as.Main,
			State:         "unconfigured",
			Reachable:     false,
			Configured:    false,
			Counted:       as.Counted,
			UsedBytes:     as.UsedBytes,
			FreeBytes:     as.FreeBytes,
			LimitBytes:    as.LimitBytes,
			FreeingBytes:  as.FreeingBytes,
			RetiringBytes: as.RetiringBytes,
			RetiringUntil: as.RetiringUntil,
			TakesAudio:    as.TakesAudio,
		})
	}
	web.WriteJSON(w, http.StatusOK, map[string]any{"storages": out, "status": status})
}

func (h *hostingStorageAdmin) check(w http.ResponseWriter, r *http.Request, _ string) {
	req, ok := decodeStorageRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), storageAdminOpTimeout)
	defer cancel()
	existing, err := h.sa.Check(ctx, req.toInput(), req.ExistingName)
	if err != nil {
		writeStorageAdminError(w, err)
		return
	}
	body := map[string]any{"ok": true}
	if existing != nil {
		body["existingLibrary"] = existing
	}
	web.WriteJSON(w, http.StatusOK, body)
}

func (h *hostingStorageAdmin) add(w http.ResponseWriter, r *http.Request, adminName string) {
	req, ok := decodeStorageRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), storageAdminOpTimeout)
	defer cancel()
	in := req.toInput()
	rec, err := h.sa.Add(ctx, in, req.TakeOver)
	if err != nil {
		writeStorageAdminError(w, err)
		return
	}
	fields := addedFieldNames(rec, in)
	log.Printf("storage admin: action=add admin=%q storage=%q kind=%q fields=%s", adminName, rec.Name, rec.Kind, strings.Join(fields, ","))
	h.events.EmitInvalidation(EventStorages)
	web.WriteJSON(w, http.StatusCreated, rec)
}

func (h *hostingStorageAdmin) update(w http.ResponseWriter, r *http.Request, adminName string) {
	name := r.PathValue("name")
	req, ok := decodeStorageRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), storageAdminOpTimeout)
	defer cancel()
	var before *storagesettings.Record
	for _, e := range h.sa.Entries() {
		if e.Name == name {
			cp := e.Record
			before = &cp
			break
		}
	}
	in := req.toInput()
	rec, err := h.sa.Update(ctx, name, in)
	if err != nil {
		writeStorageAdminError(w, err)
		return
	}
	fields := changedFieldNames(before, rec, in)
	log.Printf("storage admin: action=update admin=%q storage=%q fields=%s", adminName, rec.Name, strings.Join(fields, ","))
	h.events.EmitInvalidation(EventStorages)
	web.WriteJSON(w, http.StatusOK, rec)
}

func (h *hostingStorageAdmin) remove(w http.ResponseWriter, r *http.Request, adminName string) {
	name := r.PathValue("name")
	if err := h.sa.Remove(r.Context(), name); err != nil {
		writeStorageAdminError(w, err)
		return
	}
	log.Printf("storage admin: action=remove admin=%q storage=%q", adminName, name)
	h.events.EmitInvalidation(EventStorages)
	w.WriteHeader(http.StatusNoContent)
}

func decodeStorageRequest(w http.ResponseWriter, r *http.Request) (storageRequest, bool) {
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		web.WriteError(w, http.StatusBadRequest, "expected JSON body")
		return storageRequest{}, false
	}
	var req storageRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxStorageBody))
	if err := dec.Decode(&req); err != nil {
		web.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return storageRequest{}, false
	}
	return req, true
}

func writeStorageAdminError(w http.ResponseWriter, err error) {
	var (
		toErr    *storagesettings.TakeOverRequiredError
		checkErr *storage.CheckError
		inUseErr *library.StorageInUseError
		nrErr    *library.NotReadyError
	)
	switch {
	case errors.As(err, &toErr):
		web.WriteJSON(w, http.StatusConflict, map[string]any{
			"error":           toErr.Error(),
			"code":            "takeover_required",
			"existingLibrary": toErr.Existing,
		})
	case errors.As(err, &checkErr):
		msg := ""
		if checkErr.Err != nil {
			msg = checkErr.Err.Error()
		}
		web.WriteJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": msg,
			"code":  "check_failed",
			"step":  checkErr.Step,
		})
	case errors.As(err, &inUseErr):
		web.WriteJSON(w, http.StatusConflict, map[string]any{
			"error":   inUseErr.Error(),
			"code":    "storage_in_use",
			"storage": inUseErr.Storage,
			"reasons": inUseErr.Reasons,
		})
	case errors.As(err, &nrErr):
		web.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": nrErr.Error(),
			"code":  nrErr.Code(),
		})
	case errors.Is(err, storagesettings.ErrReadOnly):
		web.WriteJSON(w, http.StatusConflict, map[string]any{
			"error": err.Error(),
			"code":  "storage_read_only",
		})
	case errors.Is(err, storagesettings.ErrMasterKeyRequired):
		web.WriteJSON(w, http.StatusBadRequest, map[string]any{
			"error": err.Error(),
			"code":  "master_key_required",
		})
	case errors.Is(err, storagesettings.ErrNotFound):
		web.WriteJSON(w, http.StatusNotFound, map[string]any{
			"error": "storage not found",
			"code":  "storage_not_found",
		})
	case errors.Is(err, storagesettings.ErrExists):
		web.WriteJSON(w, http.StatusConflict, map[string]any{
			"error": err.Error(),
			"code":  "storage_exists",
		})
	case errors.Is(err, storagesettings.ErrInvalid):
		web.WriteJSON(w, http.StatusBadRequest, map[string]any{
			"error": strings.TrimPrefix(err.Error(), storagesettings.ErrInvalid.Error()+": "),
			"code":  "invalid_storage",
		})
	default:
		log.Printf("hosting storage admin: %v", err)
		web.WriteError(w, http.StatusInternalServerError, "internal error")
	}
}

func addedFieldNames(rec storagesettings.Record, in storagesettings.Input) []string {
	names := []string{"label", "limitBytes", "takesAudio"}
	for k := range rec.Fields {
		names = append(names, k)
	}
	for k, v := range in.Secrets {
		if v != "" {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	return names
}

func changedFieldNames(before *storagesettings.Record, after storagesettings.Record, in storagesettings.Input) []string {
	seen := map[string]bool{}
	var names []string
	add := func(k string) {
		if !seen[k] {
			seen[k] = true
			names = append(names, k)
		}
	}
	if before == nil || after.Label != before.Label {
		add("label")
	}
	if before == nil || after.LimitBytes != before.LimitBytes {
		add("limitBytes")
	}
	if before == nil || after.TakesAudio != before.TakesAudio {
		add("takesAudio")
	}
	for k, v := range after.Fields {
		if before == nil || before.Fields[k] != v {
			add(k)
		}
	}
	if before != nil {
		for k := range before.Fields {
			if _, ok := after.Fields[k]; !ok {
				add(k)
			}
		}
	}
	for k, v := range in.Secrets {
		if v != "" {
			add(k)
		}
	}
	sort.Strings(names)
	return names
}
