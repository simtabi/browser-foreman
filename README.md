# simtabi/browser-foreman

[![Release](https://img.shields.io/github/v/release/simtabi/browser-foreman?sort=semver)](https://github.com/simtabi/browser-foreman/releases)
[![CI](https://github.com/simtabi/browser-foreman/actions/workflows/ci.yml/badge.svg)](https://github.com/simtabi/browser-foreman/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Three badges, not four: a Go binary is published on its GitHub release only, so there is no registry version to show,
and static analysis (golangci-lint, govulncheck) runs inside the CI badge's checks.

> Clean bookmarks, safe tabs: a local server and web interface that keeps your browsers' bookmarks tidy and your open tabs safe from a crash.

Runs on macOS, Linux and Windows from one Go binary (macOS ships as one universal binary for Apple silicon and Intel). Open tabs are read through each browser's scripting on macOS and from its session files on Linux and Windows.

## Install

Download the binary for your platform from the
[GitHub release](https://github.com/simtabi/browser-foreman/releases), and check it against that release's
`checksums.txt`. Or build from source (Go 1.26 or newer):

```bash
git clone https://github.com/simtabi/browser-foreman.git ~/src/browser-foreman
```

```bash
cd ~/src/browser-foreman && make build
```

The binary is `build/<os>/browser-foreman`. Put it on your `PATH`; check out a tag to pin a version. See
[installation](docs/installation.md) for the universal macOS binary and every other target.

## Quick start guide and usage

### Getting started

Create the configuration once. It writes `~/.config/browser-foreman/config.json` and a private `.env` holding a new
API token (both 0600), and never overwrites either:

```bash
browser-foreman config init
```

### Usage

Bring in a browser's bookmarks as a workspace, with its full history from here on:

```bash
browser-foreman import ~/Downloads/bookmarks.html --workspace main
```

Start the server, then open <http://127.0.0.1:8765/> to clean the bookmarks, rate and tag them, and keep your open tabs
safe (it listens on localhost only):

```bash
browser-foreman serve
```

Follow every change as Server-Sent Events, for scripts and other tools:

```bash
curl -N http://127.0.0.1:8765/api/v1/events -H "Authorization: Bearer $BROFO_API_TOKEN"
```

The full walkthrough is in [getting started](docs/getting-started.md); everything else is in the
[documentation](#documentation).

## <a name="documentation"></a>Documentation

The hosted site at <https://opensource.simtabi.com/documentation/simtabi/browser-foreman/> is not published yet; these pages are the documentation.

### Guides

- [Installation](docs/installation.md) — building from source, the universal macOS binary, the Mac app, every target
- [Getting started](docs/getting-started.md) — first run, configuration, the API and events
- [Configuration](docs/configuration.md) — `~/.config/browser-foreman/{.env,*.json}`, every key and variable
- [Architecture](docs/architecture.md) — how the pieces fit, and why Go
- [Security](docs/security.md) — what the server protects and how
- [Roadmap](docs/roadmap.md) — what each release shipped, and what comes next
- [Release](docs/release.md) — how a version is cut
- [Screenshots](docs/screenshots.md) — every feature, grouped and numbered; `make screenshots` makes them again

### Reference

- [REST API](docs/tools/rest-api.md) — every endpoint under `/api/v1`
- [Events](docs/tools/events.md) — the event stream and every event type
- [Webhooks](docs/tools/webhooks.md) — subscriptions, signatures, retries
- [Browser history](docs/tools/browser-history.md) — find pages you visited but never bookmarked
- [MCP server](docs/tools/mcp.md) — bookmarks and tabs for an AI assistant, read-only unless writes are on
- [Storage](docs/tools/storage.md) — the sqlite and json drivers, history, undo and redo, migrating
- [Link checks](docs/tools/link-checks.md) — what a check finds, politeness, safety, running one
- [Browser extension](docs/tools/browser-extension.md) — Chromium, Firefox and Safari: tabs, tab groups, bookmarks in place
- [Browsers and tabs](docs/tools/browsers-and-tabs.md) — opening links, open tabs, snapshots, restoring a session
- [Backup and restore](docs/tools/backup.md) — what a backup holds and leaves out, restoring without replacing
- [Web interface](docs/tools/web-interface.md) — the views, list and grid, menus, keyboard
- [Workspaces](docs/tools/workspaces.md) — switching, managing, finding duplicates, and own or shared tab snapshots
- [Sorting into folders](docs/tools/sorting.md) — filing bookmarks by your own rules, previewed first
- [Write-back](docs/tools/write-back.md) — a cleaned workspace back into a Chromium profile, as a dry run first
- [Labels](docs/tools/labels.md) — ratings, tags and when each bookmark was last opened
- [Page snapshots](docs/tools/page-snapshots.md) — how pictures of pages are taken, window size, wait and folder
- [AI: tags and duplicates](docs/tools/ai.md) — tags suggested and look-alike bookmarks judged by Anthropic's or OpenAI's API, a local Ollama, or your assistant
- [Running at login and notifications](docs/tools/service.md) — the login service, and a notification when links stop working

### Recipes

- [Move from the Python tool](docs/recipes/migrate-from-python.md) — workspaces with history, link results, tab snapshots, settings
- [Import bookmarks](docs/recipes/import-bookmarks.md) — from Chrome, Edge, Brave, Firefox, Safari or an export
- [Merge bookmarks](docs/recipes/merge-bookmarks.md) — several browsers into one workspace, one copy of each page
- [Receive a webhook](docs/recipes/receive-a-webhook.md) — verify the signature in your endpoint
- [Stream events](docs/recipes/stream-events.md) — follow changes live, and catch up after a reconnect
- [Rate and tag bookmarks](docs/recipes/rate-and-tag-bookmarks.md) — one at a time or many at once, then find them again
- [Keep tabs per workspace](docs/recipes/keep-tabs-per-workspace.md) — give a workspace its own open-tab snapshots

## Contributing & security

Issues and PRs are welcome — see [CONTRIBUTING.md](CONTRIBUTING.md). Report vulnerabilities per
[SECURITY.md](SECURITY.md) (security@simtabi.com); participation follows the [Code of Conduct](CODE_OF_CONDUCT.md).

## License

MIT, Copyright (c) 2026 Simtabi LLC. See [LICENSE](LICENSE).
