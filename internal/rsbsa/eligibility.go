package rsbsa

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Check is one rule of a programme applied to one member.
type Check struct {
	Rule   string `json:"rule"`
	Pass   bool   `json:"pass"`
	Detail string `json:"detail"`
}

// Entitlement is what a member qualifies for under one programme.
type Entitlement struct {
	Eligible       bool    `json:"eligible"`
	Checks         []Check `json:"checks"`
	CountedAreaSqm int64   `json:"countedAreaSqm"`
	CountedParcels int     `json:"countedParcels"`
	Units          int64   `json:"units"`
	AmountCentavos int64   `json:"amountCentavos"`
}

// parcelCounts reports whether a parcel counts towards a programme and, if
// not, why.
func parcelCounts(p Parcel, prog Program) (bool, string) {
	if len(prog.Crops) > 0 && !slices.ContainsFunc(p.Crops, func(c string) bool {
		return slices.ContainsFunc(prog.Crops, func(want string) bool { return strings.EqualFold(want, c) })
	}) {
		return false, "crop " + listOr(p.Crops, "none recorded")
	}
	if len(prog.Tenures) > 0 && !slices.Contains(prog.Tenures, p.Tenure) {
		return false, "tenure " + p.Tenure
	}
	if len(prog.Municipalities) > 0 && !slices.ContainsFunc(prog.Municipalities, func(m string) bool { return strings.EqualFold(m, p.Municipality) }) {
		return false, "outside coverage (" + listOr([]string{p.Municipality}, "no municipality") + ")"
	}
	return true, ""
}

func listOr(items []string, empty string) string {
	nonEmpty := slices.DeleteFunc(slices.Clone(items), func(s string) bool { return s == "" })
	if len(nonEmpty) == 0 {
		return empty
	}
	return strings.Join(nonEmpty, ", ")
}

// Evaluate applies every rule of prog to m and, if all pass, works out the
// entitlement. The only dated rule is the RSBSA update cut-off, a fixed date
// the coop sets per programme.
func Evaluate(m Member, prog Program) Entitlement {
	var e Entitlement
	if m.Sector == "" {
		m.Sector = SectorFarmer // the registry's own default, for a member not yet saved
	}
	add := func(rule string, pass bool, detail string) {
		e.Checks = append(e.Checks, Check{Rule: rule, Pass: pass, Detail: detail})
	}

	if prog.RequireRegistered {
		switch m.RSBSAStatus {
		case StatusRegistered:
			add("RSBSA registered", true, m.RSBSANo)
		case StatusPending:
			add("RSBSA registered", false, "enrolment pending; no confirmed RSBSA number")
		default:
			add("RSBSA registered", false, "not enrolled in RSBSA")
		}
	}
	if prog.UpdatedSince != "" {
		switch {
		case m.RSBSAUpdated == "":
			add("RSBSA record updated since "+prog.UpdatedSince, false, "no update date recorded")
		case m.RSBSAUpdated < prog.UpdatedSince: // same-layout dates compare as strings
			add("RSBSA record updated since "+prog.UpdatedSince, false, "last updated "+m.RSBSAUpdated)
		default:
			add("RSBSA record updated since "+prog.UpdatedSince, true, "last updated "+m.RSBSAUpdated)
		}
	}
	if prog.RequireActiveMember {
		add("Active coop member", m.ActiveMember, map[bool]string{true: "active", false: "inactive"}[m.ActiveMember])
	}
	if len(prog.Sectors) > 0 {
		add("Sector is "+strings.Join(prog.Sectors, " or "), slices.Contains(prog.Sectors, m.Sector), m.Sector)
	}
	if prog.RequireMachinery {
		add("Owns or operates farm machinery", m.UsesMachinery, map[bool]string{true: "yes", false: "no"}[m.UsesMachinery])
	}

	var excluded []string
	for i, p := range m.Parcels {
		ok, why := parcelCounts(p, prog)
		if ok {
			e.CountedAreaSqm += p.AreaSqm
			e.CountedParcels++
		} else {
			excluded = append(excluded, fmt.Sprintf("parcel %d: %s", i+1, why))
		}
	}
	if len(prog.Crops) > 0 || len(prog.Tenures) > 0 || len(prog.Municipalities) > 0 || prog.MinAreaSqm > 0 || prog.MaxAreaSqm > 0 || prog.UnitsPerHa > 0 || prog.PerHaCentavos > 0 {
		detail := fmt.Sprintf("%s ha on %d of %d parcels", FormatHectares(e.CountedAreaSqm), e.CountedParcels, len(m.Parcels))
		if len(excluded) > 0 {
			detail += "; left out " + strings.Join(excluded, "; ")
		}
		add("Has a qualifying parcel", e.CountedParcels > 0, detail)
	}
	if prog.MinAreaSqm > 0 {
		add("Counted area at least "+FormatHectares(prog.MinAreaSqm)+" ha", e.CountedAreaSqm >= prog.MinAreaSqm, FormatHectares(e.CountedAreaSqm)+" ha")
	}
	if prog.MaxAreaSqm > 0 {
		add("Counted area at most "+FormatHectares(prog.MaxAreaSqm)+" ha", e.CountedAreaSqm <= prog.MaxAreaSqm, FormatHectares(e.CountedAreaSqm)+" ha")
	}

	e.Eligible = true
	for _, c := range e.Checks {
		if !c.Pass {
			e.Eligible = false
		}
	}
	if !e.Eligible {
		return e
	}
	e.Units, e.AmountCentavos = entitlementFor(e.CountedAreaSqm, prog)
	return e
}

