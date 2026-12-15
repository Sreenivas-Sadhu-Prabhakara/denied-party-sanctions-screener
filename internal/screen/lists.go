package screen

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Source identifies which published list an import came from. Each source is
// held once: importing a source again replaces it, so the register always
// screens against the latest version the owner downloaded.
type Source string

const (
	OFACSDN  Source = "ofac-sdn"
	OFACCons Source = "ofac-cons"
	UN       Source = "un"
	EU       Source = "eu"
	UK       Source = "uk"
	Demo     Source = "demo"
	// Custom sources are "custom-" plus a slug of the owner's label: a
	// bank's own restricted list, a buyer-supplied denied list, a list the
	// owner keeps of parties they have refused before.
	customPrefix = "custom-"
)

// SourceInfo is what the interface shows about a source before anything is
// imported: what it is, who publishes it, and where the owner downloads it.
// The tool never fetches it: the addresses are text to copy into a browser.
type SourceInfo struct {
	Source    Source `json:"source"`
	Label     string `json:"label"`
	Publisher string `json:"publisher"`
	Format    string `json:"format"`
	Where     string `json:"where"`
}

// KnownSources lists the official lists the tool reads, in the order the
// interface offers them.
func KnownSources() []SourceInfo {
	return []SourceInfo{
		{OFACSDN, "OFAC Specially Designated Nationals and Blocked Persons List (SDN)", "US Treasury, Office of Foreign Assets Control",
			"sdn.csv, with alt.csv (aliases), add.csv (addresses) and sdn_comments.csv (the rest of long remarks) — the legacy CSV files, which state no publication date of their own",
			"ofac.treasury.gov → Sanctions List Service → SDN List → download SDN.CSV, ALT.CSV, ADD.CSV and SDN_COMMENTS.CSV, then import all four at once"},
		{OFACCons, "OFAC Consolidated Sanctions List (non-SDN lists)", "US Treasury, Office of Foreign Assets Control",
			"cons_prim.csv, cons_alt.csv, cons_add.csv, cons_comments.csv — same layout as the SDN CSV files",
			"ofac.treasury.gov → Sanctions List Service → Consolidated List → download the CSV files and import them together"},
		{UN, "UN Security Council Consolidated List", "United Nations Security Council",
			"consolidated.xml — the date inside it is the night the UN generated the file, not the day the list last changed",
			"un.org/securitycouncil → Sanctions → United Nations Security Council Consolidated List → XML (scsanctions.un.org/resources/xml/en/consolidated.xml)"},
		{EU, "EU Consolidated Financial Sanctions List", "European Commission (DG FISMA)",
			"the XML file (version 1.1) of the consolidated list — not the CSV, whose rows split one party across several lines",
			"data.europa.eu → Consolidated list of persons, groups and entities subject to EU financial sanctions → XML. The Commission's link carries a public token; the address refuses the download without it"},
		{UK, "UK Sanctions List", "Foreign, Commonwealth & Development Office (FCDO)",
			"UK-Sanctions-List.csv — 58 columns, read by their headings (Name 1 … Name 6, Unique ID)",
			"gov.uk → The UK Sanctions List → CSV (sanctionslist.fcdo.gov.uk/docs/UK-Sanctions-List.csv). The separate OFSI consolidated list of asset freeze targets closed on 28 January 2026 — do not screen against an old ConList.csv"},
	}
}

// Label is the human name of a source, or the source string for a custom one.
func (s Source) Label() string {
	for _, k := range KnownSources() {
		if k.Source == s {
			return k.Label
		}
	}
	if s == Demo {
		return "Fictional demo list — not a sanctions list"
	}
	return string(s)
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// CustomSource makes a source id from the owner's label for their own list.
func CustomSource(label string) (Source, error) {
	slug := strings.Trim(slugRe.ReplaceAllString(Normalise(label), "-"), "-")
	if slug == "" {
		return "", fmt.Errorf("give your own list a name")
	}
	if len(slug) > 40 {
		slug = slug[:40]
	}
	return Source(customPrefix + slug), nil
}

// ParseSource accepts one of the known sources, "demo", or a custom one.
func ParseSource(raw string) (Source, error) {
	s := Source(strings.ToLower(strings.TrimSpace(raw)))
	switch s {
	case OFACSDN, OFACCons, UN, EU, UK, Demo:
		return s, nil
	}
	if strings.HasPrefix(string(s), customPrefix) && len(s) > len(customPrefix) {
		return s, nil
	}
	return "", fmt.Errorf("%q is not a list this tool reads", raw)
}

// Entry is one listed party, reduced to what screening needs. Every field
// comes from the file as published; nothing is inferred.
type Entry struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Aliases   []string `json:"aliases,omitempty"`
	Type      string   `json:"type,omitempty"`      // individual, entity, vessel, aircraft
	Countries []string `json:"countries,omitempty"` // ISO 3166 alpha-2, where the file's country resolved
	Places    []string `json:"places,omitempty"`    // country text the file gave that did not resolve
	Programs  []string `json:"programs,omitempty"`
	Remarks   string   `json:"remarks,omitempty"`
}

