<#
Steg 2 av testmiljön: skapar molndelen av testföretaget i Entra.
Körs på din vanliga dator, EFTER att steg 1 har synkats upp med Cloud Sync
(gruppen Lager måste synas i Entra).

Kör:       .\2-entra.ps1 -TenantId KATALOG-ID -Domain contoso.onmicrosoft.com
Utan synk: lägg till -UtanSynk
  skapar då även Erik Lund, Omar Haddad och gruppen Lager direkt i molnet.

Skapar:
  Användare Anna Berg (får Business Basic och ett tillfälligt lösenord),
            Lisa Holm, Johan Strand
  Grupp    Ekonomi        (säkerhetsgrupp) med Anna
  Grupp    Alla anställda (säkerhetsgrupp) med grupperna Lager och Ekonomi samt Lisa

Skriptet stoppar direkt om du är inloggad i någon annan tenant än den du anger.
Det går att köra flera gånger; det som redan finns hoppas över.

Kräver modulen Microsoft.Graph.Authentication:
  Install-Module Microsoft.Graph.Authentication -Scope CurrentUser
#>
#Requires -Modules Microsoft.Graph.Authentication
param(
    [Parameter(Mandatory)][string]$TenantId,
    [Parameter(Mandatory)][string]$Domain,
    [switch]$UtanSynk
)
$ErrorActionPreference = 'Stop'

$ExpectedDomain = $Domain

Connect-MgGraph -TenantId $TenantId -Scopes 'User.ReadWrite.All', 'Group.ReadWrite.All', 'Organization.Read.All' -NoWelcome

# Spärr: rör ingenting om det är fel tenant.
$org = (Invoke-MgGraphRequest GET 'v1.0/organization?$select=verifiedDomains').value[0]
$domains = $org.verifiedDomains | ForEach-Object { $_.name }
if ($domains -notcontains $ExpectedDomain) {
    Disconnect-MgGraph | Out-Null
    throw "Fel tenant! Väntade $ExpectedDomain men fick: $($domains -join ', '). Inget har ändrats."
}
Write-Host "Rätt tenant: $ExpectedDomain"

function Get-UserByUpn($upn) {
    $r = Invoke-MgGraphRequest GET "v1.0/users?`$filter=userPrincipalName eq '$upn'&`$select=id,displayName"
    if ($r.value.Count -gt 0) { return $r.value[0] }
}
function Get-GroupByName($name) {
    $r = Invoke-MgGraphRequest GET "v1.0/groups?`$filter=displayName eq '$name'&`$select=id,displayName"
    if ($r.value.Count -gt 1) { throw "Det finns flera grupper som heter $name – rensa först." }
    if ($r.value.Count -eq 1) { return $r.value[0] }
}
function New-RandomPassword {
    $chars = 'abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789!#%&*?'
    -join (1..16 | ForEach-Object { $chars[(Get-Random -Maximum $chars.Length)] }) + 'Aa1!'
}

$annaPassword = $null
$people = @(
    @{ Nick = 'anna.berg';    Name = 'Anna Berg' },
    @{ Nick = 'lisa.holm';    Name = 'Lisa Holm' },
    @{ Nick = 'johan.strand'; Name = 'Johan Strand' }
)
if ($UtanSynk) {
    $people += @{ Nick = 'erik.lund';   Name = 'Erik Lund' }
    $people += @{ Nick = 'omar.haddad'; Name = 'Omar Haddad' }
}
$ids = @{}
foreach ($p in $people) {
    $upn = "$($p.Nick)@$ExpectedDomain"
    $u = Get-UserByUpn $upn
    if ($u) {
        Write-Host "Finns redan: $($p.Name)"
    } else {
        $pw = New-RandomPassword
        $u = Invoke-MgGraphRequest POST 'v1.0/users' -Body @{
            accountEnabled    = $true
            displayName       = $p.Name
            mailNickname      = $p.Nick
            userPrincipalName = $upn
            usageLocation     = 'SE'
            passwordProfile   = @{ password = $pw; forceChangePasswordNextSignIn = $true }
        }
        if ($p.Nick -eq 'anna.berg') { $annaPassword = $pw }
        Write-Host "Skapade användare $($p.Name)"
    }
    $ids[$p.Nick] = $u.id
}

# Business Basic till Anna, så att hon kan använda SharePoint och dela filer.
$sku = (Invoke-MgGraphRequest GET 'v1.0/subscribedSkus').value |
    Where-Object { $_.skuPartNumber -eq 'O365_BUSINESS_ESSENTIALS' } | Select-Object -First 1
if (-not $sku) { throw 'Hittar inte Business Basic (O365_BUSINESS_ESSENTIALS) i tenanten.' }
$annaLic = (Invoke-MgGraphRequest GET "v1.0/users/$($ids['anna.berg'])/licenseDetails").value |
    Where-Object { $_.skuId -eq $sku.skuId }
if ($annaLic) {
    Write-Host 'Anna har redan Business Basic'
} else {
    Invoke-MgGraphRequest POST "v1.0/users/$($ids['anna.berg'])/assignLicense" -Body @{
        addLicenses = @(@{ skuId = $sku.skuId }); removeLicenses = @()
    } | Out-Null
    Write-Host 'Gav Anna Business Basic'
}

function New-TestGroup($name, $nick) {
    $g = Get-GroupByName $name
    if ($g) { Write-Host "Finns redan: gruppen $name"; return $g }
    $g = Invoke-MgGraphRequest POST 'v1.0/groups' -Body @{
        displayName = $name; mailNickname = $nick; mailEnabled = $false; securityEnabled = $true
    }
    Write-Host "Skapade gruppen $name"
    return $g
}
function Add-TestMember($group, $memberId, $label) {
    $existing = (Invoke-MgGraphRequest GET "v1.0/groups/$($group.id)/members?`$select=id").value | ForEach-Object { $_.id }
    if ($existing -contains $memberId) { Write-Host "  $label är redan med i $($group.displayName)"; return }
    Invoke-MgGraphRequest POST "v1.0/groups/$($group.id)/members/`$ref" -Body @{
        '@odata.id' = "https://graph.microsoft.com/v1.0/directoryObjects/$memberId"
    } | Out-Null
    Write-Host "  La till $label i $($group.displayName)"
}

if ($UtanSynk) {
    $lager = New-TestGroup 'Lager' 'lager'
    Add-TestMember $lager $ids['erik.lund'] 'Erik Lund'
    Add-TestMember $lager $ids['omar.haddad'] 'Omar Haddad'
} else {
    $lager = Get-GroupByName 'Lager'
    if (-not $lager) { throw 'Gruppen Lager syns inte i Entra än. Kör steg 1 och vänta på synken först (eller kör med -UtanSynk).' }
}
$ekonomi = New-TestGroup 'Ekonomi' 'ekonomi'
$alla    = New-TestGroup 'Alla anställda' 'alla-anstallda'
Add-TestMember $ekonomi $ids['anna.berg'] 'Anna Berg'
Add-TestMember $alla $lager.id 'gruppen Lager'
Add-TestMember $alla $ekonomi.id 'gruppen Ekonomi'
Add-TestMember $alla $ids['lisa.holm'] 'Lisa Holm'

Write-Host ''
Write-Host 'Klart. Johan Strand (konsulten) är med flit inte med i någon grupp.'
if ($annaPassword) {
    Write-Host ''
    Write-Host "Annas tillfälliga lösenord (byts vid första inloggningen): $annaPassword"
    Write-Host "Logga in som anna.berg@$ExpectedDomain i ett privat webbläsarfönster."
}
Disconnect-MgGraph | Out-Null
