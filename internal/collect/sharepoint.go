package collect

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// SharePointOptions styr vilka webbplatser som läses.
type SharePointOptions struct {
	// Sites är adresser till webbplatser. Tom betyder alla som kontot ser.
	Sites []string
	// REST läser behörigheterna med SharePoints eget gränssnitt. Det kräver
	// AllSites.FullControl. Standard är Graph, som klarar sig med läsbehörighet.
	REST bool
	// Raw får Graphs råa behörighetssvar (för felsökning), om den inte är nil.
	Raw io.Writer
	// Progress får veta vilken webbplats som läses, om den inte är nil.
	Progress func(done, total int, site string)
}

type spMember struct {
	ID            int    `json:"Id"`
	Title         string `json:"Title"`
	LoginName     string `json:"LoginName"`
	PrincipalType int    `json:"PrincipalType"`
}

type spRoleDef struct {
	Name         string `json:"Name"`
	RoleTypeKind int    `json:"RoleTypeKind"`
}

type spRoleAssignment struct {
	Member   spMember    `json:"Member"`
	Bindings []spRoleDef `json:"RoleDefinitionBindings"`
}

type spSiteGroup struct {
	ID    int        `json:"Id"`
	Title string     `json:"Title"`
	Users []spMember `json:"Users"`
}

type spList struct {
	ID         string `json:"Id"`
	Title      string `json:"Title"`
	Unique     bool   `json:"HasUniqueRoleAssignments"`
	RootFolder struct {
		ServerRelativeURL string `json:"ServerRelativeUrl"`
	} `json:"RootFolder"`
}

type spItem struct {
	ID      int    `json:"Id"`
	FileRef string `json:"FileRef"`
	Leaf    string `json:"FileLeafRef"`
	FSType  int    `json:"FSObjType"`
	Unique  bool   `json:"HasUniqueRoleAssignments"`
}

const (
	spPrincipalUser            = 1
	spPrincipalSecurityGroup   = 4
	spPrincipalSharePointGroup = 8
)

type spBuilder struct {
	s       *snapshot.Snapshot
	graph   *api
	sp      *api
	origin  string
	log     io.Writer
	userUPN map[string]string // gemener UPN → användar-id
	userIDs map[string]bool
	entraGr map[string]bool
	owners  map[string]bool // M365-grupper vars ägargrupp redan skapats
	warned  map[string]bool
	admins  []string // webbplatsens administratörer; de kommer åt allt på webbplatsen
	raw     io.Writer

	// per webbplats
	siteID     string
	siteGroups map[int]spSiteGroup
}

