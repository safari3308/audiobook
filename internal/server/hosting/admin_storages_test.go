package hosting

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/audiomove"
	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/storage"
	_ "github.com/safari3308/audiobook/internal/storage/folder"
	_ "github.com/safari3308/audiobook/internal/storage/s3"
	"github.com/safari3308/audiobook/internal/storagesettings"
)

type fakeStorageAdmin struct {
	status   storagesettings.Status
	entries  []storagesettings.Entry
	checkErr error
	checkRes *storagesettings.ExistingLibrary
	addErr   error
	addRec   storagesettings.Record
	updErr   error
	updRec   storagesettings.Record
	rmErr    error
	lastIn   storagesettings.Input
	lastName string
	takeOver bool
	existing string
}

func (f *fakeStorageAdmin) Status() storagesettings.Status   { return f.status }
func (f *fakeStorageAdmin) Entries() []storagesettings.Entry { return f.entries }
func (f *fakeStorageAdmin) Check(_ context.Context, in storagesettings.Input, existingName string) (*storagesettings.ExistingLibrary, error) {
	f.lastIn = in
	f.existing = existingName
	return f.checkRes, f.checkErr
}
func (f *fakeStorageAdmin) Add(_ context.Context, in storagesettings.Input, takeOver bool) (storagesettings.Record, error) {
	f.lastIn = in
	f.takeOver = takeOver
	if f.addErr != nil {
		return storagesettings.Record{}, f.addErr
	}
	return f.addRec, nil
}
func (f *fakeStorageAdmin) Update(_ context.Context, name string, in storagesettings.Input) (storagesettings.Record, error) {
	f.lastName = name
	f.lastIn = in
	if f.updErr != nil {
		return storagesettings.Record{}, f.updErr
	}
	return f.updRec, nil
}
func (f *fakeStorageAdmin) Remove(_ context.Context, name string) error {
	f.lastName = name
	return f.rmErr
}

func newStorageAdminTestServer(t *testing.T, sa StorageAdmin, lib library.Storage, email string) (http.Handler, *http.Cookie) {
	t.Helper()
	svc := signInService(email)
	cfg := hostingcfg.Config{Addr: "127.0.0.1:0"}
	h := New(cfg, nil, "test", Deps{Library: lib, StorageAdmin: sa, Auth: svc})
	if email == "" {
		return h, nil
	}
	return h, signIn(t, h)
}

func storageJSONCall(h http.Handler, method, path string, cookie *http.Cookie, body string) *httptest.ResponseRecorder {
	req := localRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	req.Header.Set("Origin", "https://books.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestStorageAdminGuards(t *testing.T) {
	sa := &fakeStorageAdmin{status: storagesettings.Status{State: library.StateNone, HasMasterKey: true}}
	lib := notReadyLibrary{state: library.StateNone}

	routes := []struct {
		method, path, body string
	}{
		{http.MethodGet, "/api/admin/storage-kinds", ""},
		{http.MethodGet, "/api/admin/storages", ""},
		{http.MethodPost, "/api/admin/storages/check", `{}`},
		{http.MethodPost, "/api/admin/storages", `{}`},
		{http.MethodPut, "/api/admin/storages/main", `{}`},
		{http.MethodDelete, "/api/admin/storages/main", ""},
	}

	// Unauthenticated -> 401.
	unauth, _ := newStorageAdminTestServer(t, sa, lib, "")
	for _, rt := range routes {
		rec := storageJSONCall(unauth, rt.method, rt.path, nil, rt.body)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("unauth %s %s = %d, want 401", rt.method, rt.path, rec.Code)
		}
	}

	// Basic (non-admin) -> 403.
	basic, basicCookie := newStorageAdminTestServer(t, sa, lib, "fan@example.com")
	for _, rt := range routes {
		rec := storageJSONCall(basic, rt.method, rt.path, basicCookie, rt.body)
		if rec.Code != http.StatusForbidden {
			t.Errorf("basic %s %s = %d, want 403", rt.method, rt.path, rec.Code)
		}
	}
}

