package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"

	"github.com/Idris1980/whyaccess/internal/collect"
	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/history"
	"github.com/Idris1980/whyaccess/internal/snapshot"
	"github.com/Idris1980/whyaccess/internal/sv"
	"github.com/Idris1980/whyaccess/testdata"
)

// state är det fönstret ritar upp.
type state struct {
	Phase    string     `json:"phase"` // start, login, working, sites eller ready
	Message  string     `json:"message,omitempty"`
	Error    string     `json:"error,omitempty"`
	Done     int        `json:"done"`
	Total    int        `json:"total"`
	Code     *loginCode `json:"code,omitempty"`
	SignedIn bool       `json:"signedIn"`
	Name     string     `json:"name,omitempty"`
	UPN      string     `json:"upn,omitempty"`
	Org      string     `json:"org,omitempty"`
	Sites    []siteItem `json:"sites"`
	Missing  []string   `json:"missing"`
	Loaded   int        `json:"loaded"` // ökar när det finns en ny ögonblicksbild
	// Busy är att allt läses om i bakgrunden. Det gamla visas under tiden.
	Busy bool `json:"busy"`
	// Check är svaret på senaste "är den borta nu?".
	Check *checked `json:"check,omitempty"`

	// Förslag i formuläret.
	Tenant     string `json:"tenant"`
	Client     string `json:"client"`
	NeedClient bool   `json:"needClient"`
	Azure      bool   `json:"azure"`
}

type checked struct {
	Key    string             `json:"key"`
	Title  string             `json:"title"`
	Result engine.CheckResult `json:"result"`
	Loaded int                `json:"loaded"`
}

type siteItem struct {
	collect.SiteRef
	Read bool `json:"read"`
}

type loginCode struct {
	URL  string `json:"url"`
	Code string `json:"code"`
}

// source är det programmet hämtar från Microsoft. Den byts ut i testerna.
type source interface {
	Me(ctx context.Context) (collect.Account, error)
	People(ctx context.Context) (*snapshot.Snapshot, error)
	Sites(ctx context.Context, s *snapshot.Snapshot) (*collect.SiteList, error)
	Read(ctx context.Context, s *snapshot.Snapshot, sites []string, progress func(done, total int, site string)) error
	Azure(ctx context.Context, s *snapshot.Snapshot) error
	Resolve(ctx context.Context, link string) (collect.Place, error)
}

type microsoft struct{ cred azcore.TokenCredential }

func (m microsoft) Me(ctx context.Context) (collect.Account, error) { return collect.Me(ctx, m.cred) }

func (m microsoft) People(ctx context.Context) (*snapshot.Snapshot, error) {
	s, err := collect.Entra(ctx, m.cred, os.Stderr)
	if err != nil {
		return nil, err
	}
	// Vem som lade till medlemmar i grupper: snabba läsningar, och går de
	// inte att göra hoppas de över. Delningar (Purview) kräver en sökning
	// och görs bara med collect -audit.
	collect.Audit(ctx, m.cred, s, collect.AuditOptions{}, os.Stderr)
	s.Resources, s.Links = []snapshot.Resource{}, []snapshot.Link{}
	return s, ctx.Err()
}

func (m microsoft) Sites(ctx context.Context, s *snapshot.Snapshot) (*collect.SiteList, error) {
	return collect.FindSites(ctx, m.cred, s)
}

func (m microsoft) Read(ctx context.Context, s *snapshot.Snapshot, sites []string, progress func(int, int, string)) error {
	return collect.SharePoint(ctx, m.cred, s, collect.SharePointOptions{Sites: sites, Progress: progress}, os.Stderr)
}

func (m microsoft) Azure(ctx context.Context, s *snapshot.Snapshot) error {
	return collect.Azure(ctx, m.cred, s, collect.AzureOptions{}, os.Stderr)
}

func (m microsoft) Resolve(ctx context.Context, link string) (collect.Place, error) {
	return collect.ResolveLink(ctx, m.cred, link)
}

// session är allt programmet vet medan fönstret är öppet. Inget sparas på
// disk utom det användaren själv sparar (och vilken organisation det gällde).
type session struct {
	connect func(tenant, client string) (source, error)
	consent string // dit Microsoft skickar administratören efter godkännandet
	device  bool
	browse  func(url string) // öppnar en sida i webbläsaren

	mu     sync.Mutex
	st     state
	ver    uint64
	src    source
	people *snapshot.Snapshot // användare och grupper, utan webbplatser
	fresh  bool               // people är nyss läst
	list   *collect.SiteList
	snap   *snapshot.Snapshot // det som visas
	picked []string           // webbplatserna som är lästa i det som visas
	azure  bool               // och om rollerna i Azure är det
	demo   bool               // det påhittade företaget
	made   []engine.Decision  // besluten för det som visas
	logged []history.Entry    // och historiken; båda bara för det påhittade företaget
	store  string             // filen med besluten
	job    int
	cancel context.CancelFunc
	wins   int
	seen   bool // något fönster har varit öppet
	closed time.Time

	load sync.Mutex // en inklistrad länk i taget
}

