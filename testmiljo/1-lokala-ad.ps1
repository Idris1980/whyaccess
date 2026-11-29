<#
Steg 1 av testmiljön: skapar Lager-avdelningen i lokala AD.
Körs på domänkontrollanten som domänadministratör.

Skapar:
  OU        Exempelbolaget (direkt under domänen)
  Användare Erik Lund, Omar Haddad
  Grupp     Lager (säkerhetsgrupp, global) med Erik och Omar

Skriptet går att köra flera gånger; det som redan finns hoppas över.
Användarna får slumpade lösenord som inte visas – de behöver aldrig logga in.
#>
#Requires -Modules ActiveDirectory
$ErrorActionPreference = 'Stop'

$domain = Get-ADDomain
$ouPath = "OU=Exempelbolaget,$($domain.DistinguishedName)"
Write-Host "Domän: $($domain.DNSRoot)"

if (-not (Get-ADOrganizationalUnit -Filter "DistinguishedName -eq '$ouPath'" -ErrorAction SilentlyContinue)) {
    New-ADOrganizationalUnit -Name 'Exempelbolaget' -Path $domain.DistinguishedName -ProtectedFromAccidentalDeletion $false
    Write-Host "Skapade OU $ouPath"
}

function New-RandomPassword {
    $chars = 'abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789!#%&*?'
    -join (1..24 | ForEach-Object { $chars[(Get-Random -Maximum $chars.Length)] }) + 'Aa1!'
}

$users = @(
    @{ Sam = 'erik.lund';   Given = 'Erik'; Sur = 'Lund' },
    @{ Sam = 'omar.haddad'; Given = 'Omar'; Sur = 'Haddad' }
)
foreach ($u in $users) {
    if (Get-ADUser -Filter "SamAccountName -eq '$($u.Sam)'" -ErrorAction SilentlyContinue) {
        Write-Host "Finns redan: $($u.Sam)"
        continue
    }
    $pw = ConvertTo-SecureString (New-RandomPassword) -AsPlainText -Force
    New-ADUser -Name "$($u.Given) $($u.Sur)" -GivenName $u.Given -Surname $u.Sur `
        -SamAccountName $u.Sam -UserPrincipalName "$($u.Sam)@$($domain.DNSRoot)" `
        -DisplayName "$($u.Given) $($u.Sur)" -Path $ouPath -AccountPassword $pw -Enabled $true
    Write-Host "Skapade användare $($u.Given) $($u.Sur)"
}

if (-not (Get-ADGroup -Filter "Name -eq 'Lager'" -ErrorAction SilentlyContinue)) {
    New-ADGroup -Name 'Lager' -GroupScope Global -GroupCategory Security -Path $ouPath
    Write-Host 'Skapade gruppen Lager'
}
Add-ADGroupMember -Identity 'Lager' -Members 'erik.lund', 'omar.haddad'
Write-Host 'Erik och Omar är med i Lager'

Write-Host ''
Write-Host 'Klart. Nästa: ställ in Cloud Sync så att OU:t Exempelbolaget synkas till Entra.'
