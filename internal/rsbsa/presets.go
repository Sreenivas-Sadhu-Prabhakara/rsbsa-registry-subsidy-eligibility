package rsbsa

import (
	"fmt"
	"slices"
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
		{Key: "rffa", Program: Program{
			Name:              "Rice Farmers Financial Assistance (RFFA)",
			Basis:             "Cash assistance to small rice farmers funded under the Rice Tariffication Law (RA 11203); RSBSA registration required",
			Note:              checkRules + " The PHP 5,000 amount and the 2-hectare ceiling are the commonly reported figures for past rounds.",
			RequireRegistered: true,
			Sectors:           []string{SectorFarmer},
			Crops:             []string{"rice"},
			MaxAreaSqm:        2 * SqmPerHectare,
			FixedCentavos:     5000_00,
			ClaimsPerSeason:   1,
		}},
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

// AddPreset copies a preset into the registry as a new, editable programme.
func (r *Registry) AddPreset(key string) (Program, error) {
	presets := Presets()
	i := slices.IndexFunc(presets, func(p Preset) bool { return p.Key == key })
	if i < 0 {
		return Program{}, fmt.Errorf("no preset %q", key)
	}
	return r.UpsertProgram(presets[i].Program)
}
