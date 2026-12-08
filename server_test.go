package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/denied-party-sanctions-screener/internal/screen"
)

var clock = time.Date(2026, 12, 8, 6, 0, 0, 0, time.UTC)

func newTestServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "data.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	srv := NewServer(store, ui)
	srv.now = func() time.Time { return clock }
	return srv, store
}

func do(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatalf("marshalling the request: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, target, reader)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

// upload posts list files the way the interface does.
func upload(t *testing.T, srv *Server, fields map[string]string, files ...string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	for _, name := range files {
		raw, err := os.ReadFile(filepath.Join("internal", "screen", "testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		part, _ := mw.CreateFormFile("file", name)
		_, _ = part.Write(raw)
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/lists", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func loadAll(t *testing.T, srv *Server) {
	t.Helper()
	for src, files := range map[string][]string{
		"ofac-sdn": {"sdn.csv", "alt.csv", "add.csv"}, "un": {"un.xml"}, "eu": {"eu.xml"}, "uk": {"uk.csv"},
	} {
		if rec := upload(t, srv, map[string]string{"source": src, "by": "Asha"}, files...); rec.Code != http.StatusOK {
			t.Fatalf("import %s = %d: %s", src, rec.Code, rec.Body)
		}
	}
}

func TestServerServesTheEmbeddedInterface(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := do(t, srv, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<!DOCTYPE html>") {
		t.Fatalf("GET / = %d %q", rec.Code, rec.Body.String())
	}
	for _, header := range []string{"X-Content-Type-Options", "Referrer-Policy", "Cache-Control"} {
		if rec.Header().Get(header) == "" {
			t.Errorf("%s is not set", header)
		}
	}
}

func TestTheRealInterfaceIsEmbedded(t *testing.T) {
	raw, err := webFiles.ReadFile("web/index.html")
	if err != nil || !bytes.Contains(raw, []byte("Content-Security-Policy")) {
		t.Fatalf("embedded index.html missing or without a CSP: %v", err)
	}
	for _, f := range []string{"web/assets/app.js", "web/assets/style.css", "web/assets/theme-init.js", "web/assets/accent.css"} {
		if _, err := webFiles.ReadFile(f); err != nil {
			t.Errorf("%s not embedded: %v", f, err)
		}
	}
}

func TestStateOnAnEmptyRegister(t *testing.T) {
	srv, store := newTestServer(t)
	state := decode[stateResponse](t, do(t, srv, http.MethodGet, "/api/state", nil))
	if state.DataFile != store.Path() || len(state.Lists) != 0 || len(state.Sources) != 5 || len(state.Countries) < 240 {
		t.Errorf("state %+v", state)
	}
	if state.Settings.ReviewAt != screen.DefaultReviewAt || len(state.RedFlags) == 0 || len(state.Dispositions) != 4 {
		t.Errorf("defaults missing: %+v", state.Settings)
	}
}

func TestImportScreenDecideEndToEnd(t *testing.T) {
	srv, store := newTestServer(t)
	loadAll(t, srv)

	state := decode[stateResponse](t, do(t, srv, http.MethodGet, "/api/state", nil))
	if len(state.Lists) != 4 || state.LogEntries != 4 {
		t.Fatalf("lists %d log %d", len(state.Lists), state.LogEntries)
	}

	rec := do(t, srv, http.MethodPost, "/api/screen", map[string]any{
		"parties":   []map[string]string{{"role": "buyer", "name": "Veltramos Holding LLC", "country": "IR"}},
		"reference": "PI-7", "by": "Asha",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("screen = %d: %s", rec.Code, rec.Body)
	}
	entry := decode[screen.LogEntry](t, rec)
	if entry.ID != "S-000005" || entry.Screening.Outcome != screen.OutcomeStop || entry.Screening.Parties[0].Matches[0].EntryID != "101" {
		t.Fatalf("entry %+v", entry)
	}

	// A strong match cannot be waved through as "no match".
	if rec := do(t, srv, http.MethodPost, "/api/decision", map[string]string{"screeningId": entry.ID, "disposition": "no-match"}); rec.Code != http.StatusBadRequest {
		t.Errorf("no-match on a strong match = %d", rec.Code)
	}
	rec = do(t, srv, http.MethodPost, "/api/decision", map[string]string{"screeningId": entry.ID, "disposition": "true-match", "note": "OFAC 101", "by": "Asha"})
	if rec.Code != http.StatusOK {
		t.Fatalf("decision = %d: %s", rec.Code, rec.Body)
	}

	row := decode[logRow](t, do(t, srv, http.MethodGet, "/api/log/entry?id="+entry.ID, nil))
	if row.Latest == nil || row.Latest.Decision.Disposition != "true-match" {
		t.Errorf("latest decision missing: %+v", row.Latest)
	}
	if rec := do(t, srv, http.MethodGet, "/api/log/entry?id=S-404", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown entry = %d", rec.Code)
	}

	logs := decode[logResponse](t, do(t, srv, http.MethodGet, "/api/log?kind=screening", nil))
	if logs.Total != 6 || len(logs.Entries) != 1 || logs.Entries[0].Latest == nil {
		t.Errorf("log %+v", logs)
	}
	if got := decode[logResponse](t, do(t, srv, http.MethodGet, "/api/log?q=pi-7", nil)); len(got.Entries) != 2 {
		t.Errorf("search by reference found %d", len(got.Entries))
	}
	if rec := do(t, srv, http.MethodGet, "/api/log?limit=0", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("limit 0 = %d", rec.Code)
	}

	v := decode[screen.Verification](t, do(t, srv, http.MethodGet, "/api/log/verify", nil))
	if !v.OK || v.Entries != 6 {
		t.Errorf("verify %+v", v)
	}

	// The data file on disk reloads into the same, verifiable log.
	again, err := OpenStore(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	again.Read(func(r *screen.Register) {
		if len(r.Log) != 6 || !r.VerifyLog().OK || len(r.Lists) != 4 {
			t.Errorf("reloaded: log %d lists %d", len(r.Log), len(r.Lists))
		}
	})
	info, err := os.Stat(store.Path())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v %v", info.Mode(), err)
	}
}

func TestScreenRefusesBadRequests(t *testing.T) {
	srv, store := newTestServer(t)
	for _, body := range []any{
		map[string]any{"parties": []any{}},
		map[string]any{"parties": []map[string]string{{"name": "x", "country": "Atlantis"}}},
		map[string]any{"parties": []map[string]string{{"name": "x"}}, "surprise": true},
		"not json",
	} {
		if rec := do(t, srv, http.MethodPost, "/api/screen", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%v = %d", body, rec.Code)
		}
	}
	store.Read(func(r *screen.Register) {
		if len(r.Log) != 0 {
			t.Errorf("refused requests logged: %d", len(r.Log))
		}
	})
}

func TestImportRefusals(t *testing.T) {
	srv, _ := newTestServer(t)
	cases := []struct {
		fields map[string]string
		files  []string
	}{
		{map[string]string{"source": "interpol"}, []string{"un.xml"}},
		{map[string]string{"source": "un"}, nil},
		{map[string]string{"source": "un"}, []string{"eu.xml"}},
		{map[string]string{"source": "custom"}, []string{"simple.csv"}},
		{map[string]string{"source": "demo"}, []string{"simple.csv"}},
	}
	for _, c := range cases {
		if rec := upload(t, srv, c.fields, c.files...); rec.Code != http.StatusBadRequest {
			t.Errorf("%v %v = %d: %s", c.fields, c.files, rec.Code, rec.Body)
		}
	}
	rec := upload(t, srv, map[string]string{"source": "custom", "label": "Bank restricted"}, "simple.csv")
	if rec.Code != http.StatusOK {
		t.Fatalf("custom import = %d: %s", rec.Code, rec.Body)
	}
	if got := decode[importResponse](t, rec); got.Entry.List.Stamp.Source != "custom-bank-restricted" || got.Entry.List.Stamp.Entries != 2 {
		t.Errorf("custom %+v", got.Entry.List.Stamp)
	}
	if rec := do(t, srv, http.MethodDelete, "/api/lists?source=custom-bank-restricted", nil); rec.Code != http.StatusOK {
		t.Errorf("delete = %d", rec.Code)
	}
	if rec := do(t, srv, http.MethodDelete, "/api/lists?source=custom-bank-restricted", nil); rec.Code != http.StatusNotFound {
		t.Errorf("second delete = %d", rec.Code)
	}
}

func TestDemoListIsNeverAScreening(t *testing.T) {
	srv, _ := newTestServer(t)
	if rec := do(t, srv, http.MethodPost, "/api/demo", nil); rec.Code != http.StatusOK {
		t.Fatalf("demo = %d", rec.Code)
	}
	entry := decode[screen.LogEntry](t, do(t, srv, http.MethodPost, "/api/screen",
		map[string]any{"parties": []map[string]string{{"name": "Orlik Machine Works"}}}))
	if entry.Screening.Outcome != screen.OutcomeNotScreened || len(entry.Screening.Parties[0].Matches) == 0 {
		t.Errorf("demo screening %+v", entry.Screening)
	}
}

func TestBatchEndpoint(t *testing.T) {
	srv, _ := newTestServer(t)
	loadAll(t, srv)
	rec := do(t, srv, http.MethodPost, "/api/batch?by=Asha", "name,country\nGranville Marine,Panama\nSunrise Overseas,India\n")
	if rec.Code != http.StatusOK {
		t.Fatalf("batch = %d: %s", rec.Code, rec.Body)
	}
	out := decode[batchResponse](t, rec)
	if len(out.Rows) != 2 || out.Rows[0].Outcome != screen.OutcomeStop || out.Rows[1].Outcome != screen.OutcomeClear {
		t.Errorf("rows %+v", out.Rows)
	}
	if rec := do(t, srv, http.MethodPost, "/api/batch", "country\nIndia\n"); rec.Code != http.StatusBadRequest {
		t.Errorf("no name column = %d", rec.Code)
	}
}

func TestLogCSVEndpoint(t *testing.T) {
	srv, _ := newTestServer(t)
	loadAll(t, srv)
	do(t, srv, http.MethodPost, "/api/screen", map[string]any{"parties": []map[string]string{{"name": "Sunrise Overseas"}}})
	rec := do(t, srv, http.MethodGet, "/api/log.csv", nil)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("csv = %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	rows, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil || len(rows) != 6 {
		t.Errorf("rows %d %v", len(rows), err)
	}
}

func TestSettingsEndpoint(t *testing.T) {
	srv, _ := newTestServer(t)
	s := screen.DefaultSettings()
	s.ReviewAt, s.StrongAt, s.WatchCountries = 85, 97, []string{"Iran", "KP"}
	body := map[string]any{"reviewAt": s.ReviewAt, "strongAt": s.StrongAt, "staleDays": 14, "watchCountries": s.WatchCountries,
		"keywords": s.Keywords, "business": "Asha Exports", "by": "Asha"}
	rec := do(t, srv, http.MethodPut, "/api/settings", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings = %d: %s", rec.Code, rec.Body)
	}
	state := decode[stateResponse](t, rec)
	if state.Settings.ReviewAt != 85 || state.Settings.StaleDays != 14 || len(state.Settings.WatchCountries) != 2 || state.LogEntries != 1 {
		t.Errorf("state %+v", state.Settings)
	}
	body["reviewAt"] = 20
	if rec := do(t, srv, http.MethodPut, "/api/settings", body); rec.Code != http.StatusBadRequest {
		t.Errorf("bad threshold = %d", rec.Code)
	}
}
