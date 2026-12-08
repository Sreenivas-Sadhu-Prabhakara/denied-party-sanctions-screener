package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/denied-party-sanctions-screener/internal/screen"
)

// maxBodyBytes caps an ordinary request: a screening, a decision, a batch CSV.
const maxBodyBytes = 4 << 20 // 4 MiB

// maxListBytes caps a list upload. The EU XML is the largest of the four and
// runs to tens of megabytes; this leaves room for it to grow.
const maxListBytes = 256 << 20 // 256 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading the names of somebody's buyers.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/log", s.handleLog)
	s.mux.HandleFunc("GET /api/log/entry", s.handleLogEntry)
	s.mux.HandleFunc("GET /api/log/verify", s.handleVerify)
	s.mux.HandleFunc("GET /api/log.csv", s.handleLogCSV)

	s.mux.HandleFunc("POST /api/screen", s.handleScreen)
	s.mux.HandleFunc("POST /api/batch", s.handleBatch)
	s.mux.HandleFunc("POST /api/decision", s.handleDecision)
	s.mux.HandleFunc("POST /api/lists", s.handleImportList)
	s.mux.HandleFunc("DELETE /api/lists", s.handleRemoveList)
	s.mux.HandleFunc("POST /api/demo", s.handleDemo)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
}

// ---------- reads ----------

