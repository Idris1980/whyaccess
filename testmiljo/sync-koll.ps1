<#
Kontroll inför ny synk med Microsoft Entra Cloud Sync.
Körs på servern med synken i PowerShell som administratör. Skriptet LÄSER bara –
det ändrar ingenting. Resultatet sparas också i C:\Temp\sync-koll.txt.

Del 1  Vad finns installerat (gamla Entra Connect, agenten, tjänster)
Del 2  Nätet: alla adresser agenten behöver, även certifikatkontroller på port 80
Del 3  Riktiga HTTPS-anrop (fångar TLS-fel som ett enkelt porttest missar)
Del 4  Senaste felen från agenten i händelseloggen
#>
param([Parameter(Mandatory)][string]$TenantId)
New-Item -ItemType Directory -Force C:\Temp | Out-Null
$log = 'C:\Temp\sync-koll.txt'
Start-Transcript -Path $log -Force | Out-Null

function Write-Rubrik($t) { Write-Host ''; Write-Host "=== $t ===" -ForegroundColor Cyan }

Write-Rubrik 'Server'
$os = Get-CimInstance Win32_OperatingSystem
Write-Host "$($os.Caption) $($os.Version)   Tid: $(Get-Date -Format 'yyyy-MM-dd HH:mm:ss')"
$net = (Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\NET Framework Setup\NDP\v4\Full' -ErrorAction SilentlyContinue).Release
Write-Host ".NET Framework release: $net (528040 eller högre = 4.8)"

Write-Rubrik 'Del 1: Installerade synkprogram'
$keys = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*', 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*'
Get-ItemProperty $keys -ErrorAction SilentlyContinue |
    Where-Object { $_.DisplayName -match 'Entra|Azure AD|AAD|Provisioning Agent|Connect Sync|Application Proxy|Private Network' } |
    Select-Object DisplayName, DisplayVersion, InstallDate | Format-Table -AutoSize | Out-String | Write-Host

Write-Rubrik 'Del 1: Tjänster'
Get-Service -ErrorAction SilentlyContinue |
    Where-Object { $_.Name -match 'ADSync|AADConnect|Provisioning|WAUpdater|AzureADConnect' -or $_.DisplayName -match 'Entra|Azure AD Connect|Provisioning' } |
    Select-Object Name, DisplayName, Status, StartType | Format-Table -AutoSize | Out-String | Write-Host

Write-Rubrik 'Del 1: Agentens filer'
$agentDir = 'C:\Program Files\Microsoft Azure AD Connect Provisioning Agent'
if (Test-Path $agentDir) {
    $exe = Join-Path $agentDir 'AADConnectProvisioningAgent.exe'
    if (Test-Path $exe) { Write-Host "Agentversion: $((Get-Item $exe).VersionInfo.FileVersion)" }
    $pap = Get-ChildItem $agentDir -Recurse -Filter 'pap_connector*' -ErrorAction SilentlyContinue
    Write-Host "pap_connector_lib.dll: $(if ($pap) { $pap.FullName -join ', ' } else { 'SAKNAS' })"
} else {
    Write-Host 'Agentmappen finns inte (agenten är inte installerad).'
}

Write-Rubrik 'Del 2: Port 443 (HTTPS)'
$https = @(
    'login.microsoftonline.com', 'login.windows.net', 'graph.microsoft.com', 'management.azure.com',
    "$TenantId.registration.msappproxy.net", "$TenantId.msappproxy.net",
    'msappproxy.net', 'servicebus.windows.net', 'aadcdn.msftauth.net'
)
foreach ($h in $https) {
    $r = Test-NetConnection $h -Port 443 -WarningAction SilentlyContinue
    '{0,-62} {1}' -f $h, $(if ($r.TcpTestSucceeded) { 'OK' } elseif (-not $r.RemoteAddress) { 'HITTAS INTE (DNS)' } else { 'STOPPAD' }) | Write-Host
}

Write-Rubrik 'Del 2: Port 80 (certifikatkontroller)'
$http = 'crl3.digicert.com', 'crl4.digicert.com', 'ocsp.digicert.com', 'crl.microsoft.com', 'mscrl.microsoft.com',
        'oneocsp.microsoft.com', 'ocsp.msocsp.com', 'www.microsoft.com', 'ctldl.windowsupdate.com'
foreach ($h in $http) {
    $r = Test-NetConnection $h -Port 80 -WarningAction SilentlyContinue
    '{0,-62} {1}' -f $h, $(if ($r.TcpTestSucceeded) { 'OK' } elseif (-not $r.RemoteAddress) { 'HITTAS INTE (DNS)' } else { 'STOPPAD' }) | Write-Host
}

Write-Rubrik 'Del 3: Riktiga HTTPS-anrop'
foreach ($u in "https://$TenantId.registration.msappproxy.net/", 'https://login.microsoftonline.com/common/discovery/keys') {
    try {
        $resp = Invoke-WebRequest $u -UseBasicParsing -TimeoutSec 20 -ErrorAction Stop
        Write-Host "$u -> $($resp.StatusCode)"
    } catch {
        $code = $_.Exception.Response.StatusCode.value__
        if ($code) { Write-Host "$u -> svarar ($code) – anslutningen fungerar" }
        else { Write-Host "$u -> FEL: $($_.Exception.Message)" -ForegroundColor Yellow }
    }
}
Write-Host "Proxy (WinHTTP):"; netsh winhttp show proxy | Write-Host
foreach ($p in 'HKLM:\SOFTWARE\Microsoft\.NETFramework\v4.0.30319', 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\.NETFramework\v4.0.30319') {
    $v = Get-ItemProperty $p -ErrorAction SilentlyContinue
    Write-Host "$p  SchUseStrongCrypto=$($v.SchUseStrongCrypto) SystemDefaultTlsVersions=$($v.SystemDefaultTlsVersions)"
}

Write-Rubrik 'Del 4: Senaste fel från agenten (7 dagar)'
$since = (Get-Date).AddDays(-7)
Get-WinEvent -ListLog '*Provisioning*', '*AzureADConnect*' -ErrorAction SilentlyContinue | ForEach-Object {
    Get-WinEvent -FilterHashtable @{ LogName = $_.LogName; Level = 1, 2; StartTime = $since } -MaxEvents 5 -ErrorAction SilentlyContinue
} | Select-Object TimeCreated, LogName, Id, @{ n = 'Meddelande'; e = { ($_.Message -split "`n")[0] } } |
    Format-List | Out-String | Write-Host

Stop-Transcript | Out-Null
Write-Host ''
Write-Host "Klart. Hela resultatet finns i $log" -ForegroundColor Green