func newSession(c config, device, azure bool, consent string) *session {
	s := &session{store: decisionPath(), browse: openBrowser, consent: consent, device: device, closed: time.Now()}
	s.st = state{Phase: "start", Sites: []siteItem{}, Missing: []string{},
		Tenant: c.Tenant, Client: c.Client, NeedClient: defaultClient == "", Azure: azure}
	s.connect = func(tenant, client string) (source, error) {
		cred, err := newCredential(tenant, client, device, func(url, code string) {
			s.set(func() { s.st.Code = &loginCode{URL: url, Code: code} })
		})
		return microsoft{cred}, err
	}
	return s
}

// set ändrar läget så att fönstret ritas om.
func (s *session) set(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
	s.ver++
}

func (s *session) State() (any, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.st
	st.Sites = append([]siteItem{}, s.st.Sites...)
	st.Missing = append([]string{}, s.st.Missing...)
	return st, s.ver
}

func (s *session) get() *snapshot.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snap
}

func (s *session) Window(delta int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wins += delta
	s.seen = true
	s.closed = time.Now()
}

// waitClosed väntar tills fönstret har varit stängt en stund (en omladdning av
// sidan ska inte räknas), eller aldrig öppnades.
func (s *session) waitClosed(ctx context.Context, grace, never time.Duration) {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.mu.Lock()
		limit := never
		if s.seen {
			limit = grace
		}
		done := s.wins == 0 && time.Since(s.closed) > limit
		s.mu.Unlock()
		if done {
			return
		}
	}
}

