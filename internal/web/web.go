// Package web är den lokala webbsidan. Den lyssnar bara på den här datorn
// och läser ögonblicksbilden; inget skickas vidare.
package web

import (
	"context"
	_ "embed"
	"encoding/json"
	"net"
	"net/http"
	"sort"
	"strings"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/snapshot"
	"github.com/Idris1980/whyaccess/internal/sv"
)

//go:embed index.html
var indexHTML []byte

type userItem struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	UPN   string `json:"upn"`
	Flags string `json:"flags,omitempty"`
}

type resourceItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Parent string `json:"parent,omitempty"`
	Unique bool   `json:"unique,omitempty"`
}

type meta struct {
	Live      bool           `json:"live"`
	Tenant    string         `json:"tenant"`
	Snapshot  string         `json:"snapshot"`
	Users     []userItem     `json:"users"`
	Resources []resourceItem `json:"resources"`
}

// Source är det sidan visar. Get ger den aktuella ögonblicksbilden. Open,
// om den finns, läser in det en inklistrad länk pekar på och ger resursens
// id; då visar sidan en ruta för länkar.
type Source struct {
	Get  func() *snapshot.Snapshot
	Open func(ctx context.Context, link string) (string, error)
}

// Fixed är en källa som bara visar en ögonblicksbild.
func Fixed(s *snapshot.Snapshot) Source {
	return Source{Get: func() *snapshot.Snapshot { return s }}
}

// Handler ger webbsidan och dess frågor. allowedHosts är de värdnamn
// (med port) som sidan får nås på; andra avvisas, vilket stoppar försök
// från andra webbplatser att läsa uppgifterna via webbläsaren.
func Handler(src Source, allowedHosts []string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(indexHTML)
	})
	mux.HandleFunc("GET /api/meta", func(w http.ResponseWriter, r *http.Request) {
		s := src.Get()
		// Tomma listor, inte null: i början har sidan inga webbplatser än.
		m := meta{Live: src.Open != nil, Tenant: s.Tenant, Snapshot: s.TakenAt.Format("2006-01-02 15:04"),
			Users: []userItem{}, Resources: []resourceItem{}}
		for _, u := range s.Users {
			var flags []string
			if u.Disabled {
				flags = append(flags, "avstängt")
			}
			if u.Guest {
				flags = append(flags, "gäst")
			}
			m.Users = append(m.Users, userItem{ID: u.ID, Name: u.Name, UPN: u.UPN, Flags: strings.Join(flags, ", ")})
		}
		sort.Slice(m.Users, func(i, j int) bool { return strings.ToLower(m.Users[i].Name) < strings.ToLower(m.Users[j].Name) })
		for _, r := range s.Resources {
			m.Resources = append(m.Resources, resourceItem{ID: r.ID, Name: r.Name, Kind: string(r.Kind), Parent: r.Parent, Unique: r.UniquePermissions && r.Parent != ""})
		}
		writeJSON(w, m)
	})
	mux.HandleFunc("GET /api/explain", func(w http.ResponseWriter, r *http.Request) {
		s := src.Get()
		res, err := engine.Explain(s, r.URL.Query().Get("user"), r.URL.Query().Get("resource"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		writeJSON(w, sv.BuildExplain(s, res))
	})
	mux.HandleFunc("GET /api/who", func(w http.ResponseWriter, r *http.Request) {
		s := src.Get()
		t := s.Resource(r.URL.Query().Get("resource"))
		if t == nil {
			http.Error(w, "okänd resurs", http.StatusNotFound)
			return
		}
		all, err := engine.Who(s, t.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, sv.BuildWho(s, t, all))
	})
	mux.HandleFunc("GET /api/open", func(w http.ResponseWriter, r *http.Request) {
		if src.Open == nil {
			http.Error(w, "sidan visar en sparad ögonblicksbild", http.StatusNotFound)
			return
		}
		id, err := src.Open(r.Context(), r.URL.Query().Get("link"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		writeJSON(w, map[string]string{"resource": id})
	})

	allowed := map[string]bool{}
	for _, h := range allowedHosts {
		allowed[h] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Host] {
			http.Error(w, "fel värdnamn", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

// AllowedHosts ger värdnamnen sidan får nås på för en adress som 127.0.0.1:1234.
func AllowedHosts(addr net.Addr) []string {
	_, port, _ := net.SplitHostPort(addr.String())
	return []string{"127.0.0.1:" + port, "localhost:" + port}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}
