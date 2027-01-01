package sv

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// maxFix är hur många ändringar som räknas upp för ett avstängt konto.
const maxFix = 8

// Fix är stegen som tar bort åtkomsten, i den ordning de görs.
func Fix(s *snapshot.Snapshot, f *engine.Finding) []string {
	r := f.Resource
	var out []string
	switch {
	case f.Link != nil:
		if r.Kind == snapshot.KindLibrary || r.Kind == snapshot.KindSite {
			out = append(out, fmt.Sprintf("Öppna %s, klicka på i-knappen (Information) och välj Hantera åtkomst (Manage access).", res(r)))
		} else {
			out = append(out, manageAccess(r))
		}
		if f.Link.Scope == snapshot.ScopeUsers {
			out = append(out, "Ta bort länken under Länkar (Links), eller bara den person som inte ska ha den.")
		} else {
			out = append(out, "Ta bort länken under Länkar (Links).",
				"Finns ingen sådan flik? Byt då vem länken gäller för till bara dem som redan är tillagda (Only people added).")
		}
	case f.Grant != nil && r.Kind.Azure():
		g := f.Grant
		on := place(r, g.InheritedFrom)
		if g.Eligible {
			out = append(out, "Öppna Privileged Identity Management i Entra.",
				fmt.Sprintf("Ta bort möjligheten att slå på rollen %s för %s på %s.", q(g.RoleName), principal(s, g.Principal), on))
			break
		}
		out = append(out, fmt.Sprintf("Öppna %s i Azure-portalen och välj Åtkomstkontroll (IAM).", on),
			fmt.Sprintf("Ta bort rollen %s för %s under Rolltilldelningar.", q(g.RoleName), principal(s, g.Principal)))
	case f.Grant != nil:
		who := principal(s, f.Grant.Principal)
		out = append(out, manageAccess(r))
		if f.Has(engine.ReasonBroad) && f.Grant.Role != snapshot.RoleRead {
			out = append(out, fmt.Sprintf("Ta bort %s, eller sänk till att bara läsa.", who))
		} else {
			out = append(out, fmt.Sprintf("Ta bort %s.", who))
		}
		if s.Group(f.Grant.Principal) != nil && len(f.Guests) > 0 {
			names := make([]string, len(f.Guests))
			for i, g := range f.Guests {
				names[i] = g.Name
			}
			out = append(out, fmt.Sprintf("Är det bara gästen som ska bort? Ta då ut %s ur %s i stället.", nameList(names), who))
		}
	case f.Disabled != nil:
		// Samma grupp öppnar ofta många ställen, så räkna på alla samtidigt.
		var paths []engine.Path
		for _, p := range append([]*snapshot.Resource{r}, f.More...) {
			if res, err := engine.Explain(s, f.Disabled.ID, p.ID); err == nil {
				for _, p := range res.Firm() {
					// Det kontot får som en av alla räknas inte; det ska inte
					// tas bort för alla andra.
					if !viaSpecial(p) {
						paths = append(paths, p)
					}
				}
			}
		}
		cuts := engine.PlanCuts(s, f.Disabled, paths).Minimal
		for i, c := range cuts {
			if i == maxFix {
				out = append(out, fmt.Sprintf("Gör samma sak på %d ställen till. De syns när du har tagit bort de här.", len(cuts)-maxFix))
				break
			}
			out = append(out, cutText(s, f.Disabled, c))
		}
		if len(out) == 0 {
			out = append(out, "Kontot kommer bara in genom något som gäller alla. Det finns inget att ta bort för just det här kontot.")
		}
		return out
	}
	if n := len(f.More); n > 0 {
		names := make([]string, n)
		for i, m := range f.More {
			names[i] = q(m.Name)
		}
		out = append(out, "Gör samma sak på "+nameList(names)+".")
	}
	return out
}

func viaSpecial(p engine.Path) bool {
	for _, id := range append([]string{p.Principal}, p.Chain...) {
		if snapshot.IsSpecial(id) {
			return true
		}
	}
	return false
}

// manageAccess är vägen till behörigheterna i SharePoint. De engelska namnen
// står med eftersom menyerna följer kontots språk.
func manageAccess(r *snapshot.Resource) string {
	switch r.Kind {
	case snapshot.KindSite:
		return fmt.Sprintf("Öppna %s, klicka på kugghjulet och välj Webbplatsbehörigheter (Site permissions).", res(r))
	case snapshot.KindLibrary:
		return fmt.Sprintf("Öppna %s, klicka på kugghjulet, Biblioteksinställningar (Library settings) och behörigheterna för biblioteket.", res(r))
	}
	return fmt.Sprintf("Klicka på de tre punkterna vid %s och välj Hantera åtkomst (Manage access).", res(r))
}