// SharePoint läser webbplatser, bibliotek, mappar och filer med egna
// behörigheter samt delningslänkar, och lägger till dem i ögonblicksbilden.
// s måste redan innehålla användare och grupper från Entra.
func SharePoint(ctx context.Context, cred azcore.TokenCredential, s *snapshot.Snapshot, opts SharePointOptions, log io.Writer) error {
	g := newGraph(cred)
	var root struct {
		WebURL string `json:"webUrl"`
	}
	if err := g.get(ctx, graphBase+"/sites/root?$select=webUrl", &root); err != nil {
		return fmt.Errorf("hittar inte SharePoint: %w", err)
	}
	u, err := url.Parse(root.WebURL)
	if err != nil {
		return err
	}
	origin := u.Scheme + "://" + u.Host

	b := &spBuilder{
		s: s, graph: g, sp: newSharePoint(cred, origin), origin: origin, log: log,
		userUPN: map[string]string{}, userIDs: map[string]bool{}, entraGr: map[string]bool{}, owners: map[string]bool{}, warned: map[string]bool{}, raw: opts.Raw,
	}
	for _, usr := range s.Users {
		b.userUPN[strings.ToLower(usr.UPN)] = usr.ID
		b.userIDs[usr.ID] = true
	}
	for _, gr := range s.Groups {
		// Ägargrupper från en webbplats som redan är läst ska inte läggas till igen.
		if strings.HasSuffix(gr.ID, "_o") {
			b.owners[strings.TrimSuffix(gr.ID, "_o")] = true
			continue
		}
		b.entraGr[gr.ID] = true
	}

	sites := opts.Sites
	if len(sites) == 0 {
		found, err := FindSites(ctx, cred, s)
		if err != nil {
			return err
		}
		for _, f := range found.Sites {
			sites = append(sites, f.URL)
		}
		s.Skipped = append(s.Skipped, found.Missing...)
	}
	me, err := Me(ctx, cred)
	if err != nil {
		return err
	}
	fmt.Fprintf(log, "  %d webbplatser att läsa\n", len(sites))

	read := 0
	for i, site := range sites {
		if opts.Progress != nil {
			opts.Progress(i, len(sites), site)
		}
		// Om en webbplats misslyckas tas allt den hann lägga till bort igen.
		nRes, nGroups, nLinks := len(s.Resources), len(s.Groups), len(s.Links)
		var err error
		if opts.REST {
			err = b.site(ctx, strings.TrimRight(site, "/"))
		} else {
			err = b.siteGraph(ctx, strings.TrimRight(site, "/"))
		}
		if err != nil {
			s.Resources, s.Groups, s.Links = s.Resources[:nRes], s.Groups[:nGroups], s.Links[:nLinks]
			b.owners = map[string]bool{}
			for _, g := range s.Groups {
				if strings.HasSuffix(g.ID, "_o") {
					b.owners[strings.TrimSuffix(g.ID, "_o")] = true
				}
			}
		}
		var he *httpError
		switch {
		case err == nil:
			read++
			// Den som inte är ägare får bara se en del av behörigheterna, utan
			// att Graph säger till.
			if hasFull(s, me.ID, b.siteID) || b.siteAdmin(ctx, b.siteID) {
				SetSkipped(s, "", site, "")
			} else {
				SetSkipped(s, "", site, snapshot.SkipLimited)
				fmt.Fprintln(log, "    bara delvis läst: kontot är inte ägare, så behörigheter och länkar kan saknas")
			}
		case errors.As(err, &he) && (he.Status == http.StatusForbidden || he.Status == http.StatusUnauthorized):
			fmt.Fprintf(log, "  hoppar över %s: åtkomst nekad (%d) vid %s\n    SharePoint svarade: %s\n", site, he.Status, he.URL, he.Detail)
			SetSkipped(s, "", site, snapshot.SkipDenied)
		case errors.As(err, &he) && he.Status == http.StatusNotFound:
			fmt.Fprintf(log, "  hoppar över %s: hittades inte\n", site)
			SetSkipped(s, "", site, snapshot.SkipNotFound)
		case errors.As(err, &he):
			// T.ex. en låst webbplats. Resten ska ändå läsas.
			fmt.Fprintf(log, "  hoppar över %s: %v\n", site, err)
			SetSkipped(s, "", site, snapshot.SkipError)
		default:
			return fmt.Errorf("%s: %w", site, err)
		}
	}
	fmt.Fprintf(log, "  %d webbplatser lästa, %d resurser, %d delningslänkar\n", read, len(s.Resources), len(s.Links))
	return nil
}

// siteAdmin säger om kontot är administratör för webbplatsen. Går det inte att
// läsa räknas svaret som nej.
func (b *spBuilder) siteAdmin(ctx context.Context, siteURL string) bool {
	var me struct {
		IsSiteAdmin bool `json:"IsSiteAdmin"`
	}
	return b.sp.get(ctx, siteURL+"/_api/web/currentuser?$select=IsSiteAdmin", &me) == nil && me.IsSiteAdmin
}

