package rsbsa

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// MemberColumns is the CSV layout for importing and exporting the member
// register: one row per parcel, with the member's own fields repeated. A
// member with no parcels is one row with the parcel columns empty.
var MemberColumns = []string{
	"rsbsa_no", "name", "rsbsa_status", "rsbsa_updated", "sector",
	"barangay", "municipality", "province", "active_member", "uses_machinery",
	"parcel_barangay", "parcel_municipality", "parcel_area_ha", "tenure", "crops",
}

// ImportReport says what an import did.
type ImportReport struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Rows    int `json:"rows"`
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "no", "n", "false", "0":
		return false, nil
	case "yes", "y", "true", "1":
		return true, nil
	}
	return false, fmt.Errorf("%q is not yes or no", s)
}

// ImportMembers reads members from CSV and merges them into the registry. Rows
// are grouped into members by RSBSA number, or by name when a row has none. A
// member whose RSBSA number (or, lacking one, name) is already in the registry
// is replaced, keeping its ID so its claims stay attached; everyone else is
// added. Nothing is changed unless every row is valid.
func (r *Registry) ImportMembers(in io.Reader) (ImportReport, error) {
	reader := csv.NewReader(in)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	records, err := reader.ReadAll()
	if err != nil {
		return ImportReport{}, fmt.Errorf("could not read the CSV: %w", err)
	}
	if len(records) == 0 {
		return ImportReport{}, errors.New("the CSV is empty")
	}
	col := map[string]int{}
	for i, h := range records[0] {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	for _, need := range []string{"name"} {
		if _, ok := col[need]; !ok {
			return ImportReport{}, fmt.Errorf("the CSV has no %q column; expected columns: %s", need, strings.Join(MemberColumns, ","))
		}
	}
	get := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}

	var order []string
	byKey := map[string]*Member{}
	var problems []string
	for n, rec := range records[1:] {
		line := n + 2
		if slices.IndexFunc(rec, func(s string) bool { return strings.TrimSpace(s) != "" }) < 0 {
			continue
		}
		name := get(rec, "name")
		no := NormaliseRSBSANo(get(rec, "rsbsa_no"))
		key := "no:" + no
		if no == "" {
			key = "name:" + strings.ToLower(name)
		}
		m, seen := byKey[key]
		if !seen {
			active, errA := parseBool(get(rec, "active_member"))
			machinery, errB := parseBool(get(rec, "uses_machinery"))
			if err := errors.Join(errA, errB); err != nil {
				problems = append(problems, fmt.Sprintf("line %d: %v", line, err))
				continue
			}
			m = &Member{
				Name: name, RSBSANo: no, RSBSAStatus: strings.ToLower(get(rec, "rsbsa_status")),
				RSBSAUpdated: get(rec, "rsbsa_updated"), Sector: strings.ToLower(get(rec, "sector")),
				Barangay: get(rec, "barangay"), Municipality: get(rec, "municipality"), Province: get(rec, "province"),
				ActiveMember: active, UsesMachinery: machinery, Parcels: []Parcel{},
			}
			byKey[key] = m
			order = append(order, key)
		}
		if area := get(rec, "parcel_area_ha"); area != "" {
			sqm, err := ParseHectares(area)
			if err != nil {
				problems = append(problems, fmt.Sprintf("line %d: %v", line, err))
				continue
			}
			m.Parcels = append(m.Parcels, Parcel{
				Barangay: get(rec, "parcel_barangay"), Municipality: get(rec, "parcel_municipality"),
				AreaSqm: sqm, Tenure: strings.ToLower(get(rec, "tenure")),
				Crops: strings.FieldsFunc(get(rec, "crops"), func(r rune) bool { return r == ';' || r == '|' }),
			})
		}
	}
	if len(problems) > 0 {
		return ImportReport{}, fmt.Errorf("nothing imported: %s", strings.Join(problems, "; "))
	}

	// Validate against a copy so a bad member leaves the registry untouched.
	work := *r
	work.Members = slices.Clone(r.Members)
	report := ImportReport{Rows: len(records) - 1}
	for _, key := range order {
		m := *byKey[key]
		existing := slices.IndexFunc(work.Members, func(x Member) bool {
			if m.RSBSANo != "" {
				return x.RSBSANo == m.RSBSANo
			}
			return x.RSBSANo == "" && strings.EqualFold(x.Name, m.Name)
		})
		if existing >= 0 {
			m.ID = work.Members[existing].ID
			report.Updated++
		} else {
			report.Added++
		}
		if _, err := work.UpsertMember(m); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", m.Name, err))
		}
	}
	if len(problems) > 0 {
		return ImportReport{}, fmt.Errorf("nothing imported: %s", strings.Join(problems, "; "))
	}
	*r = work
	return report, nil
}

// ExportMembers writes the member register in MemberColumns layout, which
// ImportMembers reads back unchanged.
func (r *Registry) ExportMembers(out io.Writer) error {
	w := csv.NewWriter(out)
	if err := w.Write(MemberColumns); err != nil {
		return err
	}
	yes := map[bool]string{true: "yes", false: "no"}
	for _, m := range r.Members {
		head := []string{safeCell(m.RSBSANo), safeCell(m.Name), m.RSBSAStatus, m.RSBSAUpdated, m.Sector,
			safeCell(m.Barangay), safeCell(m.Municipality), safeCell(m.Province), yes[m.ActiveMember], yes[m.UsesMachinery]}
		if len(m.Parcels) == 0 {
			if err := w.Write(append(head, "", "", "", "", "")); err != nil {
				return err
			}
		}
		for _, p := range m.Parcels {
			row := append(slices.Clone(head), safeCell(p.Barangay), safeCell(p.Municipality),
				FormatHectares(p.AreaSqm), p.Tenure, safeCell(strings.Join(p.Crops, ";")))
			if err := w.Write(row); err != nil {
				return err
			}
		}
	}
	w.Flush()
	return w.Error()
}

// ExportBoard writes one programme-season board as CSV, suitable as a
// distribution master list.
func ExportBoard(b Board, out io.Writer) error {
	w := csv.NewWriter(out)
	header := []string{"state", "rsbsa_no", "name", "barangay", "eligible", "counted_area_ha",
		"entitled_units", "entitled_pesos", "claimed_units", "claimed_pesos", "references", "reasons_or_flags"}
	if err := w.Write(header); err != nil {
		return err
	}
	for _, row := range b.Rows {
		var refs, notes []string
		for _, c := range row.Claims {
			if c.Reference != "" {
				refs = append(refs, c.Reference)
			}
		}
		for _, c := range row.Entitlement.Checks {
			if !c.Pass {
				notes = append(notes, c.Rule+": "+c.Detail)
			}
		}
		notes = append(notes, row.Flags...)
		rec := []string{row.State, safeCell(row.RSBSANo), safeCell(row.Name), safeCell(row.Barangay),
			strconv.FormatBool(row.Entitlement.Eligible), FormatHectares(row.Entitlement.CountedAreaSqm),
			strconv.FormatInt(row.Entitlement.Units, 10), FormatPesos(row.Entitlement.AmountCentavos),
			strconv.FormatInt(row.ClaimUnits, 10), FormatPesos(row.ClaimAmount),
			safeCell(strings.Join(refs, " ")), safeCell(strings.Join(notes, " | "))}
		if err := w.Write(rec); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

// safeCell stops a typed value being read as a formula when the CSV is opened
// in a spreadsheet.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
