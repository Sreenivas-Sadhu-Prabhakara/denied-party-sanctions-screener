package screen

import (
	"sort"
	"strings"
)

// countryTable is ISO 3166-1 alpha-2 with the English short name first and
// then the other spellings the four lists use for the same country — OFAC
// writes "Korea, North", the UN "Democratic People's Republic of Korea", the
// EU an ISO code. Comparison is on Normalise()d text.
const countryTable = `AF|Afghanistan
AX|Aland Islands
AL|Albania
DZ|Algeria
AS|American Samoa
AD|Andorra
AO|Angola
AI|Anguilla
AQ|Antarctica
AG|Antigua and Barbuda
AR|Argentina
AM|Armenia
AW|Aruba
AU|Australia
AT|Austria
AZ|Azerbaijan
BS|Bahamas;The Bahamas;Bahamas, The
BH|Bahrain
BD|Bangladesh
BB|Barbados
BY|Belarus
BE|Belgium
BZ|Belize
BJ|Benin
BM|Bermuda
BT|Bhutan
BO|Bolivia;Bolivia (Plurinational State of);Plurinational State of Bolivia
BQ|Bonaire, Sint Eustatius and Saba
BA|Bosnia and Herzegovina
BW|Botswana
BV|Bouvet Island
BR|Brazil
IO|British Indian Ocean Territory
BN|Brunei Darussalam;Brunei
BG|Bulgaria
BF|Burkina Faso
BI|Burundi
CV|Cabo Verde;Cape Verde
KH|Cambodia
CM|Cameroon
CA|Canada
KY|Cayman Islands
CF|Central African Republic
TD|Chad
CL|Chile
CN|China;People's Republic of China;China, People's Republic of
CX|Christmas Island
CC|Cocos (Keeling) Islands
CO|Colombia
KM|Comoros
CG|Congo;Republic of the Congo;Congo, Republic of the;Congo-Brazzaville
CD|Democratic Republic of the Congo;Congo, Democratic Republic of the;Congo (Democratic Republic);DR Congo;DRC;Congo-Kinshasa
CK|Cook Islands
CR|Costa Rica
CI|Cote d'Ivoire;Cote d Ivoire;Ivory Coast
HR|Croatia
CU|Cuba
CW|Curacao
CY|Cyprus
CZ|Czechia;Czech Republic
DK|Denmark
DJ|Djibouti
DM|Dominica
DO|Dominican Republic
EC|Ecuador
EG|Egypt
SV|El Salvador
GQ|Equatorial Guinea
ER|Eritrea
EE|Estonia
SZ|Eswatini;Swaziland
ET|Ethiopia
FK|Falkland Islands
FO|Faroe Islands
FJ|Fiji
FI|Finland
FR|France
GF|French Guiana
PF|French Polynesia
TF|French Southern Territories
GA|Gabon
GM|Gambia;The Gambia;Gambia, The
GE|Georgia
DE|Germany
GH|Ghana
GI|Gibraltar
GR|Greece
GL|Greenland
GD|Grenada
GP|Guadeloupe
GU|Guam
GT|Guatemala
GG|Guernsey
GN|Guinea
GW|Guinea-Bissau
GY|Guyana
HT|Haiti
HM|Heard Island and McDonald Islands
VA|Holy See;Vatican City
HN|Honduras
HK|Hong Kong;Hong Kong SAR;Hong Kong, China
HU|Hungary
IS|Iceland
IN|India
ID|Indonesia
IR|Iran;Iran (Islamic Republic of);Islamic Republic of Iran;Iran, Islamic Republic of
IQ|Iraq
IE|Ireland
IM|Isle of Man
IL|Israel
IT|Italy
JM|Jamaica
JP|Japan
JE|Jersey
JO|Jordan
KZ|Kazakhstan
KE|Kenya
KI|Kiribati
KP|North Korea;Korea, North;Democratic People's Republic of Korea;Korea, Democratic People's Republic of;DPRK
KR|South Korea;Korea, South;Republic of Korea;Korea, Republic of
XK|Kosovo
KW|Kuwait
KG|Kyrgyzstan;Kyrgyz Republic
LA|Laos;Lao People's Democratic Republic;Lao PDR
LV|Latvia
LB|Lebanon
LS|Lesotho
LR|Liberia
LY|Libya;Libyan Arab Jamahiriya
LI|Liechtenstein
LT|Lithuania
LU|Luxembourg
MO|Macao;Macau
MG|Madagascar
MW|Malawi
MY|Malaysia
MV|Maldives
ML|Mali
MT|Malta
MH|Marshall Islands
MQ|Martinique
MR|Mauritania
MU|Mauritius
YT|Mayotte
MX|Mexico
FM|Micronesia;Micronesia, Federated States of
MD|Moldova;Republic of Moldova;Moldova, Republic of
MC|Monaco
MN|Mongolia
ME|Montenegro
MS|Montserrat
MA|Morocco
MZ|Mozambique
MM|Myanmar;Burma
NA|Namibia
NR|Nauru
NP|Nepal
NL|Netherlands;The Netherlands
NC|New Caledonia
NZ|New Zealand
NI|Nicaragua
NE|Niger
NG|Nigeria
NU|Niue
NF|Norfolk Island
MK|North Macedonia;Macedonia;The former Yugoslav Republic of Macedonia
MP|Northern Mariana Islands
NO|Norway
OM|Oman
PK|Pakistan
PW|Palau
PS|Palestine;State of Palestine;West Bank;Gaza;Palestinian Territories;Occupied Palestinian Territory
PA|Panama
PG|Papua New Guinea
PY|Paraguay
PE|Peru
PH|Philippines;The Philippines
PN|Pitcairn
PL|Poland
PT|Portugal
PR|Puerto Rico
QA|Qatar
RE|Reunion
RO|Romania
RU|Russia;Russian Federation
RW|Rwanda
BL|Saint Barthelemy
SH|Saint Helena
KN|Saint Kitts and Nevis
LC|Saint Lucia
MF|Saint Martin
PM|Saint Pierre and Miquelon
VC|Saint Vincent and the Grenadines
WS|Samoa
SM|San Marino
ST|Sao Tome and Principe
SA|Saudi Arabia
SN|Senegal
RS|Serbia
SC|Seychelles
SL|Sierra Leone
SG|Singapore
SX|Sint Maarten
SK|Slovakia;Slovak Republic
SI|Slovenia
SB|Solomon Islands
SO|Somalia
ZA|South Africa
GS|South Georgia and the South Sandwich Islands
SS|South Sudan
ES|Spain
LK|Sri Lanka
SD|Sudan
SR|Suriname
SJ|Svalbard and Jan Mayen
SE|Sweden
CH|Switzerland
SY|Syria;Syrian Arab Republic
TW|Taiwan;Taiwan, Province of China
TJ|Tajikistan
TZ|Tanzania;United Republic of Tanzania;Tanzania, United Republic of
TH|Thailand
TL|Timor-Leste;East Timor
TG|Togo
TK|Tokelau
TO|Tonga
TT|Trinidad and Tobago
TN|Tunisia
TR|Turkiye;Turkey
TM|Turkmenistan
TC|Turks and Caicos Islands
TV|Tuvalu
UG|Uganda
UA|Ukraine
AE|United Arab Emirates;UAE
GB|United Kingdom;UK;Great Britain;United Kingdom of Great Britain and Northern Ireland
US|United States;United States of America;USA
UM|United States Minor Outlying Islands
UY|Uruguay
UZ|Uzbekistan
VU|Vanuatu
VE|Venezuela;Venezuela (Bolivarian Republic of);Bolivarian Republic of Venezuela
VN|Vietnam;Viet Nam
VG|British Virgin Islands;Virgin Islands, British
VI|US Virgin Islands;Virgin Islands, U.S.
WF|Wallis and Futuna
EH|Western Sahara
YE|Yemen
ZM|Zambia
ZW|Zimbabwe`

