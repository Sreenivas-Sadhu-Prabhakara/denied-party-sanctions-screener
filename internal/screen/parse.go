package screen

import (
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// File is one uploaded file: its name as the owner's browser gave it and its
// bytes, untouched.
type File struct {
	Name string
	Data []byte
}

// Import reads the files for one source into a List. It refuses a file that
// yields no entries — almost always the wrong file chosen for the list — so a
// mistaken upload can never quietly replace a good list with an empty one.
func Import(source Source, label string, files []File, now time.Time) (*List, []string, error) {
	if len(files) == 0 {
		return nil, nil, errors.New("choose the file (or files) to import")
	}
	var (
		entries   []Entry
		published string
		warnings  []string
		err       error
	)
	switch source {
	case OFACSDN, OFACCons:
		entries, warnings, err = ParseOFAC(files)
	case UN:
		entries, published, err = ParseUN(text(files[0].Data))
		if err == nil {
			warnings = append(warnings, "the date in the UN file is the night the UN generated it, not the day the list last changed — the Security Council sanctions page states that date, and this file is regenerated nightly whether or not anything changed")
		}
	case EU:
		entries, published, err = ParseEU(text(files[0].Data))
	case UK:
		entries, published, err = ParseUK(text(files[0].Data))
	default:
		entries, warnings, err = ParseSimple(text(files[0].Data))
	}
	if err != nil {
		return nil, warnings, err
	}
	if source != OFACSDN && source != OFACCons && len(files) > 1 {
		warnings = append(warnings, fmt.Sprintf("this list is one file; only %s was read", files[0].Name))
	}
	entries = finish(entries)
	if len(entries) == 0 {
		return nil, warnings, fmt.Errorf("no listed parties were found in %s — check it is the right file for %s", files[0].Name, source.Label())
	}
	if label == "" {
		label = source.Label()
	}
	l := &List{Source: source, Label: label, ImportedAt: now.UTC(), PublishedOn: published, Entries: entries}
	for _, f := range files {
		l.Files = append(l.Files, Stamp(f.Name, f.Data))
	}
	l.index()
	return l, warnings, nil
}

// text makes the bytes UTF-8: a byte-order mark is dropped, and a file that is
// not valid UTF-8 is read as Latin-1, the usual alternative for a CSV saved
// from a spreadsheet. A trailing DOS end-of-file byte is removed.
func text(raw []byte) string {
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	raw = bytes.TrimRight(raw, "\x1a")
	if utf8.Valid(raw) {
		return string(raw)
	}
	runes := make([]rune, len(raw))
	for i, b := range raw {
		runes[i] = rune(b)
	}
	return string(runes)
}

func readCSV(s string, comma rune) ([][]string, error) {
	r := csv.NewReader(strings.NewReader(s))
	r.Comma = comma
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.TrimLeadingSpace = true
	return r.ReadAll()
}

// ---------- OFAC ----------

// ofacNull is how the OFAC CSV files write an empty field.
func ofacField(s string) string {
	s = strings.TrimSpace(s)
	if s == "-0-" {
		return ""
	}
	return s
}

var ofacNationality = regexp.MustCompile(`(?i)\b(?:nationality|citizen)\s+([^;.]+)`)

// ParseOFAC reads the OFAC legacy CSV files, the layout set out in OFAC's own
// SDN data specification (dat_spec.txt, updated 25 September 2023): the main
// file (sdn.csv or cons_prim.csv, twelve columns), the alias file (alt.csv /
// cons_alt.csv, five columns), the address file (add.csv / cons_add.csv, six
// columns) and the remarks spillover file (sdn_comments.csv / cons_comments.csv,
// two columns). OFAC tells you to download all four together. Files are told
// apart by their column count, not their names, so a renamed download still
// works. The main file is required. None of these files states a publication
// date — only OFAC's XML does — so the import date is the only version marker.
func ParseOFAC(files []File) ([]Entry, []string, error) {
	var mainRows, altRows, addRows, commentRows [][]string
	for _, f := range files {
		rows, err := readCSV(text(f.Data), ',')
		if err != nil {
			return nil, nil, fmt.Errorf("%s is not a readable CSV file: %w", f.Name, err)
		}
		cols := 0
		for _, r := range rows {
			if len(r) > 1 {
				cols = len(r)
				break
			}
		}
		switch {
		case cols >= 12:
			mainRows = rows
		case cols == 6:
			addRows = rows
		case cols == 5:
			altRows = rows
		case cols == 2:
			commentRows = rows
		default:
			return nil, nil, fmt.Errorf("%s does not look like an OFAC CSV file (expected 12, 6, 5 or 2 columns, found %d)", f.Name, cols)
		}
	}
	if mainRows == nil {
		return nil, nil, errors.New("the main OFAC file (sdn.csv or cons_prim.csv) was not among the files chosen")
	}
	var warnings []string
	if altRows == nil {
		warnings = append(warnings, "no alias file (alt.csv) was included: screening will use primary names only, and many listed parties are known by several")
	}
	if addRows == nil {
		warnings = append(warnings, "no address file (add.csv) was included: matches will carry no address country")
	}

	// sdn_comments.csv carries the rest of a Remarks field that the main file
	// cuts off at 1,000 characters. It continues mid-word, so it joins on with
	// no separator, and it must be joined before the nationality is read out.
	comments := map[string]string{}
	for _, r := range commentRows {
		if len(r) < 2 || !isDigits(strings.TrimSpace(r[0])) {
			continue
		}
		comments[strings.TrimSpace(r[0])] += ofacField(r[1])
	}

	byNum := map[string]int{}
	var entries []Entry
	for _, r := range mainRows {
		if len(r) < 12 || !isDigits(strings.TrimSpace(r[0])) {
			continue // a header row, or a blank line
		}
		id := strings.TrimSpace(r[0])
		e := Entry{ID: id, Name: ofacField(r[1]), Remarks: ofacField(r[11]) + comments[id]}
		switch t := strings.ToLower(ofacField(r[2])); t {
		case "individual", "vessel", "aircraft":
			e.Type = t
		case "":
			e.Type = "entity"
		default:
			e.Type = t
		}
		for _, p := range strings.Split(strings.Trim(ofacField(r[3]), "[] "), "] [") {
			if p = strings.TrimSpace(p); p != "" {
				e.Programs = append(e.Programs, p)
			}
		}
		if flag := ofacField(r[9]); flag != "" {
			e.Places = append(e.Places, flag)
		}
		for _, m := range ofacNationality.FindAllStringSubmatch(e.Remarks, -1) {
			e.Places = append(e.Places, m[1])
		}
		byNum[e.ID] = len(entries)
		entries = append(entries, e)
	}
	orphans := 0
	for id := range comments {
		if _, ok := byNum[id]; !ok {
			orphans++
		}
	}
	for _, r := range altRows {
		if len(r) < 4 || !isDigits(strings.TrimSpace(r[0])) {
			continue
		}
		i, ok := byNum[strings.TrimSpace(r[0])]
		if !ok {
			orphans++
			continue
		}
		if a := ofacField(r[3]); a != "" {
			entries[i].Aliases = append(entries[i].Aliases, a)
		}
	}
	for _, r := range addRows {
		if len(r) < 5 || !isDigits(strings.TrimSpace(r[0])) {
			continue
		}
		i, ok := byNum[strings.TrimSpace(r[0])]
		if !ok {
			orphans++
			continue
		}
		if c := ofacField(r[4]); c != "" {
			entries[i].Places = append(entries[i].Places, c)
		}
	}
	if orphans > 0 {
		warnings = append(warnings, fmt.Sprintf("%d alias, address or remarks rows point at an entry number the main file does not have — were the files downloaded at the same time?", orphans))
	}
	return entries, warnings, nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ---------- UN ----------

type unList struct {
	Generated   string     `xml:"dateGenerated,attr"`
	Individuals []unRecord `xml:"INDIVIDUALS>INDIVIDUAL"`
	Entities    []unRecord `xml:"ENTITIES>ENTITY"`
}

type unRecord struct {
	DataID      string      `xml:"DATAID"`
	First       string      `xml:"FIRST_NAME"`
	Second      string      `xml:"SECOND_NAME"`
	Third       string      `xml:"THIRD_NAME"`
	Fourth      string      `xml:"FOURTH_NAME"`
	ListType    string      `xml:"UN_LIST_TYPE"`
	Reference   string      `xml:"REFERENCE_NUMBER"`
	Comments    string      `xml:"COMMENTS1"`
	Nationality []string    `xml:"NATIONALITY>VALUE"`
	IndAliases  []unAlias   `xml:"INDIVIDUAL_ALIAS"`
	EntAliases  []unAlias   `xml:"ENTITY_ALIAS"`
	IndAddress  []unAddress `xml:"INDIVIDUAL_ADDRESS"`
	EntAddress  []unAddress `xml:"ENTITY_ADDRESS"`
}

type unAlias struct {
	Quality string `xml:"QUALITY"`
	Name    string `xml:"ALIAS_NAME"`
}

type unAddress struct {
	Country string `xml:"COUNTRY"`
}

// ParseUN reads the UN Security Council Consolidated List XML, the layout of
// the UN's own schema at scsanctions.un.org/sc-sanctions.xsd (no namespace,
// named from the file by xsi:noNamespaceSchemaLocation). Aliases the UN marks
// "Low" quality are kept: a screener should see them, and the score still has
// to clear the threshold; an alias with a blank ALIAS_NAME, which the file does
// carry, is dropped by finish rather than indexed as a name that matches
// everything. The dateGenerated attribute is the night the file was built, not
// the day the list last changed.
func ParseUN(s string) ([]Entry, string, error) {
	var doc unList
	if err := xml.Unmarshal([]byte(s), &doc); err != nil {
		return nil, "", fmt.Errorf("this is not the UN consolidated list XML: %w", err)
	}
	var out []Entry
	add := func(r unRecord, kind string) {
		name := strings.Join(strings.Fields(strings.Join([]string{r.First, r.Second, r.Third, r.Fourth}, " ")), " ")
		e := Entry{ID: firstNonEmpty(strings.TrimSpace(r.Reference), strings.TrimSpace(r.DataID)), Name: name, Type: kind, Remarks: r.Comments}
		if t := strings.TrimSpace(r.ListType); t != "" {
			e.Programs = []string{"UN " + t}
		}
		for _, a := range append(r.IndAliases, r.EntAliases...) {
			e.Aliases = append(e.Aliases, a.Name)
		}
		e.Places = append(e.Places, r.Nationality...)
		for _, a := range append(r.IndAddress, r.EntAddress...) {
			e.Places = append(e.Places, a.Country)
		}
		out = append(out, e)
	}
	for _, r := range doc.Individuals {
		add(r, "individual")
	}
	for _, r := range doc.Entities {
		add(r, "entity")
	}
	return out, dateOnly(doc.Generated), nil
}

// ---------- EU ----------

type euExport struct {
	Generated string     `xml:"generationDate,attr"`
	Entities  []euEntity `xml:"sanctionEntity"`
}

type euEntity struct {
	LogicalID   string      `xml:"logicalId,attr"`
	EURef       string      `xml:"euReferenceNumber,attr"`
	Remark      []string    `xml:"remark"`
	Subject     euCode      `xml:"subjectType"`
	Regulations []euReg     `xml:"regulation"`
	Names       []euName    `xml:"nameAlias"`
	Citizenship []euCountry `xml:"citizenship"`
	Addresses   []euCountry `xml:"address"`
}

type euCode struct {
	Code string `xml:"code,attr"`
}

type euReg struct {
	Programme string `xml:"programme,attr"`
}

type euName struct {
	Whole string `xml:"wholeName,attr"`
}

type euCountry struct {
	ISO         string `xml:"countryIso2Code,attr"`
	Description string `xml:"countryDescription,attr"`
}

// ParseEU reads the EU Consolidated Financial Sanctions List XML (the 1.1
// export). The first name alias is taken as the name and the rest as aliases;
// the EU does not single out a primary.
func ParseEU(s string) ([]Entry, string, error) {
	var doc euExport
	if err := xml.Unmarshal([]byte(s), &doc); err != nil {
		return nil, "", fmt.Errorf("this is not the EU consolidated list XML: %w", err)
	}
	var out []Entry
	for _, r := range doc.Entities {
		e := Entry{ID: firstNonEmpty(strings.TrimSpace(r.EURef), strings.TrimSpace(r.LogicalID))}
		switch strings.ToLower(r.Subject.Code) {
		case "person":
			e.Type = "individual"
		case "enterprise":
			e.Type = "entity"
		default:
			e.Type = strings.ToLower(r.Subject.Code)
		}
		for _, n := range r.Names {
			if n.Whole == "" {
				continue
			}
			if e.Name == "" {
				e.Name = n.Whole
			} else {
				e.Aliases = append(e.Aliases, n.Whole)
			}
		}
		for _, reg := range r.Regulations {
			if reg.Programme != "" {
				e.Programs = append(e.Programs, "EU "+reg.Programme)
			}
		}
		for _, c := range append(r.Citizenship, r.Addresses...) {
			if c.ISO != "" && c.ISO != "00" {
				e.Countries = append(e.Countries, c.ISO)
			} else if !strings.EqualFold(c.Description, "unknown") {
				e.Places = append(e.Places, c.Description)
			}
		}
		e.Remarks = strings.Join(r.Remark, " ")
		out = append(out, e)
	}
	return out, dateOnly(doc.Generated), nil
}

// ---------- UK ----------

var numberedList = regexp.MustCompile(`\(\d+\)|;`)

// ParseUK reads the UK Sanctions List CSV (FCDO) by its column headings — the
// 58-column file published since 3 December 2025, which has been the single
// source for UK sanctions designations since the OFSI Consolidated List closed
// at 9am on 28 January 2026. Reading by heading, not by position, means an
// archived OFSI ConList.csv still imports.
//
// It finds the heading row by the "Name 6" column, builds each name from Name 1
// to Name 5 followed by Name 6 (the surname, or an entity's whole name), and
// gathers the rows that share a Unique ID — the UK's grouping key since the
// merge; an OFSI Group ID is now only carried by parties designated before it —
// into one party with its aliases. The file has one row per name and address
// combination, so a Unique ID repeats. Any column headed with "country" or
// "nationality", other than a birth column, is read for countries. The single
// "Report Date:" cell above the headings (or a "Last Updated" line in an
// archived OFSI file) is kept as the publication date.
func ParseUK(s string) ([]Entry, string, error) {
	rows, err := readCSV(s, ',')
	if err != nil {
		return nil, "", fmt.Errorf("this is not a readable CSV file: %w", err)
	}
	head := -1
	published := ""
	for i, r := range rows {
		if col(r, "name 6") >= 0 {
			head = i
			break
		}
		if len(r) > 0 {
			if v, ok := cutPrefixFold(strings.TrimSpace(r[0]), "report date:"); ok {
				published = v
			} else if len(r) > 1 && strings.EqualFold(strings.TrimSpace(r[0]), "last updated") {
				published = strings.TrimSpace(r[1])
			}
		}
	}
	if head < 0 {
		return nil, "", errors.New(`no "Name 6" column was found — this does not look like the UK consolidated list CSV; if the layout has changed, save it in the simple format and import it as your own list`)
	}
	h := rows[head]
	var nameCols []int
	for _, n := range []string{"name 1", "name 2", "name 3", "name 4", "name 5", "name 6"} {
		nameCols = append(nameCols, col(h, n))
	}
	idCol := col(h, "group id", "unique id", "ofsi group id")
	typeCol := col(h, "alias type", "name type")
	regimeCol := col(h, "regime", "regime name")
	kindCol := col(h, "group type", "designation type", "individual, entity, ship")
	remarkCol := col(h, "other information")
	var countryCols []int
	for i, c := range h {
		lc := strings.ToLower(c)
		if (strings.Contains(lc, "country") || strings.Contains(lc, "nationalit")) && !strings.Contains(lc, "birth") {
			countryCols = append(countryCols, i)
		}
	}

	byID := map[string]int{}
	var out []Entry
	for n, r := range rows[head+1:] {
		var parts []string
		for _, c := range nameCols {
			if v := cell(r, c); v != "" {
				parts = append(parts, v)
			}
		}
		name := strings.Join(parts, " ")
		if name == "" {
			continue
		}
		id := cell(r, idCol)
		if id == "" {
			id = fmt.Sprintf("row-%d", head+n+2)
		}
		i, seen := byID[id]
		if !seen {
			i = len(out)
			byID[id] = i
			out = append(out, Entry{ID: id})
		}
		e := &out[i]
		nameType := strings.ToLower(cell(r, typeCol))
		primary := strings.Contains(nameType, "primary") && !strings.Contains(nameType, "variation")
		switch {
		case primary && e.Name == "":
			e.Name = name
		case primary:
			e.Aliases = append(e.Aliases, e.Name)
			e.Name = name
		default:
			e.Aliases = append(e.Aliases, name)
		}
		if v := cell(r, regimeCol); v != "" {
			e.Programs = append(e.Programs, "UK "+v)
		}
		if e.Type == "" {
			switch k := strings.ToLower(cell(r, kindCol)); {
			case strings.Contains(k, "individual"):
				e.Type = "individual"
			case strings.Contains(k, "entity"):
				e.Type = "entity"
			case strings.Contains(k, "ship"):
				e.Type = "vessel"
			}
		}
		for _, c := range countryCols {
			for _, p := range numberedList.Split(cell(r, c), -1) {
				e.Places = append(e.Places, p)
			}
		}
		if v := cell(r, remarkCol); v != "" && e.Remarks == "" {
			e.Remarks = v
		}
	}
	return out, published, nil
}

// cutPrefixFold cuts a prefix whatever its case and trims what is left.
func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) < len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return "", false
	}
	return strings.TrimSpace(s[len(prefix):]), true
}