func (b *spBuilder) site(ctx context.Context, siteURL string) error {
	fmt.Fprintf(b.log, "  läser %s\n", siteURL)
	var web struct {
		Title string `json:"Title"`
	}
	if err := b.sp.get(ctx, siteURL+"/_api/web?$select=Title", &web); err != nil {
		return err
	}
	b.siteID = siteURL

	groups, err := b.fetchSiteGroups(ctx, siteURL)
	if err != nil {
		return err
	}
	webRAs, err := b.roleAssignments(ctx, siteURL+"/_api/web/roleassignments")
	if err != nil {
		return err
	}
	admins, err := getAll[spMember](ctx, b.sp, siteURL+"/_api/web/siteusers?$filter=IsSiteAdmin%20eq%20true&$select=Id,Title,LoginName,PrincipalType")
	if err != nil {
		return err
	}
	lists, err := getAll[spList](ctx, b.sp, siteURL+"/_api/web/lists?$filter=BaseTemplate%20eq%20101%20and%20Hidden%20eq%20false&$select=Id,Title,HasUniqueRoleAssignments,RootFolder/ServerRelativeUrl&$expand=RootFolder")
	if err != nil {
		return err
	}

	b.s.Resources = append(b.s.Resources, snapshot.Resource{ID: siteURL, Name: web.Title, Kind: snapshot.KindSite})
	b.addSiteGroups(ctx, siteURL, groups)
	siteIdx := len(b.s.Resources) - 1
	grants := b.grants(ctx, siteURL, webRAs)
	b.admins = nil
	for _, a := range admins {
		if id, ok := b.principal(ctx, a); ok {
			b.admins = append(b.admins, id)
			grants = addGrant(grants, id, snapshot.RoleFull)
		}
	}
	b.s.Resources[siteIdx].Grants = grants
	b.s.Resources[siteIdx].UniquePermissions = true

	for _, l := range lists {
		if err := b.library(ctx, siteURL, l); err != nil {
			return err
		}
	}
	return nil
}

// fetchSiteGroups läser webbplatsens SharePoint-grupper med medlemmar.
// Det fungerar med ren läsbehörighet (AllSites.Read).
func (b *spBuilder) fetchSiteGroups(ctx context.Context, siteURL string) ([]spSiteGroup, error) {
	return getAll[spSiteGroup](ctx, b.sp, siteURL+"/_api/web/sitegroups?$select=Id,Title,Users/Id,Users/Title,Users/LoginName,Users/PrincipalType&$expand=Users")
}

// addSiteGroups lägger till webbplatsens grupper i ögonblicksbilden.
// Grupper för delningslänkar blir inga grupper; de blir länkar senare.
func (b *spBuilder) addSiteGroups(ctx context.Context, siteURL string, groups []spSiteGroup) {
	b.siteGroups = map[int]spSiteGroup{}
	for _, gr := range groups {
		b.siteGroups[gr.ID] = gr
	}
	for _, gr := range groups {
		if isSharingLinkGroup(gr.Title) {
			continue
		}
		sg := snapshot.Group{ID: b.spGroupID(gr.ID), Name: gr.Title, Kind: snapshot.KindSharePoint, Site: siteURL, Members: []string{}}
		for _, m := range gr.Users {
			if id, ok := b.principal(ctx, m); ok {
				sg.Members = appendUnique(sg.Members, id)
			}
		}
		b.s.Groups = append(b.s.Groups, sg)
	}
}

func (b *spBuilder) library(ctx context.Context, siteURL string, l spList) error {
	libID := b.origin + l.RootFolder.ServerRelativeURL
	lib := snapshot.Resource{ID: libID, Name: l.Title, Kind: snapshot.KindLibrary, Parent: siteURL, UniquePermissions: l.Unique}
	listAPI := fmt.Sprintf("%s/_api/web/lists(guid'%s')", siteURL, l.ID)
	if l.Unique {
		ras, err := b.roleAssignments(ctx, listAPI+"/roleassignments")
		if err != nil {
			return err
		}
		lib.Grants = b.withAdmins(b.grants(ctx, libID, ras))
	}
	b.s.Resources = append(b.s.Resources, lib)

	items, err := getAll[spItem](ctx, b.sp, listAPI+"/items?$select=Id,FileRef,FileLeafRef,FSObjType,HasUniqueRoleAssignments&$top=5000")
	if err != nil {
		return err
	}
	// Föräldrar före barn.
	sort.Slice(items, func(i, j int) bool {
		return strings.Count(items[i].FileRef, "/") < strings.Count(items[j].FileRef, "/")
	})
	known := map[string]bool{libID: true}
	for _, it := range items {
		id := b.origin + it.FileRef
		parent := b.origin + path.Dir(it.FileRef)
		if !known[parent] {
			parent = libID
		}
		kind := snapshot.KindFile
		if it.FSType == 1 {
			kind = snapshot.KindFolder
		}
		r := snapshot.Resource{ID: id, Name: it.Leaf, Kind: kind, Parent: parent, UniquePermissions: it.Unique}
		if it.Unique {
			ras, err := b.roleAssignments(ctx, listAPI+"/items("+strconv.Itoa(it.ID)+")/roleassignments")
			if err != nil {
				return err
			}
			r.Grants = b.withAdmins(b.grants(ctx, id, ras))
		}
		b.s.Resources = append(b.s.Resources, r)
		known[id] = true
	}
	return nil
}

