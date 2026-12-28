package screen

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Defaults for the editable settings. None of them is set by any regulator:
// they are this tool's starting points, shown and changeable in the interface.
const (
	DefaultReviewAt  = 80 // a name scoring this or more is a possible match to review
	DefaultStrongAt  = 92 // and this or more a strong one: stop until cleared
	DefaultStaleDays = 7  // a list imported longer ago than this is flagged out of date
	MaxParties       = 8
	MaxMatches       = 15 // per party, best first
	MaxBatchRows     = 500
)

// DefaultWatchCountries is a starting list of destinations that put a
// screening up for review whatever the name result, because sanctions
// programmes that reach well beyond named persons apply to them. Which
// countries belong here changes as regimes are imposed and lifted — check
// current rules and your bank's own policy, and edit the list. Syria stays on
// it for the reason in watchNotes, not because of US country-wide sanctions.
func DefaultWatchCountries() []string { return []string{"BY", "CU", "IR", "KP", "RU", "SY"} }

// watchNotes replace the generic "sanctioned destination" reason for a watched
// country whose position has changed, so a review is asked for with the true
// reason. %s is the role of the party in that country. Sources: https://ofac.treasury.gov/sanctions-programs-and-country-information/syria-sanctions-inactive-and-archived
// (US, Executive Order 14312, effective 1 July 2025) and
// https://www.gov.uk/government/collections/uk-sanctions-on-syria (UK, page
// updated 1 May 2026); both read 22 December 2026. The EU position was not checked.
var watchNotes = map[string]string{
	"SY": "US country-wide sanctions on Syria ended on 1 July 2025 (Executive Order 14312), but named persons stay blocked and the UK's Syria sanctions regime is still in force — screen the %s against the lists and check UK, EU and export-control rules for the goods",
}

// watchReason is the review reason for a party whose country is on the watch list.
func watchReason(role, country string) string {
	if note, ok := watchNotes[country]; ok {
		return fmt.Sprintf("the %s's country, %s, is on your watch list: %s", role, CountryName(country), fmt.Sprintf(note, role))
	}
	return fmt.Sprintf("the %s's country, %s, is on your watch list of sanctioned destinations", role, CountryName(country))
}

// Settings are the owner's thresholds and lists.
type Settings struct {
	Business       string    `json:"business"`
	ReviewAt       int       `json:"reviewAt"`
	StrongAt       int       `json:"strongAt"`
	StaleDays      int       `json:"staleDays"`
	WatchCountries []string  `json:"watchCountries"`
	Keywords       []Keyword `json:"keywords"`
}

// DefaultSettings is a fresh install's settings.
func DefaultSettings() Settings {
	return Settings{
		ReviewAt: DefaultReviewAt, StrongAt: DefaultStrongAt, StaleDays: DefaultStaleDays,
		WatchCountries: DefaultWatchCountries(), Keywords: DefaultKeywords(),
	}
}

// Validate checks the settings and tidies the country list.
func (s Settings) Validate() (Settings, error) {
	if s.ReviewAt < 50 || s.ReviewAt > 100 {
		return s, fmt.Errorf("the review threshold must be between 50 and 100, not %d", s.ReviewAt)
	}
	if s.StrongAt < s.ReviewAt || s.StrongAt > 100 {
		return s, fmt.Errorf("the strong-match threshold must be between the review threshold (%d) and 100, not %d", s.ReviewAt, s.StrongAt)
	}
	if s.StaleDays < 0 || s.StaleDays > 365 {
		return s, fmt.Errorf("the out-of-date limit must be between 0 (never) and 365 days, not %d", s.StaleDays)
	}
	codes := map[string]bool{}
	for _, c := range s.WatchCountries {
		code, ok := ResolveCountry(c)
		if !ok {
			return s, fmt.Errorf("%q is not a country this tool knows", c)
		}
		codes[code] = true
	}
	s.WatchCountries = []string{}
	for c := range codes {
		s.WatchCountries = append(s.WatchCountries, c)
	}
	sort.Strings(s.WatchCountries)
	ks, err := ValidateKeywords(s.Keywords)
	if err != nil {
		return s, err
	}
	s.Keywords = ks
	s.Business = strings.TrimSpace(s.Business)
	return s, nil
}

// Register is everything the tool keeps: the settings, the imported lists and
// the screening log.
type Register struct {
	Settings Settings   `json:"settings"`
	Lists    []*List    `json:"lists"`
	Log      []LogEntry `json:"log"`
}

