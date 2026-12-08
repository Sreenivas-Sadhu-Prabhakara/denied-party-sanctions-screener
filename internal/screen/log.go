package screen

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Log entry kinds.
const (
	KindScreening = "screening"
	KindDecision  = "decision"
	KindList      = "list"
	KindSettings  = "settings"
)

// Dispositions a screener can record against a screening.
const (
	DispNoMatch       = "no-match"       // nothing came up, or what came up was looked at and is clearly not relevant
	DispFalsePositive = "false-positive" // a possible match was reviewed and is a different party
	DispEscalated     = "escalated"      // referred to a compliance adviser or the bank
	DispTrueMatch     = "true-match"     // the party is listed: do not deal
)

// Dispositions lists them with the words the interface shows.
func Dispositions() []RedFlag {
	return []RedFlag{
		{DispNoMatch, "Cleared — no match"},
		{DispFalsePositive, "Cleared — reviewed, a different party (say why)"},
		{DispEscalated, "Escalated — referred for advice, do not ship yet"},
		{DispTrueMatch, "Do not deal — the party is listed (say which entry)"},
	}
}

// Decision is a screener's disposition of an earlier screening. It is a new
// log entry, never an edit of the screening it refers to.
type Decision struct {
	ScreeningID string `json:"screeningId"`
	Disposition string `json:"disposition"`
	Note        string `json:"note,omitempty"`
}

// ListEvent records a list being imported, replaced or removed, with the
// file hashes, so the log shows which version was in force for every
// screening after it.
type ListEvent struct {
	Action   string    `json:"action"`
	Stamp    ListStamp `json:"stamp"`
	Warnings []string  `json:"warnings,omitempty"`
}

// LogEntry is one line of the screening log. The log is append-only and
// hash-chained: each entry carries the hash of the one before it, and its own
// hash covers everything in it including that link. Editing, deleting or
// reordering an entry in the data file breaks the chain from that point on,
// and VerifyLog says where.
type LogEntry struct {
	Seq       int        `json:"seq"`
	ID        string     `json:"id"`
	At        time.Time  `json:"at"`
	Kind      string     `json:"kind"`
	By        string     `json:"by,omitempty"`
	Reference string     `json:"reference,omitempty"`
	Screening *Result    `json:"screening,omitempty"`
	Decision  *Decision  `json:"decision,omitempty"`
	List      *ListEvent `json:"list,omitempty"`
	Settings  *Settings  `json:"settings,omitempty"`
	Prev      string     `json:"prev"`
	Hash      string     `json:"hash"`
}

