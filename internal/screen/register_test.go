package screen

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// loaded is a register with every fixture list imported.
func loaded(t *testing.T) *Register {
	t.Helper()
	r := New()
	for src, files := range map[Source][]string{
		OFACSDN: {"sdn.csv", "alt.csv", "add.csv"},
		UN:      {"un.xml"},
		EU:      {"eu.xml"},
		UK:      {"uk.csv"},
	} {
		l, w, err := Import(src, "", fixture(t, files...), t0)
		if err != nil {
			t.Fatal(err)
		}
		r.PutList(l, w, "tester", t0)
	}
	return r
}

func screenOne(t *testing.T, r *Register, q Request, at time.Time) Result {
	t.Helper()
	if err := q.Validate(); err != nil {
		t.Fatal(err)
	}
	return r.Screen(q, at)
}

func buyer(name, country string) Request {
	return Request{Parties: []Party{{Role: "buyer", Name: name, Country: country}}}
}

func TestScreenStrongMatchStops(t *testing.T) {
	r := loaded(t)
	res := screenOne(t, r, buyer("Veltramos Holding LLC", "Iran"), t0)
	if res.Outcome != OutcomeStop {
		t.Fatalf("outcome %s, reasons %v", res.Outcome, res.Reasons)
	}
	m := res.Parties[0].Matches[0]
	if m.Source != OFACSDN || m.EntryID != "101" || m.Score != 100 || m.Strength != "strong" || m.CountryCheck != "same" {
		t.Errorf("top match wrong: %+v", m)
	}
	if !res.Parties[0].WatchedDest {
		t.Error("Iran is on the default watch list")
	}
}

func TestScreenFindsAliasesAcrossLists(t *testing.T) {
	r := loaded(t)
	cases := []struct {
		name   string
		source Source
		id     string
	}{
		{"Veltramos Group", OFACSDN, "101"},                // OFAC alias file
		{"Tareq Nuwairi", UN, "QDi.900"},                   // UN alias
		{"OPE Ostrava", EU, "EU.9001.01"},                  // EU second nameAlias
		{"Granville Marine", UK, "RUS0901"},                // UK AKA row
		{"Andrey Voskresenskii", UK, "RUS0902"},            // UK alias, transliterated
		{"Koryang Mining Trading Corp", UN, "KPe.900"},     // company form differs
		{"Ilyich Pyotr Dravinsky", OFACSDN, "102"},         // word order differs
		{"Mehdi Farzanegan", EU, "EU.9002.02"},             // spelling differs
		{"Veltramos Holding Dubai Branch", OFACSDN, "101"}, // listed name inside a longer one
	}
	for _, c := range cases {
		res := screenOne(t, r, buyer(c.name, ""), t0)
		ms := res.Parties[0].Matches
		if len(ms) == 0 || ms[0].Source != c.source || ms[0].EntryID != c.id {
			t.Errorf("%q: want %s %s first, got %+v", c.name, c.source, c.id, ms)
			continue
		}
		if res.Outcome == OutcomeClear {
			t.Errorf("%q came out clear", c.name)
		}
	}
}

func TestScreenUnrelatedNameIsClearButSaysWhatWasNotChecked(t *testing.T) {
	r := New()
	l, _, err := Import(UN, "", fixture(t, "un.xml"), t0)
	if err != nil {
		t.Fatal(err)
	}
	r.PutList(l, nil, "", t0)
	res := screenOne(t, r, buyer("Sunrise Overseas Traders", "India"), t0.Add(24*time.Hour))
	if res.Outcome != OutcomeClear || len(res.Parties[0].Matches) != 0 {
		t.Fatalf("outcome %s matches %v", res.Outcome, res.Parties[0].Matches)
	}
	joined := strings.Join(res.Reasons, " | ")
	if !strings.Contains(joined, "2 listed parties on 1 list") || !strings.Contains(joined, "not checked against") ||
		!strings.Contains(joined, "OFAC Specially Designated Nationals") || strings.Contains(joined, "UN Security Council Consolidated List;") {
		t.Errorf("reasons: %s", joined)
	}
}

func TestScreenPossibleMatchNeedsReview(t *testing.T) {
	r := loaded(t)
	res := screenOne(t, r, buyer("Pyotr Dravinsky", "India"), t0)
	if res.Outcome != OutcomeReview {
		t.Fatalf("outcome %s", res.Outcome)
	}
	m := res.Parties[0].Matches[0]
	if m.Strength != "possible" || m.CountryCheck != "different" {
		t.Errorf("match %+v", m)
	}
}

func TestScreenNoOfficialListIsNotScreened(t *testing.T) {
	r := New()
	res := screenOne(t, r, buyer("Anyone", ""), t0)
	if res.Outcome != OutcomeNotScreened {
		t.Errorf("empty register outcome %s", res.Outcome)
	}
	demo, _ := DemoList(t0)
	r.PutList(demo, nil, "", t0)
	res = screenOne(t, r, buyer("Zentrovia Dual Trading", ""), t0)
	if res.Outcome != OutcomeNotScreened || len(res.Parties[0].Matches) == 0 {
		t.Errorf("demo list alone must still find the demo name but never count as screened: %s %v", res.Outcome, res.Parties[0].Matches)
	}
}

