package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"

	"github.com/Idris1980/whyaccess/internal/collect"
	"github.com/Idris1980/whyaccess/internal/snapshot"
	"github.com/Idris1980/whyaccess/internal/web"
)

// config är det start kommer ihåg mellan gångerna.
type config struct {
	Tenant string `json:"tenant"`
	Client string `json:"client"`
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "whyaccess", "config.json"), nil
}

func loadConfig() config {
	var c config
	if p, err := configPath(); err == nil {
		if data, err := os.ReadFile(p); err == nil {
			json.Unmarshal(data, &c)
		}
	}
	return c
}

func saveConfig(c config) (string, error) {
	p, err := configPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", err
	}
	data, _ := json.MarshalIndent(c, "", "  ")
	return p, os.WriteFile(p, append(data, '\n'), 0o600)
}

// runStart är det som händer när man bara kör whyaccess: logga in, läsa
// Entra och öppna webbsidan, där man klistrar in länken man undrar över.
// bare betyder att programmet startades utan argument, t.ex. med dubbelklick;
// då väntar det på Enter vid fel så att fönstret inte stängs direkt.
func runStart(args []string, bare bool) int {
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, err)
		if bare {
			fmt.Fprintln(os.Stderr, "\nTryck Enter för att stänga.")
			bufio.NewReader(os.Stdin).ReadString('\n')
		}
		return 1
	}

	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	tenant := fs.String("tenant", "", "domän eller katalog-id (sparas till nästa gång)")
	client := fs.String("client", "", "program-id för appregistreringen (sparas till nästa gång)")
	device := fs.Bool("device", false, "logga in med kod")
	azure := fs.Bool("azure", false, "läs även rollerna i Azure")
	port := fs.Int("port", 0, "port (standard: valfri ledig)")
	noOpen := fs.Bool("no-open", false, "öppna inte webbläsaren")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	c := loadConfig()
	changed := false
	if *tenant != "" && *tenant != c.Tenant {
		c.Tenant, changed = *tenant, true
	}
	if *client != "" && *client != c.Client {
		c.Client, changed = *client, true
	}
	in := bufio.NewReader(os.Stdin)
	ask := func(q string) string {
		fmt.Fprint(os.Stderr, q)
		line, _ := in.ReadString('\n')
		return strings.TrimSpace(line)
	}
	// Med den gemensamma appen behövs inga frågor: man loggar in i den
	// organisation kontot hör till. Annars frågar programmet första gången.
	tenantID, clientID := c.Tenant, c.Client
	if clientID == "" && defaultClient != "" {
		clientID = defaultClient
	}
	if clientID != defaultClient || defaultClient == "" {
		if c.Tenant == "" || c.Client == "" {
			fmt.Fprintln(os.Stderr, "Första gången behöver whyaccess veta vilken miljö det gäller.")
		}
		if c.Tenant == "" {
			c.Tenant, changed = ask("Domän (t.ex. contoso.onmicrosoft.com) eller katalog-id: "), true
		}
		if c.Client == "" {
			c.Client, changed = ask("Program-id för appregistreringen: "), true
		}
		if c.Tenant == "" || c.Client == "" {
			return fail(errors.New("både miljö och program-id behövs"))
		}
		tenantID, clientID = c.Tenant, c.Client
	}
	if changed {
		if p, err := saveConfig(c); err == nil {
			fmt.Fprintf(os.Stderr, "Sparat i %s (byt med -tenant och -client).\n", p)
		}
	}

	cred, err := newCredential(tenantID, clientID, *device)
	if err != nil {
		return fail(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	fmt.Fprintln(os.Stderr, "Loggar in och läser användare och grupper (inget ändras) …")
	s, err := collect.Entra(ctx, cred, os.Stderr)
	if err != nil {
		return fail(err)
	}
	// Vem som lade till medlemmar i grupper: snabba läsningar, och går de
	// inte att göra hoppas de över. Delningar (Purview) kräver en sökning
	// och görs bara med collect -audit.
	collect.Audit(ctx, cred, s, collect.AuditOptions{}, os.Stderr)
	if *azure {
		fmt.Fprintln(os.Stderr, "Azure:")
		if err := collect.Azure(ctx, cred, s, collect.AzureOptions{}, os.Stderr); err != nil {
			return fail(err)
		}
	}
	if s.Resources == nil {
		s.Resources = []snapshot.Resource{}
	}
	if s.Links == nil {
		s.Links = []snapshot.Link{}
	}
	l, err := newLive(s, cred)
	if err != nil {
		return fail(err)
	}
	fmt.Fprintln(os.Stderr, "Klart. Klistra in en länk på webbsidan för att se vem som kommer åt och varför.")
	return serveSource(web.Source{Get: l.get, Open: l.open}, *port, !*noOpen)
}

// live är ögonblicksbilden som växer när man klistrar in länkar: varje
// webbplats läses första gången något i den efterfrågas.
type live struct {
	cred azcore.TokenCredential

	mu sync.RWMutex
	s  *snapshot.Snapshot

	load  sync.Mutex // en webbplats i taget
	sites map[string]bool
}

func newLive(s *snapshot.Snapshot, cred azcore.TokenCredential) (*live, error) {
	checked, err := reparse(s)
	if err != nil {
		return nil, err
	}
	return &live{cred: cred, s: checked, sites: map[string]bool{}}, nil
}

// reparse gör en kontrollerad kopia, med uppslagen byggda.
func reparse(s *snapshot.Snapshot) (*snapshot.Snapshot, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return snapshot.Parse(data)
}

func (l *live) get() *snapshot.Snapshot {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.s
}

func (l *live) open(ctx context.Context, link string) (string, error) {
	p, err := collect.ResolveLink(ctx, l.cred, link)
	if err != nil {
		return "", err
	}
	l.load.Lock()
	defer l.load.Unlock()
	key := strings.ToLower(p.Site)
	if !l.sites[key] {
		fmt.Fprintf(os.Stderr, "Läser webbplatsen %s …\n", p.Site)
		// Läs in i en kopia; den som tittar på sidan under tiden ser den gamla.
		next, err := reparse(l.get())
		if err != nil {
			return "", err
		}
		if err := collect.SharePoint(ctx, l.cred, next, collect.SharePointOptions{Sites: []string{p.Site}}, os.Stderr); err != nil {
			return "", err
		}
		if next, err = reparse(next); err != nil {
			return "", fmt.Errorf("webbplatsen blev felaktigt inläst: %w", err)
		}
		if find(next, p.Site) == "" {
			return "", fmt.Errorf("kunde inte läsa webbplatsen %s – kontot behöver vara administratör för den (se fönstret där whyaccess körs)", p.Site)
		}
		l.mu.Lock()
		l.s = next
		l.mu.Unlock()
		l.sites[key] = true
	}
	id := find(l.get(), p.Resource)
	if id == "" {
		return "", fmt.Errorf("hittar inte %s i webbplatsen – sidor, listor och systembibliotek visas inte", p.Resource)
	}
	return id, nil
}

// find ger id:t för resursen med den adressen, oavsett stora och små bokstäver.
func find(s *snapshot.Snapshot, addr string) string {
	addr = strings.TrimRight(addr, "/")
	for _, r := range s.Resources {
		if strings.EqualFold(r.ID, addr) {
			return r.ID
		}
	}
	return ""
}
