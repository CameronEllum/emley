# Rebuilds news-gateway.exe (no console window) and restarts the scheduled task.
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
Stop-ScheduledTask -TaskName 'News Gateway' -ErrorAction SilentlyContinue
Get-Process news-gateway -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Sleep -Seconds 1
go build -ldflags "-H windowsgui" -o news-gateway.exe .
if ($LASTEXITCODE -ne 0) { throw 'build failed' }
Start-ScheduledTask -TaskName 'News Gateway'
Write-Host 'Restarted in the background; logs: data\gateway.log'
