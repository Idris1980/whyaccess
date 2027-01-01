package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Idris1980/whyaccess/internal/collect"
	"github.com/Idris1980/whyaccess/internal/snapshot"
	"github.com/Idris1980/whyaccess/internal/sv"
	"github.com/Idris1980/whyaccess/internal/web"
	"github.com/Idris1980/whyaccess/testdata"
)

const host = "https://x.sharepoint.com/sites/"

// fake är en påhittad organisation i stället för Microsoft.
type fake struct {
	wait   time.Duration
	meErr  error
	reads  int
	fixed  bool // länken är borttagen
	denied bool // webbplatserna går inte längre att läsa
	people int
}

func (f *fake) pause(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(f.wait):
		return nil
	}
}

func (f *fake) Me(ctx context.Context) (collect.Account, error) {
	if err := f.pause(ctx); err != nil {
		return collect.Account{}, err
	}
	return collect.Account{ID: "idris", Name: "Idris Altun", UPN: "idris@exempel.se"}, f.meErr
}

func (f *fake) People(ctx context.Context) (*snapshot.Snapshot, error) {
	f.people++
	return &snapshot.Snapshot{Tenant: "Exempel AB", TakenAt: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC),
		Users: []snapshot.User{{ID: "idris", Name: "Idris Altun"}, {ID: "johan", Name: "Johan Ek"}, {ID: "oskar", Name: "Oskar Dahl"},
			{ID: "sara", Name: "Sara Lind"}, {ID: "erik", Name: "Erik Berg"}, {ID: "maria", Name: "Maria Sjö", Disabled: true}},
		Groups: []snapshot.Group{
			{ID: "g", Name: "Sälj", Kind: snapshot.KindM365, Members: []string{"idris", "johan", "oskar", "maria"}},
			{ID: "g_o", Name: "Sälj (ägare)", Kind: snapshot.KindM365, Members: []string{"idris", "johan"}}},
		Resources: []snapshot.Resource{}, Links: []snapshot.Link{}}, f.pause(ctx)
}

func (f *fake) Sites(ctx context.Context, _ *snapshot.Snapshot) (*collect.SiteList, error) {
	return &collect.SiteList{
		Sites:   []collect.SiteRef{{Name: "Intranät", URL: host + "intranat"}, {Name: "Projekt", URL: host + "projekt"}, {Name: "Sälj", URL: host + "salj"}},
		Missing: []snapshot.Skipped{{Name: "Ekonomi", Reason: snapshot.SkipNoAccess}}}, f.pause(ctx)
}

func (f *fake) Read(ctx context.Context, s *snapshot.Snapshot, sites []string, progress func(int, int, string)) error {
	f.reads++
	for i, x := range sites {
		if progress != nil {
			progress(i, len(sites), x)
		}
		if err := f.pause(ctx); err != nil {
			return err
		}
		if f.denied {
			collect.SetSkipped(s, "", x, snapshot.SkipDenied)
			continue
		}
		name := x[strings.LastIndex(x, "/")+1:]
		if name == "salj" {
			name = "Sälj"
		}
		s.Resources = append(s.Resources,
			snapshot.Resource{ID: x, Name: name, Kind: snapshot.KindSite, UniquePermissions: true},
			snapshot.Resource{ID: x + "/Dok", Name: "Dokument", Kind: snapshot.KindLibrary, Parent: x, UniquePermissions: true,
				Grants: []snapshot.Grant{{Principal: "g_o", Role: snapshot.RoleFull}, {Principal: "g", Role: snapshot.RoleEdit}}})
		if name == "Sälj" {
			s.Resources = append(s.Resources, snapshot.Resource{ID: x + "/Dok/Avtal.docx", Name: "Avtal.docx", Kind: snapshot.KindFile, Parent: x + "/Dok", UniquePermissions: true,
				Grants: []snapshot.Grant{{Principal: "g_o", Role: snapshot.RoleFull}}})
			if !f.fixed {
				s.Links = append(s.Links, snapshot.Link{ID: "l", Resource: x + "/Dok/Avtal.docx", Scope: snapshot.ScopeOrganization, Role: snapshot.RoleEdit})
			}
		}
		collect.SetSkipped(s, "", x, "")
	}
	return nil
}

func (f *fake) Azure(context.Context, *snapshot.Snapshot) error { return errors.New("nej") }

func (f *fake) Resolve(_ context.Context, link string) (collect.Place, error) {
	if !strings.HasPrefix(link, host) {
		return collect.Place{}, errors.New("det ser inte ut som en länk till SharePoint")
	}
	return collect.Place{Site: host + "salj", Resource: host + "salj/Dok/Avtal.docx"}, nil
}

