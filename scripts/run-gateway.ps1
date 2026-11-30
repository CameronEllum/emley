# Launches the gateway with logs in data\gateway.log (rotated at 5 MB).
# Used by the "News Gateway" scheduled task; safe to run by hand too.
# The executable is built with -H windowsgui, so no console window appears.
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
New-Item -ItemType Directory -Force data | Out-Null
$log = Join-Path $root 'data\gateway.log'
if ((Test-Path $log) -and (Get-Item $log).Length -gt 5MB) {
    Move-Item -Force $log "$log.old"
}
# The app writes its own log (logging.go); do not redirect stdout here or the
# file would be opened twice.
& (Join-Path $root 'news-gateway.exe')
exit $LASTEXITCODE
