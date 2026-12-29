# Lint and race tests on InstaBox (`naval1`)

Agents run `golangci-lint` and `go test -race` on the shared InstaBox machine
`naval1`, not on the local host. The machine has 4 vCPU, 8 GB of memory and a
20 GB `/data` disk, which also holds the home directory and the Go caches.
NotificationSystem uses the same machine.

## Run

1. Check the space and who else is running:
   `instabox exec naval1 -- 'df -h /data; pgrep -ax "go|golangci-lint"'`.
2. Put your code in `/data/workspace/<issue key>` and nowhere else. Include
   `docs/`: some tests read files there.
3. Use the default Go caches. Do not set `GOCACHE` or `GOLANGCI_LINT_CACHE` to
   a folder of your own: the clean-up below only covers the default ones.
4. Start long runs with `instabox exec --background`, then wait for them in the
   foreground with `instabox jobs wait naval1 <job>`.
5. **At the end of the run, delete your folder:**
   `rm -rf /data/workspace/<issue key>`. Nothing else removes it.

In Git Bash, set `MSYS_NO_PATHCONV=1` first. Otherwise `/data/...` becomes a
Windows path.

## Disk space

Go has no size limit for its build cache; it only drops entries that were not
used for about five days. On 2026-12-29 one day of runs filled it to 12 GB and
left 482 MB free (TICK-1952).

A systemd user timer on `naval1`, `clear-go-cache.timer`, now checks every 10
minutes. When less than 8 GB is free, the Go build cache is over 1 GB and no Go
job is running, it clears the Go build and `golangci-lint` caches. It deletes
nothing else. Measured on 2026-12-29: `golangci-lint run ./...` with empty
caches took 91 seconds, and two lint runs plus a small race run wrote 2.2 GB.

- **What it did:** `journalctl --user -u clear-go-cache.service`.
- **Clear now, when no Go job runs:** `go clean -cache; golangci-lint cache clean`.
- **Known gap:** a run that starts in the seconds while the cache is being
  cleared can fail with a missing cache file. Run it again.
- **Still low on space afterwards:** list the largest folders with
  `du -xh --max-depth=3 /data | sort -rh | head`, and don't delete what isn't
  yours. A larger disk needs a paid plan, so the owner decides.

## Set it up again

Needed only if the machine is recreated. Save this as
`~/bin/clear-go-cache.sh` and make it executable:

```bash
#!/bin/bash
# Clears the Go build and golangci-lint caches when /data runs low and no Go job runs.
# TICK-1952; see docs/quality/instabox-lint-race.md in TicketingSystem.
min_free_mb=${MIN_FREE_MB:-8192}
free() { df --output=avail -BM /data | tail -1 | tr -dc 0-9; }
before=$(free)
[ "$before" -ge "$min_free_mb" ] && exit 0
[ "$(du -sm "$HOME/.cache/go-build" 2>/dev/null | cut -f1)" -gt 1024 ] 2>/dev/null || { echo "low on space (${before} MB), but the Go cache is not the cause"; exit 0; }
pgrep -x 'go|golangci-lint|compile|link|cgo|.*\.test' >/dev/null && { echo "a Go job is running; skipped"; exit 0; }
go clean -cache
golangci-lint cache clean
echo "cleared the Go caches: ${before} MB -> $(free) MB free"
```

`~/.config/systemd/user/clear-go-cache.service`:

```ini
[Service]
Type=oneshot
Environment=PATH=%h/bin:/usr/local/bin:/usr/bin:/bin
ExecStart=%h/bin/clear-go-cache.sh
```

`~/.config/systemd/user/clear-go-cache.timer`:

```ini
[Timer]
OnBootSec=2min
OnUnitActiveSec=10min

[Install]
WantedBy=timers.target
```

Then run `systemctl --user daemon-reload` and
`systemctl --user enable --now clear-go-cache.timer`.
