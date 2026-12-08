package screen

import (
	"math"
	"reflect"
	"testing"
)

func TestNormalise(t *testing.T) {
	cases := map[string]string{
		"  Müller-Lüdenscheidt  GmbH ": "muller ludenscheidt gmbh",
		"M/s. Sharma & Sons":           "sharma sons",
		"O'Brien":                      "obrien",
		"ŁÓDŹ Trading, Co.":            "lodz trading co",
		"Straße":                       "strasse",
		"--":                           "",
	}
	for in, want := range cases {
		if got := Normalise(in); got != want {
			t.Errorf("Normalise(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTokensDropNoiseButNeverEverything(t *testing.T) {
	if got := Tokens("The Acme Trading Co. Pvt. Ltd."); !reflect.DeepEqual(got, []string{"acme", "trading"}) {
		t.Errorf("got %v", got)
	}
	if got := Tokens("Limited Co"); !reflect.DeepEqual(got, []string{"limited", "co"}) {
		t.Errorf("a name made only of noise words must keep them, got %v", got)
	}
}

func TestJaroWinklerKnownValues(t *testing.T) {
	// Textbook values for the Winkler variant.
	cases := []struct {
		a, b string
		want float64
	}{
		{"martha", "marhta", 0.9611},
		{"dwayne", "duane", 0.84},
		{"dixon", "dicksonx", 0.8133},
		{"abc", "abc", 1},
		{"abc", "xyz", 0},
		{"", "abc", 0},
	}
	for _, c := range cases {
		if got := JaroWinkler(c.a, c.b); math.Abs(got-c.want) > 0.001 {
			t.Errorf("JaroWinkler(%q,%q) = %.4f, want %.4f", c.a, c.b, got, c.want)
		}
	}
}

func TestLevenshteinRatio(t *testing.T) {
	if got := LevenshteinRatio("kitten", "sitting"); math.Abs(got-(1-3.0/7)) > 1e-9 {
		t.Errorf("got %v", got)
	}
	if LevenshteinRatio("", "a") != 0 || LevenshteinRatio("same", "same") != 1 {
		t.Error("edge cases wrong")
	}
}

func score(a, b string) int { return int(Score(Prepare(a), Prepare(b))*100 + 0.5) }

func TestScoreOrderAndFormsDoNotMatter(t *testing.T) {
	for _, c := range [][2]string{
		{"Pyotr Ilyich Dravinsky", "DRAVINSKY, Pyotr Ilyich"},
		{"Veltramos Holding LLC", "VELTRAMOS HOLDING CO."},
		{"M/s Veltramos Holding Pvt Ltd", "Veltramos Holding"},
		{"Al Qaida", "Alqaida"},
	} {
		if s := score(c[0], c[1]); s != 100 {
			t.Errorf("%q vs %q = %d, want 100", c[0], c[1], s)
		}
	}
}

func TestScoreTransliterationIsAPossibleOrStrongMatch(t *testing.T) {
	for _, c := range [][2]string{
		{"Mohammad Farzanegan", "Muhammad Farzanegan"},
		{"Andrey Voskresenskiy", "Andrei Voskresensky"},
		{"Veltramoss Holding", "Veltramos Holding"},
	} {
		if s := score(c[0], c[1]); s < DefaultReviewAt {
			t.Errorf("%q vs %q = %d, want at least %d", c[0], c[1], s, DefaultReviewAt)
		}
	}
}

func TestScorePartialNamesAreNotStrong(t *testing.T) {
	// One word of a three-word name is not a strong match, however exact.
	if s := score("Smith", "John Michael Smith"); s >= DefaultReviewAt {
		t.Errorf("single surname scored %d", s)
	}
	// Two of three words is worth a look but not a stop.
	if s := score("John Smith", "John Michael Smith"); s < DefaultReviewAt || s >= DefaultStrongAt {
		t.Errorf("two of three words scored %d, want a possible match", s)
	}
	// An initial helps but is not proof.
	if s := score("J Smith", "John Smith"); s >= DefaultStrongAt {
		t.Errorf("initial scored %d", s)
	}
}

func TestScoreUnrelatedNamesStayLow(t *testing.T) {
	for _, c := range [][2]string{
		{"Sunrise Overseas Traders", "Veltramos Holding"},
		{"Ana Reyes", "Tariq Al-Nuwayri"},
		{"Bharat Steel Works", "Koryang Mining Trading Corporation"},
	} {
		if s := score(c[0], c[1]); s >= 60 {
			t.Errorf("%q vs %q = %d, want well under the threshold", c[0], c[1], s)
		}
	}
}

func TestScoreIsSymmetricEnough(t *testing.T) {
	a, b := "Orlik Precision Machinery", "Orlik Machine Works"
	if d := score(a, b) - score(b, a); d < -1 || d > 1 {
		t.Errorf("asymmetric: %d vs %d", score(a, b), score(b, a))
	}
}

func TestResolveCountry(t *testing.T) {
	cases := map[string]string{
		"Korea, North": "KP", "Democratic People's Republic of Korea": "KP", "kp": "KP",
		"Iran (Islamic Republic of)": "IR", "Russian Federation": "RU", "Burma": "MM",
		"UK": "GB", "Côte d'Ivoire": "CI", "Türkiye": "TR", "West Bank": "PS", "philippines": "PH",
	}
	for in, want := range cases {
		if got, ok := ResolveCountry(in); !ok || got != want {
			t.Errorf("ResolveCountry(%q) = %q,%v want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"undetermined", "Region: Crimea", "", "XX"} {
		if _, ok := ResolveCountry(bad); ok {
			t.Errorf("ResolveCountry(%q) should not resolve", bad)
		}
	}
	if CountryName("in") != "India" || CountryName("ZZ") != "ZZ" {
		t.Error("CountryName wrong")
	}
	if len(Countries()) < 240 {
		t.Errorf("country table has only %d rows", len(Countries()))
	}
}
