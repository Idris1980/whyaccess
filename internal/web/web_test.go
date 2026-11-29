package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// När programmet startar utan några webbplatser ska sidan få tomma listor,
// inte null; annars stannar sidans skript.
func TestMetaEmptyLists(t *testing.T) {
	h := Handler(Fixed(&snapshot.Snapshot{Tenant: "X"}), []string{"127.0.0.1:1"}, "")
	r := httptest.NewRequest(http.MethodGet, "/api/meta", nil)
	r.Host = "127.0.0.1:1"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var m map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err, w.Body.String())
	}
	for _, k := range []string{"users", "resources"} {
		if string(m[k]) != "[]" {
			t.Errorf("%s = %s, want []", k, m[k])
		}
	}
}

// Sidan kräver nyckeln: först i adressen, sedan som kaka.
func TestToken(t *testing.T) {
	h := Handler(Fixed(&snapshot.Snapshot{Tenant: "X"}), []string{"127.0.0.1:1"}, "hemlig")
	get := func(target string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, target, nil)
		r.Host = "127.0.0.1:1"
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// Utan nyckel: nej, både sidan och frågorna.
	for _, p := range []string{"/", "/api/meta"} {
		if w := get(p); w.Code != http.StatusForbidden {
			t.Errorf("%s utan nyckel: %d", p, w.Code)
		}
	}
	// Fel nyckel: nej, och ingen kaka.
	if w := get("/?t=fel"); w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 {
		t.Errorf("fel nyckel: %d %v", w.Code, w.Result().Cookies())
	}
	// Rätt nyckel: kaka och omdirigering till / utan nyckeln i adressen.
	w := get("/?t=hemlig")
	cs := w.Result().Cookies()
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" || len(cs) != 1 {
		t.Fatalf("rätt nyckel: %d %q %v", w.Code, w.Header().Get("Location"), cs)
	}
	if c := cs[0]; c.Name != "whyaccess_1" || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("kakan: %+v", c)
	}
	// Med kakan: in.
	if w := get("/api/meta", cs[0]); w.Code != http.StatusOK {
		t.Errorf("med kaka: %d", w.Code)
	}
	// En kaka med fel värde räcker inte.
	if w := get("/api/meta", &http.Cookie{Name: "whyaccess_1", Value: "gissning"}); w.Code != http.StatusForbidden {
		t.Errorf("fel kaka: %d", w.Code)
	}
}