func TestScreenStaleListForcesReview(t *testing.T) {
	r := loaded(t)
	res := screenOne(t, r, buyer("Sunrise Overseas Traders", "India"), t0.Add(8*24*time.Hour))
	if res.Outcome != OutcomeReview || !strings.Contains(strings.Join(res.Reasons, " "), "imported 8 days ago") {
		t.Errorf("outcome %s reasons %v", res.Outcome, res.Reasons)
	}
	r.Settings.StaleDays = 0
	if res := screenOne(t, r, buyer("Sunrise Overseas Traders", "India"), t0.Add(800*24*time.Hour)); res.Outcome != OutcomeClear {
		t.Errorf("stale check off: outcome %s", res.Outcome)
	}
}

func TestScreenGoodsAndRedFlagsForceReview(t *testing.T) {
	r := loaded(t)
	q := buyer("Sunrise Overseas Traders", "India")
	q.Goods = "2 x 5-axis CNC machining centre with Carbon-Fibre spindle cover"
	res := screenOne(t, r, q, t0)
	if res.Outcome != OutcomeReview || len(res.GoodsHits) != 2 {
		t.Fatalf("outcome %s hits %v", res.Outcome, res.GoodsHits)
	}
	q = buyer("Sunrise Overseas Traders", "India")
	q.RedFlags = []string{"reexport", "reexport", "payment"}
	res = screenOne(t, r, q, t0)
	if res.Outcome != OutcomeReview || len(res.RedFlags) != 2 {
		t.Errorf("outcome %s flags %v", res.Outcome, res.RedFlags)
	}
}

func TestScreenWatchedDestinationOnConsignee(t *testing.T) {
	r := loaded(t)
	q := Request{Parties: []Party{
		{Role: "buyer", Name: "Sunrise Overseas Traders", Country: "AE"},
		{Role: "consignee", Name: "Pacific Freight Lines", Country: "Korea, North"},
	}}
	res := screenOne(t, r, q, t0)
	if res.Outcome != OutcomeReview || res.Parties[0].WatchedDest || !res.Parties[1].WatchedDest {
		t.Errorf("outcome %s parties %+v", res.Outcome, res.Parties)
	}
	if !strings.Contains(strings.Join(res.Reasons, " "), "consignee's country, North Korea") {
		t.Errorf("reasons %v", res.Reasons)
	}
}

func TestScreenThresholdsComeFromSettings(t *testing.T) {
	r := loaded(t)
	r.Settings.ReviewAt, r.Settings.StrongAt = 95, 99
	if res := screenOne(t, r, buyer("Pyotr Dravinsky", "India"), t0); len(res.Parties[0].Matches) != 0 {
		t.Errorf("raised threshold should drop the partial match: %v", res.Parties[0].Matches)
	}
}

func TestScreenIsDeterministic(t *testing.T) {
	r := loaded(t)
	q := buyer("Granville", "")
	q.Parties[0].Name = "Granville Maritime"
	a, _ := json.Marshal(screenOne(t, r, q, t0))
	for i := 0; i < 20; i++ {
		b, _ := json.Marshal(screenOne(t, r, q, t0))
		if string(a) != string(b) {
			t.Fatal("two screenings of the same name differ")
		}
	}
}

