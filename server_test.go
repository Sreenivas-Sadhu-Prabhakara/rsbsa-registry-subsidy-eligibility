package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/rsbsa-registry-subsidy-eligibility/internal/rsbsa"
)

func newTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": {Data: []byte("<title>ui</title>")}}
	srv := httptest.NewServer(NewServer(store, ui))
	t.Cleanup(srv.Close)
	return srv, path
}

func call(t *testing.T, srv *httptest.Server, method, path, body string, out any) int {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s %s: %v in %s", method, path, err, raw)
		}
	}
	return resp.StatusCode
}

func TestEndToEnd(t *testing.T) {
	srv, path := newTestServer(t)

	var prog rsbsa.Program
	if code := call(t, srv, "POST", "/api/preset?key=rffa", "", &prog); code != 200 || prog.ID == "" {
		t.Fatalf("preset: %d %+v", code, prog)
	}
	csv := "rsbsa_no,name,rsbsa_status,parcel_area_ha,crops\n03-49-17-012-000001,Ana,registered,1.5,rice\n03-49-17-012-000002,Ben,registered,2.5,rice\n,Cora,pending,1,rice\n"
	var rep rsbsa.ImportReport
	if code := call(t, srv, "POST", "/api/members.csv", csv, &rep); code != 200 || rep.Added != 3 {
		t.Fatalf("import: %d %+v", code, rep)
	}

	var st stateResponse
	call(t, srv, "GET", "/api/state", "", &st)
	if len(st.Members) != 3 || st.DataFile != path {
		t.Fatalf("state %+v", st)
	}
	ana := st.Members[0]

	claim := `{"memberId":"` + ana.ID + `","programId":"` + prog.ID + `","season":"2026 DS","status":"received","amountCentavos":700000,"reference":"RFFA-001"}`
	var c rsbsa.Claim
	if code := call(t, srv, "PUT", "/api/claim", claim, &c); code != 200 || c.ID == "" {
		t.Fatalf("claim: %d %+v", code, c)
	}

	var b rsbsa.Board
	call(t, srv, "GET", "/api/board?program="+prog.ID+"&season=2026%20DS", "", &b)
	if b.Totals.Eligible != 1 || b.Totals.ReceivedCentavos != 700000 || b.Totals.ByState[rsbsa.StateReceived] != 1 {
		t.Errorf("board totals %+v", b.Totals)
	}

	resp, err := http.Get(srv.URL + "/api/board.csv?program=" + prog.ID + "&season=2026%20DS")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(resp.Header.Get("Content-Disposition"), "eligibility-rffa-php-7-000-da-mo-55-s-2024-2026-ds.csv") || !strings.Contains(string(raw), "RFFA-001") {
		t.Errorf("board csv: %s / %s", resp.Header.Get("Content-Disposition"), raw)
	}

	// refusals come back as 400 with a message, and change nothing
	var e map[string]string
	if code := call(t, srv, "DELETE", "/api/member?id="+ana.ID, "", &e); code != 400 || !strings.Contains(e["error"], "claims") {
		t.Errorf("delete with claims: %d %v", code, e)
	}
	if code := call(t, srv, "PUT", "/api/member", `{"name":"X","bogus":1}`, &e); code != 400 {
		t.Errorf("unknown field accepted: %d", code)
	}
	if code := call(t, srv, "GET", "/api/board?program=nope", "", &e); code != 400 {
		t.Errorf("unknown programme board: %d", code)
	}

	// the data file survives a restart
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	store.Read(func(r *rsbsa.Registry) {
		if len(r.Members) != 3 || len(r.Claims) != 1 || len(r.Programs) != 1 {
			t.Errorf("reloaded %d members %d claims %d programmes", len(r.Members), len(r.Claims), len(r.Programs))
		}
	})
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v %v", info.Mode().Perm(), err)
	}
}

func TestOpenStoreEdgeCases(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "nested", "x.json")
	if _, err := OpenStore(missing); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(missing); err == nil {
		t.Error("opening created the file")
	}
	bad := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(bad, []byte("not json"), 0o600)
	if _, err := OpenStore(bad); err == nil {
		t.Error("rubbish accepted")
	}
	empty := filepath.Join(dir, "empty.json")
	_ = os.WriteFile(empty, nil, 0o600)
	if _, err := OpenStore(empty); err != nil {
		t.Error(err)
	}
}

func TestFileSafe(t *testing.T) {
	if got := fileSafe("RCEF seed — 2026 DS!"); got != "rcef-seed-2026-ds" {
		t.Errorf("fileSafe = %q", got)
	}
}

// A data file saved with the old PHP 5,000 RFFA preset opens unchanged, the
// state names it as out of date, and the one action updates only that.
func TestOldRFFAFileOpensAndIsFlagged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.json")
	old := `{"coop":"C","members":[],"programs":[{"id":"P-0001","name":"Rice Farmers Financial Assistance (RFFA)","basis":"b","note":"n","requireRegistered":true,"sectors":["farmer"],"crops":["rice"],"maxAreaSqm":20000,"fixedCentavos":500000,"claimsPerSeason":1}],"claims":[],"nextId":2}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("old file must open: %v", err)
	}
	srv := httptest.NewServer(NewServer(store, fstest.MapFS{"index.html": {Data: []byte("x")}}))
	defer srv.Close()

	var st stateResponse
	call(t, srv, "GET", "/api/state", "", &st)
	if st.Programs[0].FixedCentavos != 500000 || len(st.Stale) != 1 || st.Stale[0].ProgramID != "P-0001" {
		t.Fatalf("state programs %+v stale %+v", st.Programs, st.Stale)
	}
	var e map[string]string
	if code := call(t, srv, "POST", "/api/program/rffa-round?id=P-0001&round=maybe", "", &e); code != 400 {
		t.Fatalf("bad round: %d", code)
	}
	var p rsbsa.Program
	if code := call(t, srv, "POST", "/api/program/rffa-round?id=P-0001&round=current", "", &p); code != 200 || p.FixedCentavos != 700000 {
		t.Fatalf("current round: %d %+v", code, p)
	}
	call(t, srv, "GET", "/api/state", "", &st)
	if len(st.Stale) != 0 {
		t.Fatalf("notice should be gone: %+v", st.Stale)
	}
}
