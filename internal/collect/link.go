package collect

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
)

// Place är det en inklistrad länk pekar på: webbplatsen den ligger i och
// resursens id så som det står i ögonblicksbilden.
type Place struct {
	Site     string
	Resource string
}

// ResolveLink tar reda på vilken webbplats och vilken fil, mapp eller vilket
// bibliotek en länk pekar på. Länken kan vara adressen i webbläsaren, en
// delningslänk eller länken från "Kopiera länk". Bara läsningar.
func ResolveLink(ctx context.Context, cred azcore.TokenCredential, link string) (Place, error) {
	link = strings.TrimSpace(link)
	u, err := url.Parse(link)
	if err != nil || u.Host == "" || !strings.HasSuffix(strings.ToLower(u.Host), ".sharepoint.com") {
		return Place{}, errors.New("det ser inte ut som en länk till SharePoint")
	}
	g := newGraph(cred)

	// Graph kan slå upp de flesta länkar direkt, även delningslänkar.
	if p, err := viaShares(ctx, g, link); err == nil {
		return p, nil
	}

	// Annars: läs ut sökvägen ur adressen och leta upp webbplatsen.
	path := pathOf(u)
	site, err := findSite(ctx, g, u.Scheme+"://"+u.Host, path)
	if err != nil {
		return Place{}, err
	}
	return Place{Site: site, Resource: strings.TrimRight(u.Scheme+"://"+u.Host+path, "/")}, nil
}

// viaShares slår upp länken med Graphs /shares.
func viaShares(ctx context.Context, g *api, link string) (Place, error) {
	token := "u!" + strings.TrimRight(base64.URLEncoding.EncodeToString([]byte(link)), "=")
	var item struct {
		Name            string    `json:"name"`
		Root            *struct{} `json:"root"`
		ParentReference struct {
			DriveID string `json:"driveId"`
			SiteID  string `json:"siteId"`
			Path    string `json:"path"`
		} `json:"parentReference"`
	}
	if err := g.get(ctx, graphBase+"/shares/"+token+"/driveItem?$select=name,root,parentReference", &item); err != nil {
		return Place{}, err
	}
	var drive, site struct {
		WebURL string `json:"webUrl"`
	}
	if err := g.get(ctx, graphBase+"/drives/"+item.ParentReference.DriveID+"?$select=webUrl", &drive); err != nil {
		return Place{}, err
	}
	if err := g.get(ctx, graphBase+"/sites/"+item.ParentReference.SiteID+"?$select=webUrl", &site); err != nil {
		return Place{}, err
	}
	lib := unescape(drive.WebURL)
	id := lib
	if item.Root == nil {
		// path är "/drives/{id}/root:" eller "/drives/{id}/root:/Mapp/Undermapp".
		rel := ""
		if i := strings.Index(item.ParentReference.Path, "root:"); i >= 0 {
			rel = unescape(item.ParentReference.Path[i+len("root:"):])
		}
		id = lib + rel + "/" + item.Name
	}
	return Place{Site: strings.TrimRight(site.WebURL, "/"), Resource: id}, nil
}

// pathOf ger sökvägen en adress i webbläsaren visar, utan sidor som
// Forms/AllItems.aspx. Mappvyer har mappen i ?id=.
func pathOf(u *url.URL) string {
	if id := u.Query().Get("id"); strings.HasPrefix(id, "/") {
		return id
	}
	p := u.Path
	for _, cut := range []string{"/Forms/", "/_layouts/", "/SitePages/"} {
		if i := strings.Index(p, cut); i >= 0 {
			p = p[:i]
		}
	}
	return strings.TrimRight(p, "/")
}

// findSite letar upp webbplatsen som sökvägen ligger i, från den längsta
// delen av sökvägen och bakåt (så att även underwebbplatser hittas).
func findSite(ctx context.Context, g *api, origin, path string) (string, error) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for n := len(parts); n >= 0; n-- {
		p := "/" + strings.Join(parts[:n], "/")
		if n == 0 {
			p = ""
		}
		var site struct {
			WebURL string `json:"webUrl"`
		}
		host := strings.TrimPrefix(origin, "https://")
		ref := graphBase + "/sites/" + host
		if p != "" {
			ref += ":" + (&url.URL{Path: p}).EscapedPath()
		}
		if err := g.get(ctx, ref+"?$select=webUrl", &site); err == nil {
			return strings.TrimRight(site.WebURL, "/"), nil
		}
	}
	return "", fmt.Errorf("hittar ingen webbplats för %s%s", origin, path)
}

func unescape(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}
