param([string]$Out)
while ($true) {
  try {
    $c = Get-Counter -Counter '\Processor(_Total)\% Processor Time','\PhysicalDisk(_Total)\Current Disk Queue Length','\PhysicalDisk(_Total)\% Disk Time','\Process(*)\% Processor Time' -SampleInterval 1 -MaxSamples 1 -ErrorAction SilentlyContinue
    $ts = (Get-Date).ToUniversalTime().ToString('HH:mm:ss')
    $cpu = ($c.CounterSamples | Where-Object { $_.Path -like '*processor(_total)*' }).CookedValue
    $dq = ($c.CounterSamples | Where-Object { $_.Path -like '*current disk queue length*' }).CookedValue
    $dt = ($c.CounterSamples | Where-Object { $_.Path -like '*% disk time*' }).CookedValue
    $top = $c.CounterSamples | Where-Object { $_.Path -like '*\process(*' -and $_.InstanceName -notin @('_total','idle') } | Sort-Object CookedValue -Descending | Select-Object -First 5 | ForEach-Object { '{0}={1:N0}' -f $_.InstanceName, $_.CookedValue }
    Add-Content -Path $Out -Encoding utf8 -Value ('{0} cpu={1:N1} diskq={2:N1} disktime={3:N0} top: {4}' -f $ts, $cpu, $dq, $dt, ($top -join ' '))
  } catch {}
  Start-Sleep -Seconds 1
}