// hashOf is the SHA-256 of the entry's JSON with the hash field empty.
func hashOf(e LogEntry) string {
	e.Hash = ""
	raw, err := json.Marshal(e)
	if err != nil {
		// Every field is a plain value; this cannot fail. If it ever did,
		// an empty hash fails verification rather than passing silently.
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (r *Register) append(e LogEntry) LogEntry {
	e.Seq = len(r.Log) + 1
	prefix := map[string]string{KindScreening: "S", KindDecision: "D", KindList: "L", KindSettings: "C"}[e.Kind]
	e.ID = fmt.Sprintf("%s-%06d", prefix, e.Seq)
	// Stored to the second in UTC so the JSON — and so the hash — reads back
	// exactly as it was written.
	e.At = e.At.UTC().Truncate(time.Second)
	if n := len(r.Log); n > 0 {
		e.Prev = r.Log[n-1].Hash
	}
	e.Hash = hashOf(e)
	r.Log = append(r.Log, e)
	return e
}

// SetSettings validates and applies new settings and records them, because
// a screening is only as strict as the thresholds it ran with.
func (r *Register) SetSettings(in Settings, by string, now time.Time) (LogEntry, error) {
	valid, err := in.Validate()
	if err != nil {
		return LogEntry{}, err
	}
	r.Settings = valid
	return r.append(LogEntry{Kind: KindSettings, By: strings.TrimSpace(by), At: now, Settings: &valid}), nil
}

// Find returns the log entry with an ID.
func (r *Register) Find(id string) (LogEntry, bool) {
	for _, e := range r.Log {
		if e.ID == id {
			return e, true
		}
	}
	return LogEntry{}, false
}

// Decide records a disposition against a screening. Clearing a possible
// match, or refusing a party, needs a note saying why: that sentence is what
// an auditor or a bank asks to see.
func (r *Register) Decide(d Decision, by string, now time.Time) (LogEntry, error) {
	d.ScreeningID = strings.TrimSpace(d.ScreeningID)
	d.Note = strings.TrimSpace(d.Note)
	by = strings.TrimSpace(by)
	target, ok := r.Find(d.ScreeningID)
	if !ok || target.Kind != KindScreening {
		return LogEntry{}, fmt.Errorf("%q is not a screening in the log", d.ScreeningID)
	}
	known := false
	for _, x := range Dispositions() {
		known = known || x.ID == d.Disposition
	}
	if !known {
		return LogEntry{}, fmt.Errorf("%q is not a disposition", d.Disposition)
	}
	if (d.Disposition == DispFalsePositive || d.Disposition == DispTrueMatch) && d.Note == "" {
		return LogEntry{}, errors.New("say why: a cleared possible match or a refused party needs a note for the record")
	}
	if d.Disposition == DispNoMatch && target.Screening.Outcome == OutcomeStop {
		return LogEntry{}, errors.New("this screening found a strong match; clear it as a reviewed false positive with a note, not as no match")
	}
	if d.Disposition == DispNoMatch && target.Screening.Outcome == OutcomeNotScreened {
		return LogEntry{}, errors.New("nothing was screened — no official list was loaded — so it cannot be cleared as no match; import a list and screen again")
	}
	if len(d.Note) > 2000 || len(by) > 200 {
		return LogEntry{}, errors.New("the note is limited to 2000 characters and the name to 200")
	}
	return r.append(LogEntry{Kind: KindDecision, By: by, At: now, Reference: target.Reference, Decision: &d}), nil
}

// LatestDecision is the most recent disposition recorded for a screening.
func (r *Register) LatestDecision(id string) (LogEntry, bool) {
	for i := len(r.Log) - 1; i >= 0; i-- {
		if e := r.Log[i]; e.Kind == KindDecision && e.Decision.ScreeningID == id {
			return e, true
		}
	}
	return LogEntry{}, false
}

// Verification is the result of walking the chain.
type Verification struct {
	OK       bool   `json:"ok"`
	Entries  int    `json:"entries"`
	BrokenAt int    `json:"brokenAt,omitempty"` // seq of the first entry that does not check
	Problem  string `json:"problem,omitempty"`
	Head     string `json:"head,omitempty"` // the last hash: write it down to pin the log as it stands
}

// VerifyLog recomputes every hash and link. It proves the file has not been
// edited since each entry was written by this tool — it cannot prove the
// owner did not rebuild the whole chain, which is why the head hash is shown
// to be noted somewhere else.
func (r *Register) VerifyLog() Verification {
	v := Verification{OK: true, Entries: len(r.Log)}
	prev := ""
	for i, e := range r.Log {
		problem := ""
		switch {
		case e.Seq != i+1:
			problem = fmt.Sprintf("entry %d is numbered %d — an entry has been removed or reordered", i+1, e.Seq)
		case e.Prev != prev:
			problem = "its link to the entry before does not match — an earlier entry was changed or removed"
		case hashOf(e) != e.Hash:
			problem = "its contents do not match its hash — the entry was edited after it was written"
		}
		if problem != "" {
			return Verification{OK: false, Entries: len(r.Log), BrokenAt: i + 1, Problem: problem}
		}
		prev = e.Hash
	}
	v.Head = prev
	return v
}

// WriteLogCSV writes the log as one row per entry, for a spreadsheet or an
// auditor. The JSON data file remains the record; this is a view of it.
func (r *Register) WriteLogCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"seq", "id", "at_utc", "kind", "by", "reference", "parties", "outcome",
		"top_match", "top_score", "lists_screened", "goods_flags", "red_flags", "refers_to", "disposition", "note", "list_action", "list_files_sha256", "prev_hash", "hash"})
	for _, e := range r.Log {
		row := make([]string, 20)
		row[0], row[1], row[2], row[3], row[4], row[5] = fmt.Sprint(e.Seq), e.ID, e.At.Format(time.RFC3339), e.Kind, csvSafe(e.By), csvSafe(e.Reference)
		if s := e.Screening; s != nil {
			var parties, flags, goods, lists []string
			var top Match
			for _, p := range s.Parties {
				c := ""
				if p.Party.Country != "" {
					c = " (" + p.Party.Country + ")"
				}
				parties = append(parties, p.Party.Role+": "+p.Party.Name+c)
				if len(p.Matches) > 0 && p.Matches[0].Score > top.Score {
					top = p.Matches[0]
				}
			}
			for _, l := range s.Lists {
				lists = append(lists, fmt.Sprintf("%s imported %s (%d entries)", l.Source, l.ImportedAt.Format("2006-01-02"), l.Entries))
			}
			for _, h := range s.GoodsHits {
				goods = append(goods, h.Term)
			}
			for _, f := range s.RedFlags {
				flags = append(flags, f.ID)
			}
			row[6], row[7] = csvSafe(strings.Join(parties, "; ")), s.Outcome
			if top.Score > 0 {
				row[8], row[9] = csvSafe(fmt.Sprintf("%s %s %s", top.Source, top.EntryID, top.Name)), fmt.Sprint(top.Score)
			}
			row[10], row[11], row[12] = strings.Join(lists, "; "), csvSafe(strings.Join(goods, "; ")), strings.Join(flags, "; ")
		}
		if d := e.Decision; d != nil {
			row[13], row[14], row[15] = d.ScreeningID, d.Disposition, csvSafe(d.Note)
		}
		if l := e.List; l != nil {
			var hashes []string
			for _, f := range l.Stamp.Files {
				hashes = append(hashes, f.Name+"="+f.SHA256)
			}
			row[16], row[17] = l.Action+" "+string(l.Stamp.Source), csvSafe(strings.Join(hashes, "; "))
		}
		row[18], row[19] = e.Prev, e.Hash
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// csvSafe stops a spreadsheet treating a typed-in name as a formula.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// ---------- batch ----------

// BatchRow is one line of a batch: a name and what the batch said about it.
type BatchRow struct {
	Line    int    `json:"line"`
	Party   Party  `json:"party"`
	ID      string `json:"id,omitempty"` // the log entry, when it was screened
	Outcome string `json:"outcome,omitempty"`
	Top     *Match `json:"top,omitempty"`
	Error   string `json:"error,omitempty"`
}

// ScreenBatch screens every row of a CSV of counterparties — a buyer master
// re-screened after a list update — logging each as its own screening. The
// CSV needs a heading row with a "name" column; "country", "role" and
// "reference" are read when present.
func (r *Register) ScreenBatch(raw string, by string, now time.Time) ([]BatchRow, error) {
	rows, err := readCSV(text([]byte(raw)), ',')
	if err != nil {
		return nil, fmt.Errorf("this is not a readable CSV file: %w", err)
	}
	if len(rows) < 2 {
		return nil, errors.New("the file needs a heading row and at least one name")
	}
	h := rows[0]
	nameCol := col(h, "name", "party", "buyer", "party name", "buyer name")
	if nameCol < 0 {
		return nil, errors.New(`the first row must be headings with a "name" column; "country", "role" and "reference" are optional`)
	}
	countryCol, roleCol, refCol := col(h, "country"), col(h, "role"), col(h, "reference", "ref")
	if len(rows)-1 > MaxBatchRows {
		return nil, fmt.Errorf("a batch is limited to %d names; split the file", MaxBatchRows)
	}
	var out []BatchRow
	for i, row := range rows[1:] {
		p := Party{Name: cell(row, nameCol), Country: cell(row, countryCol), Role: cell(row, roleCol)}
		br := BatchRow{Line: i + 2, Party: p}
		if p.Name == "" {
			continue
		}
		q := Request{Parties: []Party{p}, Reference: cell(row, refCol), By: by}
		e, err := r.RecordScreening(q, now)
		if err != nil {
			br.Error = err.Error()
			out = append(out, br)
			continue
		}
		br.ID, br.Outcome, br.Party = e.ID, e.Screening.Outcome, e.Screening.Parties[0].Party
		if ms := e.Screening.Parties[0].Matches; len(ms) > 0 {
			top := ms[0]
			br.Top = &top
		}
		out = append(out, br)
	}
	if out == nil {
		out = []BatchRow{}
	}
	return out, nil
}
