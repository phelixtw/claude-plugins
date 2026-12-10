---
name: setup
description: Use right after installing the agent-perform plugin (first-run setup, prompted by its SessionStart reminder), or when the dashboard or the Claude Mod is not working.
version: 2.0.0
author: Phelix Chen
license: MIT
---

# agent-perform setup / troubleshooting

## First run

Run these checks and report each as ✅ / ❌ in one line:

1. Container engine: `command -v podman || command -v docker` (also look in /opt/homebrew/bin,
   /usr/local/bin and /Applications/Docker.app/Contents/Resources/bin). The dashboard runs only in a
   container; without Podman or Docker it never starts.
2. Dashboard: `curl -s -m 2 -D - -o /dev/null localhost:<port>/health` answers with `X-AP-Container: 1`.
   The port is 8787 unless `AGENT_PERFORM_PORT` or `~/.config/agent-perform/port` sets another one
   (1024-65535); the dashboard, its container and the Claude Mod's links all follow that setting.
3. bin/ap: `"$ROOT/bin/ap" --version` where
   `ROOT=$(ls -d ~/.claude/plugins/cache/*/agent-perform/*/ | sort -V | tail -1)`.
   The per-call hooks (poll gate, Claude Mod/statusline, `/context` probe) run as
   `bin/ap`, a Go binary that ships prebuilt in the plugin for Apple Silicon
   (darwin/arm64) only. The Claude Mod (`hooks/auto_recap.tsx`, loaded
   via `modules` in `hooks/hooks.json`) runs `bin/ap scorecard --mod`, so it
   needs this check too.

Fix any ❌ with the matching section below. When the checks pass, run
`touch ~/.claude/agent-perform-setup-done` so the SessionStart reminder stops,
and tell the user the Claude Mod appears above the prompt from the next
session. If any leftover listed under "Old installs" exists, mention it so the
user can remove it by hand.

Most of this plugin wires itself up on the first session after install: the
hooks register via `hooks/hooks.json`, and a `SessionStart` hook starts the
`localhost:8787` dashboard; the live display is the Claude Mod above the
prompt. This doc only covers what that automation cannot safely do for you.

## Statusline (only where the Claude Mod does not load)

The Claude Mod is the live display, so nothing wires a statusline.
To get the same rows as a statusline, add this to
`~/.claude/settings.json` yourself:

```json
{
  "statusLine": {
    "type": "command",
    "command": "\"$(ls -d $HOME/.claude/plugins/cache/*/agent-perform/*/ | sort -V | tail -1)bin/ap\" statusline"
  }
}
```

If you want both statuslines, most people just have their existing script
pipe the same stdin into this one's `bin/ap scorecard` as a second command.

## bin/ap does not run

`bin/ap` is built for Apple Silicon (darwin/arm64) only. On another platform
(`uname -sm` is not `Darwin arm64`) the Claude Mod, the poll gate and the `/context`
probe stay off; tell the user this platform is not supported. On Apple Silicon,
a "bad CPU type" or "killed" error means the plugin copy is damaged: reinstall
the plugin.

## Dashboard not showing anything at localhost:<port>

The dashboard runs from the image `ghcr.io/phelixtw/agent-perform-dashboard:<plugin version>`
(linux/arm64), in a container named `agent-perform-dashboard`. The `SessionStart` hook
(`bin/ap session-start dashboard`) starts it under Podman (preferred) or Docker, pulling the image on
the first run, and replaces a container of another version. Check, in order:

1. No Podman or Docker: install one (`brew install podman`, then `podman machine init` and
   `podman machine start`; or Docker Desktop) and start a new session.
2. The engine is stopped: `podman machine start`, or open Docker Desktop, then start a new session.
3. The container failed: `tail -50 ~/.claude/agent-perform-dashboard.log` (the pull and the start) and
   `podman logs agent-perform-dashboard` (or `docker logs ...`).

Never run `bin/ap dashboard --serve` on the host: the dashboard is container-only.

A brand-new install starts with an empty dashboard — it fills in as you work
(each turn, each subagent dispatch).
