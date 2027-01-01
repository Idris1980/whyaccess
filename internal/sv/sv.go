// Package sv skriver ut förklaringar på svenska.
package sv

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Idris1980/whyaccess/internal/engine"
	"github.com/Idris1980/whyaccess/internal/snapshot"
)

const dateFmt = "2006-01-02"

func q(s string) string { return "”" + s + "”" }

func capitalize(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// def är resursens sort i bestämd form: "mappen", "prenumerationen", "nyckelvalvet".
func def(r *snapshot.Resource) string {
	switch r.Kind {
	case snapshot.KindSite:
		return "webbplatsen"
	case snapshot.KindLibrary:
		return "dokumentbiblioteket"
	case snapshot.KindFolder:
		return "mappen"
	case snapshot.KindManagementGroup:
		return "hanteringsgruppen"
	case snapshot.KindSubscription:
		return "prenumerationen"
	case snapshot.KindResourceGroup:
		return "resursgruppen"
	case snapshot.KindAzureResource:
		if d, ok := azureTypes[strings.ToLower(r.Type)]; ok {
			return d
		}
		return "resursen"
	}
	return "filen"
}

// azureTypes ger vanliga Azure-resurstyper ett svenskt namn.
var azureTypes = map[string]string{
	"microsoft.storage/storageaccounts":        "lagringskontot",
	"microsoft.keyvault/vaults":                "nyckelvalvet",
	"microsoft.compute/virtualmachines":        "den virtuella datorn",
	"microsoft.web/sites":                      "webbappen",
	"microsoft.web/serverfarms":                "App Service-planen",
	"microsoft.sql/servers":                    "SQL-servern",
	"microsoft.sql/servers/databases":          "databasen",
	"microsoft.network/virtualnetworks":        "det virtuella nätverket",
	"microsoft.network/networksecuritygroups":  "nätverksskyddsgruppen",
	"microsoft.containerregistry/registries":   "containerregistret",
	"microsoft.app/containerapps":              "containerappen",
	"microsoft.app/managedenvironments":        "containermiljön",
	"microsoft.operationalinsights/workspaces": "Log Analytics-arbetsytan",
}

func lowerSomeone(name string) string {
	if name == "Någon" {
		return "någon"
	}
	return name
}

func res(r *snapshot.Resource) string { return def(r) + " " + q(r.Name) }

func roleShort(r snapshot.Role) string {
	switch r {
	case snapshot.RoleRead:
		return "läsa"
	case snapshot.RoleEdit:
		return "redigera"
	case snapshot.RoleFull:
		return "full behörighet"
	}
	return string(r)
}

func roleRight(r snapshot.Role) string {
	switch r {
	case snapshot.RoleRead:
		return "läsrätt"
	case snapshot.RoleEdit:
		return "redigeringsrätt"
	}
	return "full behörighet"
}

// azureMeaning är vad en Azure-roll av en viss styrka låter en göra.
func azureMeaning(r snapshot.Role) string {
	switch r {
	case snapshot.RoleRead:
		return "läsa"
	case snapshot.RoleEdit:
		return "ändra"
	}
	return "ändra och ge andra åtkomst"
}

// right är behörigheten i löptext: "läsrätt", eller för en Azure-roll
// "rollen ”Contributor” (ändra)".
func right(role snapshot.Role, name string) string {
	if name == "" {
		return roleRight(role)
	}
	return "rollen " + q(name) + " (" + azureMeaning(role) + ")"
}

// short är behörigheten i en rubrik: "läsa", eller rollens namn i Azure.
func short(role snapshot.Role, name string) string {
	if name != "" {
		return name
	}
	return roleShort(role)
}

// best är den högsta behörigheten bland vägarna (sorterade, högst först).
func best(paths []engine.Path) string {
	p := paths[0]
	if p.RoleName != "" {
		return p.RoleName + " (" + azureMeaning(p.Role) + ")"
	}
	return roleShort(p.Role)
}

// place är stället där behörigheten sitter.
func place(on *snapshot.Resource, inheritedFrom string) string {
	if inheritedFrom != "" {
		return "hanteringsgruppen " + q(inheritedFrom)
	}
	return res(on)
}

func roleRightDef(r snapshot.Role) string {
	switch r {
	case snapshot.RoleRead:
		return "läsrätten"
	case snapshot.RoleEdit:
		return "redigeringsrätten"
	}
	return "den fulla behörigheten"
}

func personer(n int) string {
	if n == 1 {
		return "1 person"
	}
	return fmt.Sprintf("%d personer", n)
}

func vagar(n int) string {
	if n == 1 {
		return "1 sätt"
	}
	return fmt.Sprintf("%d sätt", n)
}

func principal(s *snapshot.Snapshot, id string) string {
	switch id {
	case snapshot.Everyone:
		return "alla (Everyone)"
	case snapshot.EveryoneExceptExternal:
		return "alla i organisationen utom gäster (Everyone except external users)"
	}
	if u := s.User(id); u != nil {
		return u.Name
	}
	if g := s.Group(id); g != nil {
		switch g.Kind {
		case snapshot.KindM365:
			return "Microsoft 365-gruppen " + q(g.Name)
		case snapshot.KindSharePoint:
			return "SharePoint-gruppen " + q(g.Name)
		}
		return "gruppen " + q(g.Name)
	}
	return id
}

func userName(s *snapshot.Snapshot, id string) string {
	if u := s.User(id); u != nil {
		return u.Name
	}
	return "Någon"
}

// when ger " 2026-01-02" om datumet är känt, annars "".
func when(t *time.Time) string {
	if t == nil {
		return ""
	}
	// Loggarna har tider i UTC; datumet ska vara det som gällde här.
	return " " + t.Local().Format(dateFmt)
}

// TakenAt är när ögonblicksbilden togs, i datorns egen tid.
func TakenAt(s *snapshot.Snapshot) string {
	return s.TakenAt.Local().Format("2006-01-02 15:04")
}

type writer struct {
	w   io.Writer
	err error
}

func (w *writer) line(indent int, format string, a ...any) {
	if w.err != nil {
		return
	}
	_, w.err = fmt.Fprintf(w.w, "%s%s\n", strings.Repeat("  ", indent), fmt.Sprintf(format, a...))
}

// chain skriver kedjan från användaren genom grupperna. Den sista raden
// avslutas inte; anroparen fortsätter med "som har ..." eller liknande.
func chain(w *writer, s *snapshot.Snapshot, u *snapshot.User, ids []string) {
	subject, member := u.Name, u.ID
	for i, id := range ids {
		verb := "är med i"
		if snapshot.IsSpecial(id) {
			verb = "räknas till"
		}
		added := addedText(s, id, member)
		if i == 0 {
			w.line(2, "%s %s %s%s,", subject, verb, principal(s, id), added)
		} else {
			w.line(2, "som %s %s%s,", verb, principal(s, id), added)
		}
		member = id
	}
}

// addedText är " (lagd dit av Anna Berg 2026-11-20)" om granskningsloggen
// säger vem som lade member i gruppen, annars "".
func addedText(s *snapshot.Snapshot, group, member string) string {
	g := s.Group(group)
	if g == nil {
		return ""
	}
	e, ok := g.MemberAdded[member]
	if !ok {
		return ""
	}
	at := e.At
	if by := giver(s, e.By, e.ByName); by != "" {
		return fmt.Sprintf(" (lagd dit av %s%s)", by, when(&at))
	}
	return fmt.Sprintf(" (lagd dit%s)", when(&at))
}

// giver är namnet på den som gjorde något, eller "" om det inte är känt.
func giver(s *snapshot.Snapshot, by, byName string) string {
	switch {
	case by != "":
		return userName(s, by)
	case byName != "":
		return byName
	}
	return ""
}

// Explain skriver hela förklaringen för ett resultat.
func Explain(out io.Writer, s *snapshot.Snapshot, r *engine.Result) error {
	w := &writer{w: out}
	u, t := r.User, r.Resource
	firm, cond := r.Firm(), r.Conditional()

	w.line(0, "%s → %s", u.Name, res(t))
	w.line(0, "(ögonblicksbild av %s, %s)", s.Tenant, TakenAt(s))
	w.line(0, "")

	for _, l := range summaryLines(s, r) {
		w.line(0, "%s", l)
	}
	diff(w, s, r)

	plan := engine.PlanCuts(s, u, firm)
	for i, p := range firm {
		w.line(0, "")
		w.line(1, "Väg %d – %s", i+1, short(p.Role, p.RoleName))
		firmPath(w, s, r, p)
		cuts(w, s, u, plan, i)
	}
	titles := condTitles(cond)
	for i, p := range cond {
		w.line(0, "")
		w.line(1, "%s", titles[i])
		condPath(w, s, r, p)
		cuts(w, s, u, engine.PlanCuts(s, u, []engine.Path{p}), 0)
	}

	if intro, items := minimalLines(s, u, len(firm), plan); intro != "" {
		w.line(0, "")
		w.line(1, "Stänga all fast åtkomst")
		w.line(2, "%s", intro)
		for _, l := range items {
			w.line(2, "• %s", l)
		}
	}

	notes := noteLines(s, r)
	if len(notes) > 0 {
		w.line(0, "")
		w.line(1, "Att tänka på")
		for _, n := range notes {
			w.line(2, "• %s", n)
		}
	}
	return w.err
}

func inherited(w *writer, r *engine.Result, p engine.Path) {
	t := r.Resource
	switch {
	case t.Kind.Azure() && (p.GrantOn != t || p.InheritedFrom != ""):
		w.line(2, "Roller på %s gäller allt som ligger under, även %s.", place(p.GrantOn, p.InheritedFrom), res(t))
		if p.InheritedFrom != "" {
			w.line(2, "Hanteringsgrupperna gick inte att läsa in, så den syns inte i trädet.")
		}
	case !t.Kind.Azure() && p.GrantOn != t:
		w.line(2, "%s ärver sin behörighet från %s.", capitalize(def(t)), res(p.GrantOn))
	}
}

func firmPath(w *writer, s *snapshot.Snapshot, r *engine.Result, p engine.Path) {
	u := r.User
	if p.Link != nil {
		l := p.Link
		target := s.Resource(l.Resource)
		if len(p.Chain) > 0 {
			chain(w, s, u, p.Chain)
			w.line(2, "och %s delade %s med %s via en länk%s.", lowerSomeone(userName(s, l.CreatedBy)), res(target), principal(s, p.Principal), when(l.Created))
		} else {
			w.line(2, "%s delade %s med %s via en länk%s.", userName(s, l.CreatedBy), res(target), u.Name, when(l.Created))
		}
		if l.Expires == nil {
			w.line(2, "Länken har inget slutdatum.")
		} else {
			w.line(2, "Länken gäller till %s.", l.Expires.Format(dateFmt))
		}
		if target != r.Resource {
			w.line(2, "%s ligger i %s, så länken gäller även här.", capitalize(def(r.Resource)), res(target))
		}
		return
	}
	rt, on := right(p.Role, p.RoleName), place(p.GrantOn, p.InheritedFrom)
	by, at := giver(s, p.GrantedBy, p.GrantedByName), when(p.GrantedAt)
	switch {
	case len(p.Chain) == 0 && by != "":
		w.line(2, "%s gav %s %s på %s%s.", by, u.Name, rt, on, at)
	case len(p.Chain) == 0:
		w.line(2, "%s har själv fått %s på %s%s.", u.Name, rt, on, at)
	default:
		chain(w, s, u, p.Chain)
		w.line(2, "som har %s på %s.", rt, on)
		if p.CopiedFrom != nil {
			w.line(2, "Den rätten kopierades från %s när arvet bröts.", res(p.CopiedFrom))
		}
		switch {
		case by != "":
			w.line(2, "Behörigheten gavs av %s%s.", by, at)
		case at != "":
			w.line(2, "Behörigheten gavs%s.", at)
		}
	}
	inherited(w, r, p)
}

// condTitles är rubrikerna för villkorade vägar, numrerade var för sig:
// "Med länk 1 – läsa", "Kan slå på 1 (PIM) – Owner".
func condTitles(cond []engine.Path) []string {
	links, pim := 0, 0
	out := make([]string, len(cond))
	for i, p := range cond {
		if p.Eligible {
			pim++
			out[i] = fmt.Sprintf("Kan slå på %d (PIM) – %s", pim, short(p.Role, p.RoleName))
		} else {
			links++
			out[i] = fmt.Sprintf("Med länk %d – %s", links, roleShort(p.Role))
		}
	}
	return out
}

func condPath(w *writer, s *snapshot.Snapshot, r *engine.Result, p engine.Path) {
	if p.Eligible {
		eligiblePath(w, s, r, p)
		return
	}
	l := p.Link
	target := s.Resource(l.Resource)
	who := "vem som helst, utan att logga in"
	if l.Scope == snapshot.ScopeOrganization {
		who = "alla i organisationen"
	}
	w.line(2, "%s skapade%s en länk till %s som fungerar för %s.", userName(s, l.CreatedBy), when(l.Created), res(target), who)
	if target != r.Resource {
		w.line(2, "%s ligger i %s, så länken gäller även här.", capitalize(def(r.Resource)), res(target))
	}
	w.line(2, "Den som har länken kommer åt. Här syns inte om %s har fått den.", r.User.Name)
}

// eligiblePath är en roll som personen kan slå på själv (PIM).
func eligiblePath(w *writer, s *snapshot.Snapshot, r *engine.Result, p engine.Path) {
	u := r.User
	rt, on := right(p.Role, p.RoleName), place(p.GrantOn, p.InheritedFrom)
	if len(p.Chain) == 0 {
		w.line(2, "%s kan själv slå på %s på %s.", u.Name, rt, on)
	} else {
		chain(w, s, u, p.Chain)
		w.line(2, "som kan slå på %s på %s.", rt, on)
	}
	w.line(2, "Rollen gäller inte förrän den slås på i Privileged Identity Management (PIM), men %s kan göra det själv när som helst – ibland krävs ett godkännande.", u.Name)
	inherited(w, r, p)
}

func cuts(w *writer, s *snapshot.Snapshot, u *snapshot.User, pl engine.Plan, idx int) {
	w.line(2, "Så stänger du den här vägen:")
	for _, l := range cutLines(s, u, pl, idx) {
		w.line(2, "• %s", l)
	}
}

// cutLines är ändringarna som stänger väg idx, med vilka andra vägar de stänger.
func cutLines(s *snapshot.Snapshot, u *snapshot.User, pl engine.Plan, idx int) []string {
	var out []string
	for _, c := range pl.Cuts[idx] {
		text := cutText(s, u, c)
		var others []int
		for _, i := range pl.Closes[c.Key()] {
			if i != idx {
				others = append(others, i)
			}
		}
		if len(others) > 0 {
			text += " " + alsoCloses(others)
		}
		out = append(out, text)
	}
	return out
}

// alsoCloses skriver "Stänger även väg 2." eller "Stänger även väg 2, 3 och 5."
func alsoCloses(idx []int) string {
	nums := make([]string, len(idx))
	for i, x := range idx {
		nums[i] = fmt.Sprint(x + 1)
	}
	if len(nums) == 1 {
		return "Stänger även väg " + nums[0] + "."
	}
	return "Stänger även väg " + strings.Join(nums[:len(nums)-1], ", ") + " och " + nums[len(nums)-1] + "."
}

func cutText(s *snapshot.Snapshot, u *snapshot.User, c engine.Cut) string {
	var text string
	switch c.Kind {
	case engine.CutMembership:
		text = fmt.Sprintf("Ta ut %s ur %s", principal(s, c.Member), principal(s, c.Group))
		if owned := ownedName(s, c.Group); owned != "" && c.Member == u.ID {
			text = fmt.Sprintf("Ta bort %s som ägare av %s", u.Name, q(owned))
		}
		if c.Member == u.ID {
			text += fmt.Sprintf(" (gäller bara %s, men %s förlorar då också allt annat som gruppen ger).", u.Name, u.Name)
		} else {
			text += fmt.Sprintf(" (påverkar %s).", personer(c.Affected))
		}
		switch c.Blocker {
		case engine.BlockedDynamic:
			text += " Gruppen är dynamisk, så ändra regeln i stället."
		case engine.BlockedSynced:
			text += " Gruppen kommer från lokala AD, så ändringen görs där."
		}
	case engine.CutGrant:
		on := place(c.Resource, c.InheritedFrom)
		switch {
		case c.Eligible:
			text = fmt.Sprintf("Ta bort möjligheten att slå på rollen %s för %s på %s", q(c.RoleName), principal(s, c.Principal), on)
		case c.RoleName != "":
			text = fmt.Sprintf("Ta bort rolltilldelningen %s för %s på %s", q(c.RoleName), principal(s, c.Principal), on)
		default:
			text = fmt.Sprintf("Ta bort %s för %s på %s", roleRightDef(c.Role), principal(s, c.Principal), on)
		}
		if c.Principal == u.ID {
			text += fmt.Sprintf(" (gäller bara %s).", u.Name)
		} else {
			text += fmt.Sprintf(" (påverkar %s).", personer(c.Affected))
		}
		if c.AlsoOn != nil {
			text += fmt.Sprintf(" Det rättar bara %s; samma rätt finns kvar på %s.", res(c.Resource), res(c.AlsoOn))
		}
		if c.Resource.Kind.Azure() && (c.Resource.Kind != snapshot.KindAzureResource || c.InheritedFrom != "") {
			text += fmt.Sprintf(" Rollen gäller allt under %s, så se efter vad mer den ger.", on)
		}
	case engine.CutRecipient:
		text = fmt.Sprintf("Ta bort %s från länkens mottagare (påverkar %s).", principal(s, c.Member), personer(c.Affected))
	case engine.CutLink:
		if c.Affected < 0 {
			text = "Ta bort länken, eller gör om den till en länk för specifika personer."
		} else {
			text = fmt.Sprintf("Ta bort länken (påverkar %s).", personer(c.Affected))
		}
	}
	return text
}

// diff berättar vad som skiljer en resurs med egna behörigheter från stället
// den annars hade ärvt från.
func diff(w *writer, s *snapshot.Snapshot, r *engine.Result) {
	heading, lines := diffLines(s, r.Root, r.Diff)
	if heading == "" {
		return
	}
	w.line(0, "")
	w.line(1, "%s", heading)
	for _, l := range lines {
		w.line(2, "%s", l)
	}
}

// sharedText säger vem som delade och när, om granskningsloggen vet det:
// " (delad av Anna Berg 2026-11-24)".
func sharedText(s *snapshot.Snapshot, g snapshot.Grant) string {
	by, at := giver(s, g.GrantedBy, g.GrantedByName), when(g.GrantedAt)
	switch {
	case by != "":
		return fmt.Sprintf(" (delad av %s%s)", by, at)
	case at != "":
		return fmt.Sprintf(" (delad%s)", at)
	}
	return ""
}

// diffLines beskriver skillnaden mot stället root annars hade ärvt från.
// Tom rubrik betyder att det inte finns något att visa.
func diffLines(s *snapshot.Snapshot, root *snapshot.Resource, d *engine.Diff) (string, []string) {
	if d == nil {
		return "", nil
	}
	heading := fmt.Sprintf("Jämfört med %s, där %s annars hade ärvt ifrån:", res(d.From), res(root))
	links := liveLinks(s, root)
	if d.Same() && links > 0 {
		what := "en delningslänk"
		if links > 1 {
			what = fmt.Sprintf("%d delningslänkar", links)
		}
		return heading, []string{
			fmt.Sprintf("De fasta behörigheterna är desamma. Det som skiljer är %s.", what),
			"Slår man på arvet igen försvinner delningen, så den som bara kommer in med länk förlorar åtkomsten.",
		}
	}
	if d.Same() {
		return heading, []string{
			"Behörigheterna är exakt desamma. Arvet bröts men inget ändrades,",
			"så det går att slå på arvet igen utan att någon får eller förlorar åtkomst.",
		}
	}
	var out []string
	for _, g := range d.Added {
		out = append(out, fmt.Sprintf("+ Tillagt: %s – %s%s", principal(s, g.Principal), roleRight(g.Role), sharedText(s, g)))
	}
	for _, c := range d.Changed {
		out = append(out, fmt.Sprintf("~ Ändrat: %s – från %s till %s", principal(s, c.Principal), roleRight(c.From), roleRight(c.To)))
	}
	for _, g := range d.Removed {
		out = append(out, fmt.Sprintf("− Borttaget: %s – %s", principal(s, g.Principal), roleRight(g.Role)))
	}
	switch {
	case len(d.Copied) == 0:
		out = append(out, "Inget annat är kopierat därifrån.")
	case len(d.Copied) == 1:
		out = append(out, "Resten (1 behörighet) är kopierat därifrån.")
	default:
		out = append(out, fmt.Sprintf("Resten (%d behörigheter) är kopierat därifrån.", len(d.Copied)))
	}
	return heading, out
}

// liveLinks räknar delningslänkar direkt på resursen som inte har gått ut.
func liveLinks(s *snapshot.Snapshot, r *snapshot.Resource) int {
	n := 0
	for i := range s.Links {
		if l := &s.Links[i]; l.Resource == r.ID && !l.ExpiredAt(s.TakenAt) {
			n++
		}
	}
	return n
}

// summaryLines är sammanfattningen överst: om och hur mycket personen kommer
// åt, och var behörigheten bestäms.
func summaryLines(s *snapshot.Snapshot, r *engine.Result) []string {
	u, t := r.User, r.Resource
	firm, cond := r.Firm(), r.Conditional()
	var out []string
	switch {
	case len(firm) > 0:
		out = append(out, fmt.Sprintf("%s kommer åt %s på %s. Högsta behörighet: %s.", u.Name, def(t), vagar(len(firm)), best(firm)))
	case len(cond) > 0:
		out = append(out, fmt.Sprintf("%s har ingen fast åtkomst till %s.", u.Name, def(t)))
	default:
		out = append(out, fmt.Sprintf("%s kommer inte åt %s.", u.Name, def(t)))
	}
	links, pim := 0, 0
	for _, p := range cond {
		if p.Eligible {
			pim++
		} else {
			links++
		}
	}
	if links > 0 {
		out = append(out, fmt.Sprintf("Det finns %s som ger åtkomst om %s har fått en viss länk.", vagar(links), u.Name))
	}
	if pim > 0 {
		out = append(out, fmt.Sprintf("Det finns %s som ger åtkomst om %s slår på en roll (PIM).", vagar(pim), u.Name))
	}
	if l := rootLine(r.Resource, r.Root); l != "" {
		out = append(out, l)
	}
	return out
}

// rootLine säger var behörigheten för t bestäms, om det är värt att nämna.
func rootLine(t, root *snapshot.Resource) string {
	switch {
	case root != t && root.Parent != "":
		return fmt.Sprintf("Behörigheten för %s bestäms på %s, som har egna behörigheter.", def(t), res(root))
	case root != t:
		return fmt.Sprintf("Behörigheten för %s bestäms på %s.", def(t), res(root))
	case t.UniquePermissions && t.Parent != "":
		return fmt.Sprintf("%s har egna behörigheter och ärver inte.", capitalize(def(t)))
	}
	return ""
}

// noteLines är punkterna under "Att tänka på".
func noteLines(s *snapshot.Snapshot, r *engine.Result) []string {
	u := r.User
	var notes []string
	if u.Guest {
		notes = append(notes, fmt.Sprintf("%s är ett gästkonto (extern användare).", u.Name))
	}
	if r.Resource.Kind.Azure() {
		for _, p := range r.Paths {
			if p.GrantOn != r.Resource || p.InheritedFrom != "" {
				notes = append(notes, "I Azure ärvs roller alltid nedåt, och arvet går inte att stänga av längre ner. En roll måste tas bort där den sitter.")
				break
			}
		}
	}
	for _, n := range r.Notes {
		switch n.Kind {
		case engine.NoteDisabled:
			notes = append(notes, fmt.Sprintf("Kontot för %s är avstängt, så %s kan inte logga in just nu. Åtkomsten finns ändå kvar och gäller direkt om kontot slås på igen.", u.Name, u.Name))
		case engine.NoteExpiredLink:
			l := n.Link
			notes = append(notes, fmt.Sprintf("%s skapade%s en länk till %s som gick ut %s. Den ger ingen åtkomst längre.",
				userName(s, l.CreatedBy), when(l.Created), res(s.Resource(l.Resource)), l.Expires.Format(dateFmt)))
		case engine.NoteLinkBlocked:
			l := n.Link
			notes = append(notes, fmt.Sprintf("Det finns en länk till %s, men den når inte hit eftersom %s har egna behörigheter.",
				res(s.Resource(l.Resource)), res(n.BlockedBy)))
		}
	}
	return notes
}

// minimalLines föreslår ett litet antal ändringar som stänger alla fasta
// vägar. Tom inledning betyder att det inte behövs (högst en väg).
func minimalLines(s *snapshot.Snapshot, u *snapshot.User, firm int, plan engine.Plan) (string, []string) {
	if firm < 2 || len(plan.Minimal) == 0 {
		return "", nil
	}
	intro := fmt.Sprintf("Alla %d vägar måste stängas. Det räcker till exempel med de här %d ändringarna:", firm, len(plan.Minimal))
	if len(plan.Minimal) == 1 {
		intro = fmt.Sprintf("En enda ändring stänger alla %d vägar:", firm)
	}
	var items []string
	for _, c := range plan.Minimal {
		items = append(items, cutText(s, u, c))
	}
	return intro, items
}
