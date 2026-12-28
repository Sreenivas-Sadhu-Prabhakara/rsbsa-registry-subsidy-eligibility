package rsbsa

import (
	"fmt"
	"slices"
	"strings"
)

// Preset is a starting programme the coop can add and then edit. Every
// number in a preset is a starting value to be checked against the season's
// own guidelines, and the note says so.
type Preset struct {
	Key     string  `json:"key"`
	Program Program `json:"program"`
}

const checkRules = "Starting values only: programme guidelines and amounts change by season and by DA memorandum. Check the current guidelines with your municipal agriculture office and edit before relying on this."

// Presets lists the starting programmes.
func Presets() []Preset {
	return []Preset{
		{Key: "rcef-seed", Program: Program{
			Name:              "RCEF certified inbred rice seed",
			Basis:             "RCEF seed component, created by the Rice Tariffication Law (RA 11203); distributed through PhilRice to RSBSA-registered rice farmers",
			Note:              checkRules + " The bags-per-hectare figure and the round-up for a part-hectare are assumptions.",
			RequireRegistered: true,
			Sectors:           []string{SectorFarmer},
			Crops:             []string{"rice"},
			Unit:              "bag (20 kg)",
			UnitsPerHa:        2,
			RoundUnitsUp:      true,
			ClaimsPerSeason:   1,
		}},
		{Key: "rffa", Program: rffaCurrent()},
		{Key: "rffa-earlier", Program: rffaEarlier()},
		{Key: "fertilizer-voucher", Program: Program{
			Name:              "Fertilizer discount voucher",
			Basis:             "DA fertilizer support for RSBSA-registered farmers; value per hectare set by the season's guidelines",
			Note:              checkRules + " The per-hectare value and cap are left at zero: enter this season's figures.",
			RequireRegistered: true,
			Sectors:           []string{SectorFarmer},
			Crops:             []string{"rice"},
			ClaimsPerSeason:   1,
		}},
		{Key: "fuel-assistance", Program: Program{
			Name:              "Fuel assistance / discount for machinery users",
			Basis:             "DA fuel support for RSBSA-registered farmers and fisherfolk who own or operate machinery or motorised boats",
			Note:              checkRules + " The amount is left at zero: enter this season's figure.",
			RequireRegistered: true,
			RequireMachinery:  true,
			Sectors:           []string{SectorFarmer, SectorFisherfolk},
			ClaimsPerSeason:   1,
		}},
	}
}

// RFFA amounts per farmer. The 2-hectare ceiling and RSBSA registration are
// the same in both. Checked 29 December 2026; no order fixing the amount for a
// round after the February 2026 payouts was found.
const (
	// RFFACentavosMO55 is PHP 7,000: DA Memorandum Order 55 s.2024
	// (3 December 2024, amending MO 68 s.2023) raised the assistance from
	// PHP 5,000 for the FY 2023-2024 implementation, distributed until
	// 31 December 2025; DA regional offices still reported PHP 7,000 payouts
	// in February 2026. https://da.gov.ph/wp-content/uploads/2024/12/mo55_s2024.pdf
	RFFACentavosMO55 int64 = 7000_00
	// RFFACentavosEarlier is PHP 5,000, the amount of the rounds before it.
	RFFACentavosEarlier int64 = 5000_00

	// OldRFFAName is the name the RFFA preset carried, at PHP 5,000, before
	// 29 December 2026. A programme saved from it is checked by StalePrograms.
	OldRFFAName = "Rice Farmers Financial Assistance (RFFA)"
)

func rffaBase() Program {
	return Program{
		Basis:             "Cash assistance to small rice farmers funded under the Rice Tariffication Law (RA 11203, extended by RA 12078); RSBSA registration and at most 2 hectares of rice land",
		RequireRegistered: true,
		Sectors:           []string{SectorFarmer},
		Crops:             []string{"rice"},
		MaxAreaSqm:        2 * SqmPerHectare,
		ClaimsPerSeason:   1,
	}
}