// New is an empty register with default settings.
func New() *Register {
	return &Register{Settings: DefaultSettings(), Lists: []*List{}, Log: []LogEntry{}}
}

// Normalise fills anything a loaded file left out and prepares the lists for
// screening. It is called after every load.
func (r *Register) Normalise() {
	if r.Settings.ReviewAt == 0 && r.Settings.StrongAt == 0 {
		keep := r.Settings
		r.Settings = DefaultSettings()
		r.Settings.Business = keep.Business
	}
	if r.Settings.Keywords == nil {
		r.Settings.Keywords = DefaultKeywords()
	}
	if r.Settings.WatchCountries == nil {
		r.Settings.WatchCountries = []string{}
	}
	if r.Lists == nil {
		r.Lists = []*List{}
	}
	if r.Log == nil {
		r.Log = []LogEntry{}
	}
	for _, l := range r.Lists {
		l.index()
	}
	sort.Slice(r.Lists, func(i, j int) bool { return r.Lists[i].Source < r.Lists[j].Source })
}

// List finds an imported list by source.
func (r *Register) List(s Source) *List {
	for _, l := range r.Lists {
		if l.Source == s {
			return l
		}
	}
	return nil
}

// PutList adds or replaces a list and records the import in the log.
func (r *Register) PutList(l *List, warnings []string, by string, now time.Time) LogEntry {
	replaced := false
	for i, old := range r.Lists {
		if old.Source == l.Source {
			r.Lists[i] = l
			replaced = true
		}
	}
	if !replaced {
		r.Lists = append(r.Lists, l)
		sort.Slice(r.Lists, func(i, j int) bool { return r.Lists[i].Source < r.Lists[j].Source })
	}
	action := "imported"
	if replaced {
		action = "replaced"
	}
	return r.append(LogEntry{Kind: KindList, By: by, At: now,
		List: &ListEvent{Action: action, Stamp: l.Stamp(now, r.Settings.StaleDays), Warnings: warnings}})
}

// RemoveList drops a list and records it.
func (r *Register) RemoveList(s Source, by string, now time.Time) (LogEntry, error) {
	for i, l := range r.Lists {
		if l.Source == s {
			r.Lists = append(r.Lists[:i], r.Lists[i+1:]...)
			return r.append(LogEntry{Kind: KindList, By: by, At: now,
				List: &ListEvent{Action: "removed", Stamp: l.Stamp(now, r.Settings.StaleDays)}}), nil
		}
	}
	return LogEntry{}, fmt.Errorf("%s is not loaded", s.Label())
}

// ---------- screening ----------

// Roles a party can play in a shipment.
var roles = []string{"buyer", "consignee", "end user", "agent", "notify party", "bank", "other"}

// Roles lists them for the interface.
func Roles() []string { return append([]string(nil), roles...) }

// Party is one name to screen, with the country the owner has for it.
type Party struct {
	Role    string `json:"role"`
	Name    string `json:"name"`
	Country string `json:"country,omitempty"` // ISO alpha-2
}

// Request is one screening: the parties to a deal, what is being shipped and
// the answers to the red-flag questions.
type Request struct {
	Parties   []Party  `json:"parties"`
	Goods     string   `json:"goods,omitempty"`
	RedFlags  []string `json:"redFlags,omitempty"`
	Reference string   `json:"reference,omitempty"`
	By        string   `json:"by,omitempty"`
}

// Validate checks a request and tidies it in place.
func (q *Request) Validate() error {
	var parties []Party
	for i, p := range q.Parties {
		p.Name = strings.Join(strings.Fields(p.Name), " ")
		p.Role = strings.ToLower(strings.TrimSpace(p.Role))
		if p.Name == "" {
			continue
		}
		if len(p.Name) > 300 {
			return fmt.Errorf("party %d's name is longer than 300 characters", i+1)
		}
		if Normalise(p.Name) == "" {
			return fmt.Errorf("party %d's name (%q) has no letters or digits to compare", i+1, p.Name)
		}
		if p.Role == "" {
			p.Role = "buyer"
		}
		if !contains(roles, p.Role) {
			return fmt.Errorf("%q is not a role; use one of %s", p.Role, strings.Join(roles, ", "))
		}
		if p.Country != "" {
			code, ok := ResolveCountry(p.Country)
			if !ok {
				return fmt.Errorf("%q is not a country this tool knows", p.Country)
			}
			p.Country = code
		}
		parties = append(parties, p)
	}
	if len(parties) == 0 {
		return errors.New("enter at least one name to screen")
	}
	if len(parties) > MaxParties {
		return fmt.Errorf("screen at most %d parties at a time", MaxParties)
	}
	q.Parties = parties
	q.Goods = strings.TrimSpace(q.Goods)
	if len(q.Goods) > 4000 {
		return errors.New("the goods description is longer than 4000 characters")
	}
	var flags []string
	for _, id := range q.RedFlags {
		if _, ok := redFlagByID(id); !ok {
			return fmt.Errorf("%q is not one of the red-flag questions", id)
		}
		if !contains(flags, id) {
			flags = append(flags, id)
		}
	}
	q.RedFlags = flags
	q.Reference = strings.TrimSpace(q.Reference)
	q.By = strings.TrimSpace(q.By)
	if len(q.Reference) > 200 || len(q.By) > 200 {
		return errors.New("the reference and the screener's name are limited to 200 characters")
	}
	return nil
}

