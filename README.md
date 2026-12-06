# ArtiTail

**A private home for everything your AI agents create.**

- It lives on your tailnet only: HTML pages, videos, PDFs, slides and Markdown stay on your own Mac, and nothing is public unless you make a share link.
- Agents publish and revise over MCP (or plain HTTP) and get back a viewer URL; you browse on desktop or iPhone.
- Every version is kept. Ask Claude about what you're looking at (even one moment of a video), leave comments for the next version, or share one version by link.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/hero-dark.png">
  <img src="docs/hero-light.png" alt="The artifact list beside an HTML report in the viewer">
</picture>

<p>
  <img src="docs/ask.png" width="300" alt="Asking Claude about the moment of a video that is paused at 0:05">
  <img src="docs/comments.png" width="300" alt="Comments for the next version, one handled in v2">
</p>

The UI is in Japanese. The screenshots show made-up artifacts.

- `https://artitail.<tailnet>.ts.net`: UI (two panes on wide or unfolded screens), JSON API, and MCP at `/mcp`.
- `https://artitail-files.<tailnet>.ts.net`: artifact files on a separate origin. HTML runs sandboxed (iframe without `allow-same-origin` and a CSP `sandbox` header), so it can't reach the app. Range requests work, so video seeks on iOS.

Access control is the tailnet: anyone who can reach the nodes can read and publish. Restrict it with tailnet ACLs if needed. Some things are the owner's alone (the tailnet user ArtiTail's node belongs to): share links, Ask AI and comments (see below).
Each version records who published it (`created_by`, from Tailscale WhoIs; publishing clients can't set it, but a restored backup keeps what its zip says).
The UI page runs under a strict CSP (its one inline script pinned by hash, no framing), and both hosts answer only to their own host name.

## Run

```sh
go build -o artitail .
./artitail                 # joins the tailnet as artitail and artitail-files
./artitail -dev            # local test: app on localhost:8080, files on localhost:8081, share links on localhost:8082
```

First run:
1. In the Tailscale admin console, enable **MagicDNS** and **HTTPS Certificates**.
2. Start the binary. It prints two login URLs (one per node). Open both, or set `TS_AUTHKEY` to a reusable auth key.
   Node state is kept in `~/Library/Application Support/artitail` (`-state` to change). It contains private keys, so don't commit it.

Flags: `-data` (default `~/Library/Application Support/artitail/data`; with `-dev`, `…/artitail/dev-data`, so a test run never touches the service's artifacts. Two artitails can't use one data folder), `-state` (default `~/Library/Application Support/artitail`), `-hostname`, `-dev`, `-version`.

## Connect an agent

```sh
claude mcp add --transport http artitail https://artitail.<tailnet>.ts.net/mcp
```

Tools: `publish_artifact` (new artifact, or a new version when `id` is given), `update_artifact` (title, description, tags, project; no new version), `delete_version` (one version; the others keep their numbers), `list_artifacts`, `get_artifact` (returns the entry file text for revisions, and the open comments).

Projects: an agent files each new artifact under the repository it works in (the main checkout's folder name, the same from every worktree). The list has a project picker (all, each project, no project); it remembers your choice on that device. A new version never moves an artifact; the pencil (or `update_artifact`) does. Names differing only in case are one project.

By hand: the + button in the list (files or photos on iPhone, or paste HTML, SVG or Markdown copied from a chat app), or drop files or a folder onto the window. 新しい版 in the viewer adds a version to the artifact shown, the same two ways. Added by hand, an artifact goes in the project the list shows (none when it shows all). The pencil in the viewer edits the title, tags, description and project. The trash deletes the version shown, or (if you choose) every version. "ソース" shows the text of an HTML, Markdown or SVG artifact (escaped, nothing runs).

Backup: the gear (設定) exports every artifact and version as a zip, and imports one. Importing adds the artifacts that aren't here and leaves the ones that are as they are, whole: a version deleted here doesn't come back from the zip (to restore the zip's copy instead, delete the artifact here first; versions published since go with it). If an artifact or version can't be read, the export fails and names it. Or `artitail -export backup.zip` in a terminal, even while the service runs. The zip holds no tailnet keys. A zip over 8 GB can't be sent to the app: stop the service (`brew services stop artitail`) and run `artitail -import backup.zip` (it exits with an error if an artifact wasn't added). Each artifact goes in only if it leaves 2 GB of disk free.

Send or save: the share button in the viewer offers the version's files. On iPhone they go to the share sheet (AirDrop, Messages, Save to Files or Photos); elsewhere they download. A page with its pictures, or files in folders, goes as one zip (a folder named after the title); otherwise the files go to the share sheet as they are. Downloaded, or opened in Safari, several files are always one zip. Over 100 MB, iPhone opens the file (or that zip) in Safari to share from there.

## Ask AI about an artifact

The sparkle button in the viewer opens a panel where you ask about the version you're looking at; the answer streams in as it's written. It's answered by Claude Code on the Mac that runs ArtiTail (`claude -p`, signed in with your own Claude subscription). ArtiTail only starts the unmodified CLI and never handles its login. Turn it on in settings (off by default).

- Only the owner can use it: the tailnet user that ArtiTail's node belongs to. Not other tailnet members, not share links, not agents over MCP. A tagged node has no owner, so there it's unavailable.
- The artifact is untrusted (anyone on the tailnet can publish), so claude runs with no tools, MCP servers, plugins, hooks, CLAUDE.md or commands (`--tools "" --safe-mode --strict-mcp-config --setting-sources ""` …), in a new empty folder each time, with only `HOME`, `USER`, `LOGNAME`, `PATH`, `LANG` and `DISABLE_AUTOUPDATER` set. An answer over 16 MB is stopped. ArtiTail stops it if it starts with any tool or tries to call one. Instructions inside the artifact are treated as data.
- What it sees: the entry file (an image up to 3.75 MB or a PDF up to 20 MB; HTML and SVG without big scripts, styles and embedded files), the version's other text files (`.tsx`, `.js`, `.md`, `.json`, `.vtt` … up to 40 KB each; not HTML, SVG or CSS), sharing 100 KB of text with the entry, and the title, description, tags and file names. Of a video, only the frame at the moment you ask about (made with `ffmpeg`, if installed; the video pauses while you type) and its subtitles first: publish the code it was made from, a script or subtitles with it. All of it goes to Anthropic through your Claude Code.
- The answer is shown as plain text: no Markdown, links or images, so nothing in it can load a URL.
- One question at a time, 2 minutes each; closing the panel or switching artifacts stops it. Questions, answers and claude's error output aren't saved or logged.
- `claude` is looked for on `PATH`, then `~/.local/bin`, Homebrew and `/usr/local/bin`; `-claude /path/to/claude` sets it.

## Comments for the next version

The speech-bubble button in the viewer (owner only, like Ask AI) keeps notes for the next version: "make this text bigger", and for a video, at the moment you're watching. The badge counts the open ones; the list shows them too.

- Your agent reads them with `get_artifact` (open comments only) and publishes the next version with `resolves` set to the comment ids it handled (`-F resolves=<id>,<id>` over HTTP). Those are marked done in that version, in the same write. "エージェントに頼む文をコピー" copies a request you can paste into Claude Code.
- Only the owner writes them: through the app, or (marking done) an agent on the owner's own device. Another tailnet user or a tagged node can't add one or mark one done, because the agent that reads them acts with its tools. Like the artifact itself, anyone on the tailnet can read them, so don't put secrets in them.
- Up to 100 per artifact, 1000 characters each. They're kept in `meta.json` and in backups; importing from the app keeps them only for the owner. A backup's comments reach your agent, so import only zips you made.

## Share links

To show one version to someone without Tailscale, turn sharing on in the gear (設定), then choose 公開リンクを作る from the viewer's share button.

- Only the owner (the tailnet user ArtiTail's node belongs to) turns sharing on or off and makes, lists, edits and revokes links, in the app or the API. Other tailnet users get 403, and their app shows no link controls. A tagged node has no owner, so there links can't be made or revoked from the app.
- Each link shows one version only. Later versions don't appear, and other artifacts can't be reached.
- A link serves what its page shows: an HTML or Markdown page with every file of its version (the page may load them; the share dialog says how many), photos with the version's other images, anything else (a video, PDF or single image) as that file alone. A poster, notes or source files published beside a video stay private. A shared Markdown page loads no images from other sites (a viewer's visit can't be tracked through them).
- Links expire after 1, 7 (default) or 30 days, or never. Revoke them in the share dialog or the settings list; a revoked link answers 404, an expired one 410.
- Links are served by a third node, `https://artitail-share.<tailnet>.ts.net`, through Tailscale Funnel. That node answers only `/s/<token>/…`: no UI, API or MCP.
- Every response says `noindex`, `no-store` and `no-referrer`. There is no `/robots.txt`: one that disallows crawling would keep crawlers from ever seeing the `noindex`. Shared HTML runs under the same sandbox CSP as on the files origin.
- Tokens are 128-bit random and kept in `data/.shares.json`, so a link can be copied again. A link can have a note (who it is for), editable later; only the app shows it. Backups leave them out. No MCP tool makes links.
- Turning sharing off stops the node; links come back when it's turned on again.

Setup, once:
1. Allow Funnel in the tailnet policy file (Access controls in the admin console), for your own devices only. `you@example.com` is your Tailscale login, which the share node logs in as:
   ```json
   "nodeAttrs": [{ "target": ["you@example.com"], "attr": ["funnel"] }]
   ```
   Many tailnets have `"target": ["autogroup:member"]` there instead, which lets every member's devices serve to the internet; ArtiTail needs it on its share node only. Narrower still: tag that node in the admin console (a tag of yours in `tagOwners`, such as `tag:artitail-share`) and target the tag.
2. Turn sharing on. The first time, the new node needs a login: the settings show a link to it (or set `TS_AUTHKEY`).

In `-dev`, links are served on `localhost:8082`.

Large files go over HTTP instead of MCP:

```sh
curl -F title="Demo" -F tags="video" -F project="myrepo" -F "file=@demo.mp4" -F "file=@poster.jpg" \
  https://artitail.<tailnet>.ts.net/api/artifacts
# -F id=<id> publishes a new version; -F "file=@x.png;filename=assets/x.png" keeps directories
```

Video thumbnails are rendered once per version with `ffmpeg` if it is on `PATH` (optional; without it the list shows the video's first frame in the browser). ffmpeg may run only the decoders for H.264, HEVC, VP8, VP9, AV1, MPEG-4, ProRes and Motion JPEG, on frames up to 8192×8192 pixels; a video in another codec gets no thumbnail. Photos (PNG, JPEG, GIF) get small list thumbnails made in Go, turned upright by their EXIF orientation; other images show the original.

## Storage

`data/<id>/meta.json` plus `data/<id>/v<N>/<files>`. Each publish creates a new version; old versions stay at their URLs. The viewer has a version menu (`#<id>/v<N>` links to one), and `get_artifact` takes `version` to read an earlier one.

## Not yet

HTML thumbnails, native iOS app.

## Code map

One Go package (`package main`); each file is one part, and `foo_test.go` tests `foo.go`.

| | Files |
|---|---|
| Start | `main.go`: flags, the tsnet nodes, the data-folder lock, `-import` |
| App origin | `http.go`: the `App`, the route table (`Handler`), guards and JSON helpers · `ui.go`: the page, its CSP, manifest and icons · `api.go`: list, get, edit, delete, upload · `backup.go`: export, import, a version as a zip · `mcp.go`: the MCP tools · `ask.go`: AI に聞く (routes, running `claude`) · `ask_input.go`: what `claude` is given · `comments.go`: comments for the next version · `settings.go`: the settings switches |
| Files origin | `files.go`: serving stored files · `markdown.go`: rendered Markdown and Mermaid · `thumb.go`: video and photo thumbnails |
| Share links | `share.go`: the links and the app's share API · `share_public.go`: the public server and its Funnel node |
| Disk | `store.go`: artifacts, versions, names and limits |
| UI | `ui/index.html`, `ui/app.css`, `ui/app.js`: edited apart, served as one page (the script stays inline, pinned by hash). `app.js` runs top to bottom, so keep its order. |

A new route goes in the `*Routes` function of its part; a check for every request goes in `http.go`.

## Install with Homebrew

```sh
brew install mh-mobile/tap/artitail
brew services start artitail   # runs at login; log: $(brew --prefix)/var/log/artitail.log
```

The first start prints two login URLs to the log (one per node).

## Third-party

`ui/vendor/mermaid-12.3.0.min.js.gz` is [Mermaid](https://github.com/mermaid-js/mermaid) 12.3.0 (MIT, see `ui/vendor/mermaid-LICENSE`; bundled libraries' notices are kept inside the file). It is loaded only by rendered Markdown pages that contain a ```` ```mermaid ```` block.
