package screen

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// tokenFloor is the Jaro-Winkler similarity below which two words are treated
// as unrelated rather than as a weak match. Without it every pair of short
// words earns a few points and long names drift upwards on noise.
const tokenFloor = 0.70

// JaroWinkler is the standard Jaro-Winkler similarity, 0 to 1, with the usual
// prefix scale of 0.1 over at most four characters. It is the measure most name
// screening uses because it forgives the transposed and dropped letters that
// transliteration produces — Mohammad, Mohamad, Muhammad.
func JaroWinkler(a, b string) float64 {
	if a == b {
		return 1
	}
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 || lb == 0 {
		return 0
	}
	window := max(la, lb)/2 - 1
	if window < 0 {
		window = 0
	}
	matchedA := make([]bool, la)
	matchedB := make([]bool, lb)
	matches := 0
	for i := 0; i < la; i++ {
		lo, hi := max(0, i-window), min(lb-1, i+window)
		for j := lo; j <= hi; j++ {
			if !matchedB[j] && ra[i] == rb[j] {
				matchedA[i], matchedB[j] = true, true
				matches++
				break
			}
		}
	}
	if matches == 0 {
		return 0
	}
	transpositions, k := 0, 0
	for i := 0; i < la; i++ {
		if !matchedA[i] {
			continue
		}
		for !matchedB[k] {
			k++
		}
		if ra[i] != rb[k] {
			transpositions++
		}
		k++
	}
	m := float64(matches)
	jaro := (m/float64(la) + m/float64(lb) + (m-float64(transpositions)/2)/m) / 3
	prefix := 0
	for prefix < min(4, la, lb) && ra[prefix] == rb[prefix] {
		prefix++
	}
	return jaro + float64(prefix)*0.1*(1-jaro)
}

// LevenshteinRatio is 1 minus the edit distance over the longer length.
func LevenshteinRatio(a, b string) float64 {
	if a == b {
		return 1
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 || len(rb) == 0 {
		return 0
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return 1 - float64(prev[len(rb)])/float64(max(len(ra), len(rb)))
}

// wordSim compares two single words. A lone initial matches a word that starts
// with it, but only partly — "J" is evidence for "John", not proof.
const initialSim = 0.6

func wordSim(a, b string) float64 {
	if a == b {
		return 1
	}
	if utf8.RuneCountInString(a) == 1 || utf8.RuneCountInString(b) == 1 {
		ra, _ := utf8.DecodeRuneInString(a)
		rb, _ := utf8.DecodeRuneInString(b)
		if ra == rb {
			return initialSim
		}
		return 0
	}
	s := JaroWinkler(a, b)
	if s < tokenFloor {
		return 0
	}
	return s
}

// Name is a name made ready for comparison once, at import, rather than on
// every screening.
type Name struct {
	Raw    string
	Tokens []string
	Joined string
}

// Prepare normalises a name for comparison.
func Prepare(raw string) Name {
	t := Tokens(raw)
	return Name{Raw: raw, Tokens: t, Joined: strings.Join(t, "")}
}

// Score compares two prepared names and returns a similarity from 0 to 1.
//
// Each word of one name is paired with at most one word of the other, best
// pairs first, so word order does not matter: lists write "SURNAME, Given" and
// invoices write "Given Surname". Coverage is measured both ways — how much of
// the typed name was found in the listed one, and how much of the listed name
// was found in the typed one — weighting each word by its length up to five
// letters, so "al" and "bin" count for less than a surname but a long surname
// does not drown everything else. The base score is the average of the two.
//
// Two adjustments lift a score into the review band without ever making it a
// strong match on their own. When every word of a name of two or more words
// is found in the other, the pair scores at least 0.80 — "John Smith" against
// "John Michael Smith", or "Veltramos Holding Dubai Branch" against the listed
// "Veltramos Holding". And the names are compared with their spaces removed,
// which catches "Al Qaida" against "Alqaida".
func Score(q, c Name) float64 {
	if len(q.Tokens) == 0 || len(c.Tokens) == 0 {
		return 0
	}
	type pair struct {
		i, j int
		s    float64
	}
	pairs := make([]pair, 0, len(q.Tokens)*len(c.Tokens))
	for i, a := range q.Tokens {
		for j, b := range c.Tokens {
			if s := wordSim(a, b); s > 0 {
				pairs = append(pairs, pair{i, j, s})
			}
		}
	}
	sort.Slice(pairs, func(x, y int) bool {
		if pairs[x].s != pairs[y].s {
			return pairs[x].s > pairs[y].s
		}
		if pairs[x].i != pairs[y].i {
			return pairs[x].i < pairs[y].i
		}
		return pairs[x].j < pairs[y].j
	})
	qBest := make([]float64, len(q.Tokens))
	cBest := make([]float64, len(c.Tokens))
	qUsed := make([]bool, len(q.Tokens))
	cUsed := make([]bool, len(c.Tokens))
	for _, p := range pairs {
		if qUsed[p.i] || cUsed[p.j] {
			continue
		}
		qUsed[p.i], cUsed[p.j] = true, true
		qBest[p.i], cBest[p.j] = p.s, p.s
	}
	qCov := coverage(q.Tokens, qBest)
	cCov := coverage(c.Tokens, cBest)
	token := (qCov + cCov) / 2
	if (qCov >= 0.95 && len(q.Tokens) >= 2) || (cCov >= 0.95 && len(c.Tokens) >= 2) {
		token = max(token, 0.8+0.1*min(qCov, cCov))
	}

	joined := 0.0
	if len(q.Tokens) != len(c.Tokens) {
		joined = LevenshteinRatio(q.Joined, c.Joined)
	}
	return max(token, joined)
}

func coverage(tokens []string, best []float64) float64 {
	total, got := 0.0, 0.0
	for i, t := range tokens {
		w := float64(min(utf8.RuneCountInString(t), 5))
		total += w
		got += w * best[i]
	}
	if total == 0 {
		return 0
	}
	return got / total
}
