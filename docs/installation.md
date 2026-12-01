# Installation

Browser Foreman is one binary: download it from a GitHub release, or build it from source.

## Requirements

- To build from source: Go 1.26 or newer, `make`, and Node.js 22.12 or newer, since `make build` builds the web
  interface first (`make web`); `web/package.json` names the same floor. A downloaded binary needs none of them.
- macOS for reading live tabs; every other feature runs on macOS, Linux, Windows and FreeBSD.

## Download

Each release on [GitHub](https://github.com/simtabi/browser-foreman/releases) carries one binary per platform,
`browser-foreman_<os>_<arch>` (`.exe` on Windows), the universal macOS binary `browser-foreman_macos_universal`, and
`checksums.txt`; the first was v0.1.0. Check a download before running it:

```bash
cd ~/Downloads && shasum -a 256 -c checksums.txt --ignore-missing
```

## Build

```bash
git clone https://github.com/simtabi/browser-foreman.git ~/src/browser-foreman
```

```bash
cd ~/src/browser-foreman && make build
```

The binary lands in `build/<os>/browser-foreman` (`build/macos/` on a Mac). Copy it onto your `PATH`:

```bash
cp ~/src/browser-foreman/build/macos/browser-foreman ~/.local/bin/
```

## The universal macOS binary

One file that runs natively on Apple silicon and Intel Macs:

```bash
cd ~/src/browser-foreman && make universal
```

It writes `build/macos/browser-foreman_macos_universal`, plus the two single-architecture builds it is made from.

## The Mac app

```bash
cd ~/src/browser-foreman && make app
```

It writes `build/macos/Browser Foreman.app` around the universal binary and signs it for this Mac (an ad-hoc
signature). Drag it to *Applications* to keep it. Opening it, from Finder, Launchpad or the Dock, runs
`browser-foreman launch`:

- When Browser Foreman is running, it opens the page in your default browser, signed in, as `browser-foreman open`
  does.
- When it is not, it first starts `browser-foreman serve --no-open` in the background, with its output in `app.log`
  in the state folder, waits for it to answer (up to a minute), then opens the page.
- A failure shows as a desktop notification, because the app has no window and no Dock icon of its own. The page is
  where you work, in the browser where its extension is.

Stop the server with `browser-foreman stop`. To start it at every login instead, see
[Running at login](tools/service.md); the app then only opens the page.

The app is made on your Mac and is not in the release: a downloaded app needs Apple's notarization to open without a
warning. Make it again after building a new version.

## Every other platform

```bash
cd ~/src/browser-foreman && make cross
```

This builds every target in `build/targets.txt` into `build/<os>/browser-foreman_<os>_<arch>` and lists their
SHA-256 sums in `build/checksums.txt`. Verify them with `cd build && shasum -a 256 -c checksums.txt`. On a Mac it also
makes the universal binary and the app; the app's files are not in `checksums.txt`.

`build/` holds only that: `targets.txt`, `checksums.txt`, a folder per system with its binaries, and the app in
`macos/`. A test fails when anything else is there.

## Pin a version

Check out a tag before building: `git -C ~/src/browser-foreman checkout v0.2.0`, or the newest tag on the
[releases page](https://github.com/simtabi/browser-foreman/releases).

## Releases

Binaries are published on the GitHub release and nowhere else: no package manager, image or `go install` path.
See [release](release.md).

---
[← Docs index](../README.md#documentation)
