package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/rsbsa-registry-subsidy-eligibility/internal/rsbsa"
)

// maxBodyBytes caps every request body. A CSV of a few thousand members is
// well inside this.
const maxBodyBytes = 4 << 20 // 4 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin and nothing leaves the machine.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// The registry holds farmers' names and landholdings; keep a stray page in
	// another tab from reading it.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/board.csv", s.handleBoardCSV)
	s.mux.HandleFunc("GET /api/members.csv", s.handleExportMembers)

	s.mux.HandleFunc("PUT /api/member", s.handlePutMember)
	s.mux.HandleFunc("DELETE /api/member", s.handleDelete(func(r *rsbsa.Registry, id string) error { return r.DeleteMember(id) }))
	s.mux.HandleFunc("PUT /api/program", s.handlePutProgram)
	s.mux.HandleFunc("DELETE /api/program", s.handleDelete(func(r *rsbsa.Registry, id string) error { return r.DeleteProgram(id) }))
	s.mux.HandleFunc("POST /api/preset", s.handleAddPreset)
	s.mux.HandleFunc("POST /api/program/rffa-round", s.handleRFFARound)
	s.mux.HandleFunc("PUT /api/claim", s.handlePutClaim)
	s.mux.HandleFunc("DELETE /api/claim", s.handleDelete(func(r *rsbsa.Registry, id string) error { return r.DeleteClaim(id) }))
	s.mux.HandleFunc("PUT /api/coop", s.handlePutCoop)
	s.mux.HandleFunc("POST /api/members.csv", s.handleImportMembers)
}

type stateResponse struct {
	DataFile string                `json:"dataFile"`
	Coop     string                `json:"coop"`
	Members  []rsbsa.Member        `json:"members"`
	Programs []rsbsa.Program       `json:"programs"`
	Stale    []rsbsa.ProgramNotice `json:"stale"`
	Claims   []rsbsa.Claim         `json:"claims"`
	Seasons  []string              `json:"seasons"`
	Presets  []rsbsa.Preset        `json:"presets"`
	Tenures  []string              `json:"tenures"`
	Columns  []string              `json:"columns"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{DataFile: s.store.Path(), Presets: rsbsa.Presets(), Tenures: rsbsa.Tenures(), Columns: rsbsa.MemberColumns}
	s.store.Read(func(reg *rsbsa.Registry) {
		out.Coop = reg.Coop
		out.Members = append([]rsbsa.Member{}, reg.Members...)
		out.Programs = append([]rsbsa.Program{}, reg.Programs...)
		out.Stale = reg.StalePrograms()
		out.Claims = append([]rsbsa.Claim{}, reg.Claims...)
		out.Seasons = reg.Seasons()
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) board(r *http.Request) (rsbsa.Board, error) {
	q := r.URL.Query()
	var b rsbsa.Board
	var err error
	s.store.Read(func(reg *rsbsa.Registry) { b, err = reg.BuildBoard(q.Get("program"), q.Get("season")) })
	return b, err
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	b, err := s.board(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) handleBoardCSV(w http.ResponseWriter, r *http.Request) {
	b, err := s.board(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var buf bytes.Buffer
	if err := rsbsa.ExportBoard(b, &buf); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeCSV(w, "eligibility-"+fileSafe(b.Program.Name+"-"+b.Season)+".csv", buf.Bytes())
}

func (s *Server) handleExportMembers(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	var err error
	s.store.Read(func(reg *rsbsa.Registry) { err = reg.ExportMembers(&buf) })
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeCSV(w, "rsbsa-members.csv", buf.Bytes())
}

func (s *Server) handlePutMember(w http.ResponseWriter, r *http.Request) {
	var in rsbsa.Member
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out rsbsa.Member
	if err := s.store.Write(func(reg *rsbsa.Registry) (err error) { out, err = reg.UpsertMember(in); return }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutProgram(w http.ResponseWriter, r *http.Request) {
	var in rsbsa.Program
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out rsbsa.Program
	if err := s.store.Write(func(reg *rsbsa.Registry) (err error) { out, err = reg.UpsertProgram(in); return }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAddPreset(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	var out rsbsa.Program
	if err := s.store.Write(func(reg *rsbsa.Registry) (err error) { out, err = reg.AddPreset(key); return }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleRFFARound answers the out-of-date RFFA notice: round=current takes
// PHP 7,000, round=earlier keeps PHP 5,000 as an earlier round.
func (s *Server) handleRFFARound(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	round := q.Get("round")
	if round != "current" && round != "earlier" {
		writeError(w, http.StatusBadRequest, errors.New("round must be current or earlier"))
		return
	}
	var out rsbsa.Program
	if err := s.store.Write(func(reg *rsbsa.Registry) (err error) {
		out, err = reg.SetRFFARound(q.Get("id"), round == "current")
		return
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutClaim(w http.ResponseWriter, r *http.Request) {
	var in rsbsa.Claim
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out rsbsa.Claim
	if err := s.store.Write(func(reg *rsbsa.Registry) (err error) { out, err = reg.UpsertClaim(in); return }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutCoop(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Coop string `json:"coop"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *rsbsa.Registry) error { reg.Coop = strings.TrimSpace(in.Coop); return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

func (s *Server) handleDelete(del func(*rsbsa.Registry, string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if err := s.store.Write(func(reg *rsbsa.Registry) error { return del(reg, id) }); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
	}
}

func (s *Server) handleImportMembers(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if len(raw) > maxBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, errors.New("the CSV is larger than 4 MiB"))
		return
	}
	var report rsbsa.ImportReport
	if err := s.store.Write(func(reg *rsbsa.Registry) (err error) {
		report, err = reg.ImportMembers(bytes.NewReader(raw))
		return
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func writeCSV(w http.ResponseWriter, name string, body []byte) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = w.Write(body)
}

// fileSafe keeps letters, digits and dashes so a programme name can go into a
// download filename.
func fileSafe(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
				b.WriteByte('-')
			}
		}
	}
	return strings.Trim(b.String(), "-")
}