func col(header []string, names ...string) int {
	for i, h := range header {
		for _, n := range names {
			if strings.EqualFold(strings.TrimSpace(h), n) {
				return i
			}
		}
	}
	return -1
}

func cell(r []string, i int) string {
	if i < 0 || i >= len(r) {
		return ""
	}
	return strings.TrimSpace(r[i])
}

// ---------- simple format ----------

// SimpleHeader is the heading row of the tool's own list format, the way to
// bring in any list the tool has no reader for.
const SimpleHeader = "name,aliases,countries,type,programs,id,remarks"

// ParseSimple reads the tool's own list format: a CSV with a heading row and
// at least a "name" column. Aliases, countries and programs may hold several
// values separated by semicolons. Commas or semicolons between columns are
// both accepted, since a spreadsheet in much of Europe saves with semicolons.
func ParseSimple(s string) ([]Entry, []string, error) {
	first, _, _ := strings.Cut(s, "\n")
	comma := ','
	if strings.Count(first, ";") > strings.Count(first, ",") {
		comma = ';'
	}
	rows, err := readCSV(s, comma)
	if err != nil {
		return nil, nil, fmt.Errorf("this is not a readable CSV file: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil, errors.New("the file is empty")
	}
	h := rows[0]
	nameCol := col(h, "name", "full name", "party", "party name")
	if nameCol < 0 {
		return nil, nil, fmt.Errorf("the first row must be headings with a \"name\" column — for example: %s", SimpleHeader)
	}
	aliasCol := col(h, "aliases", "alias", "aka")
	countryCol := col(h, "countries", "country")
	typeCol := col(h, "type")
	progCol := col(h, "programs", "program", "programme", "regime", "list")
	idCol := col(h, "id", "reference", "ref")
	remarkCol := col(h, "remarks", "remark", "notes", "note")
	multi := func(v string) []string {
		if comma == ';' {
			return strings.Split(v, "|")
		}
		return strings.FieldsFunc(v, func(r rune) bool { return r == ';' || r == '|' })
	}
	var out []Entry
	var warnings []string
	for n, r := range rows[1:] {
		e := Entry{Name: cell(r, nameCol), ID: cell(r, idCol), Remarks: cell(r, remarkCol)}
		if e.Name == "" {
			if strings.TrimSpace(strings.Join(r, "")) != "" {
				warnings = append(warnings, fmt.Sprintf("line %d has no name and was skipped", n+2))
			}
			continue
		}
		if e.ID == "" {
			e.ID = fmt.Sprintf("line-%d", n+2)
		}
		e.Aliases = multi(cell(r, aliasCol))
		e.Places = multi(cell(r, countryCol))
		e.Programs = multi(cell(r, progCol))
		switch t := strings.ToLower(cell(r, typeCol)); t {
		case "person", "individual":
			e.Type = "individual"
		case "company", "organisation", "organization", "entity", "business":
			e.Type = "entity"
		default:
			e.Type = t
		}
		out = append(out, e)
	}
	return out, warnings, nil
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

func dateOnly(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[:10]
	}
	return s
}
