// Package screen holds everything the screener knows: how the published
// sanctions lists are read, how a name is compared against them, which goods
// descriptions and answers raise an India SCOMET / dual-use question, and the
// hash-chained screening log that records what was checked, when, against
// which version of which list, and what was decided.
//
// It is pure: no network, no files, no clock it does not take as a parameter.
package screen

import (
	"strings"
	"unicode"
)

// fold maps the accented Latin letters that turn up in list spellings to the
// plain letter, so "Müller" and "Muller" compare equal. The standard library
// has no Unicode normaliser, and a table of the common ones is all a name
// screener needs. shortcut: Latin script only; a name typed in Cyrillic or
// Arabic matches only list names written in the same script.
var fold = map[rune]string{
	'à': "a", 'á': "a", 'â': "a", 'ã': "a", 'ä': "a", 'å': "a", 'ā': "a", 'ă': "a", 'ą': "a",
	'ç': "c", 'ć': "c", 'č': "c", 'ĉ': "c", 'ċ': "c",
	'ď': "d", 'đ': "d", 'ð': "d",
	'è': "e", 'é': "e", 'ê': "e", 'ë': "e", 'ē': "e", 'ė': "e", 'ę': "e", 'ě': "e", 'ĕ': "e",
	'ğ': "g", 'ģ': "g", 'ĝ': "g", 'ġ': "g",
	'ĥ': "h", 'ħ': "h",
	'ì': "i", 'í': "i", 'î': "i", 'ï': "i", 'ī': "i", 'į': "i", 'ı': "i", 'ĭ': "i", 'ĩ': "i",
	'ĵ': "j", 'ķ': "k",
	'ł': "l", 'ĺ': "l", 'ļ': "l", 'ľ': "l",
	'ñ': "n", 'ń': "n", 'ň': "n", 'ņ': "n",
	'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o", 'ö': "o", 'ø': "o", 'ō': "o", 'ő': "o", 'ŏ': "o",
	'ŕ': "r", 'ř': "r", 'ŗ': "r",
	'ś': "s", 'š': "s", 'ş': "s", 'ș': "s", 'ŝ': "s", 'ß': "ss",
	'ţ': "t", 'ť': "t", 'ț': "t", 'ŧ': "t", 'þ': "th",
	'ù': "u", 'ú': "u", 'û': "u", 'ü': "u", 'ū': "u", 'ů': "u", 'ű': "u", 'ų': "u", 'ŭ': "u", 'ũ': "u",
	'ý': "y", 'ÿ': "y", 'ŷ': "y",
	'ź': "z", 'ż': "z", 'ž': "z",
	'æ': "ae", 'œ': "oe",
}

// noise are words that say what kind of thing a name is rather than which
// one: company forms from the jurisdictions exporters meet most, honorifics,
// and connectives. They are dropped from both sides before comparing, so
// "Acme Trading FZE" and "ACME TRADING LLC" are the same two words. They are
// only dropped when something else is left.
var noise = map[string]bool{
	// company forms
	"ltd": true, "limited": true, "llc": true, "inc": true, "incorporated": true, "corp": true,
	"corporation": true, "co": true, "company": true, "plc": true, "pvt": true, "private": true,
	"pte": true, "gmbh": true, "ag": true, "sa": true, "sas": true, "sarl": true, "srl": true,
	"spa": true, "bv": true, "nv": true, "oy": true, "ab": true, "jsc": true, "ojsc": true,
	"cjsc": true, "pjsc": true, "ooo": true, "oao": true, "zao": true, "fze": true, "fzco": true,
	"fzc": true, "fz": true, "llp": true, "lp": true, "kg": true, "sdn": true, "bhd": true,
	"tbk": true, "pt": true, "cc": true, "est": true, "establishment": true, "opc": true,
	// honorifics
	"mr": true, "mrs": true, "miss": true, "dr": true, "shri": true, "sri": true, "smt": true,
	// connectives
	"the": true, "and": true, "of": true, "for": true,
}

// Normalise lowercases, folds accents, turns every run of punctuation into a
// single space and trims. "M/s." at the front — the Indian "Messrs" on an
// invoice — is removed.
func Normalise(s string) string {
	var b strings.Builder
	space := true
	for _, r := range strings.ToLower(s) {
		if f, ok := fold[r]; ok {
			b.WriteString(f)
			space = false
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
			continue
		}
		if r == '\'' || r == '’' || r == '`' {
			// O'Brien and OBrien are the same person; an apostrophe joins.
			continue
		}
		if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	out := strings.TrimSpace(b.String())
	if strings.HasPrefix(out, "m s ") {
		out = out[4:]
	}
	return out
}

// Tokens is the normalised name split into words with the noise words
// removed, unless removing them would leave nothing.
func Tokens(s string) []string {
	words := strings.Fields(Normalise(s))
	kept := make([]string, 0, len(words))
	for _, w := range words {
		if !noise[w] {
			kept = append(kept, w)
		}
	}
	if len(kept) == 0 {
		return words
	}
	return kept
}
