package rsbsa

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// RSBSA registration status of a member as the coop or LGU office knows it.
const (
	StatusRegistered = "registered" // has an RSBSA reference number on the registry
	StatusPending    = "pending"    // enrolment form filed, number not yet confirmed
	StatusNone       = "none"       // not enrolled
)

// Sectors as RSBSA enrols them: farmers, farm workers and fisherfolk.
const (
	SectorFarmer     = "farmer"
	SectorFarmworker = "farmworker"
	SectorFisherfolk = "fisherfolk"
)

// Claim statuses, in the order a benefit normally moves through them.
const (
	ClaimListed    = "listed"    // on the master list / endorsed for this season
	ClaimReleased  = "released"  // voucher, seed or cash released for pickup
	ClaimReceived  = "received"  // the member has actually received it
	ClaimCancelled = "cancelled" // withdrawn; ignored in every count
)

var (
	statuses      = []string{StatusRegistered, StatusPending, StatusNone}
	sectors       = []string{SectorFarmer, SectorFarmworker, SectorFisherfolk}
	tenures       = []string{"owner", "tenant", "lessee", "amortizing owner", "other"}
	claimStatuses = []string{ClaimListed, ClaimReleased, ClaimReceived, ClaimCancelled}
)

// Tenures lists the parcel tenure values the tool accepts.
func Tenures() []string { return slices.Clone(tenures) }

// Parcel is one farm lot a member tills.
type Parcel struct {
	ID           string   `json:"id"`
	Barangay     string   `json:"barangay"`
	Municipality string   `json:"municipality"`
	AreaSqm      int64    `json:"areaSqm"`
	Tenure       string   `json:"tenure"`
	Crops        []string `json:"crops"`
}

// Member is one coop member or farmer on the LGU list.
type Member struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	RSBSANo       string   `json:"rsbsaNo"`
	RSBSAStatus   string   `json:"rsbsaStatus"`
	RSBSAUpdated  string   `json:"rsbsaUpdated"` // date the RSBSA record was last enrolled or updated
	Sector        string   `json:"sector"`
	Barangay      string   `json:"barangay"`
	Municipality  string   `json:"municipality"`
	Province      string   `json:"province"`
	ActiveMember  bool     `json:"activeMember"`
	UsesMachinery bool     `json:"usesMachinery"` // owns or operates farm machinery (fuel programmes)
	Notes         string   `json:"notes"`
	Parcels       []Parcel `json:"parcels"`
}

// TotalAreaSqm is the sum of every parcel the member tills.
func (m Member) TotalAreaSqm() int64 {
	var total int64
	for _, p := range m.Parcels {
		total += p.AreaSqm
	}
	return total
}

// Program is one benefit and the rule that decides who gets it and how much.
// Every number is the coop's own setting: programme guidelines change every
// season, so nothing here is treated as law.
type Program struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Basis string `json:"basis"` // where the rule comes from, in the user's words
	Note  string `json:"note"`

	RequireRegistered   bool     `json:"requireRegistered"`
	UpdatedSince        string   `json:"updatedSince"` // RSBSA record must be updated on or after this date
	RequireActiveMember bool     `json:"requireActiveMember"`
	RequireMachinery    bool     `json:"requireMachinery"`
	Sectors             []string `json:"sectors"`        // empty: any sector
	Crops               []string `json:"crops"`          // parcels counted must grow one; empty: every parcel
	Tenures             []string `json:"tenures"`        // parcels counted must have one; empty: any tenure
	Municipalities      []string `json:"municipalities"` // parcels counted must lie in one; empty: anywhere
	MinAreaSqm          int64    `json:"minAreaSqm"`     // on the counted area; 0: no minimum
	MaxAreaSqm          int64    `json:"maxAreaSqm"`     // on the counted area; 0: no maximum

	Unit          string `json:"unit"`          // e.g. "bag (20 kg)"; empty when the benefit is cash only
	UnitsPerHa    int64  `json:"unitsPerHa"`    // goods per hectare of counted area
	RoundUnitsUp  bool   `json:"roundUnitsUp"`  // a part-hectare earns a whole unit
	MaxUnits      int64  `json:"maxUnits"`      // 0: no cap
	FixedCentavos int64  `json:"fixedCentavos"` // flat amount per eligible member
	PerHaCentavos int64  `json:"perHaCentavos"` // amount per hectare of counted area
	MaxCentavos   int64  `json:"maxCentavos"`   // 0: no cap

	ClaimsPerSeason int `json:"claimsPerSeason"` // 0 is read as 1
}

