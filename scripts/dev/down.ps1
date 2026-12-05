# scripts/dev/down.ps1 <task-id> [-Purge] (TICK-1256): the PowerShell twin of down.sh.
param([Parameter(Mandatory = $true)][string]$Task, [switch]$Purge)
$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..\..')
if ($Purge) { go run ./tools/dev/kcpool down -purge $Task } else { go run ./tools/dev/kcpool down $Task }
exit $LASTEXITCODE
