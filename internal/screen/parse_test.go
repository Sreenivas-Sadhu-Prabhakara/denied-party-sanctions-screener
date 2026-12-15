package screen

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 8, 6, 30, 0, 0, time.UTC)

func fixture(t *testing.T, names ...string) []File {
	t.Helper()
	var out []File
	for _, n := range names {
		raw, err := os.ReadFile(filepath.Join("testdata", n))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, File{Name: n, Data: raw})
	}
	return out
}

func entryByID(t *testing.T, l *List, id string) Entry {
	t.Helper()
	for _, e := range l.Entries {
		if e.ID == id {
			return e
		}
	}
	t.Fatalf("no entry %s in %s", id, l.Source)
	return Entry{}
}

func TestImportOFACThreeFilesInAnyOrder(t *testing.T) {
	l, warnings, err := Import(OFACSDN, "", fixture(t, "add.csv", "sdn.csv", "alt.csv"), t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Entries) != 4 || len(l.Files) != 3 {
		t.Fatalf("entries %d files %d", len(l.Entries), len(l.Files))
	}
	co := entryByID(t, l, "101")
	if co.Type != "entity" || !reflect.DeepEqual(co.Programs, []string{"IRAN", "IFSR"}) {
		t.Errorf("entity type/programs wrong: %+v", co)
	}
	if !reflect.DeepEqual(co.Aliases, []string{"VELTRAMOS GROUP", "VELTRA MOSHOLDING"}) || !reflect.DeepEqual(co.Countries, []string{"IR"}) {
		t.Errorf("aliases/countries wrong: %+v", co)
	}
	person := entryByID(t, l, "102")
	if person.Type != "individual" || !reflect.DeepEqual(person.Countries, []string{"RU"}) {
		t.Errorf("nationality from remarks + address should give RU only: %+v", person)
	}
	ship := entryByID(t, l, "103")
	if ship.Type != "vessel" || !reflect.DeepEqual(ship.Countries, []string{"KP"}) {
		t.Errorf("vessel flag should resolve: %+v", ship)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "1 alias, address or remarks rows") {
		t.Errorf("want one orphan warning, got %v", warnings)
	}
	if l.Label != OFACSDN.Label() || l.ImportedAt != t0 {
		t.Errorf("label/time wrong")
	}
}

// OFAC tells you to download sdn_comments.csv with the other three; before it
// was read, its two columns failed the whole import. Its text continues a
// Remarks field cut off mid-word, so it has to be joined on before the
// nationality is read out of the remarks.
func TestImportOFACReadsTheRemarksSpilloverFile(t *testing.T) {
	without, _, err := Import(OFACSDN, "", fixture(t, "sdn.csv", "alt.csv", "add.csv"), t0)
	if err != nil {
		t.Fatal(err)
	}
	if got := entryByID(t, without, "104"); !reflect.DeepEqual(got.Countries, []string{"AE"}) {
		t.Errorf("without the spillover file the cut-off nationality cannot be read: %+v", got)
	}
	l, warnings, err := Import(OFACSDN, "", fixture(t, "sdn.csv", "alt.csv", "add.csv", "sdn_comments.csv"), t0)
	if err != nil {
		t.Fatalf("the four files OFAC publishes must import together: %v", err)
	}
	e := entryByID(t, l, "104")
	if !strings.Contains(e.Remarks, "Registered 2014; nationality Iran;") {
		t.Errorf("remarks not continued across the cut: %q", e.Remarks)
	}
	if !reflect.DeepEqual(e.Countries, []string{"AE", "IR"}) {
		t.Errorf("nationality must be read after the remarks are joined: %+v", e)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "1 alias, address or remarks rows") {
		t.Errorf("want only the orphan-alias warning, got %v", warnings)
	}
}