// OpenURL är sidan hos Microsoft där ändringen görs, eller "" om den inte är
// känd. Adressen byggs av id:t och måste peka på Microsoft.
func OpenURL(f *engine.Finding, s *snapshot.Snapshot) string {
	r := f.Resource
	switch {
	case f.Disabled != nil:
		if r.Kind.Azure() || sharePointURL(r.ID) != "" {
			return "https://entra.microsoft.com/"
		}
		return ""
	case r.Kind.Azure() && (f.Grant.Eligible || f.Grant.InheritedFrom != ""):
		return ""
	}
	return PlaceURL(s, r)
}

// PlaceURL är sidan hos Microsoft där behörigheterna på r ändras, eller "".
func PlaceURL(s *snapshot.Snapshot, r *snapshot.Resource) string {
	switch {
	case r.Kind.Azure():
		if !strings.HasPrefix(r.ID, "/") {
			return ""
		}
		return "https://portal.azure.com/#@/resource" + (&url.URL{Path: r.ID}).EscapedPath() + "/users"
	case (r.Kind == snapshot.KindFile || r.Kind == snapshot.KindFolder) && r.Parent != "":
		// Menyn med Hantera åtkomst finns i mappen som filen ligger i.
		return sharePointURL(s.Resource(r.Parent).ID)
	}
	return sharePointURL(r.ID)
}

func sharePointURL(id string) string {
	rest, ok := strings.CutPrefix(id, "https://")
	if !ok {
		return ""
	}
	host, path, _ := strings.Cut(rest, "/")
	for _, end := range []string{".sharepoint.com", ".sharepoint.us", ".sharepoint.cn"} {
		name, ok := strings.CutSuffix(strings.ToLower(host), end)
		if ok && name != "" && !strings.ContainsAny(name, "/\\@:?#%") {
			return (&url.URL{Scheme: "https", Host: host, Path: "/" + path}).String()
		}
	}
	return ""
}

// ManageView är hur man ändrar behörigheterna på en resurs.
type ManageView struct {
	Open  string   `json:"open,omitempty"` // texten på knappen, om adressen är känd
	Steps []string `json:"steps"`
	Notes []string `json:"notes"`
	// Incomplete är att platsen inte är helt läst. Att någon saknas i listan
	// säger då inte att åtkomsten är borta.
	Incomplete bool `json:"incomplete"`
}

// BuildManage beskriver hur man ändrar behörigheterna på r.
func BuildManage(s *snapshot.Snapshot, r *snapshot.Resource) ManageView {
	v := ManageView{Notes: []string{}, Incomplete: engine.Incomplete(s, top(s, r).ID)}
	if r.Kind.Azure() {
		v.Steps = []string{fmt.Sprintf("Öppna %s i Azure-portalen och välj Åtkomstkontroll (IAM).", res(r)),
			"Ta bort rollen under Rolltilldelningar. Är den ärvd tas den bort där den är satt."}
		if PlaceURL(s, r) != "" {
			v.Open = "Ta bort behörigheter i Azure-portalen"
		}
		return v
	}
	v.Steps = []string{manageAccess(r), "Välj gruppen, personen eller länken som inte ska ha åtkomst och ta bort den."}
	if PlaceURL(s, r) != "" {
		v.Open = "Ta bort behörigheter i SharePoint"
	}
	root, _ := engine.Inheritance(s, r)
	if root != r {
		v.Notes = append(v.Notes, fmt.Sprintf("%s ärver sina behörigheter från %s. Ska ändringen gälla allt där gör du den på det stället i stället.", capitalize(res(r)), res(root)))
	}
	groups, owners := false, false
	for _, g := range root.Grants {
		groups = groups || s.Group(g.Principal) != nil
		owners = owners || ownedName(s, g.Principal) != ""
	}
	if groups {
		v.Notes = append(v.Notes, "Tar du bort en grupp förlorar alla i gruppen åtkomsten hit. Gruppen finns kvar på andra ställen.")
	}
	if owners {
		v.Notes = append(v.Notes, "Den som äger teamet är administratör för webbplatsen och kan alltid komma in. Ska en ägare stängas ute måste ägarskapet tas bort.")
	}
	return v
}

func openLabel(f *engine.Finding, s *snapshot.Snapshot) string {
	switch u := OpenURL(f, s); {
	case u == "":
		return ""
	case f.Disabled != nil:
		return "Öppna Entra"
	case f.Resource.Kind.Azure():
		return "Öppna i Azure-portalen"
	}
	return "Öppna i SharePoint"
}
