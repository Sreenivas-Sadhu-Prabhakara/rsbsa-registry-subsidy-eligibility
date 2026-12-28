package rsbsa

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseHectares(t *testing.T) {
	cases := map[string]int64{"1": 10000, "1.25": 12500, ".5": 5000, "0.0001": 1, "2.0000": 20000, " 3 ": 30000}
	for in, want := range cases {
		got, err := ParseHectares(in)
		if err != nil || got != want {
			t.Errorf("ParseHectares(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "-1", "1.00001", "abc", "1,5", "1.2.3"} {
		if _, err := ParseHectares(bad); err == nil {
			t.Errorf("ParseHectares(%q) accepted", bad)
		}
	}
	if FormatHectares(12500) != "1.25" || FormatHectares(20000) != "2" || FormatHectares(1) != "0.0001" {
		t.Errorf("FormatHectares wrong: %s %s %s", FormatHectares(12500), FormatHectares(20000), FormatHectares(1))
	}
}

func TestParsePesos(t *testing.T) {
	got, err := ParsePesos("1,250.50")
	if err != nil || got != 125050 {
		t.Fatalf("ParsePesos = %d, %v", got, err)
	}
	if FormatPesos(500000) != "5000.00" || FormatPesos(5) != "0.05" {
		t.Errorf("FormatPesos wrong: %s %s", FormatPesos(500000), FormatPesos(5))
	}
	if _, err := ParsePesos("1.005"); err == nil {
		t.Error("three decimals accepted")
	}
}

func member(name, no string, parcels ...Parcel) Member {
	return Member{Name: name, RSBSANo: no, Municipality: "Muñoz", Barangay: "Bical", ActiveMember: true, Parcels: parcels}
}

func rice(ha string, tenure string) Parcel {
	sqm, _ := ParseHectares(ha)
	return Parcel{AreaSqm: sqm, Tenure: tenure, Crops: []string{"Rice"}}
}

func TestUpsertMemberValidation(t *testing.T) {
	r := New()
	m, err := r.UpsertMember(member("Ana Cruz", " 03-49-17 -012-000123 ", rice("1.5", "")))
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "M-0001" || m.RSBSANo != "03-49-17-012-000123" || m.RSBSAStatus != StatusRegistered {
		t.Errorf("unexpected stored member %+v", m)
	}
	if m.Parcels[0].ID == "" || m.Parcels[0].Tenure != "owner" || m.Parcels[0].Crops[0] != "rice" || m.Parcels[0].Municipality != "Muñoz" {
		t.Errorf("parcel not normalised: %+v", m.Parcels[0])
	}
	if _, err := r.UpsertMember(member("Ben", "03-49-17-012-000123")); err == nil || !strings.Contains(err.Error(), "already on Ana Cruz") {
		t.Errorf("duplicate RSBSA number accepted: %v", err)
	}
	bad := []Member{
		{Name: ""},
		{Name: "X", RSBSAStatus: StatusRegistered},
		{Name: "X", RSBSAStatus: "maybe"},
		{Name: "X", RSBSAUpdated: "2026-02-30"},
		{Name: "X", Parcels: []Parcel{{AreaSqm: 0}}},
		{Name: "X", Parcels: []Parcel{{AreaSqm: 1, Tenure: "squatter"}}},
		{Name: "X", Sector: "trader"},
	}
	for _, b := range bad {
		if _, err := r.UpsertMember(b); err == nil {
			t.Errorf("accepted %+v", b)
		}
	}
	// editing keeps the ID and its own RSBSA number is not a duplicate of itself
	m.Name = "Ana M. Cruz"
	if _, err := r.UpsertMember(m); err != nil {
		t.Fatal(err)
	}
	if len(r.Members) != 1 || r.Members[0].Name != "Ana M. Cruz" {
		t.Errorf("edit did not replace: %+v", r.Members)
	}
}

func rffa() Program {
	return Presets()[1].Program
}

func presetProgram(t *testing.T, key string) Program {
	t.Helper()
	for _, p := range Presets() {
		if p.Key == key {
			return p.Program
		}
	}
	t.Fatalf("no preset %q", key)
	return Program{}
}

// The RFFA preset carries PHP 7,000 (DA MO 55 s.2024) and the earlier-round
// preset PHP 5,000; both keep the 2-hectare ceiling, which is tested on its
// last square metre and the first one over.
func TestRFFARounds(t *testing.T) {
	cur, old := presetProgram(t, "rffa"), presetProgram(t, "rffa-earlier")
	if cur.FixedCentavos != 700000 || old.FixedCentavos != 500000 {
		t.Fatalf("RFFA amounts: current %d, earlier %d", cur.FixedCentavos, old.FixedCentavos)
	}
	at := member("At", "03-49-17-012-000001", rice("2", "owner"))
	at.RSBSAStatus = StatusRegistered
	over := member("Over", "03-49-17-012-000002", Parcel{AreaSqm: 2*SqmPerHectare + 1, Tenure: "owner", Crops: []string{"rice"}})
	over.RSBSAStatus = StatusRegistered
	for _, p := range []Program{cur, old} {
		if e := Evaluate(at, p); !e.Eligible || e.AmountCentavos != p.FixedCentavos {
			t.Errorf("%s: exactly 2 ha must be eligible for %d, got %+v", p.Name, p.FixedCentavos, e)
		}
		if Evaluate(over, p).Eligible {
			t.Errorf("%s: 2 ha and 1 sqm must not be eligible", p.Name)
		}
	}
}

// A programme saved from the old PHP 5,000 preset keeps its amount until the
// coop answers; both answers keep every other rule it edited, and the claims
// keep their recorded amounts. A received PHP 5,000 under PHP 7,000 is flagged.
func TestOldRFFAProgrammeIsFlaggedNotChanged(t *testing.T) {
	r := New()
	old := rffaEarlier()
	old.Name = OldRFFAName
	old.Basis = "our coop's own wording" // something the coop edited
	saved, err := r.UpsertProgram(old)
	if err != nil {
		t.Fatal(err)
	}
	m, err := r.UpsertMember(member("Ana", "03-49-17-012-000001", rice("1", "owner")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.UpsertClaim(Claim{MemberID: m.ID, ProgramID: saved.ID, Season: "2025 WS", Status: ClaimReceived, AmountCentavos: 500000}); err != nil {
		t.Fatal(err)
	}
	n := r.StalePrograms()
	if len(n) != 1 || n[0].ProgramID != saved.ID || n[0].Now != 700000 || n[0].Since != "3 December 2024" {
		t.Fatalf("notice %+v", n)
	}
	if r.Programs[0].FixedCentavos != 500000 {
		t.Fatal("the saved programme changed without being asked")
	}
	// One programme cannot hold both amounts: the notice names the seasons an
	// answer would re-rate and the way to keep an earlier season at PHP 5,000.
	if _, err := r.UpsertClaim(Claim{MemberID: m.ID, ProgramID: saved.ID, Season: "2023 DS", Status: ClaimReceived, AmountCentavos: 500000}); err != nil {
		t.Fatal(err)
	}
	if msg := r.StalePrograms()[0].Message; !strings.Contains(msg, "for: 2023 DS, 2025 WS.") || !strings.Contains(msg, "add the PHP 7,000 preset as a new programme") {
		t.Fatalf("notice must name the seasons and the split: %q", msg)
	}
	r.Claims = r.Claims[:1]

	// Earlier round: amount kept, renamed, notice gone.
	r2 := *r
	r2.Programs = append([]Program{}, r.Programs...)
	p, err := r2.SetRFFARound(saved.ID, false)
	if err != nil || p.FixedCentavos != 500000 || p.Name == OldRFFAName || len(r2.StalePrograms()) != 0 {
		t.Fatalf("earlier round: %+v %v", p, err)
	}

	// Current round: PHP 7,000, the edited rule survives, the claim keeps 5,000
	// and the board flags the PHP 2,000 shortfall.
	p, err = r.SetRFFARound(saved.ID, true)
	if err != nil || p.FixedCentavos != 700000 || p.Basis != "our coop's own wording" || len(r.StalePrograms()) != 0 {
		t.Fatalf("current round: %+v %v", p, err)
	}
	if r.Claims[0].AmountCentavos != 500000 {
		t.Fatal("a recorded claim changed value")
	}
	b, err := r.BuildBoard(saved.ID, "2025 WS")
	if err != nil {
		t.Fatal(err)
	}
	row := b.Rows[0]
	if row.State != StateReceived || len(row.Flags) == 0 || !strings.Contains(row.Flags[0], "short ₱2000.00") {
		t.Fatalf("underpaid member must be flagged: %+v", row)
	}
	if _, err := r.SetRFFARound(saved.ID, true); err == nil {
		t.Error("a programme no longer on the old preset must not be rewritten again")
	}
}

func TestEvaluateRFFA(t *testing.T) {
	prog := rffa()
	small := member("Small", "03-49-17-012-000001", rice("1.2", "owner"), Parcel{AreaSqm: 5000, Tenure: "owner", Crops: []string{"corn"}})
	small.RSBSAStatus = StatusRegistered
	e := Evaluate(small, prog)
	if !e.Eligible || e.AmountCentavos != 700000 || e.CountedAreaSqm != 12000 || e.CountedParcels != 1 {
		t.Fatalf("small rice farmer: %+v", e)
	}

	// exactly 2 ha is inside the ceiling; one square metre more is not
	edge := member("Edge", "1", rice("2", "tenant"))
	edge.RSBSAStatus = StatusRegistered
	if e := Evaluate(edge, prog); !e.Eligible {
		t.Errorf("2.0000 ha refused: %+v", e.Checks)
	}
	edge.Parcels = []Parcel{rice("2.0001", "tenant")}
	if e := Evaluate(edge, prog); e.Eligible || e.AmountCentavos != 0 {
		t.Errorf("2.0001 ha accepted: %+v", e)
	}

	pending := member("Pending", "", rice("1", "owner"))
	pending.RSBSAStatus = StatusPending
	e = Evaluate(pending, prog)
	if e.Eligible || e.Checks[0].Pass || !strings.Contains(e.Checks[0].Detail, "pending") {
		t.Errorf("pending registration passed: %+v", e.Checks)
	}

	cornOnly := member("Corn", "2", Parcel{AreaSqm: 10000, Tenure: "owner", Crops: []string{"corn"}})
	cornOnly.RSBSAStatus = StatusRegistered
	e = Evaluate(cornOnly, prog)
	if e.Eligible {
		t.Error("corn-only farmer eligible for a rice programme")
	}
}

func TestEvaluateSeedUnitsRounding(t *testing.T) {
	prog := Presets()[0].Program // 2 bags per ha, round up
	m := member("Seed", "3", rice("1.3", "owner"))
	m.RSBSAStatus = StatusRegistered
	if e := Evaluate(m, prog); e.Units != 3 { // 2.6 bags -> 3
		t.Errorf("round up: got %d", e.Units)
	}
	prog.RoundUnitsUp = false
	if e := Evaluate(m, prog); e.Units != 2 {
		t.Errorf("round down: got %d", e.Units)
	}
	prog.RoundUnitsUp = true
	prog.MaxUnits = 2
	if e := Evaluate(m, prog); e.Units != 2 {
		t.Errorf("cap: got %d", e.Units)
	}
}

func TestEvaluatePerHectareCashAndCaps(t *testing.T) {
	prog := Program{Name: "Fert", PerHaCentavos: 1234567, FixedCentavos: 100, MaxCentavos: 0}
	m := member("Cash", "", rice("0.3333", "owner"))
	// 3333 sqm * 1,234,567 / 10,000 = 411,481.1811 -> 411,481 centavos (floor), plus 100 fixed
	if e := Evaluate(m, prog); !e.Eligible || e.AmountCentavos != 411581 {
		t.Errorf("per-ha cash = %d", e.AmountCentavos)
	}
	prog.MaxCentavos = 300000
	if e := Evaluate(m, prog); e.AmountCentavos != 300000 {
		t.Errorf("cap = %d", e.AmountCentavos)
	}
}

func TestEvaluateFilters(t *testing.T) {
	prog := Program{Name: "Local", Tenures: []string{"tenant", "lessee"}, Municipalities: []string{"muñoz"},
		RequireActiveMember: true, UpdatedSince: "2025-01-01", MinAreaSqm: 5000}
	m := member("Filter", "", rice("1", "owner"), rice("0.6", "tenant"))
	m.Parcels[1].Municipality = "MUÑOZ"
	m.RSBSAUpdated = "2025-03-01"
	e := Evaluate(m, prog)
	if !e.Eligible || e.CountedAreaSqm != 6000 {
		t.Fatalf("filtered: %+v", e)
	}
	m.RSBSAUpdated = "2024-12-31"
	if Evaluate(m, prog).Eligible {
		t.Error("stale RSBSA update passed")
	}
	m.RSBSAUpdated = "2025-01-01"
	m.ActiveMember = false
	if Evaluate(m, prog).Eligible {
		t.Error("inactive member passed")
	}
	m.ActiveMember = true
	m.Parcels[1].AreaSqm = 4999
	if Evaluate(m, prog).Eligible {
		t.Error("below minimum area passed")
	}
}

func TestFuelPresetNeedsNoParcel(t *testing.T) {
	prog := presetProgram(t, "fuel-assistance")
	prog.FixedCentavos = 300000
	boat := Member{Name: "Boat", RSBSANo: "4", RSBSAStatus: StatusRegistered, Sector: SectorFisherfolk, UsesMachinery: true}
	if e := Evaluate(boat, prog); !e.Eligible || e.AmountCentavos != 300000 {
		t.Errorf("fisherfolk with motor banca: %+v", e)
	}
	boat.UsesMachinery = false
	if Evaluate(boat, prog).Eligible {
		t.Error("no machinery passed")
	}
}

func seeded(t *testing.T) (*Registry, Program) {
	t.Helper()
	r := New()
	prog, err := r.AddPreset("rffa")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []Member{
		member("Ana", "03-49-17-012-000001", rice("1", "owner")),
		member("Ben", "03-49-17-012-000002", rice("3", "owner")),    // over 2 ha
		member("Cora", "03-49-17-012-000003", rice("0.5", "owner")), // eligible, unclaimed
		member("Dan", "03-49-17-012-000004", rice("1", "owner")),
	} {
		if _, err := r.UpsertMember(m); err != nil {
			t.Fatal(err)
		}
	}
	return r, prog
}

func TestBoardStates(t *testing.T) {
	r, prog := seeded(t)
	ids := map[string]string{}
	for _, m := range r.Members {
		ids[m.Name] = m.ID
	}
	claim := func(name, status string, cents int64) {
		if _, err := r.UpsertClaim(Claim{MemberID: ids[name], ProgramID: prog.ID, Season: "2026 DS", Status: status, AmountCentavos: cents, Reference: "V-" + name}); err != nil {
			t.Fatal(err)
		}
	}
	claim("Ana", ClaimReceived, 700000)
	claim("Ben", ClaimReleased, 700000)  // not eligible
	claim("Dan", ClaimReceived, 700000)  // two claims, limit one
	claim("Dan", ClaimListed, 0)         //
	claim("Cora", ClaimCancelled, 50000) // cancelled is ignored
	// a claim in another season does not count here
	if _, err := r.UpsertClaim(Claim{MemberID: ids["Ana"], ProgramID: prog.ID, Season: "2025 WS", Status: ClaimReceived, AmountCentavos: 500000}); err != nil {
		t.Fatal(err)
	}

	b, err := r.BuildBoard(prog.ID, "2026 DS")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, row := range b.Rows {
		got[row.Name] = row.State
	}
	want := map[string]string{"Ana": StateReceived, "Ben": StateIneligibleClaimed, "Cora": StateNotClaimed, "Dan": StateOverClaimed}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: state %s, want %s", k, got[k], v)
		}
	}
	if b.Rows[0].Name != "Ben" || b.Rows[1].Name != "Dan" {
		t.Errorf("board not worst-first: %s, %s", b.Rows[0].Name, b.Rows[1].Name)
	}
	if b.Totals.Eligible != 3 || b.Totals.EntitledCentavos != 2100000 || b.Totals.ReceivedCentavos != 1400000 {
		t.Errorf("totals %+v", b.Totals)
	}
	if _, err := r.BuildBoard("P-9999", "x"); err == nil {
		t.Error("unknown programme accepted")
	}
	if got := r.Seasons(); len(got) != 2 || got[0] != "2025 WS" {
		t.Errorf("seasons %v", got)
	}
}

func TestBoardOverAmount(t *testing.T) {
	r, prog := seeded(t)
	if _, err := r.UpsertClaim(Claim{MemberID: r.Members[0].ID, ProgramID: prog.ID, Season: "S", Status: ClaimReceived, AmountCentavos: 800000}); err != nil {
		t.Fatal(err)
	}
	b, _ := r.BuildBoard(prog.ID, "S")
	if b.Rows[0].State != StateOverClaimed || !strings.Contains(b.Rows[0].Flags[0], "₱8000.00") {
		t.Errorf("over amount not flagged: %+v", b.Rows[0])
	}
}

func TestClaimValidationAndDeletes(t *testing.T) {
	r, prog := seeded(t)
	if _, err := r.UpsertClaim(Claim{MemberID: "M-9999", ProgramID: prog.ID, Season: "S"}); err == nil {
		t.Error("unknown member accepted")
	}
	if _, err := r.UpsertClaim(Claim{MemberID: r.Members[0].ID, ProgramID: prog.ID}); err == nil {
		t.Error("claim without season accepted")
	}
	if _, err := r.UpsertClaim(Claim{MemberID: r.Members[0].ID, ProgramID: prog.ID, Season: "S", Units: -1}); err == nil {
		t.Error("negative units accepted")
	}
	c, err := r.UpsertClaim(Claim{MemberID: r.Members[0].ID, ProgramID: prog.ID, Season: "S"})
	if err != nil || c.Status != ClaimListed {
		t.Fatalf("default status: %+v %v", c, err)
	}
	if err := r.DeleteMember(r.Members[0].ID); err == nil {
		t.Error("member with claims deleted")
	}
	if err := r.DeleteProgram(prog.ID); err == nil {
		t.Error("programme with claims deleted")
	}
	if err := r.DeleteClaim(c.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.DeleteMember(r.Members[0].ID); err != nil {
		t.Error(err)
	}
	if err := r.DeleteProgram(prog.ID); err != nil {
		t.Error(err)
	}
}

func TestProgramValidation(t *testing.T) {
	r := New()
	for _, p := range []Program{
		{Name: ""},
		{Name: "x", MinAreaSqm: 3, MaxAreaSqm: 2},
		{Name: "x", FixedCentavos: -1},
		{Name: "x", Sectors: []string{"trader"}},
		{Name: "x", Tenures: []string{"squatter"}},
		{Name: "x", UpdatedSince: "2026-13-01"},
	} {
		if _, err := r.UpsertProgram(p); err == nil {
			t.Errorf("accepted %+v", p)
		}
	}
	p, err := r.UpsertProgram(Program{Name: " x ", Crops: []string{" Rice", "rice", ""}})
	if err != nil || p.ClaimsPerSeason != 1 || len(p.Crops) != 1 || p.Name != "x" {
		t.Errorf("normalise: %+v %v", p, err)
	}
	if _, err := r.AddPreset("nope"); err == nil {
		t.Error("unknown preset accepted")
	}
}

func TestImportExportRoundTrip(t *testing.T) {
	csvIn := "\ufeffRSBSA_No,Name,rsbsa_status,rsbsa_updated,sector,barangay,municipality,province,active_member,uses_machinery,parcel_barangay,parcel_municipality,parcel_area_ha,tenure,crops\n" +
		"03-49-17-012-000001,Ana Cruz,registered,2025-02-01,farmer,Bical,Muñoz,Nueva Ecija,yes,no,Bical,Muñoz,1.25,owner,rice\n" +
		"03-49-17-012-000001,Ana Cruz,registered,2025-02-01,farmer,Bical,Muñoz,Nueva Ecija,yes,no,Rang-ayan,Muñoz,0.5,tenant,rice;corn\n" +
		",Ben Santos,pending,,farmworker,Bical,Muñoz,Nueva Ecija,yes,no,,,,,\n" +
		",,,,,,,,,,,,,,\n"
	r := New()
	rep, err := r.ImportMembers(strings.NewReader(csvIn))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Added != 2 || rep.Updated != 0 || len(r.Members) != 2 {
		t.Fatalf("report %+v members %d", rep, len(r.Members))
	}
	ana := r.Members[0]
	if len(ana.Parcels) != 2 || ana.TotalAreaSqm() != 17500 || len(ana.Parcels[1].Crops) != 2 {
		t.Errorf("ana %+v", ana)
	}

	var buf bytes.Buffer
	if err := r.ExportMembers(&buf); err != nil {
		t.Fatal(err)
	}
	again := New()
	if _, err := again.ImportMembers(bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatal(err)
	}
	var buf2 bytes.Buffer
	_ = again.ExportMembers(&buf2)
	if buf.String() != buf2.String() {
		t.Errorf("round trip differs:\n%s\n---\n%s", buf.String(), buf2.String())
	}

	// re-import updates in place and keeps the ID
	rep, err = r.ImportMembers(strings.NewReader(buf.String()))
	if err != nil || rep.Updated != 2 || rep.Added != 0 || r.Members[0].ID != ana.ID {
		t.Errorf("re-import %+v %v", rep, err)
	}
}

func TestImportIsAllOrNothing(t *testing.T) {
	r := New()
	_, _ = r.UpsertMember(member("Keep", ""))
	bad := "name,parcel_area_ha,rsbsa_status\nGood,1,none\nBad,abc,none\n"
	if _, err := r.ImportMembers(strings.NewReader(bad)); err == nil || !strings.Contains(err.Error(), "line 3") {
		t.Errorf("bad area not reported with its line: %v", err)
	}
	bad2 := "name,rsbsa_status\nGood,none\nNoNumber,registered\n"
	if _, err := r.ImportMembers(strings.NewReader(bad2)); err == nil {
		t.Error("registered-without-number imported")
	}
	if len(r.Members) != 1 {
		t.Errorf("failed import changed the registry: %d members", len(r.Members))
	}
	if _, err := r.ImportMembers(strings.NewReader("rsbsa_no\n1\n")); err == nil {
		t.Error("CSV without a name column accepted")
	}
}

func TestExportBoardAndFormulaGuard(t *testing.T) {
	r, prog := seeded(t)
	r.Members[0].Name = "=HYPERLINK(\"x\")"
	b, _ := r.BuildBoard(prog.ID, "S")
	var buf bytes.Buffer
	if err := ExportBoard(b, &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "'=HYPERLINK") || !strings.Contains(out, "Counted area at most 2 ha") {
		t.Errorf("board CSV:\n%s", out)
	}
}

func TestLooksLikeRSBSANoAndDuplicates(t *testing.T) {
	if !LooksLikeRSBSANo("03-49-17-012-000123") || LooksLikeRSBSANo("12-34") || LooksLikeRSBSANo("AB-12345678901") || LooksLikeRSBSANo("03--49171200012") {
		t.Error("shape check wrong")
	}
	r := New()
	r.Members = []Member{{ID: "M-0007", RSBSANo: "X"}, {ID: "M-0002", RSBSANo: "X"}}
	r.Normalise()
	if len(r.DuplicateRSBSA()["X"]) != 2 || r.NextID != 8 {
		t.Errorf("dupes %v next %d", r.DuplicateRSBSA(), r.NextID)
	}
}