// entitlementFor works out goods and cash for an eligible member. Goods per
// hectare are rounded down, or up when the programme gives a whole unit for a
// part-hectare; cash per hectare is rounded down to the centavo. Caps apply last.
func entitlementFor(areaSqm int64, prog Program) (units, centavos int64) {
	if prog.UnitsPerHa > 0 {
		product := areaSqm * prog.UnitsPerHa
		if prog.RoundUnitsUp {
			units = ceilDiv(product, SqmPerHectare)
		} else {
			units = product / SqmPerHectare
		}
		if prog.MaxUnits > 0 && units > prog.MaxUnits {
			units = prog.MaxUnits
		}
	}
	perHa, err := mulDiv(areaSqm, prog.PerHaCentavos, SqmPerHectare)
	if err != nil {
		perHa = 0
	}
	centavos = prog.FixedCentavos + perHa
	if prog.MaxCentavos > 0 && centavos > prog.MaxCentavos {
		centavos = prog.MaxCentavos
	}
	return units, centavos
}

// Board states, worst first.
const (
	StateIneligibleClaimed = "ineligible-claimed" // claimed although the rule says not eligible
	StateOverClaimed       = "over-claimed"       // more claims or more benefit than the entitlement
	StateNotClaimed        = "not-claimed"        // eligible, nothing recorded yet
	StateListed            = "listed"
	StateReleased          = "released"
	StateReceived          = "received"
	StateIneligible        = "ineligible"
)

var stateRank = map[string]int{
	StateIneligibleClaimed: 0, StateOverClaimed: 1, StateNotClaimed: 2,
	StateListed: 3, StateReleased: 4, StateReceived: 5, StateIneligible: 6,
}

// BoardRow is one member's position under one programme for one season.
type BoardRow struct {
	MemberID    string      `json:"memberId"`
	Name        string      `json:"name"`
	RSBSANo     string      `json:"rsbsaNo"`
	Barangay    string      `json:"barangay"`
	Entitlement Entitlement `json:"entitlement"`
	State       string      `json:"state"`
	Claims      []Claim     `json:"claims"`
	ClaimUnits  int64       `json:"claimUnits"`
	ClaimAmount int64       `json:"claimAmountCentavos"`
	Flags       []string    `json:"flags"`
}

// BoardTotals sums a board.
type BoardTotals struct {
	Members          int            `json:"members"`
	Eligible         int            `json:"eligible"`
	EligibleAreaSqm  int64          `json:"eligibleAreaSqm"`
	EntitledUnits    int64          `json:"entitledUnits"`
	EntitledCentavos int64          `json:"entitledCentavos"`
	ReceivedUnits    int64          `json:"receivedUnits"`
	ReceivedCentavos int64          `json:"receivedCentavos"`
	ByState          map[string]int `json:"byState"`
}

// Board is the eligibility and claim position of every member under one
// programme for one season.
type Board struct {
	Program Program     `json:"program"`
	Season  string      `json:"season"`
	Rows    []BoardRow  `json:"rows"`
	Totals  BoardTotals `json:"totals"`
}