// withAdmins lägger till webbplatsens administratörer, som SharePoint inte
// listar där arvet är brutet men som ändå kommer åt allt.
func (b *spBuilder) withAdmins(gs []snapshot.Grant) []snapshot.Grant {
	for _, id := range b.admins {
		gs = addGrant(gs, id, snapshot.RoleFull)
	}
	return gs
}

func (b *spBuilder) roleAssignments(ctx context.Context, url string) ([]spRoleAssignment, error) {
	return getAll[spRoleAssignment](ctx, b.sp, url+"?$expand=Member,RoleDefinitionBindings")
}

// grants gör om SharePoints rolltilldelningar till behörigheter. Grupper för
// delningslänkar blir länkar i stället.
func (b *spBuilder) grants(ctx context.Context, resourceID string, ras []spRoleAssignment) []snapshot.Grant {
	var out []snapshot.Grant
	for _, ra := range ras {
		role, ok := spRole(ra.Bindings)
		if !ok {
			continue
		}
		if ra.Member.PrincipalType == spPrincipalSharePointGroup && isSharingLinkGroup(ra.Member.Title) {
			b.sharingLink(ctx, resourceID, ra.Member, role)
			continue
		}
		if id, ok := b.principal(ctx, ra.Member); ok {
			out = addGrant(out, id, role)
		}
	}
	return out
}

func isSharingLinkGroup(title string) bool { return strings.HasPrefix(title, "SharingLinks.") }

// sharingLink gör om en SharingLinks-grupp till en länk. Gruppens namn är
// "SharingLinks.<objekt-id>.<sort>.<länk-id>".
func (b *spBuilder) sharingLink(ctx context.Context, resourceID string, m spMember, role snapshot.Role) {
	parts := strings.Split(m.Title, ".")
	kind := ""
	if len(parts) >= 3 {
		kind = parts[2]
	}
	l := snapshot.Link{ID: b.spGroupID(m.ID), Resource: resourceID, Role: role}
	switch {
	case strings.HasPrefix(kind, "Anonymous"):
		l.Scope = snapshot.ScopeAnyone
	case strings.HasPrefix(kind, "Organization"):
		l.Scope = snapshot.ScopeOrganization
	default:
		l.Scope = snapshot.ScopeUsers
		for _, u := range b.siteGroups[m.ID].Users {
			if id, ok := b.principal(ctx, u); ok {
				l.Recipients = appendUnique(l.Recipients, id)
			}
		}
		if len(l.Recipients) == 0 {
			return // länk som ingen har tagit emot än
		}
	}
	for i := range b.s.Links {
		if b.s.Links[i].ID == l.ID {
			if role.Rank() > b.s.Links[i].Role.Rank() {
				b.s.Links[i].Role = role
			}
			return
		}
	}
	b.s.Links = append(b.s.Links, l)
}

func (b *spBuilder) spGroupID(id int) string { return b.siteID + "#" + strconv.Itoa(id) }

