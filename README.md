# RSBSA Registry & Subsidy Eligibility

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)** — free, open-source tools for micro and small businesses in India and the Philippines.

Explainer: https://sreenivas-sadhu-prabhakara.github.io/rsbsa-registry-subsidy-eligibility/

## What it does

Philippine farm subsidies — RCEF seed, cash assistance, fertilizer vouchers, fuel support — gate on RSBSA registration, but coops track members' RSBSA status and claims in scattered sheets. This tool keeps them in one register:

- **Member register**: RSBSA reference number and status (registered / pending / none), date the RSBSA record was last updated, sector (farmer, farm worker, fisherfolk), barangay, municipality, province, active-member and machinery flags, and any number of **parcels** (location, area in hectares, tenure, crops). Duplicate RSBSA numbers are refused.
- **Programmes with eligibility rules**: RSBSA registration, updated-since cut-off, sector, active membership, machinery, and which parcels count (crop, tenure, covered municipality) with minimum/maximum counted area. Presets for RCEF seed, RFFA, fertilizer voucher and fuel support, all editable.
- **Entitlement**: goods per hectare (round down, or a part-hectare earns a whole unit) with a cap; cash as flat + per hectare with a cap. Areas in whole square metres, money in whole centavos — no floats.
- **Claims ledger and board**: record listed / released / received / cancelled claims per member, programme and season with voucher numbers. The board sorts members worst-first — claimed but not eligible, over-claimed, eligible but not claimed, listed, released, received, not eligible — with every failed rule explained.
- **CSV**: import/export members (one row per parcel; import is all-or-nothing and matches existing members by RSBSA number), export any board as a master list. Cells that start with `= + - @` are quoted so a spreadsheet does not run them as formulas.

## Who it's for

Farmer cooperatives, irrigators' associations and LGU (municipal/city) agriculture offices in the Philippines that handle distribution of DA benefits to their members.

## The named rules it implements

| Rule | Source | In the tool |
|---|---|---|
| Benefits gate on RSBSA registration | Registry System for Basic Sectors in Agriculture (RSBSA), Department of Agriculture | Per-programme switch; pending enrolment does not count |
| RCEF seed for rice farmers | Rice Competitiveness Enhancement Fund, created by the Rice Tariffication Law (RA 11203); RA 12078 extended the fund to 2031 (https://www.dbm.gov.ph/index.php/management-2/4194-marcos-admin-proposes-p69-9-b-rice-push-to-boost-local-production-farmers-incomes-keep-rice-affordable) | Preset: RSBSA-registered, rice parcels, bags per hectare (starting value — check current rules) |
| Rice Farmers Financial Assistance (RFFA) | Cash assistance funded under RA 11203. **PHP 7,000** per farmer: DA Memorandum Order 55 s.2024 of 3 December 2024 (amending MO 68 s.2023), for the FY 2023-2024 implementation, distribution allowed to 31 December 2025, payouts still reported in February 2026 (https://da.gov.ph/wp-content/uploads/2024/12/mo55_s2024.pdf ; https://easternvisayas.da.gov.ph/leyte-rice-farmers-receive-rcef-rffa-cash-aid/, 3 February 2026). **PHP 5,000** for the rounds before. Checked 29 December 2026; no order fixing the amount for a later round was found | Two presets: "RFFA, PHP 7,000 (DA MO 55 s.2024)" and "RFFA, earlier rounds, PHP 5,000"; both RSBSA-registered, rice, ≤ 2 ha counted. Confirm the current round's amount with your DA regional office |
| Fertilizer voucher, fuel support | DA programmes, guidelines per season | Rule shape only; peso values left at zero for you to enter |
| One claim per member per season | Programme practice | Editable; extras are flagged, not refused |

Apart from the RFFA amount above, no section, memorandum or form numbers are asserted, and no rate is presented as current law: every number is a programme setting you edit.

**Programmes saved by an earlier version.** Before 29 December 2026 the RFFA preset carried PHP 5,000. A programme saved from it keeps PHP 5,000 and every claim keeps the amount recorded; nothing changes on its own. The page names such a programme as out of date since 3 December 2024 and offers two answers, one press each: "use PHP 7,000" (this programme tracks the FY 2023-2024 round or later) or "keep PHP 5,000" (an earlier round). Taking PHP 7,000 changes the entitlement on every season's board of that programme, so pick it only if the programme is that round. A cash claim received below the entitlement is now flagged on the board with the shortfall.

## Install and run

Needs Go 1.25+; standard library only, no other dependencies.

```sh
go build -o rsbsa-registry-subsidy-eligibility .
./rsbsa-registry-subsidy-eligibility                 # http://127.0.0.1:8080
./rsbsa-registry-subsidy-eligibility -addr 127.0.0.1:8143 -data ~/coop-rsbsa.json
```

Checks:

```sh
gofmt -l .        # prints nothing
go vet ./...
go test ./...
```

Layout: `main.go` (flags, server start), `server.go` (stdlib JSON API + embedded `web/`), `store.go` (one local JSON file, atomic write, mode 0600), `internal/rsbsa/` (pure logic and tests), `web/` (the local UI), `docs/` (the GitHub Pages explainer).

## Scope and accuracy

- **Offline only.** It makes no network calls and does not look anything up in the DA's RSBSA system. A member's RSBSA status is only as current as your last update.
- **RSBSA number format** is checked only loosely (digits in dash-separated groups, at least ten digits) and only as a warning; the tool does not encode an official layout.
- **Eligibility is the rule you entered**, not the DA's final list. Preset numbers (2 bags/ha for RCEF seed, PHP 7,000 or PHP 5,000 for earlier rounds and ≤ 2 ha for RFFA) are starting values — check current rules with your municipal agriculture office each season. Fertilizer and fuel presets deliberately ship with zero amounts.
- Part-hectare goods round down unless "round up" is set; per-hectare cash rounds down to the centavo; caps apply last.
- Claims that break the rules are **recorded and flagged**, never refused, because they record something that already happened.
- It does not enrol members in RSBSA, file anything, or store ID/title/tenancy scans.
- The data file holds personal data (names, RSBSA numbers, landholdings); handle it under the Data Privacy Act of 2012 (RA 10173). It is git-ignored.
- Judgement calls made while building: seasons are free text (e.g. `2026 DS`, `2026 WS`); a member with claims cannot be deleted (cancel or delete the claims first); a fisherfolk member with no parcels can still qualify for programmes with no area or crop rule (e.g. fuel support).

## Licence

MIT — see [LICENSE](LICENSE).
