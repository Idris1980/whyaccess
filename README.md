# whyaccess

Förklarar i vanlig svenska **varför en person kommer åt en fil, mapp eller webbplats** i Microsoft 365, **eller en resurs i Azure** – och vad som stänger varje väg.

> Erik Lund är med i gruppen ”Lager”,
> som är med i gruppen ”Alla anställda”,
> som är med i SharePoint-gruppen ”Ekonomi – besökare”,
> som har läsrätt på webbplatsen ”Ekonomi”.
>
> Så stänger du den här vägen:
> • Ta ut gruppen ”Lager” ur gruppen ”Alla anställda” (påverkar 2 personer). Stänger även väg 2.
> • …

![whyaccess visar åtkomster att gå igenom till vänster. Till höger står att vem som helst med länken kan läsa Prislista 2027.pdf, varför den är med och hur länken tas bort](docs/whyaccess.webp)

*Bilden visar det påhittade företaget som följer med programmet. Välj Prova med ett påhittat företag för att klicka runt själv.*

**Status:** under utveckling. Provat mot en riktig miljö: Entra, SharePoint med delningslänkar, synk från lokala AD, granskningsloggar i Entra och Purview, och roller och PIM i en Azure-prenumeration. Hanteringsgrupper är hittills bara provade mot testdata.

*In English: whyaccess explains, in plain Swedish, why a person can open a file, folder or site in Microsoft 365 or a resource in Azure – nested groups, SharePoint groups, sharing links, broken inheritance, Azure RBAC and PIM – and which change closes each path. It reads only, runs on your own computer and sends nothing anywhere.*

## Varför

Frågan ”varför kommer den här personen åt det här?” tar ofta timmar att reda ut: grupper inuti grupper, SharePoint-grupper, gamla delningslänkar, mappar som har brutit arvet, roller i Azure som sitter tre nivåer upp. Befintliga rapporter visar listor. whyaccess visar **vägen** och **var den kan klippas**.

## Vad det kan

- **`explain`** – alla vägar från en person till en resurs, med förklaring och ändringar som stänger varje väg
  - visar när en ändring stänger flera vägar, och minsta antalet ändringar som tar bort all fast åtkomst
  - varnar när en grupp kommer från lokala AD (ändras där) eller är dynamisk (ändra regeln)
  - när arvet är brutet: visar exakt vad som skiljer mot stället resursen annars hade ärvt från
  - avstängda konton, gäster, utgångna länkar och länkar som inte når fram
- **Azure** – rolltilldelningar på hanteringsgrupper, prenumerationer, resursgrupper och resurser
  - visar var rollen sitter och att den gäller allt under (arvet går inte att stänga av i Azure)
  - roller som kan slås på i PIM visas som villkorade vägar
  - rollens styrka räknas ut ur vad den får göra, så även egna roller blir rätt: läsa, ändra, eller ändra och ge andra åtkomst
- **Granskningsloggar** (`-audit`) – vem som gjorde det och när, direkt i förklaringen:
  - vem som delade en fil eller mapp, eller skapade en länk (Purview)
  - vem som lade någon i en grupp, eller om det var synken från lokala AD (Entra)
  - vem som gav en roll i Azure (det sparas på rollen och läses alltid; aktivitetsloggen fyller i det som saknas)
- **`who`** – alla som kommer åt en resurs, med behörighet och kortaste väg
- **`review`** – ”Titta här först”: åtkomsterna som är värda en fråga, viktigast först. Länkar för vem som helst, gäster, grupper som når halva organisationen, delningar äldre än ett år, ständiga ägarroller i Azure och avstängda konton. Varje punkt säger varför den är med och vem man kan fråga
- **`serve`** – en webbsida på den egna datorn (127.0.0.1) med träd, personval och vägarna som en kedja av rutor
- **`whyaccess`** (utan något efter) – programmet i ett eget fönster: logga in, välj webbplatser och se resultatet. Det går också att klistra in en länk till en enda fil
- **`collect`** – läser en ögonblicksbild från Microsoft 365: användare, grupper, SharePoint-webbplatser, bibliotek, mappar, filer och delningslänkar, och med `-azure` även rollerna i Azure

## Kom igång

Ingen installation och ingen egen appregistrering behövs.

**Det här behöver kontot**

| För att | Behövs |
|---|---|
| godkänna appen, första gången i organisationen | *Global administratör* (eller *Privileged Role Administrator*) |
| se behörigheterna på en SharePoint-webbplats | administratör för webbplatsen – Global administratör räcker inte automatiskt |
| se vem som lade till någon i en grupp | *Reports Reader* (ingår i Global administratör) |
| se roller i Azure | *Reader* på prenumerationen |

