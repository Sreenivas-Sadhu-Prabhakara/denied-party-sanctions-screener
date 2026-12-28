# Denied-Party & Sanctions Screener

A free, single-binary tool for small exporters: screen a buyer, consignee, end user or agent against the **OFAC SDN, UN, EU and UK sanctions lists** you download yourself, raise **India SCOMET / dual-use** questions about the goods, and keep a **timestamped, hash-chained screening log** for your bank or an audit.

It runs on your own machine, serves a small web interface from the binary, and stores everything in one local JSON file. It makes no network call of any kind — no buyer's name ever leaves your computer.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)** — open-source tools for micro and small businesses in India and the Philippines. Explainer: <https://sreenivas-sadhu-prabhakara.github.io/denied-party-sanctions-screener/>

## What it does

- **Screens every party to a deal** — up to eight names (buyer, consignee, end user, agent, notify party, bank), each with an optional country — against every loaded list. Names are normalised (case, accents, punctuation, company forms such as `Pvt Ltd` / `LLC` / `FZE` / `GmbH`, the Indian `M/s`), words are paired regardless of order, and each pair is scored with Jaro-Winkler similarity, so transliterated spellings still match. Every alias on every list is scored, 0–100.
- **Reads the official files as published**: OFAC's legacy CSV files (`sdn.csv` + `alt.csv` + `add.csv` + `sdn_comments.csv`, and the same layout for the consolidated non-SDN list), the UN Security Council Consolidated List XML, the EU Consolidated Financial Sanctions List XML (version 1.1), the **UK Sanctions List** CSV (the 58-column FCDO file, read by its column headings), and your own list in a simple CSV (`name,aliases,countries,type,programs,id,remarks`). **You download every list yourself** — the tool makes no outbound call, so it cannot fetch them for you.
- **Pins list versions**: each import records the file names, sizes, SHA-256 hashes and the date the file states. A list older than your limit (7 days by default) is flagged out of date and sends every screening to review.
- **Flags SCOMET / dual-use concerns**: the goods description is checked against an editable keyword list in seven groups, and nine end-use red-flag questions can be ticked. A hit sends the deal to review — it is a question, never a classification.
- **Watched destinations**: a country list you edit puts any deal touching it up for review whatever the name result.
- **One outcome with reasons**: *strong match — stop*, *review*, *no match on the lists loaded*, or *not screened* (no official list loaded). A clear result always names the lists that were not checked.
- **Append-only, hash-chained log** of every screening, decision, list import and settings change. A decision is a new entry pointing at its screening; clearing a possible match or refusing a party requires a note. *Verify the log* recomputes the chain and reports the first entry that was edited, deleted or reordered. Download as CSV.
- **Batch re-screening** of a buyer list CSV after a list update, each row logged as its own screening.
- **Fictional demo list** (six invented names) for trying it out; demo matches never count towards an outcome.

## Who it's for

Any exporter — in India or the Philippines — onboarding a new overseas buyer or agent, without a compliance team or a screening subscription, whose bank is asking for evidence of sanctions screening before handling an LC, a collection or a remittance.

## The named rules it implements

| What the tool does | Instrument / source |
| --- | --- |
| Screens names against the Specially Designated Nationals and Blocked Persons List (and the non-SDN consolidated list) | US Treasury, Office of Foreign Assets Control (OFAC) |
| Screens names against the UN Security Council Consolidated List | UN Security Council sanctions committees |
| Screens names against the Consolidated List of persons, groups and entities subject to EU financial sanctions | European Commission |
| Screens names against the UK Sanctions List | Foreign, Commonwealth & Development Office (FCDO). The separate OFSI Consolidated List of asset freeze targets closed at 9am on 28 January 2026 and the UK Sanctions List is now the only source for UK designations — an old `ConList.csv` still imports, but it is a withdrawn file |
| Raises SCOMET questions on the goods and points to the control list | SCOMET list, Appendix 3 to Schedule 2 of the ITC(HS) Classification of Export and Import Items (DGFT), under the Foreign Trade (Development and Regulation) Act, 1992; Weapons of Mass Destruction and their Delivery Systems (Prohibition of Unlawful Activities) Act, 2005 |
| Sends a deal touching Syria to review with this reason: US country-wide sanctions ended on 1 July 2025 (Executive Order 14312), named persons stay blocked, and the UK's Syria sanctions regime is still in force (`watchNotes` in `internal/screen/register.go`) | [OFAC, Syria sanctions: inactive and archived](https://ofac.treasury.gov/sanctions-programs-and-country-information/syria-sanctions-inactive-and-archived); [GOV.UK, UK sanctions on Syria](https://www.gov.uk/government/collections/uk-sanctions-on-syria) (updated 1 May 2026). Both read 22 Dec 2026 and re-opened 29 Dec 2026. The EU position was **not** checked |
| Keeps a record of who was screened, when, by whom, against which list version, and what was decided | Bank KYC / AML expectations for trade customers (counterparty due diligence evidence) |

