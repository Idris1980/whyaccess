package collect

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// Account är den som är inloggad.
type Account struct {
	ID   string `json:"id"`
	Name string `json:"displayName"`
	UPN  string `json:"userPrincipalName"`
}

// Me loggar in, om det inte redan är gjort, och ger kontot.
func Me(ctx context.Context, cred azcore.TokenCredential) (Account, error) {
	var a Account
	err := newGraph(cred).get(ctx, graphBase+"/me?$select=id,displayName,userPrincipalName", &a)
	return a, err
}

// SiteRef är en webbplats som går att läsa.
type SiteRef struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// SiteList är webbplatserna kontot ser, och de som finns men inte syns.
type SiteList struct {
	Sites   []SiteRef
	Missing []snapshot.Skipped
}

// FindSites listar webbplatserna. Sökningen i Graph visar bara det kontot
// kommer åt och säger inte om något saknas. Därför jämförs den med
// organisationens Microsoft 365-grupper, som alla har en egen webbplats.
// Webbplatser utan grupp, t.ex. för privata kanaler, kan inte upptäckas så.
func FindSites(ctx context.Context, cred azcore.TokenCredential, s *snapshot.Snapshot) (*SiteList, error) {
	g := newGraph(cred)
	type gSite struct {
		WebURL      string `json:"webUrl"`
		DisplayName string `json:"displayName"`
	}
	var root gSite
	if err := g.get(ctx, graphBase+"/sites/root?$select=webUrl", &root); err != nil {
		return nil, fmt.Errorf("hittar inte SharePoint: %w", err)
	}
	u, err := url.Parse(root.WebURL)
	if err != nil {
		return nil, err
	}
	found, err := getAll[gSite](ctx, g, graphBase+"/sites?search=*&$select=webUrl,displayName&$top=200")
	if err != nil {
		return nil, fmt.Errorf("kunde inte lista webbplatser: %w", err)
	}
	l := &SiteList{}
	seen := map[string]bool{}
	add := func(x gSite) {
		addr := strings.TrimRight(x.WebURL, "/")
		if fu, err := url.Parse(addr); err != nil || fu.Host != u.Host || seen[siteKey(addr)] {
			return
		}
		seen[siteKey(addr)] = true
		name := x.DisplayName
		if name == "" {
			name = siteName(addr)
		}
		l.Sites = append(l.Sites, SiteRef{Name: name, URL: addr})
	}
	for _, f := range found {
		add(f)
	}

	var groups []snapshot.Group
	for _, gr := range s.Groups {
		if gr.Kind == snapshot.KindM365 && !strings.HasSuffix(gr.ID, "_o") {
			groups = append(groups, gr)
		}
	}
	sites, errs := make([]gSite, len(groups)), make([]error, len(groups))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6)
	for i, gr := range groups {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			errs[i] = g.get(ctx, graphBase+"/groups/"+gr.ID+"/sites/root?$select=webUrl,displayName", &sites[i])
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for i, gr := range groups {
		if errs[i] == nil {
			add(sites[i])
			continue
		}
		l.Missing = append(l.Missing, snapshot.Skipped{Name: gr.Name, Reason: groupReason(errs[i])})
	}
	sort.Slice(l.Sites, func(i, j int) bool { return strings.ToLower(l.Sites[i].URL) < strings.ToLower(l.Sites[j].URL) })
	return l, nil
}

func groupReason(err error) snapshot.SkipReason {
	var he *httpError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusForbidden, http.StatusUnauthorized:
			return snapshot.SkipNoAccess
		case http.StatusNotFound:
			return snapshot.SkipNoSite
		}
	}
	return snapshot.SkipError
}

func siteKey(addr string) string { return strings.ToLower(unescape(strings.TrimRight(addr, "/"))) }

// siteName är sista delen av adressen, när webbplatsen inte har något namn.
func siteName(addr string) string {
	addr = unescape(strings.TrimRight(addr, "/"))
	return addr[strings.LastIndex(addr, "/")+1:]
}

// SetSkipped sparar varför en webbplats inte är helt kontrollerad. Tom
// anledning betyder att den nu är läst.
func SetSkipped(s *snapshot.Snapshot, name, addr string, reason snapshot.SkipReason) {
	var kept []snapshot.Skipped
	for _, k := range s.Skipped {
		if k.Site == "" || siteKey(k.Site) != siteKey(addr) {
			kept = append(kept, k)
		} else if name == "" {
			name = k.Name
		}
	}
	if reason != "" {
		if name == "" {
			name = siteName(addr)
		}
		kept = append(kept, snapshot.Skipped{Name: name, Site: addr, Reason: reason})
	}
	s.Skipped = kept
}

// hasFull säger om kontot har full behörighet någonstans på webbplatsen,
// enligt det som nyss lästes in.
func hasFull(s *snapshot.Snapshot, user, siteURL string) bool {
	members := map[string][]string{}
	for _, g := range s.Groups {
		members[g.ID] = g.Members
	}
	seen := map[string]bool{}
	var in func(id string) bool
	in = func(id string) bool {
		if id == user {
			return true
		}
		if seen[id] {
			return false
		}
		seen[id] = true
		for _, m := range members[id] {
			if in(m) {
				return true
			}
		}
		return false
	}
	for _, r := range s.Resources {
		if r.ID != siteURL && r.Parent != siteURL {
			continue
		}
		for _, g := range r.Grants {
			clear(seen)
			if g.Role == snapshot.RoleFull && in(g.Principal) {
				return true
			}
		}
	}
	return false
}
