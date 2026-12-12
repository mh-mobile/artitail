[ArtiTail](../README.md) › Development · [日本語](ja/development.md)

# Development

## Run from source

```sh
go build -o artitail .
./artitail                 # joins the tailnet as artitail and artitail-files
./artitail -dev            # local test: app on localhost:8080, files on localhost:8081, share links on localhost:8082
```

Flags: `-data` (default `~/Library/Application Support/artitail/data`; with `-dev`, `…/artitail/dev-data`, so a test run never touches the service's artifacts. Two artitails can't use one data folder), `-state` (default `~/Library/Application Support/artitail`), `-hostname` (default `artitail`; the other nodes are `<hostname>-files` and `<hostname>-share`), `-claude` ([Ask AI](ask-ai.md)), `-export` and `-import` ([Backup](usage.md#backup)), `-dev`, `-version`.

### Linux

It builds and runs on Linux too (Homebrew and `scripts/release.sh` are for the Mac). The folders follow Go's defaults: `~/.config/artitail` instead of `~/Library/Application Support/artitail` (`data/` and the node keys, as above), and `~/.cache/artitail` for Ask AI's work folder. To build on a Mac for a Linux machine: `GOOS=linux GOARCH=arm64 go build -o artitail .` (`amd64` for x86). To keep it running, a systemd user service:

```ini
# ~/.config/systemd/user/artitail.service
[Unit]
Description=ArtiTail
After=network-online.target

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

Three Go packages: `main` (the root) starts the service, `internal/store` keeps the artifacts on the disk, and `internal/server` answers HTTP and MCP, through store's exported API. Each file is one part, and `foo_test.go` tests `foo.go`; a test that goes through HTTP is in `internal/server`, even for a part of store.

| | Files |
|---|---|
| Start | `main.go`: flags, the tsnet nodes and who a request comes from (WhoIs), the data-folder lock, `-export` and `-import` |
| App origin | `internal/server/`: `http.go`: the `App`, the route table (`Handler`), guards (host, CSRF, bots, owner), the page's error texts in Japanese and English (`words`, `japanese`) and JSON helpers · `ui.go`: the page, its CSP, manifest and icons · `api.go`: list, get, edit, delete, upload · `list.go`: a page of the list (filters, search, counts for the pickers) · `backup.go`: export, import, a version as a zip · `mcp.go`: the MCP tools · `ask.go`: Ask AI (routes, running `claude`) · `ask_input.go`: what `claude` is given · `comments.go`: the comment routes |
| Files origin | `internal/server/`: `files.go`: serving stored files · `markdown.go`: rendered Markdown and Mermaid |
| Share links | `internal/server/`: `share.go`: the links and the app's share API · `share_public.go`: the public server and its Funnel node |
| Other devices | `internal/server/isolation.go`: the nodes' tags, kept and asked for again, and the policy the settings show ([Protect your other devices](security.md#protect-your-other-devices)); the owner of a tagged node is `isOwnerOf` in `main.go` |
| Disk | `internal/store/`: `store.go`: artifacts, versions, names, limits, what a bot may touch, and the errors a person can cause (with their Japanese, `Words`) · `comments.go`: comments for the next version · `backup.go`: the backup zip (also `-export`, `-import`) · `settings.go`: the settings switches · `thumb.go`: video, photo and page thumbnails, and a video's frame for Ask AI |
| UI | `internal/server/ui/`: `index.html`, `app.css`, `en.js`, `js/*.js`: edited apart, served as one page (the script stays inline, pinned by hash). `js/`'s files (list, viewer, diff, upload, share, ask, comments…) are joined in their names' order and run top to bottom, so keep it. Its texts are Japanese, through `t()`; `en.js` has the English for each, which `i18n_test.go` checks. |
| iOS app | `ios/`: `project.yml` (XcodeGen), `ArtiTail/Domain` (the server's JSON as values), `Network/API.swift` (the requests), `State/` (`Library`: what the screens read; `Server`: the address), `UI/` (list, artifact, players, comments, adding and editing, Ask AI, diffs). `ArtiTailShare/`: the share extension, `ArtiTailWidget/`: the widget, `ArtiTailNotify/`: a notification's title (each compiles `Domain` and `Network` too). The server's side of notifications: `internal/server/push.go`. Tests: `ArtiTailTests`, run with `xcodebuild test`. |
| Release | `scripts/release.sh <version>`: the release gate (gofmt, vet, tests and govulncheck on a clean export of HEAD), then the tag, the Homebrew formula, a restart of the service and a check that it's live. `GATE_ONLY=1` runs the gate only. |

A new route goes in the `*Routes` function of its part; a check for every request goes in `internal/server/http.go`, and a route bots may use also in `botRoutes` (`http.go`).