Thresholds (review 80, strong 92), the 7-day out-of-date limit, the watched-destination list (BY, CU, IR, KP, RU, SY; Syria stays for the reason in the table below, not for US country-wide sanctions) and the SCOMET keywords are **this tool's defaults, not regulatory figures** — all are editable in Settings, and every change is logged. Regimes change: check current rules.

## Install and run

Go 1.25 or later, standard library only:

```sh
go build -o denied-party-sanctions-screener .
./denied-party-sanctions-screener                      # http://127.0.0.1:8080/
./denied-party-sanctions-screener -addr 127.0.0.1:8137 -data ~/screening.json

gofmt -l . && go vet ./... && go test ./...
```

Then open **Sanctions lists**, download each list from the publisher address shown (the tool never fetches anything), and import the file(s). For OFAC choose all four CSV files at once — `SDN.CSV`, `ALT.CSV`, `ADD.CSV` and `SDN_COMMENTS.CSV`.

Layout: `main.go` (flags), `server.go` (stdlib JSON API + embedded `web/`), `store.go` (one JSON file, atomic owner-only writes), `internal/screen/` (pure logic: parsers, matching, countries, SCOMET prompts, log — with tests and fictional fixtures in `testdata/`), `docs/` (Pages explainer).

## Scope and accuracy — what it does NOT do

- A clear result means no name scored above your threshold **on the lists you loaded, on the day you loaded them**. It is a screening aid, not legal advice, not a licence decision.
- **No ownership or control analysis** (e.g. entities owned by listed parties that are not themselves named), and no sectoral or export-control entity lists (such as the US Entity List) unless you import them yourself as your own list.
- **No cross-script matching**: accented Latin letters are folded, but a name in Cyrillic or Arabic only matches list names in the same script. No phonetic algorithm beyond Jaro-Winkler.
- **No goods classification**: SCOMET keyword hits are prompts. Whether an item is controlled depends on its specification against the current SCOMET list.
- **File layouts — what is validated against a published spec, and what is not.** A file that yields no entries is refused rather than silently replacing a good list, and a file whose layout is not recognised is refused with a message; the simple CSV is the fallback if a layout changes.

  | List | Layout follows | Checked against the files as served |
  | --- | --- | --- |
  | OFAC SDN / consolidated CSV | OFAC's *SDN and Blocked Persons Data Specification* (`dat_spec.txt`, updated 25 September 2023): 12 / 5 / 6 / 2 columns, `-0-` null, text quoted, CRLF records and one DOS end-of-file byte | Yes — 15 December 2026 |
  | UN Consolidated List XML | The UN's own schema, `scsanctions.un.org/sc-sanctions.xsd` | Yes — 15 December 2026 |
  | EU Consolidated List XML 1.1 | The element and attribute layout of the Commission's published 1.1 export | Yes — 15 December 2026 |
  | UK Sanctions List CSV | gov.uk's *Format guide for the UK Sanctions List*: a `Report Date:` cell, then 58 columns, grouped by **Unique ID** | Yes — 15 December 2026 |

  **Not validated, and read leniently:** the values *inside* the UK `Designation Type` column — `individual`, `entity` and `ship` are recognised and anything else leaves the party type blank rather than guessing. **Not read at all:** OFAC's fixed-width (`.FF`) and XML files, and the EU CSV (its rows split one party across several lines, so the XML is the file to download).

  **The fixtures in `testdata/` are small synthetic files written in the real layouts — invented names, real framing.** No published sanctions data is committed to this repository, and because the tool makes no network call nothing is checked against a live download at build time: if a publisher changes a layout, the import is refused rather than read wrongly.

- **Which version you screened against**: OFAC's CSV files state no publication date of their own — only OFAC's XML does — so for OFAC the import date is the only version marker. The date inside the UN file is the night the UN regenerated it, **not** the day the list last changed; the Security Council sanctions page states that date.
- **Tamper evidence, not tamper proof**: the hash chain shows the data file was edited after writing; someone could rebuild the whole chain, which is why *Verify* shows the head hash to note elsewhere.
- Matching is in memory; a batch is capped at 500 names and a screening at 8 parties.

## Licence

MIT — see [LICENSE](LICENSE).
