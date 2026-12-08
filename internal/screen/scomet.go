package screen

import (
	"fmt"
	"sort"
	"strings"
)

// Keyword is one word or phrase that, found in a goods description, raises the
// question whether the goods are on India's SCOMET list or are otherwise
// dual-use. A hit is a question, never an answer: whether an item is SCOMET
// depends on its technical parameters against the entry in Appendix 3 to
// Schedule 2 of the ITC(HS) classification, which no keyword can decide.
type Keyword struct {
	Term  string `json:"term"`
	Group string `json:"group"`
}

// DefaultKeywords is a starting list of terms, grouped by the broad kind of
// controlled item they point towards. It is indicative, and editable in the
// tool's settings, because the SCOMET list is amended by DGFT notification.
func DefaultKeywords() []Keyword {
	groups := []struct {
		group string
		terms string
	}{
		{"Nuclear materials and equipment",
			"uranium;thorium;plutonium;deuterium;heavy water;tritium;zirconium;hafnium;beryllium;centrifuge;gas centrifuge;nuclear"},
		{"Toxic chemicals and precursors",
			"thiodiglycol;phosphorus oxychloride;phosphorus trichloride;thionyl chloride;triethanolamine;hydrogen cyanide;sodium cyanide;potassium cyanide;dimethyl methylphosphonate;arsenic trichloride;pinacolyl alcohol;3 quinuclidinol;diethyl phosphite;nerve agent"},
		{"Micro-organisms, toxins and biological equipment",
			"pathogen;toxin;bacterial culture;virus culture;fermenter;fermentor;bioreactor;biosafety cabinet;freeze dryer;lyophiliser;lyophilizer;spray dryer;cross flow filtration"},
		{"Materials and materials-processing equipment",
			"maraging steel;carbon fibre;carbon fiber;aramid;titanium alloy;tungsten alloy;filament winding;isostatic press;vacuum furnace;induction furnace;5 axis;five axis;flow forming;spin forming;electron beam welding"},
		{"Aerospace, drones and propulsion",
			"uav;drone;unmanned aerial;rocket;missile;gyroscope;accelerometer;inertial navigation;propellant;rocket motor;servo valve;guidance system"},
		{"Munitions and military items",
			"ammunition;firearm;military;armour plate;armor plate;explosive;detonator;night vision;weapon;ballistic"},
		{"Electronics, telecoms, encryption, sensors and lasers",
			"encryption;cryptographic;thermal imaging;infrared camera;laser;radar;sonar;frequency synthesiser;frequency synthesizer;signal analyser;signal analyzer;high speed camera"},
	}
	var out []Keyword
	for _, g := range groups {
		for _, t := range strings.Split(g.terms, ";") {
			out = append(out, Keyword{Term: t, Group: g.group})
		}
	}
	return out
}

// KeywordHit is a term found in the goods description.
type KeywordHit struct {
	Term  string `json:"term"`
	Group string `json:"group"`
}

// MatchGoods finds every keyword that appears in the description as whole
// words, after both are normalised, so "Carbon-Fibre sheets" finds "carbon
// fibre" and "lasers" does not find "laser" — plural and inflected forms are
// worth listing separately in the keyword list if they matter.
func MatchGoods(goods string, keywords []Keyword) []KeywordHit {
	text := " " + Normalise(goods) + " "
	if strings.TrimSpace(text) == "" {
		return nil
	}
	seen := map[string]bool{}
	var hits []KeywordHit
	for _, k := range keywords {
		term := Normalise(k.Term)
		if term == "" || seen[term] {
			continue
		}
		if strings.Contains(text, " "+term+" ") {
			seen[term] = true
			hits = append(hits, KeywordHit{Term: k.Term, Group: k.Group})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Group < hits[j].Group })
	return hits
}

// ValidateKeywords checks an edited keyword list.
func ValidateKeywords(ks []Keyword) ([]Keyword, error) {
	out := []Keyword{}
	for i, k := range ks {
		k.Term, k.Group = strings.TrimSpace(k.Term), strings.TrimSpace(k.Group)
		if k.Term == "" {
			continue
		}
		if Normalise(k.Term) == "" {
			return nil, fmt.Errorf("keyword %d (%q) has no letters or digits", i+1, k.Term)
		}
		if k.Group == "" {
			k.Group = "Your own keywords"
		}
		out = append(out, k)
	}
	return out, nil
}

// RedFlag is one of the end-use and end-user warning signs that export-control
// due diligence commonly asks about. The owner ticks the ones that apply; any
// ticked flag puts the screening up for review.
type RedFlag struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// RedFlags is the fixed question set. The IDs are stored in the log, so they
// never change meaning; new questions get new IDs.
func RedFlags() []RedFlag {
	return []RedFlag{
		{"end-use-unclear", "The buyer will not say, or is vague about, what the goods are for or where they will finally be used."},
		{"capability-mismatch", "What the product can do does not fit the buyer's line of business."},
		{"reexport", "The goods are to be re-exported or transshipped, or the ship-to country differs from the buyer's country without a clear reason."},
		{"intermediary", "The consignee is a freight forwarder, trading house or post-office box rather than the business that will use the goods."},
		{"payment", "Unusual payment: cash or prepayment for a high-value order, a third party paying, or money routed through an unrelated country."},
		{"declines-service", "The buyer declines installation, training or warranty that a real user would normally want."},
		{"secrecy", "The buyer asks for unusual secrecy, plain or misleading packaging, or labelling that misdescribes the goods."},
		{"military-end-user", "The buyer or end user is a military, defence, nuclear or weapons-research body, or supplies one."},
		{"unfamiliar", "The buyer seems unfamiliar with the product's basic performance or use."},
	}
}

func redFlagByID(id string) (RedFlag, bool) {
	for _, f := range RedFlags() {
		if f.ID == id {
			return f, true
		}
	}
	return RedFlag{}, false
}