func TestStorageAdminCRUDCheckKindsAndAuditNoSecrets(t *testing.T) {
	var logBuf bytes.Buffer
	oldOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(oldOut)

	const secretVal = "SUPER_SECRET_VALUE_999"
	free := int64(123_000_000)
	used := int64(456_000)
	sa := &fakeStorageAdmin{
		status: storagesettings.Status{
			State:            library.StateReady,
			HasMasterKey:     true,
			RemovableEnvVars: []string{"AUDIOBOOK_S3_ENDPOINT"},
		},
		entries: []storagesettings.Entry{
			{
				Record: storagesettings.Record{
					Name:       "cloud",
					Label:      "Cloud",
					Kind:       "s3",
					Fields:     map[string]string{"endpoint": "s3.example.com", "region": "us-east-1", "bucket": "b"},
					Secrets:    map[string]string{"accessKey": "ENC1", "secretKey": "ENC2"},
					HasSecrets: map[string]bool{"accessKey": true, "secretKey": true},
					TakesAudio: true,
					Main:       true,
					UpdatedAt:  time.Now(),
				},
				State: library.StateReady,
			},
			{
				Record: storagesettings.Record{
					Name:       "lockednas",
					Label:      "Locked NAS",
					Kind:       "s3",
					Fields:     map[string]string{"endpoint": "nas.example.com", "region": "us-east-1", "bucket": "n"},
					HasSecrets: map[string]bool{"secretKey": true},
					TakesAudio: false,
				},
				State:  library.StateLocked,
				Reason: "locked: wrong master key",
			},
		},
		checkRes: &storagesettings.ExistingLibrary{ID: "lib1", BookCount: 3},
		addRec: storagesettings.Record{
			Name:       "nas",
			Label:      "NAS",
			Kind:       "s3",
			Fields:     map[string]string{"endpoint": "nas.example.com", "region": "us-east-1", "bucket": "b2"},
			Secrets:    map[string]string{"secretKey": secretVal},
			HasSecrets: map[string]bool{"secretKey": true},
			TakesAudio: true,
		},
		updRec: storagesettings.Record{
			Name:       "cloud",
			Label:      "Cloud 2",
			Kind:       "s3",
			Fields:     map[string]string{"endpoint": "s3.example.com", "region": "us-east-1", "bucket": "b"},
			Secrets:    map[string]string{"secretKey": secretVal},
			HasSecrets: map[string]bool{"accessKey": true, "secretKey": true},
			TakesAudio: true,
		},
	}

	lib := &stubAdminLib{
		storages: []library.AdminStorage{
			{
				StorageState: library.StorageState{Name: "main", Label: "Cloud", Main: true, Reachable: true, UsedBytes: &used},
				Configured:   true,
				Counted:      true,
				FreeBytes:    &free,
				TakesAudio:   true,
			},
			{
				StorageState: library.StorageState{Name: "orphan", Label: "orphan"},
				Configured:   false,
			},
		},
	}

	h, cookie := newStorageAdminTestServer(t, sa, lib, "boss@example.com")

	// 1. GET /api/admin/storage-kinds
	rec := storageJSONCall(h, http.MethodGet, "/api/admin/storage-kinds", cookie, "")
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("kinds = %d %q %s", rec.Code, rec.Header().Get("Cache-Control"), rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"id":"folder"`) || !strings.Contains(rec.Body.String(), `"id":"s3"`) {
		t.Fatalf("kinds body = %s", rec.Body)
	}

	// 2. GET /api/admin/storages
	rec = storageJSONCall(h, http.MethodGet, "/api/admin/storages", cookie, "")
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	if strings.Contains(body, "ENC1") || strings.Contains(body, "ENC2") {
		t.Fatalf("secrets leaked in list: %s", body)
	}
	var listResp struct {
		Storages []adminStorageView     `json:"storages"`
		Status   storagesettings.Status `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Storages) != 3 || listResp.Status.State != library.StateReady || len(listResp.Status.RemovableEnvVars) != 1 {
		t.Fatalf("unexpected list response: %+v", listResp)
	}
	if listResp.Storages[0].FreeBytes == nil || *listResp.Storages[0].FreeBytes != free {
		t.Fatalf("expected FreeBytes on main storage, got %+v", listResp.Storages[0])
	}
	if listResp.Storages[1].State != library.StateLocked {
		t.Fatalf("expected lockednas state locked, got %+v", listResp.Storages[1])
	}
	if listResp.Storages[2].State != "unconfigured" || listResp.Storages[2].Configured {
		t.Fatalf("expected orphan unconfigured, got %+v", listResp.Storages[2])
	}

	// 3. POST /api/admin/storages/check
	rec = storageJSONCall(h, http.MethodPost, "/api/admin/storages/check", cookie, `{"name":"main","label":"Main","kind":"folder","fields":{"folder":"main"}}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"bookCount":3`) {
		t.Fatalf("check = %d %s", rec.Code, rec.Body)
	}

	// 4. POST /api/admin/storages (first without takeOver -> 409, then with takeOver -> 201)
	sa.addErr = &storagesettings.TakeOverRequiredError{Existing: storagesettings.ExistingLibrary{ID: "lib1", BookCount: 3}}
	rec = storageJSONCall(h, http.MethodPost, "/api/admin/storages", cookie, `{"name":"nas","label":"NAS","kind":"s3","fields":{"endpoint":"nas.example.com","region":"us-east-1","bucket":"b2"},"secrets":{"secretKey":"`+secretVal+`"},"takesAudio":true}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"takeover_required"`) || strings.Contains(rec.Body.String(), secretVal) {
		t.Fatalf("takeover prompt = %d %s", rec.Code, rec.Body)
	}
	sa.addErr = nil
	rec = storageJSONCall(h, http.MethodPost, "/api/admin/storages", cookie, `{"name":"nas","label":"NAS","kind":"s3","fields":{"endpoint":"nas.example.com","region":"us-east-1","bucket":"b2"},"secrets":{"secretKey":"`+secretVal+`"},"takesAudio":true,"takeOver":true}`)
	if rec.Code != http.StatusCreated || !sa.takeOver || strings.Contains(rec.Body.String(), secretVal) {
		t.Fatalf("add = %d takeOver=%v body=%s", rec.Code, sa.takeOver, rec.Body)
	}

	// 5. PUT /api/admin/storages/cloud
	rec = storageJSONCall(h, http.MethodPut, "/api/admin/storages/cloud", cookie, `{"label":"Cloud 2","fields":{"endpoint":"s3.example.com","region":"us-east-1","bucket":"b"},"secrets":{"secretKey":"`+secretVal+`"},"takesAudio":true}`)
	if rec.Code != http.StatusOK || sa.lastName != "cloud" || strings.Contains(rec.Body.String(), secretVal) {
		t.Fatalf("update = %d body=%s", rec.Code, rec.Body)
	}

	// 6. DELETE /api/admin/storages/nas
	rec = storageJSONCall(h, http.MethodDelete, "/api/admin/storages/nas", cookie, "")
	if rec.Code != http.StatusNoContent || sa.lastName != "nas" {
		t.Fatalf("remove = %d name=%q", rec.Code, sa.lastName)
	}

	// Verify audit logs contain admin, storage, and changed field names, NEVER secret values.
	logs := logBuf.String()
	if strings.Contains(logs, secretVal) {
		t.Fatalf("secret leaked in audit logs: %s", logs)
	}
	for _, want := range []string{
		`action=add admin="Ann" storage="nas"`,
		`secretKey`,
		`action=update admin="Ann" storage="cloud" fields=label,secretKey`,
		`action=remove admin="Ann" storage="nas"`,
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("audit log missing %q:\n%s", want, logs)
		}
	}
}