**1. Ladda ner.** Under [Releases](https://github.com/Idris1980/whyaccess/releases), ta `whyaccess-windows-amd64.exe` under den senaste versionen. Filen är hela programmet. (Det finns också versioner för macOS och Linux.)

**2. Starta.** Dubbelklicka på filen. Programmet är inte kodsignerat, så Windows varnar första gången: *Mer info* → *Kör ändå*. whyaccess öppnas i ett eget fönster. Vill du bara titta först, välj *Prova med ett påhittat företag*.

**3. Logga in.** Klicka på *Logga in med Microsoft*. Webbläsaren öppnar Microsofts inloggning, där du väljer konto. Gå sedan tillbaka till fönstret. Hör kontot till flera organisationer skriver du vilken det gäller under *Fler val*.

**4. Godkänn appen, bara första gången i organisationen.** Microsoft visar *whyaccess* från *idrisaltun.com*, vilka läsbehörigheter appen ber om och en länk till [integritetspolicyn](https://idrisaltun.com/whyaccess/integritet/).
- Är du Global administratör: kryssa i *Godkänn för organisationens räkning* och klicka *Godkänn*. Då slipper alla andra i organisationen rutan.
- Annars får du beskedet att en administratör måste godkänna. Klicka på frågan om godkännande i fönstret och sedan *Öppna godkännandet som administratör*. En Global administratör loggar in där en gång. Logga sedan in som vanligt med ditt eget konto.

**5. Välj vad som ska läsas.** Programmet visar webbplatserna kontot ser. Det visar också vilka grupper som har en webbplats kontot inte kommer åt. Undrar du bara över en fil klistrar du in länken till den i stället.

**6. Gå igenom listan.** Till vänster står åtkomsterna som är värda en fråga. Till höger ser du varför den valda är med och vilka som kan komma in. Klicka på ett namn för att se varför just den personen kommer in. *Tillbaka* tar dig till där du var. Under *Alla filer* kan du välja vilken fil som helst. Där leder *Ta bort behörigheter* till rätt ställe i SharePoint.

Svara sedan på frågan *Ska det vara så här?*

- **Nej** visar hur du tar bort åtkomsten och öppnar rätt sida hos Microsoft.
- **Ja** bockar av den. Du skriver varför. Den kommer tillbaka om åtkomsten blir större, till exempel om läsa blir redigera eller om en gäst tillkommer. Annars kommer frågan tillbaka efter ett år.
- **Vet inte** ger ett färdigt meddelande att skicka till den som vet.

**7. Kontrollera att den är borta.** whyaccess ändrar ingenting själv. När du har gjort ändringen klickar du på *Jag har gjort det, kontrollera*. Då läses allt om i bakgrunden och du får svar på samma sida. *Uppdatera* läser också om utan att du behöver lämna sidan.

**8. Ta fram rapporten.** Under *Historik* står vad som är borttaget och godkänt, när och vem som bekräftade det. *Skriv ut eller spara som PDF* ger en rapport att skicka vidare. En borttagning antecknas först när whyaccess har läst om och sett att åtkomsten är borta, så kontrollera innan du stänger programmet.

**9. Stäng fönstret** när du är klar. Då avslutas programmet och allt som lästs försvinner. Godkännanden och historik finns kvar. Vill du behålla det väljer du *Mer* och *Spara genomgången* först.

**Mer, från PowerShell**

```
cd $HOME\Downloads
.\whyaccess-windows-amd64.exe start -azure
```

Azure finns också som en kryssruta i fönstret. Vem som delade filer kommer ur Purview, som kräver en sökning:

```
.\whyaccess-windows-amd64.exe collect -audit -out snapshot.json
.\whyaccess-windows-amd64.exe serve -snapshot snapshot.json
```

Se [Läsa en riktig miljö](#läsa-en-riktig-miljö) för alla val.

**Kontrollera filen (valfritt).** Varje fil i en release har ett signerat ursprung som visar att den byggdes från koden här:

```
gh attestation verify whyaccess-windows-amd64.exe --repo Idris1980/whyaccess
```

Vill du hellre ha en egen app i den egna organisationen, se [Egen appregistrering](#egen-appregistrering).

## Bygga

Kräver Go 1.27 eller senare.

```
go build -o bin/whyaccess.exe ./cmd/whyaccess
go test ./...
```

Ikonen och Windows-manifestet ligger i `cmd/whyaccess/winres`. Ändras de byggs `.syso`-filerna om därifrån, i mappen `cmd/whyaccess`:

```
go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64,arm64
```

## Prova utan Microsoft 365

`testdata/exempelbolaget.json` är ett påhittat företag (Exempelbolaget AB) med planterade fel:

```
.\bin\whyaccess.exe explain -snapshot testdata\exempelbolaget.json -user erik -resource budget
.\bin\whyaccess.exe review  -snapshot testdata\exempelbolaget.json
.\bin\whyaccess.exe who     -snapshot testdata\exempelbolaget.json -resource lonelista
.\bin\whyaccess.exe explain -snapshot testdata\exempelbolaget.json -user sara -resource kv-ekonomi
.\bin\whyaccess.exe serve   -snapshot testdata\exempelbolaget.json
```

## Läsa en riktig miljö

### Egen appregistrering

Behövs bara om du bygger programmet själv eller inte vill använda den gemensamma appen. Skapa en appregistrering i Entra ID:

- **Konton:** endast den egna organisationen
- **Omdirigering:** *Public client/native* med `http://localhost`
- **Allow public client flows:** på (för inloggning med kod, `-device`)
- **Delegerade behörigheter**, med administratörsgodkännande:
  - Microsoft Graph: `User.Read`, `User.Read.All`, `Group.Read.All` (eller `GroupMember.Read.All`), `Sites.Read.All`
  - SharePoint: `AllSites.Read` – för medlemmarna i webbplatsernas egna grupper
  - Azure Service Management: `user_impersonation` – bara om Azure ska läsas (`-azure`)
  - Microsoft Graph: `AuditLog.Read.All` och `AuditLogsQuery-SharePoint.Read.All` – bara för granskningsloggarna (`-audit`)

Inga hemliga nycklar och inga skrivbehörigheter. Appen gör bara det inloggade kontot får göra, och programmet gör bara läsanrop – utom sökningen i granskningsloggen med `-audit`, se nedan.

### Snabbast: bara starta

```
.\bin\whyaccess.exe
```

Programmet öppnas i ett eget fönster i Edge eller Chrome, utan flikar och adressfält. Finns ingen av dem blir det en vanlig flik. Med en färdig release loggar man in direkt i den organisation kontot hör till. Har du byggt det själv skriver du organisationen (domän, t.ex. `contoso.onmicrosoft.com`, eller katalog-id) och din egen apps program-id under *Fler val*. De sparas till nästa gång.

Vem som lade till medlemmar i grupper tas med om kontot får läsa granskningsloggen i Entra. Vem som delade (Purview) kräver `collect -audit`.

Allt finns bara i minnet tills du själv väljer *Spara*. Programmet avslutas när fönstret stängs.

### Läsa allt på en gång

```
.\bin\whyaccess.exe collect -tenant TENANT-ID -client APP-ID -out snapshot.json
.\bin\whyaccess.exe collect -tenant TENANT-ID -client APP-ID -site https://contoso.sharepoint.com/sites/Ekonomi -out snapshot.json
```

Utan `-site` läses alla webbplatser kontot ser. Kontot behöver vara administratör för webbplatserna för att se deras behörigheter.

```
.\bin\whyaccess.exe collect -tenant TENANT-ID -client APP-ID -azure -out snapshot.json
.\bin\whyaccess.exe collect -tenant TENANT-ID -client APP-ID -no-sharepoint -subscription Produktion -out snapshot.json
```

`-azure` läser alla prenumerationer kontot ser; `-subscription` begränsar till en eller flera. Kontot behöver rollen **Reader** på prenumerationerna, eller på en hanteringsgrupp ovanför för att även se hanteringsgrupperna. Går de inte att läsa hamnar rollerna därifrån på prenumerationen, med en anteckning om var de egentligen sitter.

```
.\bin\whyaccess.exe collect -tenant TENANT-ID -client APP-ID -azure -audit -out snapshot.json
```

`-audit` läser tre granskningsloggar:

| Logg | Vad | Hur långt bakåt | Kontot behöver |
|---|---|---|---|
| Purview | vem som delade filer och mappar, och skapade länkar | 180 dagar | rollen *Audit Reader* (eller *View-Only Audit Logs*) i Purview |
| Entra | vem som lade till medlemmar i grupper | 7 dagar, 30 med Entra ID P1/P2 | rollen *Reports Reader* (eller *Security Reader*) i Entra |
| Azure | vem som gav roller | så länge rollen finns (aktivitetsloggen 90 dagar) | rollen *Reader* på prenumerationen |

**Purview kräver en sökning.** Med `-audit` ber whyaccess Purview starta en sökning i granskningsloggen. Det är det enda anropet som inte är en ren läsning: sökningen ändrar ingenting i filer, grupper eller behörigheter, men den sparas och syns i Purview under *Granskning*. Utan `-audit` gör programmet bara läsningar.

Sökningen kan ta allt från några minuter till en timme. whyaccess väntar i upp till 20 minuter (`-audit-wait`). Hinner den inte bli klar sparas ögonblicksbilden ändå, och programmet skriver ut ett `-audit-query`-id. Kör samma kommando igen senare med det tillagt så hämtas svaret utan att en ny sökning startas.

En logg som inte går att läsa (fel roll, saknad licens) skrivs ut och hoppas över; resten läses ändå.

`-rest` läser behörigheterna med SharePoints eget gränssnitt i stället för Graph. Det kräver `AllSites.FullControl` och finns för jämförelse.

## Integritet

En ögonblicksbild innehåller namn och e-postadresser för riktiga personer, och med `-audit` även vem som gjorde vad och när. Den sparas bara lokalt, `.gitignore` stoppar `snapshot*.json`, och webbsidan nås bara från den egna datorn.

Webbsidan kräver dessutom en hemlig nyckel som skapas varje gång programmet startar och finns i adressen det öppnar. Första besöket byter nyckeln mot en kaka i just den webbläsaren. Så kan inte heller andra som är inloggade på samma dator, till exempel på en terminalserver, öppna sidan. Startas programmet om byts nyckeln, så gamla bokmärken slutar fungera.

Åtkomsterna du har svarat *Ja* på sparas i `beslut.json` i mappen `whyaccess` bland användarens egna inställningar (`%APPDATA%` i Windows). Där står vilken åtkomst det gäller, anledningen, vem som beslutade och när. Besluten finns bara på den datorn och delas inte med kollegor.

Historiken sparas i `historik.jsonl` i samma mapp. Där står namn på personer, platser, vem som bekräftade och när. whyaccess lägger bara till rader och ändrar aldrig gamla, men filen är en vanlig fil som den som använder datorn kan ändra. Den är alltså en arbetslogg och ersätter inte Microsofts granskningslogg. Vill du ta bort historiken raderar du filen.

Programmet skickar ingenting till mig eller någon annan. Hela integritetspolicyn: [idrisaltun.com/whyaccess/integritet](https://idrisaltun.com/whyaccess/integritet/) ([in English](https://idrisaltun.com/whyaccess/privacy/)).

## Kända begränsningar

- ”Titta här först” gissar vad som är känsligt från namnen på filer och mappar. Innehållet läses inte. Ordningen är en bedömning, inget mått på risk.
- ”Titta här först” tar bara med det som är inläst och säger vilka webbplatser som saknas. Det går att se för Microsoft 365-grupper. En webbplats utan grupp, till exempel för en privat kanal, kan saknas utan att det syns.
- Den som inte är ägare till en webbplats får bara se en del av behörigheterna. Programmet skriver då att webbplatsen bara är delvis läst.
- Graph säger inte om ett avstängt konto är en delad postlåda. Sådana är avstängda med flit men kommer ändå med i listan.
- En länk till en extern person som inte finns som gäst i katalogen syns inte.
- Graph berättar inte **vem** som delade en fil eller **när**; det kommer från granskningsloggen med `-audit`, och bara så långt bakåt som loggen sparar. Det som är äldre visas utan vem och när.
- Granskning: en länk får vem och när bara när det är tydligt vilken länk händelsen gäller (en länk av samma sort på samma fil).
- Granskning: tillägg i SharePoint-gruppers medlemslistor läses inte, bara grupper i Entra.
- Granskning: när en roll i Azure har skapats av ett program eller ett skript visas bara när, inte vem.
- Behörigheter på själva webbplatsen syns via biblioteken när Graph används.
- Systembibliotek (Site Assets, Style Library m.fl.) syns inte via Graph.
- Underwebbplatser läses som egna webbplatser.
- Azure: nekande tilldelningar (deny assignments) och villkor på rolltilldelningar (ABAC) läses inte, så en roll kan visas trots att ett villkor begränsar den.
- Azure: roller till tjänstekonton och hanterade identiteter tas inte med, bara personer och grupper. Loggen säger hur många som hoppades över.
- Azure: roller i Entra ID (t.ex. Global administratör) och de gamla klassiska administratörerna läses inte.
- Azure: roller som kan slås på (PIM) kräver att kontot får läsa dem; annars skriver `collect` det och fortsätter utan dem.

## Testmiljö

`testmiljo/` innehåller skript för att bygga upp testföretaget i en egen labbtenant (lokala AD, Entra och SharePoint) och för att felsöka synken mellan lokala AD och Entra. Tenanten anges när skripten körs, till exempel `.\2-entra.ps1 -TenantId KATALOG-ID -Domain contoso.onmicrosoft.com`, och skriptet stoppar om du är inloggad någon annanstans. Kör dem bara i en labbtenant.

## Uppbyggnad

```
cmd/whyaccess      kommandona (collect, explain, who, serve)
internal/snapshot  formatet för en ögonblicksbild, med kontroll
internal/engine    räknar ut vägar, ändringar och skillnader
internal/sv        texten på svenska (och vyerna till webbsidan)
internal/collect   läser från Microsoft Graph, SharePoint och Azure
internal/web       den lokala webbsidan
testdata           det påhittade testföretaget
```