// Country is one row of the table, for the interface's picker.
type Country struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

var (
	countryByCode = map[string]string{}
	countryByName = map[string]string{}
	countryList   []Country
)

func init() {
	for _, line := range strings.Split(countryTable, "\n") {
		code, rest, _ := strings.Cut(line, "|")
		names := strings.Split(rest, ";")
		countryByCode[code] = names[0]
		countryList = append(countryList, Country{code, names[0]})
		for _, n := range names {
			countryByName[Normalise(n)] = code
		}
	}
	sort.Slice(countryList, func(i, j int) bool { return countryList[i].Name < countryList[j].Name })
}

// Countries is every country the tool knows, sorted by name.
func Countries() []Country { return append([]Country(nil), countryList...) }

// CountryName is the short English name for an ISO code, or the code itself.
func CountryName(code string) string {
	if n, ok := countryByCode[strings.ToUpper(code)]; ok {
		return n
	}
	return code
}

// ResolveCountry turns a code or a name as any of the lists writes it into an
// ISO 3166-1 alpha-2 code. Text it cannot place — "undetermined", a region, a
// city — is reported as unresolved rather than guessed.
func ResolveCountry(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) == 2 {
		if _, ok := countryByCode[strings.ToUpper(s)]; ok {
			return strings.ToUpper(s), true
		}
	}
	code, ok := countryByName[Normalise(s)]
	return code, ok
}
