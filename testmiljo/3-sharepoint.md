# Steg 3 av testmiljön: SharePoint (för hand)

Görs efter steg 1 och 2. Allt sker i labbtenanten (här kallad **contoso.onmicrosoft.com**).

## A. Skapa webbplatsen Ekonomi (som administratör)

1. Öppna SharePoint admin center: https://contoso-admin.sharepoint.com
2. **Sites → Active sites → Create**.
3. Välj **Team site** och sedan alternativet **utan Microsoft 365-grupp**
   (”Team site (no Microsoft 365 group)” – ligger under *Browse more sites* / *Other options*).
4. Namn: `Ekonomi`. Primär administratör: ditt administratörskonto. Lägg till **Anna Berg** som ägare/administratör också.
5. Klicka **Finish**.

## B. Plantera felet: alla anställda får läsa

1. Öppna webbplatsen Ekonomi (https://contoso.sharepoint.com/sites/Ekonomi).
2. Kugghjulet → **Site permissions** → **Advanced permissions settings**.
3. Klicka **Ekonomi Visitors** → **New → Add users to this group** → skriv `Alla anställda` → **Share**.
4. Tillbaka: klicka **Ekonomi Owners** → lägg till gruppen `Ekonomi`.

## C. Lönemappen med egna behörigheter

1. **Documents** → **New → Folder** → `Löner`.
2. Ladda upp vilken fil som helst i Löner, döp den till `Lönelista 2026.xlsx`.
3. Markera mappen Löner → **⋯ → Manage access → Advanced settings**.
4. **Stop Inheriting Permissions** → OK.
5. Kryssa i **Ekonomi Visitors** och **Ekonomi Members** → **Remove User Permissions**.
   Kvar ska bara **Ekonomi Owners** finnas.

## D. Anna delar budgeten med konsulten (som Anna)

1. Ladda upp vilken fil som helst i **Documents** (inte i Löner) och döp den till `Budget 2027.xlsx`.
2. Logga in som **anna.berg@contoso.onmicrosoft.com** i ett privat fönster
   (tillfälligt lösenord från steg 2, du får byta det).
3. Öppna webbplatsen Ekonomi → Documents → markera `Budget 2027.xlsx` → **Share**.
4. Välj **Specific people**, skriv `Johan Strand`, sätt **Can view**, avmarkera e-postutskicket om det går → **Send**.

## Klart – det här ska verktyget hitta

| Fråga | Rätt svar |
|---|---|
| Varför kommer Erik åt budgeten? | Lager (från lokala AD) → Alla anställda → Ekonomi Visitors → läsrätt på webbplatsen |
| Varför kommer Johan åt budgeten? | Annas länk till Johan |
| Kommer Erik åt lönelistan? | Nej – Löner har egna behörigheter |
| Varför kommer Anna åt lönelistan? | Ekonomi → Ekonomi Owners |