// Claim is one release of a benefit to a member for a season.
type Claim struct {
	ID             string `json:"id"`
	MemberID       string `json:"memberId"`
	ProgramID      string `json:"programId"`
	Season         string `json:"season"` // free text, e.g. "2026 DS" or "2026-2027 WS"
	Status         string `json:"status"`
	Date           string `json:"date"`
	Units          int64  `json:"units"`
	AmountCentavos int64  `json:"amountCentavos"`
	Reference      string `json:"reference"` // voucher or control number
	Note           string `json:"note"`
}

// Registry is the whole data file.
type Registry struct {
	Coop     string    `json:"coop"`
	Members  []Member  `json:"members"`
	Programs []Program `json:"programs"`
	Claims   []Claim   `json:"claims"`
	NextID   int       `json:"nextId"`
}

// New returns an empty registry.
func New() *Registry { return &Registry{NextID: 1} }

// Normalise repairs what a hand-edited data file might leave behind: nil
// slices and an ID counter behind the highest ID in use.
func (r *Registry) Normalise() {
	if r.Members == nil {
		r.Members = []Member{}
	}
	if r.Programs == nil {
		r.Programs = []Program{}
	}
	if r.Claims == nil {
		r.Claims = []Claim{}
	}
	if r.NextID < 1 {
		r.NextID = 1
	}
	bump := func(id string) {
		_, digits, ok := strings.Cut(id, "-")
		if !ok {
			return
		}
		var n int
		if _, err := fmt.Sscanf(digits, "%d", &n); err == nil && n >= r.NextID {
			r.NextID = n + 1
		}
	}
	for i := range r.Members {
		bump(r.Members[i].ID)
		if r.Members[i].Parcels == nil {
			r.Members[i].Parcels = []Parcel{}
		}
		for _, p := range r.Members[i].Parcels {
			bump(p.ID)
		}
	}
	for _, p := range r.Programs {
		bump(p.ID)
	}
	for _, c := range r.Claims {
		bump(c.ID)
	}
}

func (r *Registry) newID(prefix string) string {
	if r.NextID < 1 {
		r.NextID = 1
	}
	id := fmt.Sprintf("%s-%04d", prefix, r.NextID)
	r.NextID++
	return id
}

// NormaliseRSBSANo trims, upper-cases and removes inner spaces so the same
// number typed two ways is recognised as one.
func NormaliseRSBSANo(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}

func cleanList(in []string) []string {
	out := []string{}
	for _, s := range in {
		s = strings.ToLower(strings.TrimSpace(s))
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func cleanPlaces(in []string) []string {
	out := []string{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, s) }) {
			out = append(out, s)
		}
	}
	return out
}

// validateMember cleans m in place and reports the first problem.
func (r *Registry) validateMember(m *Member) error {
	m.Name = strings.TrimSpace(m.Name)
	if m.Name == "" {
		return errors.New("a member needs a name")
	}
	m.RSBSANo = NormaliseRSBSANo(m.RSBSANo)
	if m.RSBSAStatus == "" {
		m.RSBSAStatus = StatusNone
		if m.RSBSANo != "" {
			m.RSBSAStatus = StatusRegistered
		}
	}
	if !slices.Contains(statuses, m.RSBSAStatus) {
		return fmt.Errorf("RSBSA status %q is not one of %s", m.RSBSAStatus, strings.Join(statuses, ", "))
	}
	if m.RSBSAStatus == StatusRegistered && m.RSBSANo == "" {
		return fmt.Errorf("%s is marked registered but has no RSBSA number", m.Name)
	}
	if m.RSBSANo != "" {
		for _, other := range r.Members {
			if other.ID != m.ID && other.RSBSANo == m.RSBSANo {
				return fmt.Errorf("RSBSA number %s is already on %s", m.RSBSANo, other.Name)
			}
		}
	}
	if err := ValidDate(m.RSBSAUpdated); err != nil {
		return fmt.Errorf("RSBSA update %w", err)
	}
	if m.Sector == "" {
		m.Sector = SectorFarmer
	}
	if !slices.Contains(sectors, m.Sector) {
		return fmt.Errorf("sector %q is not one of %s", m.Sector, strings.Join(sectors, ", "))
	}
	m.Barangay = strings.TrimSpace(m.Barangay)
	m.Municipality = strings.TrimSpace(m.Municipality)
	m.Province = strings.TrimSpace(m.Province)
	if m.Parcels == nil {
		m.Parcels = []Parcel{}
	}
	for i := range m.Parcels {
		p := &m.Parcels[i]
		if p.AreaSqm <= 0 {
			return fmt.Errorf("parcel %d of %s needs an area above zero", i+1, m.Name)
		}
		if p.Tenure == "" {
			p.Tenure = "owner"
		}
		if !slices.Contains(tenures, p.Tenure) {
			return fmt.Errorf("tenure %q is not one of %s", p.Tenure, strings.Join(tenures, ", "))
		}
		p.Crops = cleanList(p.Crops)
		p.Barangay = strings.TrimSpace(p.Barangay)
		p.Municipality = strings.TrimSpace(p.Municipality)
		if p.Municipality == "" {
			p.Municipality = m.Municipality
		}
		if p.Barangay == "" {
			p.Barangay = m.Barangay
		}
	}
	return nil
}