func newFakeSession(t *testing.T, f *fake) *session {
	// Inställningarna ska inte hamna bland användarens egna.
	dir := t.TempDir()
	t.Setenv("AppData", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	old := defaultClient
	defaultClient = "app"
	t.Cleanup(func() { defaultClient = old })
	s := newSession(config{}, false, false, "http://localhost:1")
	s.store = filepath.Join(dir, "beslut.json")
	s.connect = func(string, string) (source, error) { return f, nil }
	return s
}

func wait(t *testing.T, s *session, phase string) state {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if st, _ := s.State(); st.(state).Phase == phase {
			return st.(state)
		}
	}
	st, _ := s.State()
	t.Fatalf("kom aldrig till %q: %+v", phase, st)
	return state{}
}

func do(t *testing.T, s *session, action string, body any) {
	t.Helper()
	data, _ := json.Marshal(body)
	if err := s.Do(action, data); err != nil {
		t.Fatalf("%s: %v", action, err)
	}
}

func TestSessionFlow(t *testing.T) {
	f := &fake{}
	s := newFakeSession(t, f)
	if err := s.Do("read", []byte(`{"sites":["x"]}`)); err == nil {
		t.Error("gick att läsa utan inloggning")
	}
	do(t, s, "login", config{})
	st := wait(t, s, "sites")
	if st.Name != "Idris Altun" || len(st.Sites) != 3 || len(st.Missing) != 1 || !strings.Contains(st.Missing[0], "Ekonomi") {
		t.Fatalf("efter inloggning: %+v", st)
	}
	if err := s.Do("read", []byte(`{"sites":["https://ond.example"]}`)); err == nil {
		t.Error("en okänd webbplats gick att läsa")
	}

	do(t, s, "read", map[string]any{"sites": []string{host + "salj"}, "azure": true})
	st = wait(t, s, "ready")
	if !st.Sites[2].Read || st.Sites[0].Read {
		t.Errorf("lästa webbplatser: %+v", st.Sites)
	}
	miss := strings.Join(sv.Missing(s.get()), "\n")
	for _, want := range []string{"Ekonomi: kontot kommer inte åt", "Intranät och Projekt: valdes inte", "Azure: gick inte att läsa"} {
		if !strings.Contains(miss, want) {
			t.Errorf("saknar %q i:\n%s", want, miss)
		}
	}
	if strings.Contains(miss, "Sälj") {
		t.Errorf("Sälj är läst men står som saknad:\n%s", miss)
	}

	// Läsa igen hämtar även användare och grupper på nytt.
	before := f.people
	do(t, s, "choose", nil)
	do(t, s, "read", map[string]any{"sites": []string{host + "salj"}})
	wait(t, s, "ready")
	if f.people != before+1 {
		t.Errorf("användarna lästes %d gånger till", f.people-before)
	}

	do(t, s, "reset", nil)
	if st = wait(t, s, "start"); st.SignedIn || st.UPN != "" || s.get() != nil {
		t.Errorf("något finns kvar: %+v", st)
	}
}

