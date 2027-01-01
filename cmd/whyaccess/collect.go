package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"

	"github.com/Idris1980/whyaccess/internal/collect"
	"github.com/Idris1980/whyaccess/internal/snapshot"
)

func runCollect(args []string) int {
	fs := flag.NewFlagSet("collect", flag.ContinueOnError)
	tenant := fs.String("tenant", "", "domän eller katalog-id (behövs inte med den gemensamma appen)")
	client := fs.String("client", defaultClient, "program-id för appregistreringen")
	out := fs.String("out", "snapshot.json", "fil att spara i")
	device := fs.Bool("device", false, "logga in med kod")
	noSP := fs.Bool("no-sharepoint", false, "läs bara Entra")
	rawPath := fs.String("raw", "", "spara Graphs råa behörighetssvar i den här filen (felsökning)")
	rest := fs.Bool("rest", false, "läs SharePoint-behörigheter med SharePoints eget gränssnitt (kräver AllSites.FullControl)")
	var sites, subs siteList
	fs.Var(&sites, "site", "webbplats att läsa (kan anges flera gånger)")
	azure := fs.Bool("azure", false, "läs även rolltilldelningar i Azure")
	audit := fs.Bool("audit", false, "läs även granskningsloggarna: vem som delade, lade till i grupper och gav roller")
	auditWait := fs.Duration("audit-wait", 20*time.Minute, "hur länge sökningen i granskningsloggen får ta")
	auditQuery := fs.String("audit-query", "", "hämta en sökning i granskningsloggen som redan är startad (id)")
	fs.Var(&subs, "subscription", "Azure-prenumeration att läsa, id eller namn (kan anges flera gånger; betyder -azure)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *client == "" || (*tenant == "" && *client != defaultClient) {
		usage(os.Stderr)
		return 2
	}

	cred, err := newCredential(*tenant, *client, *device, func(url, code string) {
		fmt.Fprintf(os.Stderr, "Gå till %s och skriv koden %s\n", url, code)
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if len(subs) > 0 {
		*azure = true
	}
	if *auditQuery != "" {
		*audit = true
	}
	fmt.Fprintln(os.Stderr, "Läser från Microsoft 365 (inget ändras) …")
	s, err := collect.Entra(ctx, cred, os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !*noSP {
		fmt.Fprintln(os.Stderr, "SharePoint:")
		opts := collect.SharePointOptions{Sites: sites, REST: *rest}
		s.Partial = len(sites) > 0
		if *rawPath != "" {
			f, err := os.Create(*rawPath)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			defer f.Close()
			opts.Raw = f
		}
		if err := collect.SharePoint(ctx, cred, s, opts, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	if *azure {
		fmt.Fprintln(os.Stderr, "Azure:")
		if err := collect.Azure(ctx, cred, s, collect.AzureOptions{Subscriptions: subs, Audit: *audit}, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	pending := ""
	if *audit {
		fmt.Fprintln(os.Stderr, "Granskningsloggar:")
		opts := collect.AuditOptions{SharePoint: !*noSP, Wait: *auditWait, Query: *auditQuery}
		id, err := collect.Audit(ctx, cred, s, opts, os.Stderr)
		switch {
		case errors.Is(err, collect.ErrAuditPending):
			pending = id
		case err != nil:
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	if s.Resources == nil {
		s.Resources = []snapshot.Resource{}
	}
	if s.Links == nil {
		s.Links = []snapshot.Link{}
	}

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	// Kontrollera att det vi sparar går att läsa tillbaka.
	if _, err := snapshot.Parse(data); err != nil {
		fmt.Fprintln(os.Stderr, "ögonblicksbilden blev felaktig:", err)
		return 1
	}
	if err := os.WriteFile(*out, append(data, '\n'), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "Klart: %s sparad i %s\n", s.Tenant, *out)
	fmt.Fprintln(os.Stderr, "Filen innehåller uppgifter om riktiga personer – dela den inte och lägg den inte i git.")
	if pending != "" {
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "Sökningen i granskningsloggen var inte klar, så vem som delade saknas i filen.")
		fmt.Fprintln(os.Stderr, "Kör samma kommando igen om en stund med det här tillagt (ingen ny sökning startas):")
		fmt.Fprintln(os.Stderr, "  -audit-query "+pending)
	}
	return 0
}

// newCredential loggar in som en person, i webbläsaren eller med kod.
// Utan tenant loggar man in i den organisation kontot hör till; det kräver
// en app som är öppen för alla organisationer.
func newCredential(tenant, client string, device bool, showCode func(url, code string)) (azcore.TokenCredential, error) {
	if tenant == "" {
		tenant = "organizations"
	}
	if device {
		return azidentity.NewDeviceCodeCredential(&azidentity.DeviceCodeCredentialOptions{
			TenantID: tenant,
			ClientID: client,
			UserPrompt: func(_ context.Context, m azidentity.DeviceCodeMessage) error {
				showCode(m.VerificationURL, m.UserCode)
				return nil
			},
		})
	}
	return azidentity.NewInteractiveBrowserCredential(&azidentity.InteractiveBrowserCredentialOptions{
		TenantID:    tenant,
		ClientID:    client,
		RedirectURL: "http://localhost",
	})
}

// siteList låter -site anges flera gånger.
type siteList []string

func (l *siteList) String() string { return strings.Join(*l, ",") }

func (l *siteList) Set(v string) error {
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			*l = append(*l, s)
		}
	}
	return nil
}