// FileStamp pins the exact file an import was read from, so the log can say
// which version of a list a screening was run against.
type FileStamp struct {
	Name   string `json:"name"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// Stamp hashes a file's bytes.
func Stamp(name string, raw []byte) FileStamp {
	sum := sha256.Sum256(raw)
	return FileStamp{Name: name, Bytes: len(raw), SHA256: hex.EncodeToString(sum[:])}
}

// List is one imported source.
type List struct {
	Source      Source      `json:"source"`
	Label       string      `json:"label"`
	ImportedAt  time.Time   `json:"importedAt"`
	PublishedOn string      `json:"publishedOn,omitempty"` // the date the file itself states, if it states one
	Files       []FileStamp `json:"files"`
	Entries     []Entry     `json:"entries"`

	names []indexed
}

type indexed struct {
	entry int
	name  Name
}

// index prepares every name and alias once.
func (l *List) index() {
	l.names = l.names[:0]
	for i, e := range l.Entries {
		l.names = append(l.names, indexed{i, Prepare(e.Name)})
		for _, a := range e.Aliases {
			l.names = append(l.names, indexed{i, Prepare(a)})
		}
	}
}

// ListStamp is the part of a list a log entry records.
type ListStamp struct {
	Source      Source      `json:"source"`
	Label       string      `json:"label"`
	ImportedAt  time.Time   `json:"importedAt"`
	PublishedOn string      `json:"publishedOn,omitempty"`
	Entries     int         `json:"entries"`
	Files       []FileStamp `json:"files"`
	AgeDays     int         `json:"ageDays"`
	Stale       bool        `json:"stale"`
}

// Stamp summarises the list as of a moment, flagging it stale when it was
// imported more than staleDays ago.
func (l *List) Stamp(now time.Time, staleDays int) ListStamp {
	age := int(now.Sub(l.ImportedAt).Hours() / 24)
	if age < 0 {
		age = 0
	}
	return ListStamp{
		Source: l.Source, Label: l.Label, ImportedAt: l.ImportedAt, PublishedOn: l.PublishedOn,
		Entries: len(l.Entries), Files: l.Files, AgeDays: age, Stale: staleDays > 0 && age > staleDays,
	}
}

// finish tidies a parsed list: drops entries with no name, de-duplicates
// aliases against the name, sorts countries, and resolves country text.
func finish(entries []Entry) []Entry {
	out := entries[:0]
	for _, e := range entries {
		e.Name = strings.TrimSpace(e.Name)
		if e.Name == "" {
			if len(e.Aliases) == 0 {
				continue
			}
			e.Name, e.Aliases = e.Aliases[0], e.Aliases[1:]
		}
		e.Aliases = uniqueNames(e.Name, e.Aliases)
		codes := map[string]bool{}
		for _, c := range e.Countries {
			if code, ok := ResolveCountry(c); ok {
				codes[code] = true
			}
		}
		var places []string
		for _, p := range e.Places {
			if code, ok := ResolveCountry(p); ok {
				codes[code] = true
			} else if p = strings.TrimSpace(p); p != "" {
				places = append(places, p)
			}
		}
		e.Countries = e.Countries[:0]
		for c := range codes {
			e.Countries = append(e.Countries, c)
		}
		sort.Strings(e.Countries)
		e.Places = uniqueStrings(places)
		e.Programs = uniqueStrings(e.Programs)
		e.Remarks = strings.TrimSpace(e.Remarks)
		out = append(out, e)
	}
	return out
}

func uniqueNames(name string, aliases []string) []string {
	seen := map[string]bool{Normalise(name): true}
	var out []string
	for _, a := range aliases {
		a = strings.TrimSpace(a)
		k := Normalise(a)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, a)
	}
	return out
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[strings.ToLower(s)] {
			continue
		}
		seen[strings.ToLower(s)] = true
		out = append(out, s)
	}
	return out
}
