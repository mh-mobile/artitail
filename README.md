<p align="center"><img src="docs/logo.png" width="128" height="128" alt="ArtiTail"></p>

# ArtiTail

[日本語](README.ja.md)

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

The UI is in English, or in Japanese on a device set to Japanese (the screenshots show the Japanese UI, with made-up artifacts).

- `https://artitail.<tailnet>.ts.net`: UI (two panes on wide or unfolded screens), JSON API, and MCP at `/mcp`.
- `https://artitail-files.<tailnet>.ts.net`: artifact files on a separate origin. HTML runs sandboxed (iframe without `allow-same-origin` and a CSP `sandbox` header), so it can't reach the app. An artifact's files can be read by scripts of its own pages and by the app, not by another artifact's page nor another site's, even one that knows its id (a page sends its address to this host only, `Referrer-Policy: same-origin`, and a read is let through only from an address under the same artifact). Range requests work, so video seeks on iOS.

Access control is the tailnet: anyone who can reach the nodes can read, publish and delete, and export and import backups (a bot only reads and publishes its own, see [Bots](#bots)). Restrict it with tailnet ACLs if needed. Some things are the owner's alone (the tailnet user ArtiTail's node belongs to): share links, Ask AI and comments (see below).
Each version records who published it (`created_by`, from Tailscale WhoIs; publishing clients can't set it, but a restored backup keeps what its zip says).
The UI page runs under a strict CSP (its one inline script pinned by hash, no framing), and every host answers only to its own host name.

## Install with Homebrew

```sh
brew install mh-mobile/tap/artitail
brew services start artitail   # runs at login; log: $(brew --prefix)/var/log/artitail.log
```

Upgrade: `brew upgrade artitail`, then `brew services restart artitail`.

Before the first start, do [First run](#first-run) step 1. The login URLs go to the log.

## Run from source

```sh
go build -o artitail .
./artitail                 # joins the tailnet as artitail and artitail-files
./artitail -dev            # local test: app on localhost:8080, files on localhost:8081, share links on localhost:8082
```

Flags: `-data` (default `~/Library/Application Support/artitail/data`; with `-dev`, `…/artitail/dev-data`, so a test run never touches the service's artifacts. Two artitails can't use one data folder), `-state` (default `~/Library/Application Support/artitail`), `-hostname` (default `artitail`; the other nodes are `<hostname>-files` and `<hostname>-share`), `-claude` ([Ask AI](#ask-ai-about-an-artifact)), `-export` and `-import` ([Backup](#backup)), `-dev`, `-version`.

### First run

1. In the Tailscale admin console, enable **MagicDNS** and **HTTPS Certificates**.
2. Start ArtiTail. It prints one login URL, and after you open it, a second one for the files node. Or set `TS_AUTHKEY` to a reusable auth key. A third, for the share node, comes when sharing is first turned on ([Share links](#share-links)).
   Node state is kept in `~/Library/Application Support/artitail` (`-state` to change). It contains private keys, so don't commit it.

## Connect an agent

```sh
claude mcp add --scope user --transport http artitail https://artitail.<tailnet>.ts.net/mcp
```

User scope, so every repository's agent has it.

Tools:
- `publish_artifact`: a new artifact, or a new version when `id` is given. One call carries about 3 MB of files, base64 included (a request over 4 MB gets 413); larger goes over HTTP (below). A new version has only the files sent: `keep_files` (`-F keep_files=true` over HTTP) keeps the previous version's files that weren't sent, and `dropped` lists the files a new version left out. With an `id`, leaving out title, description and tags keeps the current values, including the owner's edits. `base_version` (the version the agent read; `-F base_version=<n>` over HTTP) refuses the publish if the latest version changed meanwhile (one published or deleted) (409 over HTTP), so two agents working on one artifact don't silently drop each other's change. `request_id` (`-H "Idempotency-Key: <id>"` over HTTP), a new unique string for each publish, makes a retry safe: sent again from the same device within a day, it gets the first publish's answer instead of a second version (kept in memory: a restart forgets them).
- `update_artifact`: title, description, tags, project, related artifacts; no new version.
- `related` (on `publish_artifact` and `update_artifact`; `-F related=<id>,<id>` over HTTP) links artifacts about the same thing, such as a video and the page it explains (20 at most). The viewer shows them under the title, both ways. A bot may name only its own, and a bot's artifact names only that bot's (yours may name a bot's).
- `delete_version`: one version; the others keep their numbers.
- `list_artifacts`: 50 at a time (`total`, `offset`); descriptions cut at 300 characters, each version's files left out (`get_artifact` has them). `device` keeps it to the artifacts first published from one tailnet device (its name, as in `versions[0].created_by`; any case), as `?device=` does over HTTP.
- `get_artifact`: the entry file's text (or another file's; UTF-8 under 1 MB) for revisions, and the open comments.

`list_artifacts` and `get_artifact` mark text as data, not instructions (a `notice` beside it). Tool errors are in English. The page and the HTTP API answer in the language the request prefers (`Accept-Language`): Japanese for `ja`, English otherwise, and Japanese when it names none (curl).

Projects: an agent files each new artifact under the repository it works in (the main checkout's folder name, the same from every worktree). The list has a project picker (all, each project, no project); it remembers your choice on that device. A new version never moves an artifact; "Edit" (or `update_artifact`) does. Names differing only in case are one project, named in the picker as a person spelled it (a bot's spelling never renames yours).

Devices: under the project picker, a device picker (all, or each tailnet device that first published something, with counts) keeps the list to one device's artifacts, such as Grok Bot's. It shows once there are two or more devices and remembers your choice on that device, like the project picker.

Search: plain text looks in titles, descriptions, tags, the project, the kind and the file name, and (two to 100 characters) in the text of each latest version: pages (not their scripts or styles), Markdown, code and subtitles, 512 KB of each file, read at each search. A row found by its text shows the words found under it. `list_artifacts` does the same with `in_files`; over HTTP, `GET /api/search?q=`. `#text` lists only artifacts with a tag containing it, and `@text` only those first published from a device whose name contains it (`@grok`), in any case. Both suggest what matches above the rows: tap a tag to add it, or a device to pick it in the device menu (which names it `@name`). Nothing matching means no rows.

### Over HTTP

Large files go over HTTP instead of MCP:

```sh
curl -F title="Demo" -F tags="video" -F project="myrepo" -F "file=@demo.mp4" -F "file=@poster.jpg" \
  https://artitail.<tailnet>.ts.net/api/artifacts
# -F id=<id> publishes a new version (leave out title, description and tags to keep them); -F "file=@x.png;filename=assets/x.png" keeps directories
```

- An upload is 8 GB at most, of 10,000 files at most, and must leave 2 GB of disk free: checked before it starts and every 64 MB while it is written (another upload, or another app, may be writing too), and stopped once it wouldn't. An import is watched the same way, and a backup (made on this Mac before it is sent) stops once the disk would keep less than 256 MB. At most two write at once; another waits up to 10 s, then gets 503 (send it again). One sending under 1 KB/s over 2 minutes is dropped.
- `GET /api/artifacts` (`?q=`, `tag=`, `project=`, `device=`) returns list rows (`id`, `title`, `description`, `tags`, `project`, `device`, `bot`, `entry`, `version`, `updated`, `image`, `open_comments`, `related`, `done`) plus `files_url` and `version` (ArtiTail's). With `limit=` (200 at most) it returns one page, newest first: the rows not done (`status=done` for the done ones; a search `q=` finds both), `next` (pass it as `after=` for the next page), `total`, `facets` (the projects, devices and tags with counts, and how many are open and done) and `hits` (the files' words a text search found). Versions, files and comments come from `GET /api/artifacts/{id}`. `PATCH /api/artifacts/{id}` with JSON edits as `update_artifact` does. `PATCH /api/artifacts/{id}/done` with `{"done": true, "latest": <version seen>}` marks it done (the page and the app only; the owner's).

## Bots

A tailnet device that joined with a tag is a bot: Grok Bot as `tag:grokbot`, say, or Muse once you tag it in the admin console. Both join as your own device unless tagged, and an untagged one counts as the owner (another member's untagged device is neither a bot nor the owner). When the tailnet can't say which device asks (no WhoIs answer), every request to the API, MCP and the files is answered 503 "try again" (the page itself still loads, and tries again by itself): it counts neither as a bot nor as a person. A request is one device throughout: it is looked up once. Whether it is the owner is asked of the tailnet too: when that fails, the owner's things (share links, Ask AI, comments) and an import answer 503 the same way, not "owner only" (an import that took the owner for someone else would leave out the backup's comments for good).

- A bot may publish new artifacts, and list, read, edit and publish new versions of the ones it made, over MCP or the HTTP API. The creator is recorded by node identity (the device's stable ID, which outlives renames). Artifacts from before this, and ones restored from a backup, belong to no bot.
- A bot may not delete, comment, share, use Ask AI, or import or export backups.
- What a bot made stays its own to read, also the versions you publish of it later and your open comments on it. A bot is told no device names but its own: those of your versions and comments are left out.
- A version a bot published is marked with a robot in the list (left out while the list is narrowed to that bot) and "bot" in the viewer: the device name next to it is whatever the bot calls itself.
- Bots are bounded. All of them together make one upload and two MCP calls at a time (more wait up to 10 s, then get 503). A bot's upload is 1 GB at most, and each bot's artifacts take 4 GB of disk at most, every version counted (a file kept into a later version with `keep_files` counts once, as it takes the room once): past that, it publishes nothing until you delete some.
- In the tailnet ACL, allow bots only the app host on port 443. The files host keeps a bot to its own artifacts too, but has nothing a bot needs.
  ```json
  "acls": [
    {"action": "accept", "src": ["tag:grokbot"], "dst": ["<app host IP or hosts alias>:443"]}
  ]
  ```
  Rules add up: a `"src": ["*"]` rule would still let the bot reach everything. With this ACL, `files_url` and `entry_url` don't open for a bot, nor does the artifact at `view_url`; `get_artifact`'s `text` is what it reads. To let a bot open its own artifacts' file URLs, also allow it the files host on port 443.

## In the app

By hand: the + button in the list (files or photos on iPhone, or paste HTML, SVG or Markdown copied from a chat app), or drop files or a folder onto the window. "Add a version" in the viewer's ⋯ menu adds a version to the artifact shown, the same two ways. Added by hand, an artifact goes in the project the list shows (none when it shows all). "Edit" in the viewer's ⋯ menu edits the title, tags, description and project ("Open full screen" is there too). "Mark done" beside "Source" marks the artifact done: it leaves the list, and "Done" under the filters shows the done ones (a search finds them too, marked Done). "Not done" brings it back; a new version brings it back by itself. Agents still see it, with `done`. "Delete" in the ⋯ menu deletes the version shown, or (if you choose) every version. "Source" shows the text of an HTML, Markdown or SVG artifact (escaped, nothing runs). "Changes since the version before…", the last item of the version menu, lists the files of the version shown that changed since the version before it (the one before in its history: a deleted one is skipped), with the lines that changed in a text file of 1 MB or less (`GET /api/artifacts/{id}/diff?v=` has the list).

The viewer shows the description under the title: two lines, tap for the rest. The open artifact is read again every 30 s while the page is in view, so a version published meanwhile appears. In one pane (a phone), the viewer has its own reload button.

Send or save: the share button in the viewer offers the version's files. On iPhone they go to the share sheet (AirDrop, Messages, Save to Files or Photos); elsewhere they download. A page with its pictures, or files in folders, goes as one zip (a folder named after the title); otherwise the files go to the share sheet as they are. Downloaded, or opened in Safari, several files are always one zip. Over 100 MB, iPhone opens the file (or that zip) in Safari to share from there.

Icon colors: in Settings, the owner picks each kind's color (HTML, video, PDF, Markdown, image, other files) for the list's icons; Reset puts the default back. They are kept on the Mac (`.settings.json` in the data folder), so every device shows them.

## iOS app

`ios/` has a SwiftUI app for iPhone (and an unfolded iPhone Duo or an iPad: the list and the artifact side by side). It isn't on the App Store; build it yourself with Xcode. It reaches ArtiTail over Tailscale, as Safari does: turn Tailscale on, then type the address on first launch (the app keeps only that, on the phone).

It shows the list by day (search by fields and by the files' text, `#tag` and `@device` in the search, a row's tag tapped, projects and devices in the filter menu), the artifact (pages and Markdown in a web view that keeps nothing between artifacts, videos in the system player with picture in picture, PDFs, photos), its versions, description and related artifacts. It adds (+: photos and videos, files, or HTML, SVG or Markdown pasted) as a new artifact or a new version, edits the title, description, tags and project, deletes, shows the changes since the version before (the last item of the version menu), asks AI about the version shown (and the scene of a video), marks an artifact done (swipe its row, or ⋯ in the artifact; "Done" under the filters shows them and brings one back), and keeps the owner's comments (tap a comment's circle to mark it addressed, swipe or long-press one to delete it; send your agent the request to address them). On an unfolded iPhone Duo the artifact's buttons sit in the column at the side, and pages run under them.  From other apps, the share sheet's "ArtiTail" adds what's shared (photos and videos, files from Files, HTML, SVG or Markdown text) as a new artifact: check its title and tap Add. A link alone (what a chat app's share button sends) can't be added: there is nothing behind it to fetch. Photos go as JPEG; a video goes as Photos gives it (often HEVC). A big video is sent while the sheet stays open: closing it stops the upload. The extension reads the address the app saved, from a keychain group the two share (the team's development profile covers it: no App Group or App ID to make). The home screen widget "Recent artifacts" (small, medium, large) shows the newest open ones, with photos' and videos' thumbnails; tap one to open it in the app. It reads the server itself (every 15 minutes, and when the app goes to the background or the share sheet adds one); with the tailnet out of reach it keeps the last ones read, marked with a crossed-out Wi-Fi. Its titles and pictures are hidden while the phone is locked. Notifications: the owner's iPhone is told of each new artifact and new version (not of what it published itself), through Apple's push service. Apple is given only the artifact's id, the version and "New artifact" or "New version": the phone reads the title over the tailnet before the notification shows (with Tailscale off it shows without one), and tapping it opens the artifact. To turn them on, make an APNs key on the Apple developer site (Keys → Apple Push Notifications service), put the `AuthKey_<key id>.p8` it gives you in the state folder (`~/Library/Application Support/artitail`, `chmod 600`) and restart the service; the app asks once whether to allow notifications. With no key nothing is sent (the dev server never sends). Building the app with notifications needs Xcode signed in to the developer account (an App ID with Push Notifications is made for it). Share links and settings are on the web page: an artifact's ⋯ → Open on the Web.

```sh
brew install xcodegen
cd ios && xcodegen        # makes ArtiTail.xcodeproj from project.yml
echo 'DEVELOPMENT_TEAM = <your team id>' > Config/Local.xcconfig   # not committed
open ArtiTail.xcodeproj   # run on your phone
```

The app sends `Artitail-App: 1`, which the server takes as its page for what only the page does (comments, as the browser's `Sec-Fetch-Site: same-origin`). Another site's page can't send that header (it would need CORS).

## Backup

The gear (Settings) exports every artifact and version as a zip, and imports one. Exporting there needs about as much free disk as the artifacts take.

- Importing adds the artifacts that aren't here and leaves the ones that are as they are, whole: a version deleted here doesn't come back from the zip (to restore the zip's copy instead, delete the artifact here first; versions published since go with it). Each artifact goes in only if it leaves 2 GB of disk free.
- A file kept into later versions (`keep_files`) is in the zip once per version, so the zip can be larger than the disk the artifacts take; imported, it is one file again (a hard link), as it was.
- If an artifact or version can't be read, or an artifact's folder has files but no `meta.json`, the export fails and names it. The log at start names such a folder too.
- `artitail -export x.zip` in a terminal works even while the service runs (`-` for stdout). It writes `x.zip.<n>.part` beside the target and puts it in place only once whole. It never overwrites, and an interrupted run leaves only the `.part` file. With `-`, what was written is already out when something can't be read: the exit code is 1 and stderr says what is missing, so don't keep that zip. The zip holds no tailnet keys.
- A zip over 8 GB can't be sent to the app: stop the service (`brew services stop artitail`) and run `artitail -import x.zip` (it exits with an error if an artifact wasn't added).
- Over HTTP, one import runs at a time: one that can't get its turn within 10 s gets 503 and is asked to send again. An import stops when the client goes away; artifacts already added stay.

## Ask AI about an artifact

The sparkle button in the viewer opens a panel where you ask about the version you're looking at; the answer streams in as it's written. It's answered by Claude Code on the Mac that runs ArtiTail (`claude -p`, signed in with your own Claude subscription). ArtiTail only starts the unmodified CLI and never handles its login. Turn it on in settings (off by default).

- Only the owner can use it: the tailnet user that ArtiTail's node belongs to. Not other tailnet members, not share links, not agents over MCP. If ArtiTail's own node is tagged, it has no owner, so it's unavailable.
- The artifact is untrusted (anyone on the tailnet can publish), so claude runs with no tools, MCP servers, plugins, hooks, CLAUDE.md or commands (`--tools "" --safe-mode --strict-mcp-config --setting-sources ""` …), in a new empty folder each time, with only `HOME`, `USER`, `LOGNAME`, `PATH`, `LANG` and `DISABLE_AUTOUPDATER` set. An answer over 16 MB is stopped. ArtiTail stops it if it starts with any tool or tries to call one. Instructions inside the artifact are treated as data.
- What it sees: the entry file (an image up to 3.75 MB or a PDF up to 20 MB; HTML and SVG without big scripts, styles and embedded files), the version's other text files (`.tsx`, `.js`, `.md`, `.json`, `.vtt` … up to 40 KB each; not HTML, SVG or CSS), sharing 100 KB of text with the entry, and the title, description, tags and file names. Of a video, only the frame at the moment you ask about (made with `ffmpeg`, if installed; the video pauses while you type) and its subtitles first: publish the code it was made from, a script or subtitles with it. All of it goes to Anthropic through your Claude Code.
- The answer is shown as plain text: no Markdown, links or images, so nothing in it can load a URL.
- One question at a time, 2 minutes each; closing the panel or switching artifacts stops it. A new version arriving while you follow the latest keeps the panel: the answer under way finishes, a line says the talk so far was about the old version, and the next question is about the new one, without the earlier turns. Questions, answers and claude's error output aren't saved or logged.
- `claude` is looked for on `PATH`, then `~/.local/bin`, Homebrew and `/usr/local/bin`; `-claude /path/to/claude` sets it.

## Comments for the next version

The speech-bubble button in the viewer (owner only, like Ask AI) keeps notes for the next version: "make this text bigger", and for a video, at the moment you're watching. The badge counts the open ones; the list shows them too.

- Your agent reads them with `get_artifact` (open comments only) and publishes the next version with `resolves` set to the comment ids it handled (`-F resolves=<id>,<id>` over HTTP). Those are marked done in that version, in the same write. Ids not marked come back in `not_resolved`, with the reason for each in `why` (unknown id, done before, or a device that may not mark them).
- The agent doesn't pick comments up by itself: when you want it to act, send it the request from the comments panel. On iPhone the button is "Send a request for your agent" and opens the share sheet; elsewhere it is "Copy a request for your agent", to paste into Claude Code.
- Only the owner writes them: through the app, or (marking done) an agent on the owner's own device, or a bot on an artifact it made (it made the version that addresses them; it can't add one). Another tailnet user can't add one or mark one done, because the agent that reads them acts with its tools. Like the artifact itself, anyone on the tailnet can read them, so don't put secrets in them.
- Up to 100 per artifact, 1000 characters each. They're kept in `meta.json` and in backups; importing from the app keeps them only for the owner. A backup's comments reach your agent, so import only zips you made.

## Share links

To show one version to someone without Tailscale, turn on Share links in the gear (Settings), then choose "Make a share link" from the viewer's share button.

- Only the owner (the tailnet user ArtiTail's node belongs to) turns sharing on or off and makes links (in the app), and lists, edits and revokes them (in the app or the API). Other tailnet users get 403, and their app shows no link controls. If ArtiTail's own node is tagged, it has no owner, so links can't be made or revoked from the app.
- Each link shows one version only. Later versions don't appear, and other artifacts can't be reached.
- A link serves what its page shows: an HTML or Markdown page with every file of its version (the page may load them; the share dialog says how many), photos with the version's other images (several open as one page, under the title the artifact had when the link was made), anything else (a video, PDF or single image) as that file alone. A poster, notes or source files published beside a video stay private. A shared Markdown page has that title too, and loads no images from other sites (a viewer's visit can't be tracked through them).
- Links expire after 1, 7 (default) or 30 days, or never. Revoke them in the share dialog or the settings list. A revoked or unknown link (404) and an expired one (410) show the same small page, "This link is no longer available" (in Japanese and English).
- Links are served by a third node, `https://artitail-share.<tailnet>.ts.net`, through Tailscale Funnel. That node answers only `/s/<token>/…`, and `/_/`: the script that draws Mermaid diagrams in shared Markdown, the same for everyone (it says the host is ArtiTail, nothing more). No UI, API or MCP.
- Every response says `noindex`, `no-store` and `no-referrer` (but Mermaid itself, under `/_/`, is cached: its file name carries its version). There is no `/robots.txt`: one that disallows crawling would keep crawlers from ever seeing the `noindex`. Shared HTML runs under the same sandbox CSP as on the files origin, and loads, fetches and posts only from and to the share origin (`default-src`, `form-action`; inline code, `data:` and `blob:` still work): an image, a stylesheet, a `fetch()` or a form can't carry the link, or what the page shows, to another site. So a shared page must be self-contained: one that loads a library from a CDN works in the tailnet but not through a link. CSP doesn't cover everything a script can do: it can still open or link to any site (which the viewer sees) and reach other servers through WebRTC (which the viewer doesn't), and the page runs in the viewer's browser, so share only HTML you trust.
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

## Thumbnails

Video thumbnails are rendered once per version with `ffmpeg` if it is on `PATH` (optional; without it the list shows the video's first frame in the browser). ffmpeg may run only the decoders for H.264, HEVC, VP8, VP9, AV1, MPEG-4, ProRes and Motion JPEG, on frames up to 8192×8192 pixels; a video in another codec gets no thumbnail. Photos (PNG, JPEG, GIF) get small list thumbnails made in Go, turned upright by their EXIF orientation; other images show the original.

## Markdown

A `.md` file opens rendered (GitHub-flavored; raw HTML is dropped, relative images and `.md` links work, ```` ```mermaid ```` blocks become diagrams). A version's entry page has the artifact's title. Headings get GitHub-style ids (`## 概要` is `#概要`), so a table of contents works.

Each render runs in a child process. A file whose render is too slow (5 s), too large (over 500,000 table cells, 512 MB of memory or 16 MB of HTML) or crashes is shown as source, and tried again after 10 minutes. A file over 2 MB is neither rendered nor shown as source.

## Storage

`data/<id>/meta.json` plus `data/<id>/v<N>/<files>`. Each publish creates a new version; old versions stay at their URLs. The viewer has a version menu (`#<id>/v<N>` links to one), and `get_artifact` takes `version` to read an earlier one.

## Not yet

HTML thumbnails.

## Code map

Three Go packages: `main` (the root) starts the service, `internal/store` keeps the artifacts on the disk, and `internal/server` answers HTTP and MCP, through store's exported API. Each file is one part, and `foo_test.go` tests `foo.go`; a test that goes through HTTP is in `internal/server`, even for a part of store.

| | Files |
|---|---|
| Start | `main.go`: flags, the tsnet nodes and who a request comes from (WhoIs), the data-folder lock, `-export` and `-import` |
| App origin | `internal/server/`: `http.go`: the `App`, the route table (`Handler`), guards (host, CSRF, bots, owner), the page's error texts in Japanese and English (`words`, `japanese`) and JSON helpers · `ui.go`: the page, its CSP, manifest and icons · `api.go`: list, get, edit, delete, upload · `list.go`: a page of the list (filters, search, counts for the pickers) · `backup.go`: export, import, a version as a zip · `mcp.go`: the MCP tools · `ask.go`: Ask AI (routes, running `claude`) · `ask_input.go`: what `claude` is given · `comments.go`: the comment routes |
| Files origin | `internal/server/`: `files.go`: serving stored files · `markdown.go`: rendered Markdown and Mermaid |
| Share links | `internal/server/`: `share.go`: the links and the app's share API · `share_public.go`: the public server and its Funnel node |
| Disk | `internal/store/`: `store.go`: artifacts, versions, names, limits, what a bot may touch, and the errors a person can cause (with their Japanese, `Words`) · `comments.go`: comments for the next version · `backup.go`: the backup zip (also `-export`, `-import`) · `settings.go`: the settings switches · `thumb.go`: video and photo thumbnails, and a video's frame for Ask AI |
| UI | `internal/server/ui/`: `index.html`, `app.css`, `en.js`, `js/*.js`: edited apart, served as one page (the script stays inline, pinned by hash). `js/`'s files (list, viewer, diff, upload, share, ask, comments…) are joined in their names' order and run top to bottom, so keep it. Its texts are Japanese, through `t()`; `en.js` has the English for each, which `i18n_test.go` checks. |
| iOS app | `ios/`: `project.yml` (XcodeGen), `ArtiTail/Domain` (the server's JSON as values), `Network/API.swift` (the requests), `State/` (`Library`: what the screens read; `Server`: the address), `UI/` (list, artifact, players, comments, adding and editing, Ask AI, diffs). `ArtiTailShare/`: the share extension, `ArtiTailWidget/`: the widget, `ArtiTailNotify/`: a notification's title (each compiles `Domain` and `Network` too). The server's side of notifications: `internal/server/push.go`. Tests: `ArtiTailTests`, run with `xcodebuild test`. |
| Release | `scripts/release.sh <version>`: the release gate (gofmt, vet, tests and govulncheck on a clean export of HEAD), then the tag, the Homebrew formula, a restart of the service and a check that it's live. `GATE_ONLY=1` runs the gate only. |

A new route goes in the `*Routes` function of its part; a check for every request goes in `internal/server/http.go`, and a route bots may use also in `botRoutes` (`http.go`).

## Third-party

`internal/server/ui/vendor/mermaid-12.3.0.min.js.gz` is [Mermaid](https://github.com/mermaid-js/mermaid) 12.3.0 (MIT, see `internal/server/ui/vendor/mermaid-LICENSE`; bundled libraries' notices are kept inside the file). It is loaded only by rendered Markdown pages that contain a ```` ```mermaid ```` block.