// UpsertMember adds m (empty ID) or replaces the member with its ID, and
// returns the stored copy.
func (r *Registry) UpsertMember(m Member) (Member, error) {
	idx := -1
	if m.ID != "" {
		idx = slices.IndexFunc(r.Members, func(x Member) bool { return x.ID == m.ID })
		if idx < 0 {
			return Member{}, fmt.Errorf("no member with id %s", m.ID)
		}
	}
	if err := r.validateMember(&m); err != nil {
		return Member{}, err
	}
	if m.ID == "" {
		m.ID = r.newID("M")
	}
	for i := range m.Parcels {
		if m.Parcels[i].ID == "" {
			m.Parcels[i].ID = r.newID("L")
		}
	}
	if idx < 0 {
		r.Members = append(r.Members, m)
	} else {
		r.Members[idx] = m
	}
	return m, nil
}

// DeleteMember removes a member who has no claims. A member with claims is
// kept so the claim ledger never points at nobody.
func (r *Registry) DeleteMember(id string) error {
	idx := slices.IndexFunc(r.Members, func(x Member) bool { return x.ID == id })
	if idx < 0 {
		return fmt.Errorf("no member with id %s", id)
	}
	if slices.ContainsFunc(r.Claims, func(c Claim) bool { return c.MemberID == id }) {
		return fmt.Errorf("%s has claims on record; cancel or delete them first", r.Members[idx].Name)
	}
	r.Members = slices.Delete(r.Members, idx, idx+1)
	return nil
}

func (r *Registry) validateProgram(p *Program) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return errors.New("a programme needs a name")
	}
	if err := ValidDate(p.UpdatedSince); err != nil {
		return fmt.Errorf("updated-since %w", err)
	}
	p.Sectors = cleanList(p.Sectors)
	for _, s := range p.Sectors {
		if !slices.Contains(sectors, s) {
			return fmt.Errorf("sector %q is not one of %s", s, strings.Join(sectors, ", "))
		}
	}
	p.Crops = cleanList(p.Crops)
	p.Tenures = cleanList(p.Tenures)
	for _, t := range p.Tenures {
		if !slices.Contains(tenures, t) {
			return fmt.Errorf("tenure %q is not one of %s", t, strings.Join(tenures, ", "))
		}
	}
	p.Municipalities = cleanPlaces(p.Municipalities)
	for _, n := range []int64{p.MinAreaSqm, p.MaxAreaSqm, p.UnitsPerHa, p.MaxUnits, p.FixedCentavos, p.PerHaCentavos, p.MaxCentavos} {
		if n < 0 {
			return errors.New("programme numbers cannot be negative")
		}
	}
	if p.MaxAreaSqm > 0 && p.MinAreaSqm > p.MaxAreaSqm {
		return errors.New("the minimum area is above the maximum area")
	}
	if p.ClaimsPerSeason < 0 {
		return errors.New("claims per season cannot be negative")
	}
	if p.ClaimsPerSeason == 0 {
		p.ClaimsPerSeason = 1
	}
	p.Unit = strings.TrimSpace(p.Unit)
	return nil
}

