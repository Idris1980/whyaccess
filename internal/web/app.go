package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// App är programmet bakom sidan när det har ett eget fönster: inloggning, val
// av webbplatser och inläsning. Utan App visar sidan bara en ögonblicksbild.
type App interface {
	// State är läget som sidan ritar upp, och ett tal som ökar när det ändras.
	State() (any, uint64)
	// Do gör det en knapp på sidan begär.
	Do(action string, body []byte) error
	// Window säger att ett fönster öppnades (+1) eller stängdes (-1).
	Window(delta int)
}

// En sparad genomgång av en stor organisation kan vara stor, men inte så här.
const maxBody = 512 << 20

func appRoutes(mux *http.ServeMux, src Source) {
	app := src.App
	mux.HandleFunc("POST /api/do/{action}", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			http.Error(w, "filen är för stor", http.StatusRequestEntityTooLarge)
			return
		}
		if err := app.Do(r.PathValue("action"), body); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// Läget skickas när det ändras. Anslutningen visar också att fönstret är
	// öppet; när den bryts kan programmet avslutas.
	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		app.Window(1)
		defer app.Window(-1)
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		tick := time.NewTicker(150 * time.Millisecond)
		defer tick.Stop()
		var last uint64
		for first := true; ; first = false {
			if st, v := app.State(); first || v != last {
				last = v
				data, err := json.Marshal(st)
				if err != nil {
					return
				}
				if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
					return
				}
				if fl != nil {
					fl.Flush()
				}
			}
			select {
			case <-r.Context().Done():
				return
			case <-tick.C:
			}
		}
	})
	mux.HandleFunc("GET /api/save", func(w http.ResponseWriter, r *http.Request) {
		s := src.Get()
		if s == nil {
			http.Error(w, "det finns inget att spara", http.StatusNotFound)
			return
		}
		name := "whyaccess-" + fileName(s.Tenant) + s.TakenAt.Local().Format("2006-01-02") + ".json"
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		writeJSON(w, s)
	})
}

// fileName gör namnet användbart i ett filnamn, med ett streck efter.
func fileName(s string) string {
	s = strings.NewReplacer("å", "a", "ä", "a", "ö", "o", " ", "-").Replace(strings.ToLower(s))
	s = strings.Map(func(r rune) rune {
		if r == '-' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	if s = strings.Trim(s, "-"); s == "" {
		return ""
	}
	return s + "-"
}

// consentDone svarar när Microsoft skickar tillbaka administratören som har
// godkänt appen. Sidan kräver ingen nyckel och visar inga uppgifter.
func consentDone(w http.ResponseWriter, r *http.Request) bool {
	q := r.URL.Query()
	if r.Method != http.MethodGet || r.URL.Path != "/" || q.Has("t") || !(q.Has("admin_consent") || q.Has("error")) {
		return false
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if q.Has("error") {
		fmt.Fprintln(w, "Appen blev inte godkänd. Gå tillbaka till whyaccess och försök igen med ett konto som är Global administratör.")
	} else {
		fmt.Fprintln(w, "Klart. Appen är godkänd för organisationen. Stäng den här fliken, gå tillbaka till whyaccess och logga in igen med ditt vanliga konto.")
	}
	return true
}
