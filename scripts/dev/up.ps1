# scripts/dev/up.ps1 <task-id> (TICK-1256): the PowerShell twin of up.sh.
param([Parameter(Mandatory = $true)][string]$Task)
$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..\..')
if (-not (Test-Path 'deploy/compose/certs/ca.pem')) { make dev-ca; if ($LASTEXITCODE) { exit $LASTEXITCODE } }
make dev-secret-keys; if ($LASTEXITCODE) { exit $LASTEXITCODE }
go run ./tools/dev/kcpool up $Task
exit $LASTEXITCODE
