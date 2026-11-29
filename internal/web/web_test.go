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
	h := Handler(Fixed(&snapshot.Snapshot{Tenant: "X"}), []string{"127.0.0.1:1"})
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