// UpsertProgram adds or replaces a programme.
func (r *Registry) UpsertProgram(p Program) (Program, error) {
	idx := -1
	if p.ID != "" {
		idx = slices.IndexFunc(r.Programs, func(x Program) bool { return x.ID == p.ID })
		if idx < 0 {
			return Program{}, fmt.Errorf("no programme with id %s", p.ID)
		}
	}
	if err := r.validateProgram(&p); err != nil {
		return Program{}, err
	}
	if p.ID == "" {
		p.ID = r.newID("P")
		r.Programs = append(r.Programs, p)
	} else {
		r.Programs[idx] = p
	}
	return p, nil
}

// DeleteProgram removes a programme that has no claims.
func (r *Registry) DeleteProgram(id string) error {
	idx := slices.IndexFunc(r.Programs, func(x Program) bool { return x.ID == id })
	if idx < 0 {
		return fmt.Errorf("no programme with id %s", id)
	}
	if slices.ContainsFunc(r.Claims, func(c Claim) bool { return c.ProgramID == id }) {
		return fmt.Errorf("%s has claims on record; delete them first", r.Programs[idx].Name)
	}
	r.Programs = slices.Delete(r.Programs, idx, idx+1)
	return nil
}

// UpsertClaim adds or replaces a claim. It checks the claim points at a real
// member and programme; whether the member was entitled to it is not a reason
// to refuse the record — a claim that already happened is recorded and then
// flagged on the board.
func (r *Registry) UpsertClaim(c Claim) (Claim, error) {
	idx := -1
	if c.ID != "" {
		idx = slices.IndexFunc(r.Claims, func(x Claim) bool { return x.ID == c.ID })
		if idx < 0 {
			return Claim{}, fmt.Errorf("no claim with id %s", c.ID)
		}
	}
	if _, ok := r.Member(c.MemberID); !ok {
		return Claim{}, fmt.Errorf("no member with id %s", c.MemberID)
	}
	if _, ok := r.Program(c.ProgramID); !ok {
		return Claim{}, fmt.Errorf("no programme with id %s", c.ProgramID)
	}
	c.Season = strings.TrimSpace(c.Season)
	if c.Season == "" {
		return Claim{}, errors.New("a claim needs a season")
	}
	if c.Status == "" {
		c.Status = ClaimListed
	}
	if !slices.Contains(claimStatuses, c.Status) {
		return Claim{}, fmt.Errorf("claim status %q is not one of %s", c.Status, strings.Join(claimStatuses, ", "))
	}
	if err := ValidDate(c.Date); err != nil {
		return Claim{}, err
	}
	if c.Units < 0 || c.AmountCentavos < 0 {
		return Claim{}, errors.New("claim units and amount cannot be negative")
	}
	c.Reference = strings.TrimSpace(c.Reference)
	if c.ID == "" {
		c.ID = r.newID("C")
		r.Claims = append(r.Claims, c)
	} else {
		r.Claims[idx] = c
	}
	return c, nil
}

// DeleteClaim removes a claim record outright (use status cancelled to keep a trail).
func (r *Registry) DeleteClaim(id string) error {
	idx := slices.IndexFunc(r.Claims, func(x Claim) bool { return x.ID == id })
	if idx < 0 {
		return fmt.Errorf("no claim with id %s", id)
	}
	r.Claims = slices.Delete(r.Claims, idx, idx+1)
	return nil
}

// Member finds a member by ID.
func (r *Registry) Member(id string) (Member, bool) {
	i := slices.IndexFunc(r.Members, func(x Member) bool { return x.ID == id })
	if i < 0 {
		return Member{}, false
	}
	return r.Members[i], true
}

// Program finds a programme by ID.
func (r *Registry) Program(id string) (Program, bool) {
	i := slices.IndexFunc(r.Programs, func(x Program) bool { return x.ID == id })
	if i < 0 {
		return Program{}, false
	}
	return r.Programs[i], true
}

// Seasons lists every season that has a claim, sorted, so the board can offer them.
func (r *Registry) Seasons() []string {
	out := []string{}
	for _, c := range r.Claims {
		if !slices.Contains(out, c.Season) {
			out = append(out, c.Season)
		}
	}
	sort.Strings(out)
	return out
}