// The files are served with CRLF records and one DOS end-of-file byte, and a
// text value may itself contain "-0-" — only a whole field of it is the null.
func TestImportOFACFileFraming(t *testing.T) {
	raw := fixture(t, "sdn.csv")[0].Data
	if !bytes.HasSuffix(raw, []byte("\r\n\x1a")) {
		t.Fatal("the fixture no longer mirrors OFAC's CRLF + 0x1A framing")
	}
	l, _, err := Import(OFACSDN, "", []File{{Name: "sdn.csv", Data: raw}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Entries) != 4 {
		t.Errorf("the end-of-file byte must not become a fifth entry: %d", len(l.Entries))
	}
	if e := entryByID(t, l, "101"); !strings.Contains(e.Remarks, "CH-217-0-431-423-3") {
		t.Errorf("\"-0-\" inside a text value is data, not a null: %q", e.Remarks)
	}
}

func TestImportOFACWithoutAliasesWarns(t *testing.T) {
	_, warnings, err := Import(OFACSDN, "", fixture(t, "sdn.csv"), t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 2 {
		t.Errorf("want alias + address warnings, got %v", warnings)
	}
	if _, _, err := Import(OFACSDN, "", fixture(t, "alt.csv"), t0); err == nil {
		t.Error("alias file alone must be refused")
	}
	if _, _, err := Import(OFACSDN, "", fixture(t, "un.xml"), t0); err == nil {
		t.Error("an XML file is not an OFAC CSV")
	}
}

func TestImportUN(t *testing.T) {
	l, _, err := Import(UN, "", fixture(t, "un.xml"), t0)
	if err != nil {
		t.Fatal(err)
	}
	if l.PublishedOn != "2026-11-30" || len(l.Entries) != 2 {
		t.Fatalf("published %q entries %d", l.PublishedOn, len(l.Entries))
	}
	ind := entryByID(t, l, "QDi.900")
	// Three INDIVIDUAL_ALIAS elements, one of them with a blank ALIAS_NAME as
	// the live file carries: a blank name must never be indexed.
	if ind.Name != "TARIQ AL-NUWAYRI" || ind.Type != "individual" || len(ind.Aliases) != 2 {
		t.Errorf("individual wrong: %+v", ind)
	}
	if !reflect.DeepEqual(ind.Countries, []string{"SO", "YE"}) || !reflect.DeepEqual(ind.Programs, []string{"UN Al-Qaida"}) {
		t.Errorf("countries/programs wrong: %+v", ind)
	}
	ent := entryByID(t, l, "KPe.900")
	if ent.Type != "entity" || !reflect.DeepEqual(ent.Countries, []string{"KP"}) {
		t.Errorf("entity wrong: %+v", ent)
	}
}

func TestImportUNDateIsFlaggedAsAGenerationStamp(t *testing.T) {
	_, warnings, err := Import(UN, "", fixture(t, "un.xml"), t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "not the day the list last changed") {
		t.Errorf("the owner must be told dateGenerated is a nightly stamp, got %v", warnings)
	}
}

func TestImportEU(t *testing.T) {
	l, _, err := Import(EU, "", fixture(t, "eu.xml"), t0)
	if err != nil {
		t.Fatal(err)
	}
	if l.PublishedOn != "2026-12-01" || len(l.Entries) != 2 {
		t.Fatalf("published %q entries %d", l.PublishedOn, len(l.Entries))
	}
	co := entryByID(t, l, "EU.9001.01")
	if co.Name != "Ostrava Precision Engineering JSC" || !reflect.DeepEqual(co.Aliases, []string{"OPE Ostrava", "Ostrava Precision"}) ||
		co.Type != "entity" || !reflect.DeepEqual(co.Countries, []string{"BY"}) || !reflect.DeepEqual(co.Programs, []string{"EU RUS"}) {
		t.Errorf("entity wrong: %+v", co)
	}
	p := entryByID(t, l, "EU.9002.02")
	if p.Type != "individual" || !reflect.DeepEqual(p.Countries, []string{"IR"}) || len(p.Places) != 0 {
		t.Errorf("person wrong (code 00 must be ignored): %+v", p)
	}
}

// The fixture is the UK Sanctions List layout: the "Report Date:" cell above a
// 58-column heading row, Unique ID as the grouping key (an OFSI Group ID only
// on the party designated before the lists merged), and one row per name and
// address combination, so the Unique ID repeats.
func TestImportUKGroupsAliasesByUniqueID(t *testing.T) {
	l, _, err := Import(UK, "", fixture(t, "uk.csv"), t0)
	if err != nil {
		t.Fatal(err)
	}
	if l.PublishedOn != "14-Dec-2026" || len(l.Entries) != 2 {
		t.Fatalf("published %q entries %d", l.PublishedOn, len(l.Entries))
	}
	co := entryByID(t, l, "RUS0901")
	if co.Name != "GRANVILLE MARITIME SERVICES" || !reflect.DeepEqual(co.Aliases, []string{"GRANVILLE MARINE"}) ||
		co.Type != "entity" || !reflect.DeepEqual(co.Countries, []string{"PA"}) {
		t.Errorf("entity wrong (a repeated primary row must not become an alias): %+v", co)
	}
	p := entryByID(t, l, "RUS0902")
	// "Primary name variation" is an alias; it must not displace the primary.
	if p.Name != "Andrei Pavlovich VOSKRESENSKY" ||
		!reflect.DeepEqual(p.Aliases, []string{"Andrei VOSKRESENSKIY", "Andrey VOSKRESENSKII"}) {
		t.Errorf("person names wrong: %+v", p)
	}
	// Nationality "(1) Russia (2) Cyprus"; country of birth is not read.
	if !reflect.DeepEqual(p.Countries, []string{"CY", "RU"}) || !reflect.DeepEqual(p.Programs, []string{"UK Russia"}) {
		t.Errorf("person countries/programs wrong: %+v", p)
	}
	if _, _, err := Import(UK, "", fixture(t, "simple.csv"), t0); err == nil || !strings.Contains(err.Error(), "Name 6") {
		t.Errorf("a CSV without Name 6 must be refused with a pointer to the simple format, got %v", err)
	}
}

func TestImportSimpleAndCustomSource(t *testing.T) {
	src, err := CustomSource("  Bank's restricted list! ")
	if err != nil || src != "custom-banks-restricted-list" {
		t.Fatalf("got %q %v", src, err)
	}
	if _, err := CustomSource("!!"); err == nil {
		t.Error("an empty label must be refused")
	}
	l, warnings, err := Import(src, "Bank's restricted list", fixture(t, "simple.csv"), t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Entries) != 2 || len(warnings) != 0 {
		t.Fatalf("entries %d warnings %v", len(l.Entries), warnings)
	}
	e := entryByID(t, l, "B-1")
	if e.Type != "entity" || !reflect.DeepEqual(e.Aliases, []string{"Sunrise Overseas", "SOT"}) || !reflect.DeepEqual(e.Countries, []string{"IN"}) {
		t.Errorf("entry wrong: %+v", e)
	}
	if entryByID(t, l, "line-4").Type != "individual" {
		t.Error("person type not mapped")
	}
}

func TestImportSimpleSemicolonSeparated(t *testing.T) {
	raw := "name;aliases;country\nAcme Export;Acme Exports|Acme Ex;India\n"
	l, _, err := Import(Source("custom-x"), "x", []File{{Name: "x.csv", Data: []byte(raw)}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if e := l.Entries[0]; !reflect.DeepEqual(e.Aliases, []string{"Acme Exports", "Acme Ex"}) || e.Countries[0] != "IN" {
		t.Errorf("got %+v", e)
	}
}

func TestImportRefusesEmptyAndWrongFiles(t *testing.T) {
	if _, _, err := Import(UN, "", fixture(t, "eu.xml"), t0); err == nil {
		t.Error("EU XML imported as UN must yield no entries and be refused")
	}
	if _, _, err := Import(EU, "", []File{{Name: "x", Data: []byte("not xml")}}, t0); err == nil {
		t.Error("garbage must be refused")
	}
	if _, _, err := Import(UN, "", nil, t0); err == nil {
		t.Error("no files must be refused")
	}
	if _, _, err := Import(Source("custom-x"), "", []File{{Name: "x", Data: []byte("who,what\na,b\n")}}, t0); err == nil {
		t.Error("simple CSV without a name column must be refused")
	}
}

func TestTextLatin1AndBOM(t *testing.T) {
	if got := text([]byte{0xEF, 0xBB, 0xBF, 'a'}); got != "a" {
		t.Errorf("BOM not stripped: %q", got)
	}
	if got := text([]byte{'M', 0xFC, 'l', 'l', 'e', 'r', 0x1a}); got != "Müller" {
		t.Errorf("Latin-1 not converted: %q", got)
	}
}

func TestParseSource(t *testing.T) {
	for _, ok := range []string{"ofac-sdn", " UN ", "eu", "uk", "demo", "custom-abc", "ofac-cons"} {
		if _, err := ParseSource(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "custom-", "interpol"} {
		if _, err := ParseSource(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestDemoListIsFictionalAndLabelled(t *testing.T) {
	l, err := DemoList(t0)
	if err != nil {
		t.Fatal(err)
	}
	if l.Source != Demo || len(l.Entries) < 5 || !strings.Contains(l.Label, "not a sanctions list") {
		t.Errorf("demo list wrong: %s %d", l.Label, len(l.Entries))
	}
	for _, e := range l.Entries {
		if !strings.Contains(e.Remarks, "Fictional") {
			t.Errorf("%s does not say it is fictional", e.Name)
		}
	}
}
