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

	claim := `{"memberId":"` + ana.ID + `","programId":"` + prog.ID + `","season":"2026 DS","status":"received","amountCentavos":500000,"reference":"RFFA-001"}`
	var c rsbsa.Claim
	if code := call(t, srv, "PUT", "/api/claim", claim, &c); code != 200 || c.ID == "" {
		t.Fatalf("claim: %d %+v", code, c)
	}

	var b rsbsa.Board
	call(t, srv, "GET", "/api/board?program="+prog.ID+"&season=2026%20DS", "", &b)
	if b.Totals.Eligible != 1 || b.Totals.ReceivedCentavos != 500000 || b.Totals.ByState[rsbsa.StateReceived] != 1 {
		t.Errorf("board totals %+v", b.Totals)
	}

	resp, err := http.Get(srv.URL + "/api/board.csv?program=" + prog.ID + "&season=2026%20DS")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(resp.Header.Get("Content-Disposition"), "eligibility-rice-farmers-financial-assistance-rffa-2026-ds.csv") || !strings.Contains(string(raw), "RFFA-001") {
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
