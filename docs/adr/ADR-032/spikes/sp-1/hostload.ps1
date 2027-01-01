# Every 5 s: UTC time, CPU of the whole host in %, CPU used outside the WSL
# machine (everything but Docker) in threads. Stops when the stop file exists.
param([string]$Out, [string]$Stop)
$n = [Environment]::ProcessorCount; $prev = (Get-Process vmmemWSL -ErrorAction SilentlyContinue).CPU; $t0 = Get-Date
while (-not (Test-Path $Stop)) {
  $total = (Get-Counter '\Processor(_Total)\% Processor Time' -SampleInterval 5).CounterSamples[0].CookedValue
  $cpu = (Get-Process vmmemWSL -ErrorAction SilentlyContinue).CPU; $t = Get-Date
  $wsl = ($cpu - $prev) / ($t - $t0).TotalSeconds; $prev = $cpu; $t0 = $t
  '{0} {1:N0} {2:N1}' -f $t.ToUniversalTime().ToString('HH:mm:ss'), $total, ($total / 100 * $n - $wsl) | Out-File $Out -Append -Encoding ascii
}
