package screen

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRecordScreeningChainsAndNumbers(t *testing.T) {
	r := loaded(t) // four list imports: L-000001..L-000004
	e, err := r.RecordScreening(Request{Parties: []Party{{Name: "Veltramos Holding"}}, Reference: "PI-2026-114", By: "Asha"}, t0.Add(1500*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != "S-000005" || e.Seq != 5 || e.Prev != r.Log[3].Hash || e.Hash == "" || e.By != "Asha" {
		t.Errorf("entry %+v", e)
	}
	if !e.At.Equal(t0.Add(time.Second)) || e.At.Location() != time.UTC {
		t.Errorf("time not truncated to the second in UTC: %v", e.At)
	}
	if e.Screening.Outcome != OutcomeStop || len(e.Screening.Lists) != 4 {
		t.Errorf("screening %+v", e.Screening)
	}
	if v := r.VerifyLog(); !v.OK || v.Entries != 5 || v.Head != e.Hash {
		t.Errorf("verify %+v", v)
	}
	if _, err := r.RecordScreening(Request{}, t0); err == nil {
		t.Error("empty request logged")
	}
	if len(r.Log) != 5 {
		t.Error("a refused request must not be logged")
	}
}

func TestLogSurvivesJSONRoundTrip(t *testing.T) {
	r := loaded(t)
	q := Request{Parties: []Party{{Name: "Pyotr Dravinsky", Country: "RU"}, {Role: "consignee", Name: "Nobody Ltd"}},
		Goods: "drone parts", RedFlags: []string{"secrecy"}}
	s, _ := r.RecordScreening(q, t0)
	if _, err := r.Decide(Decision{ScreeningID: s.ID, Disposition: DispEscalated}, "Asha", t0); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	back := New()
	if err := json.Unmarshal(raw, back); err != nil {
		t.Fatal(err)
	}
	back.Normalise()
	if v := back.VerifyLog(); !v.OK {
		t.Fatalf("chain broken after a save and load: %+v", v)
	}
	// The reloaded lists screen the same way.
	if res := back.Screen(buyer("Veltramos Group", ""), t0); res.Outcome != OutcomeStop {
		t.Errorf("reloaded lists not indexed: %s", res.Outcome)
	}
}

func TestVerifyLogFindsTampering(t *testing.T) {
	build := func() *Register {
		r := loaded(t)
		for _, n := range []string{"Alpha Exports", "Beta Imports", "Gamma Traders"} {
			if _, err := r.RecordScreening(Request{Parties: []Party{{Name: n}}}, t0); err != nil {
				t.Fatal(err)
			}
		}
		return r
	}
	r := build()
	r.Log[5].Screening.Outcome = OutcomeStop // edit in place
	if v := r.VerifyLog(); v.OK || v.BrokenAt != 6 || !strings.Contains(v.Problem, "edited") {
		t.Errorf("edit not caught: %+v", v)
	}
	r = build()
	r.Log = append(r.Log[:5], r.Log[6:]...) // delete one
	if v := r.VerifyLog(); v.OK || v.BrokenAt != 6 {
		t.Errorf("deletion not caught: %+v", v)
	}
	r = build()
	r.Log[6].Hash = hashOf(r.Log[6]) // rehash one without relinking the next
	r.Log[5].By = "someone else"
	r.Log[5].Hash = hashOf(r.Log[5])
	if v := r.VerifyLog(); v.OK || v.BrokenAt != 7 || !strings.Contains(v.Problem, "link") {
		t.Errorf("relink not caught: %+v", v)
	}
}

func TestDecideRules(t *testing.T) {
	r := loaded(t)
	stop, _ := r.RecordScreening(Request{Parties: []Party{{Name: "Veltramos Holding"}}}, t0)
	clear, _ := r.RecordScreening(Request{Parties: []Party{{Name: "Sunrise Overseas Traders", Country: "IN"}}}, t0)
	cases := []struct {
		d  Decision
		ok bool
	}{
		{Decision{ScreeningID: "S-999999", Disposition: DispNoMatch}, false},
		{Decision{ScreeningID: "L-000001", Disposition: DispNoMatch}, false},
		{Decision{ScreeningID: clear.ID, Disposition: "maybe"}, false},
		{Decision{ScreeningID: stop.ID, Disposition: DispNoMatch}, false},
		{Decision{ScreeningID: stop.ID, Disposition: DispFalsePositive}, false},
		{Decision{ScreeningID: stop.ID, Disposition: DispTrueMatch}, false},
		{Decision{ScreeningID: stop.ID, Disposition: DispFalsePositive, Note: "Different address and registration; buyer is a Mumbai firm"}, true},
		{Decision{ScreeningID: clear.ID, Disposition: DispNoMatch}, true},
		{Decision{ScreeningID: clear.ID, Disposition: DispEscalated}, true},
	}
	for i, c := range cases {
		_, err := r.Decide(c.d, "Asha", t0)
		if (err == nil) != c.ok {
			t.Errorf("case %d: err %v", i, err)
		}
	}
	latest, ok := r.LatestDecision(clear.ID)
	if !ok || latest.Decision.Disposition != DispEscalated || latest.Kind != KindDecision {
		t.Errorf("latest %+v", latest)
	}
	if _, ok := r.LatestDecision("S-123456"); ok {
		t.Error("decision found for unknown screening")
	}

	empty := New()
	ns, _ := empty.RecordScreening(Request{Parties: []Party{{Name: "Anyone"}}}, t0)
	if _, err := empty.Decide(Decision{ScreeningID: ns.ID, Disposition: DispNoMatch}, "", t0); err == nil {
		t.Error("a screening against no list was cleared as no match")
	}
}

func TestWriteLogCSV(t *testing.T) {
	r := loaded(t)
	s, _ := r.RecordScreening(Request{Parties: []Party{{Name: "=Veltramos Holding", Country: "IR"}}, Reference: "+PO 7", Goods: "uranium"}, t0)
	if _, err := r.Decide(Decision{ScreeningID: s.ID, Disposition: DispTrueMatch, Note: "-listed under IRAN"}, "Asha", t0); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := r.WriteLogCSV(&buf); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 7 || len(rows[0]) != 20 {
		t.Fatalf("rows %d cols %d", len(rows), len(rows[0]))
	}
	sc, dc := rows[5], rows[6]
	if sc[1] != s.ID || sc[5] != "'+PO 7" || !strings.HasPrefix(sc[6], "buyer: =Veltramos") || sc[7] != OutcomeStop || sc[9] != "100" || sc[11] != "uranium" {
		t.Errorf("screening row %v", sc)
	}
	if dc[13] != s.ID || dc[14] != DispTrueMatch || dc[15] != "'-listed under IRAN" {
		t.Errorf("decision row %v", dc)
	}
	if l := rows[1]; !strings.HasPrefix(l[16], "imported ") || !strings.Contains(l[17], "=") {
		t.Errorf("list row %v", l)
	}
}

func TestScreenBatch(t *testing.T) {
	r := loaded(t)
	raw := "Name,Country,Reference\nVeltramos Holding,Iran,B1\n,,\nSunrise Overseas Traders,India,B2\nAcme,Atlantis,B3\n"
	rows, err := r.ScreenBatch(raw, "Asha", t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows %+v", rows)
	}
	if rows[0].Outcome != OutcomeStop || rows[0].Top == nil || rows[0].Top.EntryID != "101" || rows[0].Line != 2 {
		t.Errorf("row 1 %+v", rows[0])
	}
	if rows[1].Outcome != OutcomeClear || rows[1].Top != nil || rows[1].ID == "" {
		t.Errorf("row 2 %+v", rows[1])
	}
	if rows[2].Error == "" || rows[2].ID != "" || rows[2].Line != 5 {
		t.Errorf("row 3 %+v", rows[2])
	}
	if got := len(r.Log); got != 6 {
		t.Errorf("want 4 list entries + 2 screenings logged, got %d", got)
	}
	for _, bad := range []string{"", "Country\nIndia\n", "Name\n"} {
		if _, err := r.ScreenBatch(bad, "", t0); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	big := "name\n" + strings.Repeat("x\n", MaxBatchRows+1)
	if _, err := r.ScreenBatch(big, "", t0); err == nil {
		t.Error("oversized batch accepted")
	}
}

func TestSetSettingsIsLoggedAndSurvivesReload(t *testing.T) {
	r := New()
	in := DefaultSettings()
	in.ReviewAt, in.StrongAt, in.Keywords, in.WatchCountries = 85, 95, nil, nil
	e, err := r.SetSettings(in, "Asha", t0)
	if err != nil {
		t.Fatal(err)
	}
	if e.Kind != KindSettings || e.ID != "C-000001" || e.Settings.ReviewAt != 85 {
		t.Errorf("entry %+v", e)
	}
	raw, _ := json.Marshal(r)
	back := New()
	if err := json.Unmarshal(raw, back); err != nil {
		t.Fatal(err)
	}
	back.Normalise()
	// Clearing the keyword list must stay cleared, not come back as the defaults.
	if len(back.Settings.Keywords) != 0 || back.Settings.StrongAt != 95 || !back.VerifyLog().OK {
		t.Errorf("reloaded settings %+v", back.Settings)
	}
	bad := DefaultSettings()
	bad.ReviewAt = 10
	if _, err := r.SetSettings(bad, "", t0); err == nil || len(r.Log) != 1 || r.Settings.ReviewAt != 85 {
		t.Error("bad settings applied or logged")
	}
}
