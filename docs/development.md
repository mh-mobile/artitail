[ArtiTail](../README.md) › Development · [日本語](ja/development.md)

# Development

## Run from source

It needs Go 1.27.4 or later (`go.mod`).

```sh
go build -o artitail .
./artitail                 # joins the tailnet as artitail and artitail-files
./artitail -dev            # local test: app on localhost:8080, files on localhost:8081, share links on localhost:8082
```

Flags: `-data` (default `~/Library/Application Support/artitail/data`; with `-dev`, `…/artitail/dev-data`, so a test run never touches the service's artifacts. Two artitails can't use one data folder), `-state` (default `~/Library/Application Support/artitail`), `-hostname` (default `artitail`; the other nodes are `<hostname>-files` and `<hostname>-share`), `-claude` ([Ask AI](ask-ai.md)), `-export` and `-import` ([Backup](usage.md#backup)), `-dev`, `-version`.

### Linux

It builds and runs on Linux too (Homebrew and `scripts/release.sh` are for the Mac). The folders follow Go's defaults: `~/.config/artitail` instead of `~/Library/Application Support/artitail` (`data/` and the node keys, as above), and `~/.cache/artitail` for Ask AI's work folder. To build on a Mac for a Linux machine: `GOOS=linux GOARCH=arm64 go build -o artitail .` (`amd64` for x86). To keep it running, copy the binary to `~/bin/artitail` and make it a systemd user service:

```ini
# ~/.config/systemd/user/artitail.service
[Unit]
Description=ArtiTail

[Service]
ExecStart=%h/bin/artitail
Restart=on-failure

[Install]
WantedBy=default.target
```

```sh
systemctl --user enable --now artitail
loginctl enable-linger "$USER"     # keep it running while you're logged out
journalctl --user -u artitail -f   # the first run prints the login URLs here
```

On a machine that already runs ArtiTail, or in a tailnet that has one, give another name with `-hostname` (on the same machine also another `-data`).

## Storage

`data/<id>/meta.json` plus `data/<id>/v<N>/<files>`. Each publish creates a new version; old versions stay at their URLs. The viewer has a version menu (`#<id>/v<N>` links to one), and `get_artifact` takes `version` to read an earlier one.

## Code map

Three Go packages: `main` (the root) starts the service, `internal/store` keeps the artifacts on the disk, and `internal/server` answers HTTP and MCP, reading and writing artifacts through store's exported API. Each file is one part. Tests are in `*_test.go` files beside the code, and a test that goes through HTTP is in `internal/server`, even for a part of store.

| | Files |
|---|---|
| Start | `main.go`: flags, the tsnet nodes and who a request comes from (WhoIs), the data-folder lock, `-export` and `-import` |
| App origin | `internal/server/`: `http.go`: the `App`, the route table (`Handler`), guards (host, CSRF, bots, owner), the page's error texts in Japanese and English (`words`, `japanese`) and JSON helpers · `ui.go`: the page, its CSP, manifest and icons · `api.go`: list, get, edit, delete, upload · `list.go`: a page of the list (filters, search, counts for the pickers) · `backup.go`: export, import, a version as a zip · `mcp.go`: the MCP tools · `ask.go`: Ask AI (routes, running `claude`) · `ask_input.go`: what `claude` is given · `comments.go`: the comment routes · `board.go`: a board drawn as a page without scripts (`?render`, share links), and `edit_board`'s operations · `search.go`: the full-text search · `events.go`: `GET /api/events`, the owner's stream of new versions |
| Files origin | `internal/server/`: `files.go`: serving stored files · `markdown.go`: rendered Markdown and Mermaid |
| Share links | `internal/server/`: `share.go`: the links and the app's share API · `share_public.go`: the public server and its Funnel node |
| Other devices | `internal/server/isolation.go`: the nodes' tags, kept and asked for again, and the policy the settings show ([Protect your other devices](security.md#protect-your-other-devices)); the owner of a tagged node is `isOwnerOf` in `main.go` |
| Disk | `internal/store/`: `store.go`: artifacts, versions, names, limits, what a bot may touch, and the errors a person can cause (with their Japanese, `Words`) · `comments.go`: comments for the next version · `backup.go`: the backup zip (also `-export`, `-import`) · `trash.go`: deleted artifacts, for 30 days · `settings.go`: the settings switches · `thumb.go`: video, photo and page thumbnails, and a video's frame for Ask AI · `board.go`: what a board must be to be published · `diff.go`: the files that changed from the version before |
| UI | `internal/server/ui/`: `index.html`, `app.css`, `en.js`, `js/*.js`: edited apart, served as one page (the script stays inline, pinned by hash). `js/`'s files (list, viewer, diff, upload, share, ask, comments…) are joined in their names' order and run top to bottom, so keep it. Its texts are Japanese, through `t()`; `en.js` has the English for each, which `i18n_test.go` checks. |
| iOS app | `ios/`: `project.yml` (XcodeGen), `ArtiTail/Domain` (the server's JSON as values; `Board.swift`: boards, their drafts and the change review), `Network/` (`API.swift`: the requests; `SharedAddress.swift`: the address the share extension reads; `Recent.swift`: the widget's rows), `State/` (`Library`: what the screens read; `Server`: the address; `Saved`: videos saved for offline), `UI/` (list, artifact, players, comments, adding and editing, Ask AI, diffs, settings; `BoardView.swift` and `BoardInk.swift`: boards and handwriting; `DigestView.swift`: the unread as cards; `SavedView.swift`: saved videos). `ArtiTailShare/`: the share extension, `ArtiTailWidget/`: the widget, `ArtiTailNotify/`: a notification's title (each compiles `Domain` and `Network` too). The server's side of notifications: `internal/server/push.go`. Tests: `ArtiTailTests`, run with `cd ios && xcodebuild test -scheme ArtiTail -destination 'platform=iOS Simulator,name=<simulator>'`; GitHub Actions runs them too, on a project made with XcodeGen and signed ad hoc (no team). |
| Release | `scripts/release.sh <version>`: run it on `main` with no uncommitted changes and a version not tagged yet (or tagged on this commit by a run that failed); the gate needs `ffmpeg`, `node`, Playwright's Chromium (`npx playwright install chromium`) and `govulncheck`, and the rest `python3`, the `tailscale` CLI (or `ARTITAIL_URL`), the tap checked out with push rights and `gh` (for the CI run and the GitHub release). It runs the release gate (gofmt, vet, tests and govulncheck on a clean export of HEAD; the tests with `ARTITAIL_STRICT=1`, so a test that needs a program that isn't installed fails instead of being skipped: set it too when you run them that way yourself). Then it pushes `main` and waits for its CI run (`.github/workflows/test.yml`, which also builds and tests the iOS app with Xcode 26) to pass, and stops if it fails. Then it clones the service's data folder (`ARTITAIL_DATA`, by default `~/Library/Application Support/artitail/data`) into `ARTITAIL_BACKUPS` (by default `~/Library/Application Support/artitail-backups`; an APFS clone, at once, made by `scripts/copy-data.sh`; the newest 5 kept) and stops if it can't, pushes the tag, updates the formula in the `mh-mobile/tap` tap (with `brew upgrade` and `brew test`), restarts the service, checks that it's live and makes a GitHub release. If it fails after the tag, run it again on the same commit: it goes on from the tag (the data folder is copied again if the new version isn't installed yet). `GATE_ONLY=1` runs the gate only. |

**Going back to a release's copy.** Each copy (`data-v<version before>-<time>`) is the whole data folder, with the trash, the share links and the settings. What was published or commented since isn't in it. Put it back with the service stopped, and keep the folder it replaces until you have looked:

```sh
brew services stop artitail
cd ~/Library/Application\ Support/artitail
mv data data-before
cp -cR ../artitail-backups/data-v0.107.0-20261223-065432 data   # the copy you want
brew services start artitail
```

What you delete for good, or share links you revoke, stay in the copies made before that until five more releases have replaced them, and so does the disk they take. To be rid of them now, delete those copies. When the data folder is left out of Time Machine, the script leaves the copies out too; the folder put back needs it again (`tmutil addexclusion data`).

A new route goes in the `*Routes` function of its part; a check for every request goes in `internal/server/http.go`, and a route bots may use also in `botRoutes` (`http.go`).
