# Live recipe check: fetches every provider (or one) and reports card counts/issues.
# Usage: .\scripts\check-recipes.ps1
#        .\scripts\check-recipes.ps1 -HostName www.bbc.com
param([string]$HostName)

$root = Split-Path -Parent $PSScriptRoot
$port = 18080
$m = Select-String -Path (Join-Path $root 'settings.yaml') -Pattern '^\s*port:\s*(\d+)' | Select-Object -First 1
if ($m) { $port = [int]$m.Matches[0].Groups[1].Value }

$uri = "http://localhost:$port/api/recipes/check"
if ($HostName) { $uri += "?host=" + [uri]::EscapeDataString($HostName) }

$data = Invoke-RestMethod -Uri $uri -Method Get -TimeoutSec 600
$data.items | ForEach-Object {
    $detail = if ($_.issues) { $_.issues -join '; ' } elseif ($_.error) { $_.error } else { '' }
    "{0,-34} {1,-8} {2,4} cards  {3}" -f $_.host, $_.status, $_.cards, $detail
}