// Match is one listed party a name came close to.
type Match struct {
	Source       Source   `json:"source"`
	EntryID      string   `json:"entryId"`
	Name         string   `json:"name"`
	MatchedName  string   `json:"matchedName"`
	Score        int      `json:"score"`
	Strength     string   `json:"strength"` // strong or possible
	Type         string   `json:"type,omitempty"`
	Countries    []string `json:"countries,omitempty"`
	Places       []string `json:"places,omitempty"`
	CountryCheck string   `json:"countryCheck"` // same, different, none
	Programs     []string `json:"programs,omitempty"`
	Remarks      string   `json:"remarks,omitempty"`
}

// PartyResult is one party's matches and country flag.
type PartyResult struct {
	Party       Party   `json:"party"`
	Matches     []Match `json:"matches"`
	WatchedDest bool    `json:"watchedDestination"`
}

// Outcome values, worst first.
const (
	OutcomeStop        = "stop"
	OutcomeReview      = "review"
	OutcomeClear       = "clear"
	OutcomeNotScreened = "not-screened"
)

// Result is a screening's full answer, and what the log keeps of it.
type Result struct {
	Parties   []PartyResult `json:"parties"`
	Goods     string        `json:"goods,omitempty"`
	GoodsHits []KeywordHit  `json:"goodsHits"`
	RedFlags  []RedFlag     `json:"redFlags"`
	Lists     []ListStamp   `json:"lists"`
	NotLoaded []string      `json:"notLoaded"`
	ReviewAt  int           `json:"reviewAt"`
	StrongAt  int           `json:"strongAt"`
	Outcome   string        `json:"outcome"`
	Reasons   []string      `json:"reasons"`
}

