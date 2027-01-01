package collect

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// Läsning av SharePoint via Microsoft Graph. Behörigheter och delningslänkar
// hämtas per bibliotek, mapp och fil med bara läsbehörighet. Webbplatsens egna
// grupper (Owners/Members/Visitors) och deras medlemmar finns inte i Graph och
// läses därför med SharePoints gränssnitt, vilket också går med läsbehörighet.

type gIdentity struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	LoginName   string `json:"loginName"`
}

type gIdentitySet struct {
	User      *gIdentity `json:"user"`
	Group     *gIdentity `json:"group"`
	SiteUser  *gIdentity `json:"siteUser"`
	SiteGroup *gIdentity `json:"siteGroup"`
}

type gPermission struct {
	ID                    string         `json:"id"`
	Roles                 []string       `json:"roles"`
	GrantedToV2           *gIdentitySet  `json:"grantedToV2"`
	GrantedToIdentitiesV2 []gIdentitySet `json:"grantedToIdentitiesV2"`
	Link                  *struct {
		Scope string `json:"scope"`
		Type  string `json:"type"`
	} `json:"link"`
	InheritedFrom *struct {
		ID string `json:"id"`
	} `json:"inheritedFrom"`
	Expiration *time.Time `json:"expirationDateTime"`
	Created    *time.Time `json:"createdDateTime"`
	Invitation *struct {
		InvitedBy *gIdentitySet `json:"invitedBy"`
	} `json:"invitation"`
	GrantedBy *gIdentitySet `json:"grantedBy"`
}

type gItem struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Folder *struct{} `json:"folder"`
}

func (b *spBuilder) siteGraph(ctx context.Context, siteURL string) error {
	fmt.Fprintf(b.log, "  läser %s\n", siteURL)
	u, err := url.Parse(siteURL)
	if err != nil {
		return err
	}
	var site struct {
		ID          string `json:"id"`
		DisplayName string `json:"displayName"`
	}
	if err := b.graph.get(ctx, graphBase+"/sites/"+u.Host+":"+u.EscapedPath(), &site); err != nil {
		return err
	}
	b.siteID = siteURL

	groups, err := b.fetchSiteGroups(ctx, siteURL)
	if err != nil {
		return err
	}
	drives, err := getAll[struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		WebURL string `json:"webUrl"`
	}](ctx, b.graph, graphBase+"/sites/"+site.ID+"/drives?$select=id,name,webUrl")
	if err != nil {
		return err
	}

	// Graph visar inte behörigheter på själva webbplatsen; de syns i stället
	// på varje bibliotek, som därför räknas som platsen där de bestäms.
	b.s.Resources = append(b.s.Resources, snapshot.Resource{ID: siteURL, Name: site.DisplayName, Kind: snapshot.KindSite, UniquePermissions: true})
	b.addSiteGroups(ctx, siteURL, groups)

	for _, d := range drives {
		libID, err := url.PathUnescape(d.WebURL)
		if err != nil {
			libID = d.WebURL
		}
		perms, err := b.permissions(ctx, graphBase+"/drives/"+d.ID+"/root/permissions", libID)
		if err != nil {
			return err
		}
		lib := snapshot.Resource{ID: libID, Name: d.Name, Kind: snapshot.KindLibrary, Parent: siteURL, UniquePermissions: true}
		lib.Grants = b.graphGrants(ctx, libID, perms, true)
		b.s.Resources = append(b.s.Resources, lib)
		if err := b.graphChildren(ctx, d.ID, "root", libID, 0); err != nil {
			return err
		}
	}
	return nil
}