// Uppdatera och kontrollera sker medan det gamla visas.
func TestRefreshAndCheck(t *testing.T) {
	f := &fake{}
	s := newFakeSession(t, f)
	if err := s.Do("refresh", nil); err == nil {
		t.Error("gick att läsa om utan inloggning")
	}
	do(t, s, "login", config{})
	wait(t, s, "sites")
	do(t, s, "read", map[string]any{"sites": []string{host + "salj"}})
	key := "link|l"
	idle := func(loaded int) state {
		t.Helper()
		for range 1000 {
			if v, _ := s.State(); !v.(state).Busy && v.(state).Loaded == loaded {
				return v.(state)
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("blev aldrig klar")
		return state{}
	}
	n := wait(t, s, "ready").Loaded
	check := func(want string) {
		t.Helper()
		f.wait = 20 * time.Millisecond
		do(t, s, "check", map[string]string{"key": key})
		if v, _ := s.State(); v.(state).Phase != "ready" || !v.(state).Busy || s.get() == nil {
			t.Errorf("det gamla försvann under tiden: %+v", v)
		}
		if err := s.Do("refresh", nil); err == nil {
			t.Error("två omläsningar samtidigt")
		}
		n++
		if st := idle(n); st.Check == nil || string(st.Check.Result) != want || st.Check.Loaded != n {
			t.Errorf("check = %+v, want %s", st.Check, want)
		}
	}
	check("left")
	f.fixed = true
	check("gone")
	// Att webbplatsen inte går att läsa betyder inte att länken är borta.
	f.fixed = false
	do(t, s, "refresh", nil)
	n++
	idle(n)
	f.denied = true
	check("unknown")

	// Ett avbrott lämnar det gamla kvar.
	f.wait = time.Hour
	old := s.get()
	do(t, s, "refresh", nil)
	do(t, s, "cancel", nil)
	if v, _ := s.State(); v.(state).Phase != "ready" || v.(state).Busy || s.get() != old {
		t.Errorf("efter avbrott: %+v", v)
	}
}

func TestSessionOpenLink(t *testing.T) {
	f := &fake{}
	s := newFakeSession(t, f)
	do(t, s, "login", config{})
	wait(t, s, "sites")
	for range 2 {
		id, err := s.open(context.Background(), host+"salj/vad-som-helst")
		if err != nil || id != host+"salj/Dok/Avtal.docx" {
			t.Fatal(id, err)
		}
	}
	if f.reads != 1 {
		t.Errorf("webbplatsen lästes %d gånger", f.reads)
	}
	wait(t, s, "ready")
}

func TestSessionCancelAndErrors(t *testing.T) {
	f := &fake{wait: time.Hour}
	s := newFakeSession(t, f)
	do(t, s, "login", config{})
	do(t, s, "cancel", nil)
	if st := wait(t, s, "start"); st.Error != "" {
		t.Errorf("avbrott visas som fel: %q", st.Error)
	}
	f.wait, f.meErr = 0, errors.New("inloggningen misslyckades: AADSTS65001: ...")
	do(t, s, "login", config{})
	time.Sleep(50 * time.Millisecond)
	if st := wait(t, s, "start"); !strings.Contains(st.Error, "inte godkänd") {
		t.Errorf("fel text: %q", st.Error)
	}
	if err := s.Do("load", []byte(`{"hej":1}`)); err == nil {
		t.Error("en felaktig fil gick att öppna")
	}
	do(t, s, "demo", nil)
	wait(t, s, "ready")
}

func TestConsentURL(t *testing.T) {
	s := newFakeSession(t, &fake{})
	got, err := s.consentURL([]byte(`{"tenant":"a/b?c"}`))
	if want := "https://login.microsoftonline.com/a%2Fb%3Fc/adminconsent?client_id=app&redirect_uri=http%3A%2F%2Flocalhost%3A1"; err != nil || got != want {
		t.Errorf("%s %v", got, err)
	}
}

func TestWaitClosed(t *testing.T) {
	s := newFakeSession(t, &fake{})
	done := make(chan struct{})
	s.Window(1)
	go func() { s.waitClosed(context.Background(), 600*time.Millisecond, time.Hour); close(done) }()
	s.Window(-1) // omladdning
	s.Window(1)
	select {
	case <-done:
		t.Fatal("avslutades med öppet fönster")
	case <-time.After(1200 * time.Millisecond):
	}
	s.Window(-1)
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("avslutades inte")
	}
}

// Ögonblicksbilden följer med till spara och går att öppna igen.
func TestSaveAndLoad(t *testing.T) {
	s := newFakeSession(t, &fake{})
	h := web.Handler(web.Source{Get: s.get, Open: s.open, App: s}, []string{"127.0.0.1:1"}, "")
	call := func(method, path, origin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "127.0.0.1:1"
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := call("POST", "/api/do/demo", "http://127.0.0.1:2", ""); w.Code != http.StatusForbidden {
		t.Errorf("från en annan port: %d", w.Code)
	}
	if w := call("GET", "/api/review", "", ""); w.Code != http.StatusNotFound {
		t.Errorf("innan något är inläst: %d", w.Code)
	}
	if w := call("POST", "/api/do/load", "http://127.0.0.1:1", string(testdata.Exempelbolaget)); w.Code != http.StatusNoContent {
		t.Fatal(w.Code, w.Body)
	}
	w := call("GET", "/api/save", "", "")
	if _, err := snapshot.Parse(w.Body.Bytes()); err != nil || !strings.Contains(w.Header().Get("Content-Disposition"), "whyaccess-exempelbolaget-ab-2026-11-22.json") {
		t.Errorf("%v %v", err, w.Header())
	}
}

// TestServeFake är ingen test utan ett sätt att titta på fönstret utan konto:
// WHYACCESS_FAKE=1 go test ./cmd/whyaccess -run TestServeFake -v
func TestServeFake(t *testing.T) {
	if os.Getenv("WHYACCESS_FAKE") == "" {
		t.Skip("startas bara för hand")
	}
	f := &fake{wait: 400 * time.Millisecond}
	s := newFakeSession(t, f)
	// Den som öppnar SharePoint tar bort länken på låtsas, andra gången.
	opened := 0
	s.browse = func(u string) {
		fmt.Println("ÖPPNAR", u)
		opened++
		f.fixed = opened > 1
	}
	srv := httptest.NewUnstartedServer(nil)
	srv.Config.Handler = web.Handler(web.Source{Get: s.get, Open: s.open, App: s, Decisions: s.decisions, History: s.history}, web.AllowedHosts(srv.Listener.Addr()), "")
	srv.Start()
	defer srv.Close()
	fmt.Println("URL", srv.URL)
	s.waitClosed(context.Background(), 3*time.Second, 30*time.Second)
}
