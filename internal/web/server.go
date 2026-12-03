package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"github.com/criptogus/agentic-crm/internal/agent"
	"github.com/criptogus/agentic-crm/internal/crm"
	"io"
	"net/http"
	"strings"
)

//go:embed index.html app.js style.css
var assets embed.FS

type principalKey struct{}

func Handler(s *crm.Store, c crm.Config) http.Handler { return HandlerWithPolicy(s, c, nil) }
func HandlerWithPolicy(s *crm.Store, c crm.Config, policy *agent.Policy) http.Handler {
	mux := http.NewServeMux()
	respond := func(w http.ResponseWriter, v any, e error) {
		w.Header().Set("Content-Type", "application/json")
		if e != nil {
			code := 400
			if errors.Is(e, crm.ErrConflict) {
				code = 409
			}
			w.WriteHeader(code)
			json.NewEncoder(w).Encode(map[string]string{"error": e.Error()})
			return
		}
		json.NewEncoder(w).Encode(v)
	}
	decode := func(w http.ResponseWriter, r *http.Request, v any) error {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		if e := d.Decode(v); e != nil {
			return e
		}
		var extra any
		if d.Decode(&extra) != io.EOF {
			return errors.New("one JSON object required")
		}
		return nil
	}
	mux.HandleFunc("GET /api/brain", func(w http.ResponseWriter, r *http.Request) {
		v, e := crm.ScanBrain(c)
		if e == nil {
			q := strings.ToLower(r.URL.Query().Get("q"))
			if q != "" {
				entities := []crm.Entity{}
				for _, x := range v.Entities {
					if strings.Contains(strings.ToLower(x.Name+" "+x.Content), q) {
						entities = append(entities, x)
					}
				}
				v.Entities = entities
			}
		}
		respond(w, v, e)
	})
	mux.HandleFunc("POST /api/entities", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		}
		if e := decode(w, r, &a); e != nil {
			respond(w, nil, e)
			return
		}
		v, e := crm.CreateEntity(c, a.Kind, a.Name)
		respond(w, v, e)
	})
	mux.HandleFunc("GET /api/deals", func(w http.ResponseWriter, r *http.Request) { v, e := s.Deals(); respond(w, v, e) })
	mux.HandleFunc("POST /api/deals", func(w http.ResponseWriter, r *http.Request) {
		var d crm.Deal
		if e := decode(w, r, &d); e != nil {
			respond(w, nil, e)
			return
		}
		v, e := crm.SaveLinked(s, c, d)
		respond(w, v, e)
	})
	mux.HandleFunc("GET /api/drafts", func(w http.ResponseWriter, r *http.Request) { v, e := s.Drafts(); respond(w, v, e) })
	mux.HandleFunc("POST /api/drafts", func(w http.ResponseWriter, r *http.Request) {
		var d crm.Draft
		if e := decode(w, r, &d); e != nil {
			respond(w, nil, e)
			return
		}
		v, e := s.CreateDraft(d)
		respond(w, v, e)
	})
	mux.HandleFunc("GET /api/export", func(w http.ResponseWriter, r *http.Request) {
		v, e := s.Export()
		w.Header().Set("Content-Disposition", "attachment; filename=crm-export.json")
		respond(w, v, e)
	})
	mux.HandleFunc("POST /api/tools/{name}", func(w http.ResponseWriter, r *http.Request) {
		var raw json.RawMessage
		if e := decode(w, r, &raw); e != nil {
			respond(w, nil, e)
			return
		}
		principal, _ := r.Context().Value(principalKey{}).(*agent.Principal)
		result := (agent.Service{Store: s, Brain: c, Principal: principal}).Call(r.PathValue("name"), raw)
		w.Header().Set("Content-Type", "application/json")
		if !result.OK {
			code := 400
			if result.Error.Code == "conflict" || result.Error.Code == "idempotency_conflict" {
				code = 409
			}
			if result.Error.Code == "read_only" || result.Error.Code == "forbidden" || result.Error.Code == "approval_required" {
				code = 403
			}
			w.WriteHeader(code)
		}
		json.NewEncoder(w).Encode(result)
	})
	mux.Handle("/", http.FileServer(http.FS(assets)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if !strings.HasPrefix(host, "127.0.0.1:") && !strings.HasPrefix(host, "localhost:") {
			http.Error(w, "loopback host required", 403)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+host {
			http.Error(w, "cross-origin request denied", 403)
			return
		}
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "cross-site request denied", 403)
			return
		}
		if r.Method == "POST" && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			http.Error(w, "application/json required", 415)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if policy != nil {
			// Disable every legacy and static route in policy mode. They are owner-only
			// and must never provide an alternate path around the scoped tool service.
			if r.Method != "POST" || !strings.HasPrefix(r.URL.Path, "/api/tools/") {
				http.Error(w, "policy mode exposes scoped tools only", 403)
				return
			}
			header := r.Header.Get("Authorization")
			if !strings.HasPrefix(header, "Bearer ") {
				http.Error(w, "bearer token required", 401)
				return
			}
			principal, e := policy.Authenticate(strings.TrimPrefix(header, "Bearer "))
			if e != nil {
				http.Error(w, "invalid agent token", 401)
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal))
		}
		mux.ServeHTTP(w, r)
	})
}