func TestRequestValidate(t *testing.T) {
	bad := []Request{
		{},
		{Parties: []Party{{Name: "   "}}},
		{Parties: []Party{{Name: "x", Role: "smuggler"}}},
		{Parties: []Party{{Name: "x", Country: "Atlantis"}}},
		{Parties: []Party{{Name: "x"}}, RedFlags: []string{"made-up"}},
		{Parties: []Party{{Name: "--"}}},
		{Parties: make([]Party, 0)},
	}
	for i, q := range bad {
		if err := q.Validate(); err == nil {
			t.Errorf("request %d accepted", i)
		}
	}
	many := Request{}
	for i := 0; i < MaxParties+1; i++ {
		many.Parties = append(many.Parties, Party{Name: "x"})
	}
	if err := many.Validate(); err == nil {
		t.Error("too many parties accepted")
	}
	ok := Request{Parties: []Party{{Name: "  Acme   Ltd ", Country: "india"}, {Name: ""}}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(ok.Parties) != 1 || ok.Parties[0].Name != "Acme Ltd" || ok.Parties[0].Role != "buyer" || ok.Parties[0].Country != "IN" {
		t.Errorf("not tidied: %+v", ok.Parties)
	}
}

func TestSettingsValidate(t *testing.T) {
	s := DefaultSettings()
	s.WatchCountries = []string{"Iran", "IR", "burma"}
	got, err := s.Validate()
	if err != nil || len(got.WatchCountries) != 2 || got.WatchCountries[0] != "IR" || got.WatchCountries[1] != "MM" {
		t.Errorf("got %v %v", got.WatchCountries, err)
	}
	for _, f := range []func(*Settings){
		func(s *Settings) { s.ReviewAt = 40 },
		func(s *Settings) { s.StrongAt = s.ReviewAt - 1 },
		func(s *Settings) { s.StrongAt = 101 },
		func(s *Settings) { s.StaleDays = -1 },
		func(s *Settings) { s.WatchCountries = []string{"Narnia"} },
		func(s *Settings) { s.Keywords = []Keyword{{Term: "--"}} },
	} {
		s := DefaultSettings()
		f(&s)
		if _, err := s.Validate(); err == nil {
			t.Errorf("bad settings accepted: %+v", s)
		}
	}
}

func TestMatchGoods(t *testing.T) {
	hits := MatchGoods("Lasers and a LASER level; thermal-imaging camera; sodium cyanide 98%", DefaultKeywords())
	terms := map[string]bool{}
	for _, h := range hits {
		terms[h.Term] = true
	}
	if !terms["laser"] || !terms["thermal imaging"] || !terms["sodium cyanide"] || len(hits) != 3 {
		t.Errorf("hits %v", hits)
	}
	if hits := MatchGoods("cotton t-shirts, 100% combed", DefaultKeywords()); len(hits) != 0 {
		t.Errorf("garments flagged: %v", hits)
	}
	if hits := MatchGoods("dronevision cameras", DefaultKeywords()); len(hits) != 0 {
		t.Errorf("part-word matched: %v", hits)
	}
	if MatchGoods("", DefaultKeywords()) != nil {
		t.Error("empty goods")
	}
}

func TestRemoveList(t *testing.T) {
	r := loaded(t)
	if _, err := r.RemoveList(UN, "me", t0); err != nil {
		t.Fatal(err)
	}
	if r.List(UN) != nil {
		t.Error("UN still loaded")
	}
	if _, err := r.RemoveList(UN, "me", t0); err == nil {
		t.Error("removing twice accepted")
	}
	if last := r.Log[len(r.Log)-1]; last.Kind != KindList || last.List.Action != "removed" {
		t.Errorf("removal not logged: %+v", last)
	}
}

func TestPutListReplacesSameSource(t *testing.T) {
	r := loaded(t)
	l, _, _ := Import(UN, "", fixture(t, "un.xml"), t0.Add(time.Hour))
	e := r.PutList(l, nil, "", t0.Add(time.Hour))
	if len(r.Lists) != 4 || e.List.Action != "replaced" || !r.List(UN).ImportedAt.Equal(t0.Add(time.Hour)) {
		t.Errorf("lists %d action %s", len(r.Lists), e.List.Action)
	}
}

func TestDemoMatchesNeverDecideARealScreening(t *testing.T) {
	r := loaded(t)
	demo, _ := DemoList(t0)
	r.PutList(demo, nil, "", t0)
	res := screenOne(t, r, buyer("Orlik Machine Works", ""), t0)
	if res.Outcome != OutcomeClear || len(res.Parties[0].Matches) == 0 || res.Parties[0].Matches[0].Source != Demo {
		t.Fatalf("outcome %s matches %v", res.Outcome, res.Parties[0].Matches)
	}
	if !strings.Contains(strings.Join(res.Reasons, " "), "fictional demo list") {
		t.Errorf("reasons %v", res.Reasons)
	}
}

// Syria still goes to review, but never as a country under US country-wide
// sanctions: those ended on 1 July 2025.
func TestScreenSyriaReviewGivesTheCurrentReason(t *testing.T) {
	r := loaded(t)
	res := screenOne(t, r, buyer("Sunrise Overseas Traders", "Syria"), t0)
	if res.Outcome != OutcomeReview || !res.Parties[0].WatchedDest {
		t.Fatalf("outcome %s parties %+v", res.Outcome, res.Parties)
	}
	all := strings.Join(res.Reasons, " ")
	for _, want := range []string{"Syria", "ended on 1 July 2025", "UK's Syria sanctions regime is still in force"} {
		if !strings.Contains(all, want) {
			t.Errorf("reasons %q do not say %q", all, want)
		}
	}
	if strings.Contains(all, "Syria, is on your watch list of sanctioned destinations") {
		t.Errorf("Syria still called a sanctioned destination: %v", res.Reasons)
	}
}

// The Syria reason names the party that is in Syria, not always the buyer.
func TestScreenSyriaReasonNamesTheConsigneeNotTheBuyer(t *testing.T) {
	r := loaded(t)
	q := Request{Parties: []Party{{Role: "buyer", Name: "Gulf Star Trading LLC", Country: "United Arab Emirates"}, {Role: "consignee", Name: "Al Noor Logistics", Country: "Syria"}}}
	res := screenOne(t, r, q, t0)
	if res.Outcome != OutcomeReview {
		t.Fatalf("outcome %s", res.Outcome)
	}
	all := strings.Join(res.Reasons, " ")
	if !strings.Contains(all, "screen the consignee against the lists") || strings.Contains(all, "screen the buyer") || strings.Contains(all, "%!") {
		t.Errorf("reasons %q", all)
	}
}