func (s *session) Do(action string, body []byte) error {
	switch action {
	case "login":
		var in config
		if err := json.Unmarshal(body, &in); err != nil {
			return err
		}
		return s.login(strings.TrimSpace(in.Tenant), strings.TrimSpace(in.Client))
	case "read":
		var in struct {
			Sites []string `json:"sites"`
			Azure bool     `json:"azure"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			return err
		}
		return s.read(in.Sites, in.Azure)
	case "refresh":
		var in struct{ Resource string }
		if len(body) > 0 {
			if err := json.Unmarshal(body, &in); err != nil {
				return err
			}
		}
		return s.refresh("", in.Resource)
	case "check":
		var in struct{ Key string }
		if err := json.Unmarshal(body, &in); err != nil {
			return err
		}
		return s.refresh(in.Key, "")
	case "open":
		var in struct {
			Key, Resource string
			Entra         bool
		}
		if err := json.Unmarshal(body, &in); err != nil {
			return err
		}
		snap, u := s.get(), ""
		switch {
		case in.Entra:
			u = "https://entra.microsoft.com/"
		case in.Resource != "":
			if snap == nil || snap.Resource(in.Resource) == nil {
				return errors.New("platsen finns inte längre")
			}
			u = sv.PlaceURL(snap, snap.Resource(in.Resource))
		default:
			f := engine.Find(snap, in.Key)
			if f == nil {
				return errors.New("åtkomsten finns inte längre")
			}
			u = sv.OpenURL(f, snap)
		}
		if u == "" {
			return errors.New("adressen är inte känd")
		}
		s.browse(u)
	case "cancel":
		s.stop()
		s.set(func() { s.back("") })
	case "choose": // tillbaka till listan över webbplatser
		s.stop()
		s.set(func() {
			s.st.Busy, s.st.Message = false, ""
			if s.list != nil && s.st.Phase == "ready" {
				s.st.Phase, s.st.Error = "sites", ""
			}
		})
	case "show":
		s.set(func() {
			if s.snap != nil && s.st.Phase == "sites" {
				s.st.Phase, s.st.Error = "ready", ""
			}
		})
	case "reset":
		s.stop()
		s.set(func() {
			s.src, s.people, s.list, s.snap = nil, nil, nil, nil
			s.st = state{Phase: "start", Sites: []siteItem{}, Missing: []string{}, Loaded: s.st.Loaded + 1,
				Tenant: s.st.Tenant, Client: s.st.Client, NeedClient: s.st.NeedClient, Azure: s.st.Azure}
		})
	case "demo":
		return s.loadFile(testdata.Exempelbolaget, true)
	case "load":
		return s.loadFile(body, false)
	case "accept":
		return s.accept(body)
	case "unaccept":
		return s.unaccept(body)
	case "consent":
		u, err := s.consentURL(body)
		if err != nil {
			return err
		}
		s.browse(u)
	default:
		return fmt.Errorf("okänd åtgärd %q", action)
	}
	return nil
}

// consentURL är sidan där en administratör godkänner appen för alla.
func (s *session) consentURL(body []byte) (string, error) {
	var in config
	if err := json.Unmarshal(body, &in); err != nil {
		return "", err
	}
	client := clientOr(strings.TrimSpace(in.Client))
	if client == "" {
		return "", errors.New("program-id saknas")
	}
	tenant := strings.TrimSpace(in.Tenant)
	if tenant == "" {
		tenant = "organizations"
	}
	q := url.Values{"client_id": {client}, "redirect_uri": {s.consent}}
	return "https://login.microsoftonline.com/" + url.PathEscape(tenant) + "/adminconsent?" + q.Encode(), nil
}

func clientOr(client string) string {
	if client == "" {
		return defaultClient
	}
	return client
}

func (s *session) loadFile(data []byte, demo bool) error {
	snap, err := snapshot.Parse(data)
	if err != nil {
		return errors.New("filen är inte en genomgång som whyaccess har sparat")
	}
	s.stop()
	s.set(func() {
		s.src, s.people, s.list = nil, nil, nil
		s.st.SignedIn, s.st.Name, s.st.UPN = false, "", ""
		s.made, s.logged, s.demo = nil, nil, demo
		s.show(snap)
	})
	return nil
}

// show byter det som visas. Anropas med låset.
func (s *session) show(snap *snapshot.Snapshot) {
	s.snap = snap
	s.st.Org = snap.Tenant
	s.st.Loaded++
	s.st.Phase, s.st.Message, s.st.Error, s.st.Code = "ready", "", "", nil
	s.st.Busy, s.st.Check = false, nil
	s.mark()
}

// mark visar vilka webbplatser som är lästa. Anropas med låset.
func (s *session) mark() {
	s.st.Sites = []siteItem{}
	if s.list == nil {
		return
	}
	for _, x := range s.list.Sites {
		s.st.Sites = append(s.st.Sites, siteItem{x, s.snap != nil && find(s.snap, x.URL) != ""})
	}
}

// stop avbryter det som pågår.
func (s *session) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.job++
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

// back går till senaste läget som fungerade. Anropas med låset.
func (s *session) back(msg string) {
	s.st.Message, s.st.Error, s.st.Code = "", msg, nil
	if s.st.Busy { // det som visades är kvar
		s.st.Busy = false
		return
	}
	switch {
	case s.list != nil:
		s.st.Phase = "sites"
	case s.snap != nil:
		s.st.Phase = "ready"
	default:
		s.st.Phase, s.st.SignedIn, s.src = "start", false, nil
	}
}

// run gör något i bakgrunden, en sak i taget. step visar hur långt det kommit;
// finish sparar resultatet, om ingen hann avbryta.
func (s *session) run(phase, msg string, work func(ctx context.Context, step func(func())) (finish func(), err error)) {
	s.stop()
	ctx, cancel := context.WithCancel(context.Background())
	var id int
	s.set(func() {
		id, s.cancel = s.job, cancel
		s.st.Phase, s.st.Message, s.st.Error, s.st.Done, s.st.Total, s.st.Code = phase, msg, "", 0, 0, nil
		s.st.Busy = phase == "ready"
	})
	current := func(f func()) {
		s.set(func() {
			if s.job == id {
				f()
			}
		})
	}
	go func() {
		defer cancel()
		finish, err := work(ctx, current)
		current(func() {
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				s.back(friendly(err))
				return
			}
			finish()
		})
	}()
}

func (s *session) login(tenant, client string) error {
	if clientOr(client) == "" {
		return errors.New("skriv program-id för din appregistrering under Fler val")
	}
	if client != "" && client != defaultClient && tenant == "" {
		return errors.New("med en egen app behövs även organisationen")
	}
	src, err := s.connect(tenant, clientOr(client))
	if err != nil {
		return errors.New("organisationen ser inte rätt ut. Skriv till exempel contoso.onmicrosoft.com")
	}
	if c := (config{Tenant: tenant, Client: client}); c != loadConfig() {
		saveConfig(c)
	}
	s.set(func() {
		s.src, s.people, s.list, s.snap = src, nil, nil, nil
		s.demo = false
		s.st.Tenant, s.st.Client = tenant, client
		s.st.Sites, s.st.Missing = []siteItem{}, []string{}
	})
	s.run("login", "", func(ctx context.Context, step func(func())) (func(), error) {
		me, err := src.Me(ctx)
		if err != nil {
			return nil, err
		}
		step(func() {
			s.st.SignedIn, s.st.Name, s.st.UPN = true, me.Name, me.UPN
			s.st.Phase, s.st.Message, s.st.Code = "working", "Läser användare och grupper", nil
		})
		people, err := src.People(ctx)
		if err != nil {
			return nil, err
		}
		step(func() { s.st.Message, s.st.Org = "Letar upp webbplatser", people.Tenant })
		list, err := src.Sites(ctx, people)
		if err != nil {
			return nil, err
		}
		return func() {
			s.people, s.fresh, s.list = people, true, list
			s.st.Phase, s.st.Message = "sites", ""
			s.st.Missing = sv.Missing(&snapshot.Snapshot{Skipped: list.Missing})
			s.mark()
		}, nil
	})
	return nil
}

// base är en kopia av användare och grupper, med varje webbplats markerad som
// inte vald. Det som sedan läses tas bort ur den listan.
func base(people *snapshot.Snapshot, list *collect.SiteList) (*snapshot.Snapshot, error) {
	b, err := reparse(people)
	if err != nil {
		return nil, err
	}
	b.Skipped = append([]snapshot.Skipped{}, list.Missing...)
	for _, x := range list.Sites {
		b.Skipped = append(b.Skipped, snapshot.Skipped{Name: x.Name, Site: x.URL, Reason: snapshot.SkipNotSelected})
	}
	return b, nil
}

func (s *session) read(sites []string, azure bool) error {
	s.mu.Lock()
	src, list := s.src, s.list
	known := map[string]bool{}
	for _, x := range s.st.Sites {
		known[x.URL] = true
	}
	s.mu.Unlock()
	if src == nil || list == nil {
		return errors.New("logga in först")
	}
	if len(sites) == 0 && !azure {
		return errors.New("välj minst en webbplats")
	}
	for _, x := range sites {
		if !known[x] {
			return fmt.Errorf("okänd webbplats %q", x)
		}
	}
	s.collect("working", sites, azure, "", nil)
	return nil
}

// refresh läser om samma webbplatser medan det gamla visas. Med key svarar den
// också på om just den åtkomsten är borta. Allt läses om, inte bara en
// webbplats: en ändring i en grupp kan ha stängt något helt annat.
func (s *session) refresh(key, place string) error {
	s.mu.Lock()
	ready := s.src != nil && s.list != nil && s.snap != nil && s.st.Phase == "ready"
	busy, old, sites, azure := s.st.Busy, s.snap, s.picked, s.azure
	s.mu.Unlock()
	switch {
	case !ready:
		return errors.New("logga in för att läsa om")
	case busy:
		return errors.New("läser redan om")
	}
	if key == "" {
		s.collect("ready", sites, azure, place, nil)
		return nil
	}
	f := engine.Find(old, key)
	if f == nil {
		return errors.New("åtkomsten finns inte längre i listan")
	}
	s.collect("ready", sites, azure, "", func(now *snapshot.Snapshot) *checked {
		return &checked{Key: key, Title: sv.ReviewTitle(old, f), Result: engine.Check(old, now, f)}
	})
	return nil
}

// collect läser webbplatserna i bakgrunden och visar dem. check, om den finns,
// jämför det nya med det gamla. Det som har försvunnit skrivs i historiken;
// place är resursen som visas, se changes.
func (s *session) collect(phase string, sites []string, azure bool, place string, check func(*snapshot.Snapshot) *checked) {
	s.mu.Lock()
	src, people, list, fresh, old := s.src, s.people, s.list, s.fresh && phase != "ready", s.snap
	s.mu.Unlock()
	s.run(phase, "Läser användare och grupper", func(ctx context.Context, step func(func())) (func(), error) {
		var err error
		if !fresh { // någon kan ha ändrat något sedan förra gången
			if people, err = src.People(ctx); err != nil {
				return nil, err
			}
			if list, err = src.Sites(ctx, people); err != nil {
				return nil, err
			}
		}
		next, err := base(people, list)
		if err != nil {
			return nil, err
		}
		names := map[string]string{}
		for _, x := range list.Sites {
			names[x.URL] = x.Name
		}
		if len(sites) > 0 {
			err = src.Read(ctx, next, sites, func(done, total int, site string) {
				name := names[site]
				if name == "" {
					name = site
				}
				step(func() { s.st.Message, s.st.Done, s.st.Total = "Läser "+name, done, total })
			})
			if err != nil {
				return nil, err
			}
		}
		if azure {
			step(func() { s.st.Message, s.st.Done, s.st.Total = "Läser roller i Azure", 0, 0 })
			if err := src.Azure(ctx, next); err != nil {
				if ctx.Err() != nil {
					return nil, err
				}
				fmt.Fprintln(os.Stderr, err)
				next.Skipped = append(next.Skipped, snapshot.Skipped{Name: "Azure", Reason: snapshot.SkipError})
			}
		}
		if next, err = reparse(next); err != nil {
			return nil, err
		}
		var answer *checked
		if check != nil {
			answer = check(next)
		}
		var events []history.Entry
		if old != nil {
			events = changes(old, next, place)
		}
		return func() {
			s.people, s.list, s.fresh = people, list, false
			s.picked, s.azure = sites, azure
			s.st.Azure = azure
			s.st.Missing = sv.Missing(&snapshot.Snapshot{Skipped: list.Missing})
			s.show(next)
			if answer != nil {
				answer.Loaded = s.st.Loaded
				s.st.Check = answer
			}
			if err := s.log(next.Tenant, events...); err != nil {
				fmt.Fprintln(os.Stderr, err)
				s.st.Error = "Historiken gick inte att spara: " + err.Error()
			}
		}, nil
	})
}

// open läser webbplatsen som en inklistrad länk pekar på, om den inte redan
// är läst, och ger resursens id.
func (s *session) open(ctx context.Context, link string) (string, error) {
	s.load.Lock()
	defer s.load.Unlock()
	s.mu.Lock()
	src, people, list, snap, job, busy := s.src, s.people, s.list, s.snap, s.job, s.st.Busy
	s.mu.Unlock()
	if busy {
		return "", errors.New("läser om just nu. Försök igen när det är klart")
	}
	if src == nil || list == nil {
		return "", errors.New("logga in först")
	}
	p, err := src.Resolve(ctx, link)
	if err != nil {
		return "", err
	}
	if snap == nil || find(snap, p.Site) == "" {
		// Läs in i en kopia; den som tittar under tiden ser den gamla.
		var next *snapshot.Snapshot
		if snap == nil {
			next, err = base(people, list)
		} else {
			next, err = reparse(snap)
		}
		if err != nil {
			return "", err
		}
		if err := src.Read(ctx, next, []string{p.Site}, nil); err != nil {
			return "", err
		}
		if next, err = reparse(next); err != nil {
			return "", fmt.Errorf("webbplatsen blev felaktigt inläst: %w", err)
		}
		if find(next, p.Site) == "" {
			return "", fmt.Errorf("kunde inte läsa %s. Kontot behöver vara administratör för webbplatsen", p.Site)
		}
		snap = next
	}
	id := find(snap, p.Resource)
	if id == "" {
		return "", fmt.Errorf("hittar inte %s i webbplatsen. Sidor, listor och systembibliotek visas inte", p.Resource)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != job {
		return "", errors.New("avbrutet")
	}
	if snap != s.snap {
		if s.snap == nil {
			s.picked, s.azure = nil, false
		}
		s.picked = append(append([]string{}, s.picked...), p.Site)
		s.show(snap)
	} else {
		s.st.Phase = "ready"
	}
	s.fresh = false
	s.ver++
	return id, nil
}

// friendly gör om de vanligaste felen till något man kan göra något åt.
func friendly(err error) string {
	t := err.Error()
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(t, p) {
				return true
			}
		}
		return false
	}
	switch {
	case errors.Is(err, context.Canceled):
		return ""
	case has("AADSTS65001", "AADSTS90094", "AADSTS650", "consent_required", "access_denied"):
		return "Appen är inte godkänd i organisationen. En administratör behöver godkänna den en gång, se nedan."
	case has("AADSTS50020", "AADSTS90072", "AADSTS50177"):
		return "Kontot hör inte till den organisation du skrev. Välj ett annat konto, eller ändra organisationen under Fler val."
	case has("AADSTS90002", "AADSTS900023", "unable to resolve an endpoint"):
		return "Organisationen hittades inte. Kontrollera stavningen under Fler val."
	case has("AADSTS530", "AADSTS53003"):
		return "Organisationens säkerhetsregler stoppade inloggningen. Fråga IT."
	case has("no such host", "dial tcp", "connection refused", "Client.Timeout"):
		return "Ingen kontakt med Microsoft. Kontrollera internetanslutningen och försök igen."
	}
	if len(t) > 400 {
		t = t[:400] + " …"
	}
	return strings.ToValidUTF8(t, "")
}
