package sv

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/snapshot"
)

// Step är en ruta i en väg: personen, en grupp, eller behörigheten/länken
// som vägen slutar i. Kind används för färg och ikon på webbsidan.
type Step struct {
	Kind  string `json:"kind"` // user, group, m365, sharepoint, special, grant, link, pim
	Label string `json:"label"`
	// Note är vem som lade dit steget och när, om granskningsloggen vet det.
	Note string `json:"note,omitempty"`
	// Tag säger var gruppen ändras när det inte är i Entra: "lokala AD" eller "dynamisk".
	Tag string `json:"tag,omitempty"`
}

type PathView struct {
	Title string   `json:"title"`
	Firm  bool     `json:"firm"`
	Steps []Step   `json:"steps"`
	Lines []string `json:"lines"`
	Cuts  []string `json:"cuts"`
}

type Section struct {
	Heading string   `json:"heading"`
	Lines   []string `json:"lines"`
}

// ExplainView är hela förklaringen för en person och en resurs.
type ExplainView struct {
	// Level är svaret i ett ord: full, edit, read, cond (bara villkorat) eller none.
	Level    string     `json:"level"`
	Best     string     `json:"best"` // högsta behörigheten, t.ex. "läsa" eller "Owner (allt)"
	Firm     int        `json:"firm"`
	Cond     int        `json:"cond"`
	Heading  string     `json:"heading"`
	Snapshot string     `json:"snapshot"`
	Summary  []string   `json:"summary"`
	Diff     *Section   `json:"diff,omitempty"`
	Paths    []PathView `json:"paths"`
	Minimal  *Section   `json:"minimal,omitempty"`
	Notes    []string   `json:"notes"`
}

// WhoRow är en person i listan över alla som kommer åt en resurs.
type WhoRow struct {
	UserID string   `json:"userId"`
	Name   string   `json:"name"`
	Role   string   `json:"role"` // "" om bara med länk
	Ways   int      `json:"ways"`
	Steps  []Step   `json:"steps"` // kortaste vägen
	Flags  []string `json:"flags"`
}

type WhoView struct {
	Heading  string   `json:"heading"`
	Snapshot string   `json:"snapshot"`
	Summary  []string `json:"summary"`
	Diff     *Section `json:"diff,omitempty"`
	Firm     []WhoRow `json:"firm"`
	ViaLink  []WhoRow `json:"viaLink"`
	Eligible []WhoRow `json:"eligible"`
}

func snapshotLine(s *snapshot.Snapshot) string {
	return fmt.Sprintf("ögonblicksbild av %s, %s", s.Tenant, s.TakenAt.Format("2006-01-02 15:04"))
}