// principal översätter en SharePoint-huvudman till ett id i ögonblicksbilden.
func (b *spBuilder) principal(ctx context.Context, m spMember) (string, bool) {
	if m.PrincipalType == spPrincipalSharePointGroup {
		if gr, ok := b.siteGroups[m.ID]; ok && !isSharingLinkGroup(gr.Title) {
			return b.spGroupID(m.ID), true
		}
		return "", false
	}
	login := strings.ToLower(m.LoginName)
	switch {
	case strings.HasPrefix(login, "i:0#.f|membership|"):
		id, ok := b.userUPN[strings.TrimPrefix(login, "i:0#.f|membership|")]
		return id, ok
	case strings.HasPrefix(login, "c:0t.c|tenant|"):
		id := strings.TrimPrefix(login, "c:0t.c|tenant|")
		return id, b.entraGr[id]
	case strings.HasPrefix(login, "c:0o.c|federateddirectoryclaimprovider|"):
		id := strings.TrimPrefix(login, "c:0o.c|federateddirectoryclaimprovider|")
		if strings.HasSuffix(id, "_o") {
			return b.ownersGroup(ctx, strings.TrimSuffix(id, "_o"))
		}
		return id, b.entraGr[id]
	case strings.HasPrefix(login, "c:0-.f|rolemanager|spo-grid-all-users"):
		return snapshot.EveryoneExceptExternal, true
	case login == "c:0(.s|true":
		return snapshot.Everyone, true
	}
	if m.PrincipalType == spPrincipalUser || m.PrincipalType == spPrincipalSecurityGroup {
		if !b.warned[login] && !strings.HasPrefix(login, "sharepoint\\") && !strings.Contains(login, "app@sharepoint") {
			b.warned[login] = true
			fmt.Fprintf(b.log, "  okänd huvudman hoppas över: %s (%s)\n", m.Title, m.LoginName)
		}
	}
	return "", false
}

// ownersGroup skapar en grupp för ägarna till en Microsoft 365-grupp.
func (b *spBuilder) ownersGroup(ctx context.Context, groupID string) (string, bool) {
	if !b.entraGr[groupID] {
		return "", false
	}
	id := groupID + "_o"
	if b.owners[groupID] {
		return id, true
	}
	owners, err := getAll[graphMember](ctx, b.graph, graphBase+"/groups/"+groupID+"/owners?$select=id")
	if err != nil {
		fmt.Fprintf(b.log, "  kunde inte läsa ägare för grupp %s: %v\n", groupID, err)
		return "", false
	}
	name := groupID
	for _, g := range b.s.Groups {
		if g.ID == groupID {
			name = g.Name
		}
	}
	sg := snapshot.Group{ID: id, Name: name + " (ägare)", Kind: snapshot.KindM365, Members: []string{}}
	for _, o := range owners {
		for _, u := range b.s.Users {
			if u.ID == o.ID {
				sg.Members = append(sg.Members, o.ID)
			}
		}
	}
	b.s.Groups = append(b.s.Groups, sg)
	b.owners[groupID] = true
	return id, true
}

// spRole väljer den starkaste rollen. Begränsad åtkomst ("Limited Access")
// ger inte tillgång till innehåll och räknas inte.
func spRole(defs []spRoleDef) (snapshot.Role, bool) {
	var best snapshot.Role
	for _, d := range defs {
		var r snapshot.Role
		switch d.RoleTypeKind {
		case 5, 4:
			r = snapshot.RoleFull
		case 6, 3:
			r = snapshot.RoleEdit
		case 2:
			r = snapshot.RoleRead
		case 1:
			continue
		default:
			switch strings.ToLower(d.Name) {
			case "limited access", "web-only limited access", "begränsad åtkomst":
				continue
			case "full control", "fullständig behörighet":
				r = snapshot.RoleFull
			case "edit", "contribute", "design", "redigera", "bidra":
				r = snapshot.RoleEdit
			default:
				r = snapshot.RoleRead
			}
		}
		if r.Rank() > best.Rank() {
			best = r
		}
	}
	return best, best != ""
}

func addGrant(gs []snapshot.Grant, principal string, role snapshot.Role) []snapshot.Grant {
	for i := range gs {
		if gs[i].Principal == principal {
			if role.Rank() > gs[i].Role.Rank() {
				gs[i].Role = role
			}
			return gs
		}
	}
	return append(gs, snapshot.Grant{Principal: principal, Role: role})
}

func appendUnique(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}
