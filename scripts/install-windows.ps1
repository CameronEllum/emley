<#
  Windows setup for the news gateway.

    powershell -ExecutionPolicy Bypass -File scripts\install-windows.ps1

  1. Registers a per-user scheduled task "News Gateway" that starts the gateway
     at logon (hidden, restarts on crash, log in data\gateway.log).
  2. Firewall (needs admin; a UAC prompt appears): removes the broad
     "Allow from anywhere" rules Windows auto-created for gateway builds and adds
     one inbound rule that allows the gateway's TCP port only from the local
     subnet, on every network profile.

  Remove everything with:  scripts\install-windows.ps1 -Uninstall
#>
param(
    [switch]$FirewallOnly,
    [switch]$Uninstall
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $root 'news-gateway.exe'
$taskName = 'News Gateway'
$ruleName = 'News Gateway (local network only)'

$port = 18080
$m = Select-String -Path (Join-Path $root 'settings.yaml') -Pattern '^\s*port:\s*(\d+)' | Select-Object -First 1
if ($m) { $port = [int]$m.Matches[0].Groups[1].Value }

function Test-Admin {
    ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

function Set-FirewallRules {
    # Auto-created "Query User" rules for any news-gateway build allow every address on Public networks.
    Get-NetFirewallApplicationFilter | Where-Object { $_.Program -match 'news-gateway' } |
        Get-NetFirewallRule | Remove-NetFirewallRule
    Get-NetFirewallRule -DisplayName $ruleName -ErrorAction SilentlyContinue | Remove-NetFirewallRule
    if ($Uninstall) { return }
    New-NetFirewallRule -DisplayName $ruleName -Direction Inbound -Action Allow -Protocol TCP `
        -LocalPort $port -Program $exe -RemoteAddress LocalSubnet -Profile Any | Out-Null
    Write-Host "Firewall: TCP $port allowed from the local subnet only."
}

if ($FirewallOnly) {
    Set-FirewallRules
    exit 0
}

# --- scheduled task (current user, no admin needed) ---
Get-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue | Unregister-ScheduledTask -Confirm:$false
if (-not $Uninstall) {
    $psArgs = "-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File `"$(Join-Path $PSScriptRoot 'run-gateway.ps1')`""
    $action = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument $psArgs -WorkingDirectory $root
    $trigger = New-ScheduledTaskTrigger -AtLogOn -User "$env:USERDOMAIN\$env:USERNAME"
    $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries `
        -StartWhenAvailable -MultipleInstances IgnoreNew -ExecutionTimeLimit ([TimeSpan]::Zero) `
        -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)
    $principal = New-ScheduledTaskPrincipal -UserId "$env:USERDOMAIN\$env:USERNAME" -LogonType Interactive -RunLevel Limited
    Register-ScheduledTask -TaskName $taskName -Action $action -Trigger $trigger -Settings $settings -Principal $principal | Out-Null
    Write-Host "Scheduled task '$taskName' registered (starts at logon)."
}

# --- firewall (elevate if needed) ---
if (Test-Admin) {
    Set-FirewallRules
} else {
    Write-Host 'Requesting administrator rights for the firewall rules (UAC prompt)...'
    $a = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', "`"$PSCommandPath`"", '-FirewallOnly')
    if ($Uninstall) { $a += '-Uninstall' }
    Start-Process powershell.exe -Verb RunAs -Wait -ArgumentList $a
}

if (-not $Uninstall) {
    Get-Process news-gateway -ErrorAction SilentlyContinue | Stop-Process -Force
    Start-Sleep -Seconds 1
    Start-ScheduledTask -TaskName $taskName
    Write-Host 'Gateway started.'
}