// capture kör en utskriftsfunktion och ger tillbaka raderna utan indrag.
func capture(f func(w *writer)) []string {
	var b bytes.Buffer
	f(&writer{w: &b})
	var out []string
	for _, l := range strings.Split(b.String(), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func diffSection(s *snapshot.Snapshot, root *snapshot.Resource, d *engine.Diff) *Section {
	h, lines := diffLines(s, root, d)
	if h == "" {
		return nil
	}
	return &Section{Heading: h, Lines: lines}
}

func stepKind(s *snapshot.Snapshot, id string) string {
	if snapshot.IsSpecial(id) {
		return "special"
	}
	if g := s.Group(id); g != nil {
		switch g.Kind {
		case snapshot.KindM365:
			return "m365"
		case snapshot.KindSharePoint:
			return "sharepoint"
		}
		return "group"
	}
	return "user"
}

// shortName är namnet utan "gruppen"/"SharePoint-gruppen" framför.
func shortName(s *snapshot.Snapshot, id string) string {
	switch id {
	case snapshot.Everyone:
		return "Alla (Everyone)"
	case snapshot.EveryoneExceptExternal:
		return "Alla utom gäster"
	}
	if g := s.Group(id); g != nil {
		return g.Name
	}
	if u := s.User(id); u != nil {
		return u.Name
	}
	return id
}

// Steps gör en väg till rutor: personen, grupperna och slutet.
func Steps(s *snapshot.Snapshot, u *snapshot.User, p engine.Path) []Step {
	steps := []Step{{Kind: "user", Label: u.Name}}
	prev := u.ID
	for _, id := range p.Chain {
		st := Step{Kind: stepKind(s, id), Label: shortName(s, id)}
		if g := s.Group(id); g != nil {
			if e, ok := g.MemberAdded[prev]; ok {
				at := e.At
				st.Note = note("lagd dit", giver(s, e.By, e.ByName), &at)
			}
			switch {
			case g.OnPremSynced:
				st.Tag = "lokala AD"
			case g.Dynamic:
				st.Tag = "dynamisk"
			}
		}
		steps = append(steps, st)
		prev = id
	}
	defer func() {
		last := &steps[len(steps)-1]
		switch {
		case p.Link != nil:
			by := ""
			if p.Link.CreatedBy != "" {
				by = userName(s, p.Link.CreatedBy)
			}
			last.Note = note("skapad", by, p.Link.Created)
		case p.GrantOn != nil && p.GrantOn.Kind.Azure():
			last.Note = note("given", giver(s, p.GrantedBy, p.GrantedByName), p.GrantedAt)
		default:
			last.Note = note("delad", giver(s, p.GrantedBy, p.GrantedByName), p.GrantedAt)
		}
	}()
	switch {
	case p.NeedsLink && p.Link.Scope == snapshot.ScopeAnyone:
		steps = append(steps, Step{Kind: "link", Label: "länk för vem som helst – " + roleShort(p.Role)})
	case p.NeedsLink:
		steps = append(steps, Step{Kind: "link", Label: "länk för organisationen – " + roleShort(p.Role)})
	case p.Link != nil:
		steps = append(steps, Step{Kind: "link", Label: "delningslänk – " + roleShort(p.Role)})
	case p.Eligible:
		steps = append(steps, Step{Kind: "pim", Label: "kan slå på " + q(p.RoleName) + " på " + place(p.GrantOn, p.InheritedFrom)})
	case p.RoleName != "":
		steps = append(steps, Step{Kind: "grant", Label: q(p.RoleName) + " på " + place(p.GrantOn, p.InheritedFrom)})
	default:
		steps = append(steps, Step{Kind: "grant", Label: roleRight(p.Role) + " på " + res(p.GrantOn)})
	}
	return steps
}

// note är "lagd dit av Anna Berg · 2026-11-24", eller "" om inget är känt.
func note(what, by string, at *time.Time) string {
	d := strings.TrimSpace(when(at))
	switch {
	case by != "" && d != "":
		return what + " av " + by + " · " + d
	case by != "":
		return what + " av " + by
	case d != "":
		return what + " " + d
	}
	return ""
}

// BuildExplain bygger förklaringen för en person och en resurs.
func BuildExplain(s *snapshot.Snapshot, r *engine.Result) ExplainView {
	u, t := r.User, r.Resource
	firm, cond := r.Firm(), r.Conditional()
	v := ExplainView{
		Heading:  fmt.Sprintf("%s → %s", u.Name, res(t)),
		Snapshot: snapshotLine(s),
		Summary:  summaryLines(s, r),
		Diff:     diffSection(s, r.Root, r.Diff),
		Notes:    noteLines(s, r),
		Firm:     len(firm),
		Cond:     len(cond),
	}
	switch {
	case len(firm) > 0:
		v.Level, v.Best = string(firm[0].Role), best(firm)
	case len(cond) > 0:
		v.Level, v.Best = "cond", best(cond)
	default:
		v.Level = "none"
	}
	plan := engine.PlanCuts(s, u, firm)
	for i, p := range firm {
		v.Paths = append(v.Paths, PathView{
			Title: fmt.Sprintf("Väg %d – %s", i+1, short(p.Role, p.RoleName)), Firm: true,
			Steps: Steps(s, u, p),
			Lines: capture(func(w *writer) { firmPath(w, s, r, p) }),
			Cuts:  cutLines(s, u, plan, i),
		})
	}
	titles := condTitles(cond)
	for i, p := range cond {
		v.Paths = append(v.Paths, PathView{
			Title: titles[i],
			Steps: Steps(s, u, p),
			Lines: capture(func(w *writer) { condPath(w, s, r, p) }),
			Cuts:  cutLines(s, u, engine.PlanCuts(s, u, []engine.Path{p}), 0),
		})
	}
	if intro, items := minimalLines(s, u, len(firm), plan); intro != "" {
		v.Minimal = &Section{Heading: intro, Lines: items}
	}
	return v
}

// BuildWho bygger listan över alla som kommer åt en resurs.
func BuildWho(s *snapshot.Snapshot, t *snapshot.Resource, all []engine.Access) WhoView {
	root, d := engine.Inheritance(s, t)
	v := WhoView{
		Heading:  fmt.Sprintf("Vem kommer åt %s?", res(t)),
		Snapshot: snapshotLine(s),
		Diff:     diffSection(s, root, d),
		Firm:     []WhoRow{},
		ViaLink:  []WhoRow{},
		Eligible: []WhoRow{},
	}
	for _, a := range all {
		firm, cond := a.Result.Firm(), a.Result.Conditional()
		row := WhoRow{UserID: a.User.ID, Name: a.User.Name}
		if a.User.Disabled {
			row.Flags = append(row.Flags, "avstängt konto")
		}
		if a.User.Guest {
			row.Flags = append(row.Flags, "gäst")
		}
		switch {
		case len(firm) > 0:
			row.Role, row.Ways, row.Steps = short(firm[0].Role, firm[0].RoleName), len(firm), Steps(s, a.User, firm[0])
			for _, p := range cond {
				if p.Eligible && p.Role.Rank() > firm[0].Role.Rank() {
					row.Flags = append(row.Flags, "kan även slå på "+p.RoleName+" (PIM)")
					break
				}
			}
			v.Firm = append(v.Firm, row)
		case cond[0].Eligible:
			row.Role, row.Ways, row.Steps = "kan slå på "+short(cond[0].Role, cond[0].RoleName), len(cond), Steps(s, a.User, cond[0])
			v.Eligible = append(v.Eligible, row)
		default:
			row.Ways, row.Steps = len(cond), Steps(s, a.User, cond[0])
			v.ViaLink = append(v.ViaLink, row)
		}
	}
	switch len(v.Firm) {
	case 0:
		v.Summary = append(v.Summary, "Ingen har fast åtkomst.")
	case 1:
		v.Summary = append(v.Summary, "1 person har fast åtkomst.")
	default:
		v.Summary = append(v.Summary, fmt.Sprintf("%d personer har fast åtkomst.", len(v.Firm)))
	}
	if n := len(v.ViaLink); n > 0 {
		v.Summary = append(v.Summary, fmt.Sprintf("%s till kan komma åt om de har fått en länk.", personer(n)))
	}
	if n := len(v.Eligible); n > 0 {
		v.Summary = append(v.Summary, fmt.Sprintf("%s till kan komma åt om de slår på en roll (PIM).", personer(n)))
	}
	if l := rootLine(t, root); l != "" {
		v.Summary = append(v.Summary, l)
	}
	return v
}

// Who skriver listan över alla som kommer åt en resurs som text.
func Who(out io.Writer, s *snapshot.Snapshot, t *snapshot.Resource, all []engine.Access) error {
	v := BuildWho(s, t, all)
	w := &writer{w: out}
	w.line(0, "%s", v.Heading)
	w.line(0, "(%s)", v.Snapshot)
	w.line(0, "")
	for _, l := range v.Summary {
		w.line(0, "%s", l)
	}
	if v.Diff != nil {
		w.line(0, "")
		w.line(1, "%s", v.Diff.Heading)
		for _, l := range v.Diff.Lines {
			w.line(2, "%s", l)
		}
	}
	row := func(r WhoRow) {
		var labels []string
		for _, st := range r.Steps[1:] {
			labels = append(labels, st.Label)
		}
		extra := ""
		if r.Ways > 1 {
			extra = fmt.Sprintf(" (+%d sätt till)", r.Ways-1)
		}
		flags := ""
		if len(r.Flags) > 0 {
			flags = " [" + strings.Join(r.Flags, ", ") + "]"
		}
		role := r.Role
		if role == "" {
			role = "med länk"
		}
		w.line(1, "• %s – %s%s", r.Name, role, flags)
		if len(labels) == 1 {
			w.line(2, "direkt: %s%s", labels[0], extra)
		} else {
			w.line(2, "via %s%s", strings.Join(labels, " → "), extra)
		}
	}
	if len(v.Firm) > 0 {
		w.line(0, "")
		w.line(0, "Fast åtkomst:")
		for _, r := range v.Firm {
			row(r)
		}
	}
	if len(v.ViaLink) > 0 {
		w.line(0, "")
		w.line(0, "Bara med länk (om de har fått den):")
		for _, r := range v.ViaLink {
			row(r)
		}
	}
	if len(v.Eligible) > 0 {
		w.line(0, "")
		w.line(0, "Kan slå på en roll (PIM):")
		for _, r := range v.Eligible {
			row(r)
		}
	}
	w.line(0, "")
	w.line(0, "Kör explain med -user för att se alla vägar och hur de stängs för en person.")
	return w.err
}