func rffaCurrent() Program {
	p := rffaBase()
	p.Name = "RFFA, PHP 7,000 (DA MO 55 s.2024)"
	p.Note = checkRules + " PHP 7,000 per farmer is the amount DA Memorandum Order 55 s.2024 (3 December 2024) set for the FY 2023-2024 implementation, paid into February 2026. Confirm the amount for the current round with your DA regional office."
	p.FixedCentavos = RFFACentavosMO55
	return p
}

func rffaEarlier() Program {
	p := rffaBase()
	p.Name = "RFFA, earlier rounds, PHP 5,000"
	p.Note = checkRules + " PHP 5,000 per farmer was the amount of the rounds before DA Memorandum Order 55 s.2024 (3 December 2024) raised it to PHP 7,000. Use this only for those earlier rounds."
	p.FixedCentavos = RFFACentavosEarlier
	return p
}

// ProgramNotice names a saved programme whose figure was out of date when the
// tool's preset supplied it. The programme is never changed until the user
// picks one of the two answers (see SetRFFARound).
type ProgramNotice struct {
	ProgramID string `json:"programId"`
	Name      string `json:"name"`
	Saved     int64  `json:"savedCentavos"`
	Now       int64  `json:"nowCentavos"`
	Since     string `json:"since"`
	Message   string `json:"message"`
}

// StalePrograms lists programmes saved from the old PHP 5,000 RFFA preset.
func (r *Registry) StalePrograms() []ProgramNotice {
	out := []ProgramNotice{}
	for _, p := range r.Programs {
		if p.Name == OldRFFAName && p.FixedCentavos == RFFACentavosEarlier {
			// Programmes carry no per-season amount, so name the seasons the
			// answer will re-rate.
			var seasons []string
			for _, c := range r.Claims {
				if c.ProgramID == p.ID && c.Status != ClaimCancelled && !slices.Contains(seasons, c.Season) {
					seasons = append(seasons, c.Season)
				}
			}
			slices.Sort(seasons)
			held := "No claims are recorded under it yet."
			if len(seasons) > 0 {
				held = "Claims are recorded under it for: " + strings.Join(seasons, ", ") + "."
			}
			out = append(out, ProgramNotice{
				ProgramID: p.ID, Name: p.Name, Saved: p.FixedCentavos, Now: RFFACentavosMO55,
				Since:   "3 December 2024",
				Message: "This programme pays PHP 5,000, the amount of RFFA rounds before DA Memorandum Order 55 s.2024 (3 December 2024), which set PHP 7,000 per farmer for the FY 2023-2024 implementation. If this programme tracks that round or a later one, every entitled total is PHP 2,000 short per member and a member paid PHP 5,000 looks fully paid. Changing the amount changes the board for every season of this programme; claims keep the amounts recorded. " + held + " If those seasons span both rounds, keep PHP 5,000 here, add the PHP 7,000 preset as a new programme, and move the later seasons' claims to it in the Claims ledger.",
			})
		}
	}
	return out
}

// SetRFFARound answers a ProgramNotice. current=true sets the programme to
// PHP 7,000 with the current note; current=false keeps PHP 5,000 and names it
// as an earlier round. Only the name, note and amount change; every other
// rule the coop edited is kept.
func (r *Registry) SetRFFARound(id string, current bool) (Program, error) {
	i := slices.IndexFunc(r.Programs, func(p Program) bool { return p.ID == id })
	if i < 0 {
		return Program{}, fmt.Errorf("no programme %q", id)
	}
	p := r.Programs[i]
	if p.Name != OldRFFAName {
		return Program{}, fmt.Errorf("programme %q is not the old RFFA preset", p.Name)
	}
	src := rffaEarlier()
	if current {
		src = rffaCurrent()
	}
	p.Name, p.Note, p.FixedCentavos = src.Name, src.Note, src.FixedCentavos
	return r.UpsertProgram(p)
}

// AddPreset copies a preset into the registry as a new, editable programme.
func (r *Registry) AddPreset(key string) (Program, error) {
	presets := Presets()
	i := slices.IndexFunc(presets, func(p Preset) bool { return p.Key == key })
	if i < 0 {
		return Program{}, fmt.Errorf("no preset %q", key)
	}
	return r.UpsertProgram(presets[i].Program)
}