func TestStorageAdminErrorMappingAndNotReadyList(t *testing.T) {
	sa := &fakeStorageAdmin{
		status: storagesettings.Status{State: library.StateLocked, ReadOnly: true, ReadOnlyReason: "master_key_missing"},
		entries: []storagesettings.Entry{
			{Record: storagesettings.Record{Name: "main", Label: "Main", Kind: "s3", Main: true}, State: library.StateLocked, Reason: "wrong key"},
		},
	}
	lib := notReadyLibrary{state: library.StateLocked}
	h, cookie := newStorageAdminTestServer(t, sa, lib, "boss@example.com")

	// GET /api/admin/storages stays 200 even when Library is locked so Admin can fix it.
	rec := storageJSONCall(h, http.MethodGet, "/api/admin/storages", cookie, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"readOnly":true`) {
		t.Fatalf("locked list = %d %s", rec.Code, rec.Body)
	}

	// Non-JSON content type and bad JSON return 400.
	req := localRequest(http.MethodPost, "/api/admin/storages", strings.NewReader("x=1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://books.example")
	req.AddCookie(cookie)
	badCT := httptest.NewRecorder()
	h.ServeHTTP(badCT, req)
	if badCT.Code != http.StatusBadRequest {
		t.Fatalf("bad content-type = %d, want 400", badCT.Code)
	}
	if rec := storageJSONCall(h, http.MethodPost, "/api/admin/storages/check", cookie, "{bad"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json = %d, want 400", rec.Code)
	}

	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"check_failed", &storage.CheckError{Step: storage.CheckStepWrite, Err: storage.ErrAccessDenied}, http.StatusUnprocessableEntity, "check_failed"},
		{"storage_in_use", &library.StorageInUseError{Storage: "NAS", Reasons: []string{"1 book(s)"}}, http.StatusConflict, "storage_in_use"},
		{"not_ready", &library.NotReadyError{State: library.StateLocked}, http.StatusServiceUnavailable, "library_locked"},
		{"read_only", storagesettings.ErrReadOnly, http.StatusConflict, "storage_read_only"},
		{"master_key", storagesettings.ErrMasterKeyRequired, http.StatusBadRequest, "master_key_required"},
		{"not_found", storagesettings.ErrNotFound, http.StatusNotFound, "storage_not_found"},
		{"exists", storagesettings.ErrExists, http.StatusConflict, "storage_exists"},
		{"invalid", storagesettings.ErrInvalid, http.StatusBadRequest, "invalid_storage"},
		{"internal", errors.New("boom"), http.StatusInternalServerError, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sa.rmErr = tc.err
			rec := storageJSONCall(h, http.MethodDelete, "/api/admin/storages/main", cookie, "")
			if rec.Code != tc.status {
				t.Fatalf("%s: status = %d, want %d (%s)", tc.name, rec.Code, tc.status, rec.Body)
			}
			if tc.code != "" && !strings.Contains(rec.Body.String(), `"code":"`+tc.code+`"`) {
				t.Fatalf("%s: body = %s, want code %q", tc.name, rec.Body, tc.code)
			}
			if tc.code == "check_failed" && strings.Contains(rec.Body.String(), "check failed at") {
				t.Fatalf("check_failed duplicated prefix: %s", rec.Body)
			}
		})
	}
}

type stubMoves struct {
	gotTo string
}

func (m *stubMoves) List(context.Context) ([]audiomove.Move, error) { return nil, nil }
func (m *stubMoves) AddAll(_ context.Context, books []string, to, _ string) []error {
	m.gotTo = to
	return make([]error, len(books))
}
func (m *stubMoves) Continue(context.Context, int64) error { return nil }
func (m *stubMoves) Cancel(context.Context, int64) error   { return nil }

func TestAdminMovesNormalizesCustomMainStorageName(t *testing.T) {
	sa := &fakeStorageAdmin{
		status: storagesettings.Status{State: library.StateReady, HasMasterKey: true},
		entries: []storagesettings.Entry{
			{Record: storagesettings.Record{Name: "cloud", Label: "Cloud", Main: true}, State: library.StateReady},
			{Record: storagesettings.Record{Name: "nas", Label: "NAS"}, State: library.StateReady},
		},
	}
	mv := &stubMoves{}
	svc := signInService("boss@example.com")
	h := New(hostingcfg.Config{Addr: "127.0.0.1:0"}, nil, "test", Deps{Library: &stubAdminLib{}, Moves: mv, StorageAdmin: sa, Auth: svc})
	cookie := signIn(t, h)
	rec := storageJSONCall(h, http.MethodPost, "/api/admin/audio-moves", cookie, `{"books":["111111111111"],"to":"cloud"}`)
	if rec.Code != http.StatusOK || mv.gotTo != library.MainStorageName() {
		t.Fatalf("audio-moves = %d %s gotTo=%q, want %q", rec.Code, rec.Body, mv.gotTo, library.MainStorageName())
	}
}

type stubAdminLib struct {
	notReadyLibrary
	storages []library.AdminStorage
}

func (s *stubAdminLib) AdminStorages(context.Context) []library.AdminStorage { return s.storages }
