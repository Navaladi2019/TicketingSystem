# Waits until the host is under 30% CPU for 15 s, at most $Max seconds.
param([int]$Max = 180)
$ok = 0; $end = (Get-Date).AddSeconds($Max); $v = 0
while ((Get-Date) -lt $end -and $ok -lt 3) { $v = (Get-Counter '\Processor(_Total)\% Processor Time' -SampleInterval 5).CounterSamples[0].CookedValue; if ($v -lt 30) { $ok++ } else { $ok = 0 } }
"host before the run: $([int]$v)% CPU, quiet: $($ok -eq 3)"