// BuildBoard evaluates every member against the programme and matches the
// season's claims to them.
func (r *Registry) BuildBoard(programID, season string) (Board, error) {
	prog, ok := r.Program(programID)
	if !ok {
		return Board{}, fmt.Errorf("no programme with id %s", programID)
	}
	season = strings.TrimSpace(season)
	b := Board{Program: prog, Season: season, Rows: []BoardRow{}, Totals: BoardTotals{ByState: map[string]int{}}}
	dupes := r.DuplicateRSBSA()
	limit := max(prog.ClaimsPerSeason, 1)

	for _, m := range r.Members {
		row := BoardRow{MemberID: m.ID, Name: m.Name, RSBSANo: m.RSBSANo, Barangay: m.Barangay,
			Entitlement: Evaluate(m, prog), Claims: []Claim{}, Flags: []string{}}
		best := ""
		for _, c := range r.Claims {
			if c.MemberID != m.ID || c.ProgramID != prog.ID || c.Season != season || c.Status == ClaimCancelled {
				continue
			}
			row.Claims = append(row.Claims, c)
			row.ClaimUnits += c.Units
			row.ClaimAmount += c.AmountCentavos
			if c.Status == ClaimReceived {
				b.Totals.ReceivedUnits += c.Units
				b.Totals.ReceivedCentavos += c.AmountCentavos
			}
			if best == "" || stateRank[c.Status] > stateRank[best] {
				best = c.Status
			}
		}
		ent := row.Entitlement
		switch {
		case len(row.Claims) > 0 && !ent.Eligible:
			row.State = StateIneligibleClaimed
			row.Flags = append(row.Flags, "claim recorded for a member the rule marks not eligible")
		case len(row.Claims) > limit:
			row.State = StateOverClaimed
			row.Flags = append(row.Flags, fmt.Sprintf("%d claims this season; the programme allows %d", len(row.Claims), limit))
		case prog.UnitsPerHa > 0 && row.ClaimUnits > ent.Units:
			row.State = StateOverClaimed
			row.Flags = append(row.Flags, fmt.Sprintf("%d units claimed against an entitlement of %d", row.ClaimUnits, ent.Units))
		case (prog.FixedCentavos > 0 || prog.PerHaCentavos > 0) && row.ClaimAmount > ent.AmountCentavos:
			row.State = StateOverClaimed
			row.Flags = append(row.Flags, fmt.Sprintf("₱%s claimed against an entitlement of ₱%s", FormatPesos(row.ClaimAmount), FormatPesos(ent.AmountCentavos)))
		case len(row.Claims) > 0:
			row.State = best
		case ent.Eligible:
			row.State = StateNotClaimed
		default:
			row.State = StateIneligible
		}
		// A cash benefit received below the entitlement (for example PHP 5,000
		// paid in a PHP 7,000 round) must not read as settled.
		if row.State == StateReceived && (prog.FixedCentavos > 0 || prog.PerHaCentavos > 0) && row.ClaimAmount < ent.AmountCentavos {
			row.Flags = append(row.Flags, fmt.Sprintf("₱%s recorded against an entitlement of ₱%s: short ₱%s", FormatPesos(row.ClaimAmount), FormatPesos(ent.AmountCentavos), FormatPesos(ent.AmountCentavos-row.ClaimAmount)))
		}
		if others, ok := dupes[m.RSBSANo]; ok && m.RSBSANo != "" && len(others) > 1 {
			row.Flags = append(row.Flags, "RSBSA number shared with another member record")
		}
		if m.RSBSAStatus == StatusRegistered && !LooksLikeRSBSANo(m.RSBSANo) {
			row.Flags = append(row.Flags, "RSBSA number does not look like a reference number (check it)")
		}

		b.Totals.Members++
		if ent.Eligible {
			b.Totals.Eligible++
			b.Totals.EligibleAreaSqm += ent.CountedAreaSqm
			b.Totals.EntitledUnits += ent.Units
			b.Totals.EntitledCentavos += ent.AmountCentavos
		}
		b.Totals.ByState[row.State]++
		b.Rows = append(b.Rows, row)
	}
	sort.SliceStable(b.Rows, func(i, j int) bool {
		if stateRank[b.Rows[i].State] != stateRank[b.Rows[j].State] {
			return stateRank[b.Rows[i].State] < stateRank[b.Rows[j].State]
		}
		return strings.ToLower(b.Rows[i].Name) < strings.ToLower(b.Rows[j].Name)
	})
	return b, nil
}

// DuplicateRSBSA maps each RSBSA number to the IDs of the members carrying it.
// The registry refuses new duplicates, so more than one ID here means the data
// file was edited by hand or imported from a sheet that had one.
func (r *Registry) DuplicateRSBSA() map[string][]string {
	out := map[string][]string{}
	for _, m := range r.Members {
		if m.RSBSANo != "" {
			out[m.RSBSANo] = append(out[m.RSBSANo], m.ID)
		}
	}
	return out
}

// LooksLikeRSBSANo is a loose shape check only: digits in dash-separated
// groups, at least ten digits in all. shortcut: the official layout of the
// reference number is not encoded; tighten if the DA publishes a fixed format.
func LooksLikeRSBSANo(s string) bool {
	if s == "" {
		return false
	}
	digits := 0
	for _, part := range strings.Split(s, "-") {
		if part == "" {
			return false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
			digits++
		}
	}
	return digits >= 10
}