// Screen runs a validated request against every loaded list. It changes
// nothing; RecordScreening is what writes it to the log.
func (r *Register) Screen(q Request, now time.Time) Result {
	s := r.Settings
	res := Result{Goods: q.Goods, GoodsHits: MatchGoods(q.Goods, s.Keywords), RedFlags: []RedFlag{},
		Lists: []ListStamp{}, NotLoaded: []string{}, ReviewAt: s.ReviewAt, StrongAt: s.StrongAt, Reasons: []string{}}
	if res.GoodsHits == nil {
		res.GoodsHits = []KeywordHit{}
	}
	for _, id := range q.RedFlags {
		f, _ := redFlagByID(id)
		res.RedFlags = append(res.RedFlags, f)
	}
	official := 0
	for _, l := range r.Lists {
		res.Lists = append(res.Lists, l.Stamp(now, s.StaleDays))
		if l.Source != Demo {
			official++
		}
	}
	for _, k := range KnownSources() {
		if r.List(k.Source) == nil && k.Source != OFACCons {
			res.NotLoaded = append(res.NotLoaded, k.Label)
		}
	}

	strong, possible, demoHits := 0, 0, 0
	for _, p := range q.Parties {
		pr := PartyResult{Party: p, Matches: r.match(p, s)}
		pr.WatchedDest = p.Country != "" && contains(s.WatchCountries, p.Country)
		for _, m := range pr.Matches {
			if m.Source == Demo {
				demoHits++
				continue
			}
			if m.Strength == "strong" {
				strong++
			} else {
				possible++
			}
		}
		res.Parties = append(res.Parties, pr)
	}

	// The reasons read as the audit trail will: what was found, then what was
	// not checked, so a "clear" is never mistaken for more than it is.
	review := false
	if strong > 0 {
		res.Reasons = append(res.Reasons, fmt.Sprintf("%s scored %d or more against a listed party", plural(strong, "name match", "name matches"), s.StrongAt))
	}
	if possible > 0 {
		review = true
		res.Reasons = append(res.Reasons, fmt.Sprintf("%s scored between %d and %d", plural(possible, "possible match", "possible matches"), s.ReviewAt, s.StrongAt-1))
	}
	for _, p := range res.Parties {
		if p.WatchedDest {
			review = true
			res.Reasons = append(res.Reasons, watchReason(p.Party.Role, p.Party.Country))
		}
	}
	if len(res.GoodsHits) > 0 {
		review = true
		res.Reasons = append(res.Reasons, fmt.Sprintf("the goods description mentions %s — check the item against India's SCOMET list before export", quoteTerms(res.GoodsHits)))
	}
	if len(res.RedFlags) > 0 {
		review = true
		res.Reasons = append(res.Reasons, plural(len(res.RedFlags), "end-use red flag was", "end-use red flags were")+" ticked")
	}
	for _, l := range res.Lists {
		if l.Stale {
			review = true
			res.Reasons = append(res.Reasons, fmt.Sprintf("%s was imported %d days ago — download the current file and import it again", l.Label, l.AgeDays))
		}
	}
	switch {
	case official == 0:
		res.Outcome = OutcomeNotScreened
		res.Reasons = append([]string{"no official sanctions list is loaded, so nothing has been screened — import at least one list"}, res.Reasons...)
	case strong > 0:
		res.Outcome = OutcomeStop
	case review:
		res.Outcome = OutcomeReview
	default:
		res.Outcome = OutcomeClear
		entries := 0
		for _, l := range res.Lists {
			if l.Source != Demo {
				entries += l.Entries
			}
		}
		res.Reasons = append(res.Reasons, fmt.Sprintf("no name scored %d or more against %s on %s", s.ReviewAt, plural(entries, "listed party", "listed parties"), plural(official, "list", "lists")))
	}
	if demoHits > 0 {
		res.Reasons = append(res.Reasons, plural(demoHits, "match was", "matches were")+" on the fictional demo list — shown for practice, never counted")
	}
	if len(res.NotLoaded) > 0 {
		res.Reasons = append(res.Reasons, "not checked against: "+strings.Join(res.NotLoaded, "; "))
	}
	return res
}

func (r *Register) match(p Party, s Settings) []Match {
	q := Prepare(p.Name)
	var out []Match
	for _, l := range r.Lists {
		best := map[int]Match{}
		for _, n := range l.names {
			score := int(Score(q, n.name)*100 + 0.5)
			if score < s.ReviewAt {
				continue
			}
			if prev, ok := best[n.entry]; ok && prev.Score >= score {
				continue
			}
			e := l.Entries[n.entry]
			m := Match{Source: l.Source, EntryID: e.ID, Name: e.Name, MatchedName: n.name.Raw, Score: score,
				Strength: "possible", Type: e.Type, Countries: e.Countries, Places: e.Places, Programs: e.Programs,
				Remarks: e.Remarks, CountryCheck: "none"}
			if score >= s.StrongAt {
				m.Strength = "strong"
			}
			if p.Country != "" && len(e.Countries) > 0 {
				m.CountryCheck = "different"
				if contains(e.Countries, p.Country) {
					m.CountryCheck = "same"
				}
			}
			best[n.entry] = m
		}
		for _, m := range best {
			out = append(out, m)
		}
	}
	// Best first; on a tie a country that agrees ranks higher, then by list
	// and ID so the order — and the log — is the same every time.
	rank := map[string]int{"same": 0, "none": 1, "different": 2}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if rank[a.CountryCheck] != rank[b.CountryCheck] {
			return rank[a.CountryCheck] < rank[b.CountryCheck]
		}
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		return a.EntryID < b.EntryID
	})
	if len(out) > MaxMatches {
		out = out[:MaxMatches]
	}
	if out == nil {
		out = []Match{}
	}
	return out
}

// RecordScreening validates, screens and writes the screening to the log.
func (r *Register) RecordScreening(q Request, now time.Time) (LogEntry, error) {
	if err := q.Validate(); err != nil {
		return LogEntry{}, err
	}
	res := r.Screen(q, now)
	return r.append(LogEntry{Kind: KindScreening, By: q.By, At: now, Reference: q.Reference, Screening: &res}), nil
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func quoteTerms(hits []KeywordHit) string {
	var ts []string
	for _, h := range hits {
		ts = append(ts, "“"+h.Term+"”")
	}
	return strings.Join(ts, ", ")
}
