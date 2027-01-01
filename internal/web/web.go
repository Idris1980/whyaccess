// Package web är den lokala webbsidan. Den lyssnar bara på den här datorn
// och läser ögonblicksbilden; inget skickas vidare.
package web

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/history"
	"github.com/Idris1980/whyaccess/internal/snapshot"
	"github.com/Idris1980/whyaccess/internal/sv"
)

//go:embed index.html
var indexHTML []byte

//go:embed icon.png
var iconPNG []byte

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
	App       bool           `json:"app"`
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
	// App, om den finns, är programmet med inloggning och inläsning. Get kan då
	// ge nil innan något är inläst.
	App App
	// Decisions är besluten om vad som är meningen, om de går att spara.
	Decisions func() []engine.Decision
	// History är loggen för organisationen som visas, om den sparas, och hur
	// många rader som inte gick att läsa.
	History func() ([]history.Entry, int, error)
}

// Fixed är en källa som bara visar en ögonblicksbild.
func Fixed(s *snapshot.Snapshot) Source {
	return Source{Get: func() *snapshot.Snapshot { return s }}
}

// Handler ger webbsidan och dess frågor. allowedHosts är de värdnamn
// (med port) som sidan får nås på; andra avvisas, vilket stoppar försök
// från andra webbplatser att läsa uppgifterna via webbläsaren.
//
// token är den hemliga nyckeln som adressen till sidan innehåller (?t=…).
// Första besöket byter den mot en kaka, och därefter krävs kakan. Så kommer
// bara den som har adressen åt sidan, även på en dator som flera använder
// samtidigt (t.ex. en terminalserver), där alla når 127.0.0.1. Tom token
// stänger av kontrollen (används i tester).
func Handler(src Source, allowedHosts []string, token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(indexHTML)
	})
	mux.HandleFunc("GET /icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(iconPNG)
	})
	if src.App != nil {
		appRoutes(mux, src)
	}
	mux.HandleFunc("GET /api/meta", func(w http.ResponseWriter, r *http.Request) {
		s := src.Get()
		if s == nil {
			s = &snapshot.Snapshot{}
		}
		// Tomma listor, inte null: i början har sidan inga webbplatser än.
		m := meta{App: src.App != nil, Live: src.Open != nil, Tenant: s.Tenant, Snapshot: sv.TakenAt(s),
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
		if s == nil {
			http.Error(w, "inget är inläst", http.StatusNotFound)
			return
		}
		res, err := engine.Explain(s, r.URL.Query().Get("user"), r.URL.Query().Get("resource"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		writeJSON(w, sv.BuildExplain(s, res))
	})
	mux.HandleFunc("GET /api/who", func(w http.ResponseWriter, r *http.Request) {
		s := src.Get()
		if s == nil {
			http.Error(w, "inget är inläst", http.StatusNotFound)
			return
		}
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
	mux.HandleFunc("GET /api/review", func(w http.ResponseWriter, r *http.Request) {
		s := src.Get()
		if s == nil {
			http.Error(w, "inget är inläst", http.StatusNotFound)
			return
		}
		var ds []engine.Decision
		if src.Decisions != nil {
			ds = src.Decisions()
		}
		v := sv.BuildReview(s, engine.Review(s), ds)
		v.CanDecide = src.Decisions != nil
		writeJSON(w, v)
	})
	mux.HandleFunc("GET /api/fix", func(w http.ResponseWriter, r *http.Request) {
		s := src.Get()
		f := engine.Find(s, r.URL.Query().Get("key"))
		if f == nil {
			http.Error(w, "åtkomsten finns inte längre", http.StatusNotFound)
			return
		}
		writeJSON(w, append([]string{}, sv.Fix(s, f)...))
	})
	mux.HandleFunc("GET /api/history", func(w http.ResponseWriter, r *http.Request) {
		if src.History == nil {
			http.Error(w, "ingen historik sparas här", http.StatusNotFound)
			return
		}
		es, damaged, err := src.History()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if es == nil {
			es = []history.Entry{}
		}
		writeJSON(w, map[string]any{"entries": es, "damaged": damaged})
	})
	mux.HandleFunc("GET /api/manage", func(w http.ResponseWriter, r *http.Request) {
		s := src.Get()
		if s == nil {
			http.Error(w, "inget är inläst", http.StatusNotFound)
			return
		}
		t := s.Resource(r.URL.Query().Get("resource"))
		if t == nil {
			http.Error(w, "okänd resurs", http.StatusNotFound)
			return
		}
		writeJSON(w, sv.BuildManage(s, t))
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
		// Kakan följer med från andra portar på samma dator. Därför måste det
		// som ändrar något komma från sidan själv.
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") != "http://"+r.Host {
			http.Error(w, "fel avsändare", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if src.App != nil && consentDone(w, r) {
			return
		}
		if token != "" && !admitted(w, r, token) {
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// NewToken ger en ny slumpad nyckel till sidan.
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// admitted släpper in den som har nyckeln, i adressen eller som kaka.
// Annars svarar den själv och ger false.
func admitted(w http.ResponseWriter, r *http.Request, token string) bool {
	// Kakan gäller per port, så att två program som körs samtidigt inte
	// skriver över varandras kakor (kakor skiljer inte på portar).
	_, port, _ := net.SplitHostPort(r.Host)
	name := "whyaccess_" + port
	same := func(s string) bool { return subtle.ConstantTimeCompare([]byte(s), []byte(token)) == 1 }

	if t := r.URL.Query().Get("t"); t != "" {
		if !same(t) {
			http.Error(w, "fel nyckel i adressen", http.StatusForbidden)
			return false
		}
		http.SetCookie(w, &http.Cookie{Name: name, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		// Ta bort nyckeln ur adressfältet.
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return false
	}
	if c, err := r.Cookie(name); err == nil && same(c.Value) {
		return true
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	fmt.Fprintln(w, "Den här sidan kräver adressen som whyaccess skrev ut när det startade (den innehåller en nyckel).")
	fmt.Fprintln(w, "Öppna den adressen igen. Har programmet startats om har nyckeln bytts.")
	return false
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