func (b *spBuilder) graphChildren(ctx context.Context, driveID, itemRef, parentID string, depth int) error {
	if depth > 50 {
		return nil
	}
	base := graphBase + "/drives/" + driveID + "/"
	if itemRef == "root" {
		base += "root"
	} else {
		base += "items/" + itemRef
	}
	children, err := getAll[gItem](ctx, b.graph, base+"/children?$select=id,name,folder,file&$top=999")
	if err != nil {
		return err
	}
	for _, c := range children {
		id := parentID + "/" + c.Name
		perms, err := b.permissions(ctx, graphBase+"/drives/"+driveID+"/items/"+c.ID+"/permissions", id)
		if err != nil {
			return err
		}
		unique := hasUniquePermissions(perms)
		kind := snapshot.KindFile
		if c.Folder != nil {
			kind = snapshot.KindFolder
		}
		r := snapshot.Resource{ID: id, Name: c.Name, Kind: kind, Parent: parentID, UniquePermissions: unique}
		if unique {
			r.Grants = b.graphGrants(ctx, id, perms, false)
		}
		b.s.Resources = append(b.s.Resources, r)
		if c.Folder != nil {
			if err := b.graphChildren(ctx, driveID, c.ID, id, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

// graphGrants gör om Graphs behörigheter till behörigheter och länkar.
// Ärvda behörigheter hoppas över, utom på bibliotekets rot (all=true), där
// de är det enda Graph visar om webbplatsens behörigheter.
func (b *spBuilder) graphGrants(ctx context.Context, resourceID string, perms []gPermission, all bool) []snapshot.Grant {
	var out []snapshot.Grant
	for _, p := range perms {
		inherited := p.InheritedFrom != nil
		if inherited && !all {
			continue
		}
		role, ok := graphRole(p.Roles)
		if !ok {
			continue
		}
		if p.Link != nil {
			if !inherited {
				b.graphLink(ctx, resourceID, p, role)
			}
			continue
		}
		if p.GrantedToV2 == nil {
			continue
		}
		// Grupper för delningslänkar dyker ibland upp som vanliga behörigheter.
		if sg := p.GrantedToV2.SiteGroup; sg != nil && isSharingLinkGroup(sg.DisplayName) {
			continue
		}
		id, ok := b.identity(ctx, *p.GrantedToV2)
		if !ok {
			continue
		}
		out = addGrant(out, id, role)
		if by := b.grantedBy(p); by != "" {
			for i := range out {
				if out[i].Principal == id && out[i].GrantedBy == "" {
					out[i].GrantedBy = by
				}
			}
		}
	}
	return out
}

func (b *spBuilder) graphLink(ctx context.Context, resourceID string, p gPermission, role snapshot.Role) {
	l := snapshot.Link{ID: resourceID + "#" + p.ID, Resource: resourceID, Role: role, CreatedBy: b.grantedBy(p), Created: realTime(p.Created), Expires: realTime(p.Expiration)}
	switch strings.ToLower(p.Link.Scope) {
	case "anonymous":
		l.Scope = snapshot.ScopeAnyone
	case "organization":
		l.Scope = snapshot.ScopeOrganization
	case "existingaccess":
		return // "personer som redan har åtkomst" ger ingen ny åtkomst
	default:
		l.Scope = snapshot.ScopeUsers
		sets := p.GrantedToIdentitiesV2
		if p.GrantedToV2 != nil {
			sets = append(sets, *p.GrantedToV2)
		}
		for _, is := range sets {
			if id, ok := b.identity(ctx, is); ok && !snapshot.IsSpecial(id) {
				l.Recipients = appendUnique(l.Recipients, id)
			}
		}
		if len(l.Recipients) == 0 {
			return
		}
	}
	b.s.Links = append(b.s.Links, l)
}

// identity översätter en Graph-identitet till ett id i ögonblicksbilden.
func (b *spBuilder) identity(ctx context.Context, is gIdentitySet) (string, bool) {
	switch {
	case is.SiteGroup != nil:
		n, err := strconv.Atoi(is.SiteGroup.ID)
		if err != nil {
			return "", false
		}
		return b.principal(ctx, spMember{ID: n, Title: is.SiteGroup.DisplayName, PrincipalType: spPrincipalSharePointGroup})
	case is.User != nil && b.userIDs[is.User.ID]:
		return is.User.ID, true
	case is.Group != nil && b.entraGr[is.Group.ID]:
		// Webbplatsens ägare visas med Microsoft 365-gruppens id men betyder
		// gruppens ägare, inte dess medlemmar.
		if b.isM365(is.Group.ID) && b.meansOwners(is) {
			return b.ownersGroup(ctx, is.Group.ID)
		}
		return is.Group.ID, true
	case is.SiteUser != nil && is.SiteUser.LoginName != "":
		return b.principal(ctx, spMember{Title: is.SiteUser.DisplayName, LoginName: is.SiteUser.LoginName, PrincipalType: spPrincipalUser})
	case is.User != nil && is.User.Email != "":
		id, ok := b.userUPN[strings.ToLower(is.User.Email)]
		return id, ok
	}
	return "", false
}

// permissions hämtar behörigheterna för ett objekt och sparar vid behov
// Graphs råa svar för felsökning.
func (b *spBuilder) permissions(ctx context.Context, url, resourceID string) ([]gPermission, error) {
	if b.raw == nil {
		return getAll[gPermission](ctx, b.graph, url)
	}
	raw, err := getAll[json.RawMessage](ctx, b.graph, url)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(b.raw, "=== %s\n", resourceID)
	perms := make([]gPermission, 0, len(raw))
	for _, r := range raw {
		fmt.Fprintf(b.raw, "%s\n", r)
		var p gPermission
		if err := json.Unmarshal(r, &p); err != nil {
			return nil, err
		}
		perms = append(perms, p)
	}
	return perms, nil
}

// hasUniquePermissions säger om ett objekt har egna behörigheter. Graph
// märker ärvda behörigheter med fältet inheritedFrom, ofta som ett tomt
// objekt ({}), så det är fältets närvaro som räknas, inte innehållet.
func hasUniquePermissions(perms []gPermission) bool {
	if len(perms) == 0 {
		return false
	}
	for _, p := range perms {
		if p.InheritedFrom != nil {
			return false
		}
	}
	return true
}

// meansOwners säger om en Microsoft 365-grupp i en behörighet står för gruppens
// ägare. Säkrast är inloggningsnamnet, som då slutar på _o. Annars avgör
// visningsnamnet, som beror på webbplatsens språk: "Sälj Owners", "Ägare på Sälj".
func (b *spBuilder) meansOwners(is gIdentitySet) bool {
	if is.SiteUser != nil && strings.HasSuffix(strings.ToLower(is.SiteUser.LoginName), strings.ToLower(is.Group.ID)+"_o") {
		return true
	}
	for _, g := range b.s.Groups {
		// En grupp som själv heter så här är gruppen, inte dess ägare.
		if g.ID == is.Group.ID && strings.EqualFold(strings.TrimSpace(g.Name), strings.TrimSpace(is.Group.DisplayName)) {
			return false
		}
	}
	return isOwnersName(is.Group.DisplayName)
}

func isOwnersName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, word := range []string{"owners", "ägare"} {
		if strings.HasSuffix(n, " "+word) || strings.HasPrefix(n, word+" ") {
			return true
		}
	}
	return false
}

func (b *spBuilder) isM365(groupID string) bool {
	for _, g := range b.s.Groups {
		if g.ID == groupID {
			return g.Kind == snapshot.KindM365
		}
	}
	return false
}

func (b *spBuilder) grantedBy(p gPermission) string {
	for _, set := range []*gIdentitySet{p.GrantedBy, invitedBy(p)} {
		if set != nil && set.User != nil && b.userIDs[set.User.ID] {
			return set.User.ID
		}
	}
	return ""
}

func invitedBy(p gPermission) *gIdentitySet {
	if p.Invitation == nil {
		return nil
	}
	return p.Invitation.InvitedBy
}

// realTime tar bort tomma datum (Graph skickar ibland år 1 för "inget").
func realTime(t *time.Time) *time.Time {
	if t == nil || t.Year() < 2000 {
		return nil
	}
	return t
}

func graphRole(roles []string) (snapshot.Role, bool) {
	var best snapshot.Role
	for _, r := range roles {
		var role snapshot.Role
		lr := strings.ToLower(r)
		switch {
		case strings.Contains(lr, "limited"):
			continue
		case lr == "owner" || strings.Contains(lr, "full"):
			role = snapshot.RoleFull
		case lr == "write" || strings.Contains(lr, "edit") || strings.Contains(lr, "contribute") || strings.Contains(lr, "design"):
			role = snapshot.RoleEdit
		default:
			role = snapshot.RoleRead
		}
		if role.Rank() > best.Rank() {
			best = role
		}
	}
	return best, best != ""
}