type stateResponse struct {
	Now          time.Time           `json:"now"`
	DataFile     string              `json:"dataFile"`
	Settings     screen.Settings     `json:"settings"`
	Defaults     screen.Settings     `json:"defaults"`
	Sources      []screen.SourceInfo `json:"sources"`
	Lists        []screen.ListStamp  `json:"lists"`
	Countries    []screen.Country    `json:"countries"`
	Roles        []string            `json:"roles"`
	RedFlags     []screen.RedFlag    `json:"redFlags"`
	Dispositions []screen.RedFlag    `json:"dispositions"`
	LogEntries   int                 `json:"logEntries"`
	SimpleHeader string              `json:"simpleHeader"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	out := stateResponse{
		Now: now.UTC().Truncate(time.Second), DataFile: s.store.Path(), Defaults: screen.DefaultSettings(),
		Sources: screen.KnownSources(), Lists: []screen.ListStamp{}, Countries: screen.Countries(),
		Roles: screen.Roles(), RedFlags: screen.RedFlags(), Dispositions: screen.Dispositions(),
		SimpleHeader: screen.SimpleHeader,
	}
	s.store.Read(func(reg *screen.Register) {
		out.Settings = reg.Settings
		for _, l := range reg.Lists {
			out.Lists = append(out.Lists, l.Stamp(now, reg.Settings.StaleDays))
		}
		out.LogEntries = len(reg.Log)
	})
	writeJSON(w, http.StatusOK, out)
}

// logRow is a log entry with the latest decision recorded against it, when it
// is a screening, so the interface can show where each screening stands.
type logRow struct {
	screen.LogEntry
	Latest *screen.LogEntry `json:"latest,omitempty"`
}

type logResponse struct {
	Total   int      `json:"total"`
	Entries []logRow `json:"entries"`
}

// handleLog lists the log newest first. kind filters by entry kind; q keeps
// the entries whose names, reference, note or ID contain the text; limit caps
// the count (default 200).
func (s *Server) handleLog(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	kind := strings.TrimSpace(query.Get("kind"))
	needle := strings.ToLower(strings.TrimSpace(query.Get("q")))
	limit := 200
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 5000 {
			writeError(w, http.StatusBadRequest, fmt.Errorf("limit %q must be a number from 1 to 5000", raw))
			return
		}
		limit = n
	}
	out := logResponse{Entries: []logRow{}}
	s.store.Read(func(reg *screen.Register) {
		out.Total = len(reg.Log)
		for i := len(reg.Log) - 1; i >= 0 && len(out.Entries) < limit; i-- {
			e := reg.Log[i]
			if kind != "" && e.Kind != kind {
				continue
			}
			if needle != "" && !strings.Contains(strings.ToLower(searchText(e)), needle) {
				continue
			}
			row := logRow{LogEntry: e}
			if e.Kind == screen.KindScreening {
				if d, ok := reg.LatestDecision(e.ID); ok {
					row.Latest = &d
				}
			}
			out.Entries = append(out.Entries, row)
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func searchText(e screen.LogEntry) string {
	parts := []string{e.ID, e.By, e.Reference}
	if e.Screening != nil {
		for _, p := range e.Screening.Parties {
			parts = append(parts, p.Party.Name)
		}
	}
	if e.Decision != nil {
		parts = append(parts, e.Decision.ScreeningID, e.Decision.Note)
	}
	if e.List != nil {
		parts = append(parts, e.List.Stamp.Label)
	}
	return strings.Join(parts, "\n")
}

func (s *Server) handleLogEntry(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	var (
		row   logRow
		found bool
	)
	s.store.Read(func(reg *screen.Register) {
		var e screen.LogEntry
		if e, found = reg.Find(id); found {
			row.LogEntry = e
			if d, ok := reg.LatestDecision(id); ok {
				row.Latest = &d
			}
		}
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("%q is not in the log", id))
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	var v screen.Verification
	s.store.Read(func(reg *screen.Register) { v = reg.VerifyLog() })
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleLogCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="screening-log.csv"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the owner simply downloads it again.
	s.store.Read(func(reg *screen.Register) { _ = reg.WriteLogCSV(w) })
}

// ---------- writes ----------

func (s *Server) handleScreen(w http.ResponseWriter, r *http.Request) {
	var in screen.Request
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var entry screen.LogEntry
	if err := s.store.Write(func(reg *screen.Register) error {
		var err error
		entry, err = reg.RecordScreening(in, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

type batchResponse struct {
	Rows []screen.BatchRow `json:"rows"`
}

func (s *Server) handleBatch(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to screen in one batch: %w", err))
		return
	}
	by := strings.TrimSpace(r.URL.Query().Get("by"))
	var out batchResponse
	if err := s.store.Write(func(reg *screen.Register) error {
		var err error
		out.Rows, err = reg.ScreenBatch(string(body), by, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type decisionRequest struct {
	screen.Decision
	By string `json:"by"`
}

func (s *Server) handleDecision(w http.ResponseWriter, r *http.Request) {
	var in decisionRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var entry screen.LogEntry
	if err := s.store.Write(func(reg *screen.Register) error {
		var err error
		entry, err = reg.Decide(in.Decision, in.By, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

type importResponse struct {
	Entry    screen.LogEntry `json:"entry"`
	Warnings []string        `json:"warnings"`
}

// handleImportList takes a multipart upload: a "source" field (ofac-sdn,
// ofac-cons, un, eu, uk, or "custom" with a "label"), an optional "by", and
// one or more "file" parts. The list is parsed in full before the register is
// touched, so a bad file leaves the list it would have replaced in place.
func (s *Server) handleImportList(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxListBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("could not read the upload: %w", err))
		return
	}
	defer r.MultipartForm.RemoveAll()

	label := strings.TrimSpace(r.FormValue("label"))
	var (
		source screen.Source
		err    error
	)
	if strings.EqualFold(strings.TrimSpace(r.FormValue("source")), "custom") {
		source, err = screen.CustomSource(label)
	} else {
		source, err = screen.ParseSource(r.FormValue("source"))
		label = ""
	}
	if err == nil && source == screen.Demo {
		err = errors.New("the demo list is loaded with its own button")
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	var files []screen.File
	for _, header := range r.MultipartForm.File["file"] {
		f, err := header.Open()
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("could not open %s: %w", header.Filename, err))
			return
		}
		raw, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("could not read %s: %w", header.Filename, err))
			return
		}
		files = append(files, screen.File{Name: header.Filename, Data: raw})
	}

	now := s.now()
	list, warnings, err := screen.Import(source, label, files, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if warnings == nil {
		warnings = []string{}
	}
	out := importResponse{Warnings: warnings}
	if err := s.store.Write(func(reg *screen.Register) error {
		out.Entry = reg.PutList(list, warnings, strings.TrimSpace(r.FormValue("by")), now)
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRemoveList(w http.ResponseWriter, r *http.Request) {
	source, err := screen.ParseSource(r.URL.Query().Get("source"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var entry screen.LogEntry
	if err := s.store.Write(func(reg *screen.Register) error {
		var err error
		entry, err = reg.RemoveList(source, strings.TrimSpace(r.URL.Query().Get("by")), s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) handleDemo(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	list, err := screen.DemoList(now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	var entry screen.LogEntry
	if err := s.store.Write(func(reg *screen.Register) error {
		entry = reg.PutList(list, nil, strings.TrimSpace(r.URL.Query().Get("by")), now)
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

type settingsRequest struct {
	screen.Settings
	By string `json:"by"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *screen.Register) error {
		_, err := reg.SetSettings(in.Settings, in.By, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
