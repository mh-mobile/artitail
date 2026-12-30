[ArtiTail](../README.md) › Agents and the API · [日本語](ja/api.md)

# Agents and the API

## Connect

```sh
claude mcp add --scope user --transport http artitail https://artitail.<tailnet>.ts.net/mcp   # Claude Code
codex mcp add artitail --url https://artitail.<tailnet>.ts.net/mcp                            # Codex
```

User scope, so every repository's agent has it. Settings › Connect an agent shows these with your address, ready to copy.

The skill teaches agents how to make an artifact (self-contained, for phones and desktops, light and dark) and how to answer comments with a new version:

```sh
npx skills add mh-mobile/artitail
```

It is [skills/artitail/SKILL.md](../skills/artitail/SKILL.md).

## MCP tools

- `publish_artifact`: a new artifact, or a new version when `id` is given. One call carries about 3 MB of files, base64 included (a request over 4 MB gets 413). Larger files go over HTTP (below). An agent draws on a whiteboard by publishing its `.ink` with strokes of its own added (new ids; the owner's kept as they are); the tool's description has the format, and one the server can't read is refused, saying why. Files under `handwriting/` are the owner's: agents don't change them.
  - `project` (required): the git repository the agent works in (the tool's description says how to find it), or an empty string outside a repository. A new version ignores it: move an artifact with `update_artifact`.
  - `files` (required): the version's files, each `{path, content, base64}`. `path` is relative to the artifact's top and may hold directories (`assets/app.js`). A page reads them by relative addresses, not by `/<id>/…` (Chrome and Firefox refuse that), and, for Safari, without a `no-referrer` policy of its own. `content` is UTF-8 text, or base64 when `base64` is `true`.
  - `entry`: the file the viewer opens. By default it is a board (`.canvas`), else `index.html`, else a whiteboard (`.ink`), a page, a video, a sound, a PDF, Markdown or the first photo, in that order. With `keep_files`, the default is the previous version's entry.
  - `title`, `description` and `tags`: with an `id`, leaving them out keeps the current values, including the owner's edits.
  - `keep_files` (`--form-string keep_files=true` over HTTP): a new version has only the files sent, unless `keep_files` also keeps the previous version's files that weren't sent.
  - `base_version` (the version the agent read; `--form-string base_version=<n>` over HTTP) refuses the publish if the latest version changed meanwhile, by a publish or a delete (409 over HTTP). So two agents working on one artifact don't silently drop each other's change.
  - `resolves` (with `id`; `--form-string resolves=<id>,<id>` over HTTP): the ids of the open comments this version addresses. They are marked addressed in that version, in the same write. Only the owner's agents, and a bot on its own artifact, can mark comments. Another caller's ids all come back in `not_resolved`.
  - `request_id` (`-H "Idempotency-Key: <id>"` over HTTP), a new unique string for each publish, makes a retry safe. Sent again from the same device, it gets the first publish's answer instead of a second version, after a restart of ArtiTail too: the id is kept (hashed) with the artifact for 7 days (one the owner's page or app sent, for as long as the version it made is there, and 7 days after it is deleted). Send exactly the same request: with other contents (a file, a field, the fields' order) it is refused, and the error says which version the first one made. Over HTTP the files may come in another order. Only `base_version`, `change_note` and `resolves` may differ. If the version it made was deleted since, it is published again.
  - The answer has `id`, `version` (the version this publish made: a retry's is the first one's, though a newer one may have come since), `view_url` and `entry_url` (that version's entry). With `resolves`, it also has `resolved` (the ids now marked done) and `not_resolved` (the others), with the reason for each in `why`. `dropped` lists the previous version's files that the new version doesn't have. To bring them back, publish again with `keep_files` and those files: `keep_files` alone keeps only the last version's. Without `entry`, the previous version's entry sent back this way is the entry again (an `index.html` dropped when `data.json` was sent alone).
- `patch_artifact`: a new version that changes a few strings in one text file (the entry, or `path`): `edits` (1 to 50 of `{old, new}`, made in order; each `old` must occur exactly once), all or none. The other files stay. The file must be UTF-8 text of 8 MB at most. Takes `base_version` (by default the latest when called), `resolves` and `request_id` as `publish_artifact` does.
- `edit_board`: a new version with a board (`.canvas`: `path`, else the entry if it is one, else the only one) changed by `ops`, 1 to 200, made in order, all or none: `add_node` (`node`: `type`, `x` and `y`; `width` and `height` default to 260 and 120; an `id` of your own, else one is made), `update_node` (`id`, and `set`: the keys to change, not `id`; `null` removes a key, except `x`, `y`, `width`, `height` and `type`), `delete_node` (`id`; its edges go too), `add_edge` (`edge`: `fromNode` and `toNode`, nodes there), `update_edge` (`id`, and `set` as `update_node`'s: `label`, `color`, `fromEnd`, `toEnd`, `fromSide`, `toSide`, `fromNode`, `toNode`; `fromNode` and `toNode` must name nodes there, so `null` can't remove them; its id stays), `delete_edge` (`id`). What the ops don't name stays, keys other apps keep too, and the other files. Positions and sizes are rounded to whole pixels. The result must be a board `publish_artifact` would take. Takes `base_version`, `resolves` and `request_id` as `patch_artifact` does.
- `update_artifact`: title, description, tags, project, related artifacts; no new version. Fields left out are kept. `tags` and `related` replace the whole list.
- `related` (on `publish_artifact` and `update_artifact`; `--form-string related=<id>,<id>` over HTTP) links artifacts about the same thing, such as a video and the page it explains (20 at most). The viewer shows them under the title, both ways. A bot may name only its own, and a bot's artifact names only that bot's (yours may name a bot's).
- `delete_version`: deletes one version, given `id` and `version`. The others keep their numbers. If it was the latest, the previous version becomes the latest. The only version can't be deleted: delete the artifact over HTTP instead. Bots can't call it.
- `list_artifacts`: the artifacts the caller sees, newest first, 50 at a time (`total` says how many match; `offset` pages).
  - `query`: any case, in the title, description, tags, entry file name or project.
  - `in_files`: with a `query` of 2 to 100 characters, also search the text of each latest version (pages, Markdown, boards, code, subtitles, and text, JSON, YAML, TOML and CSV files).
  - `tag` (exact) and `project` (any case).
  - `device`: only the artifacts first published from one tailnet device (its name, as in `versions[0].created_by`; any case), as `?device=` does over HTTP.
  - `limit` (50 at most, the default) and `offset`.
  - The answer has `artifacts` and `total`. With `in_files`, it also has `in_files` (for this page's artifacts, by id: the `file` and the `text` around the match) and `partial` (`true` when not every file was read to its end: 8 MB of each, and 512 MB or 20 seconds in all; narrow by `project` or `tag`). A page is searched as it is read: not its scripts and styles, and a word partly in bold is found; so is one in Markdown. Each artifact has `open_comments` instead of its comments, and of its versions only the first and the latest, their `files` `null`. Its own `files` is `null` when it has over 50 files, and its description is cut at 300 characters. `get_artifact` has the files and the open comments of the version it reads.
- `wait_for_comments`: waits up to `timeout` seconds (30 at most, the default) for the owner to send an artifact's open comments from the app or the page. It returns those artifacts' `ids`, empty when none came (call again to keep waiting).
  - Each send goes to one call. A call with `project` (any case) gets the sends for that project's artifacts. A call without `project` gets any send, except one whose project has its own agent waiting. A send for an artifact with no project goes to a call without `project` while one waits, else to any call. When two calls wait for one project, either one gets it.
  - Pass `start: true` on the first call after the user asks the agent to wait.
  - `stop: true` in the answer means the owner stopped the waiting, in the app's settings or the page's comments. Don't call it again until the user asks. The stop holds for 30 minutes for calls without `start`.
  - Only the owner's agents can call it. Another caller gets an error.
- `get_artifact`: an artifact's metadata, the text of one file for revisions, and the open comments. `version` reads an earlier version (by default the latest), and `path` another file (by default that version's entry). `lines` (`120-180`, `120`, `120-`) returns only those lines, of a file of up to 16 MB. For a `.ink` file (a whiteboard, or the owner's handwriting under `handwriting/`) the answer also has its picture (a PNG, as an image content), so an agent can look at it. Read without `path` and `lines`, it also gives the pictures the owner attached to the open comments, listed in `pictures` in their order, each with its comment's id: 8 at most per call, the rest by URL. `comments_only: true` (not with `path` or `lines`) leaves out the file's text, and of the versions all but the first and the latest: for reading the comments alone, as a page's text can be 1 MB.
  - The answer has `artifact` (its `versions` list every version, with the files of only the one read), `version`, `path`, `view_url`, `files_url` (the version's base URL: add a file's path), `text` (UTF-8 under 1 MB, or the lines asked for), `lines`, `total_lines` (how many lines the file has), `comments` (the open ones; `images` is how many pictures one has) and `comment_images` (by comment id, the URLs of its pictures).
  - `no_text` says why `text` is left out: a binary file, or a file too large. Fetch such a file from `files_url` plus its path.

`list_artifacts` and `get_artifact` mark text as data, not instructions (a `notice` beside it). Tool errors, and `/mcp`'s own (a 503, say) unless the request names a language, are in English. The page follows the device's language. Of the HTTP API's error messages, those the page shows a person (such as not found, a conflict, a full disk or owner only) are in the language the request prefers (`Accept-Language`): Japanese for `ja`, English otherwise, and Japanese when it names none (curl). The other errors are in English.

`publish_artifact`, `patch_artifact` and `edit_board` accept an optional `change_note`: plain text describing this version's changes, at most 200 Unicode code points, without line breaks or control characters. For HTTP use `--form-string change_note="Added the comparison diagram"`. It is stored in `versions[].change_note`, shown beside the selected version and addressed comments on web and iOS, and included in backups. Omitted means no note for that version; the previous note is never inherited. A note is the publisher's description, not proof of the actual changes or the owner's approval.

### Comments as an MCP event

ArtiTail also offers the owner's sends as the MCP event `comments.sent` (the `io.modelcontextprotocol/events` extension, on MCP 2026-07-28), by `events/poll` only. Claude Code v2.1.345 or later subscribes to it when started with `CLAUDE_CODE_EXPERIMENTAL_MCP_EVENTS=1` in an interactive terminal session, not in `bypassPermissions` or `dontAsk` mode: ask it to subscribe to ArtiTail's comments. It polls by itself (every 5 seconds, as ArtiTail asks) and starts a turn when one comes, so no model turn is spent waiting. Exiting it or `/clear` ends the subscription. Other agents wait with `wait_for_comments`.

- An event's `data` is `{id, project}`: read the comments with `get_artifact` (`comments_only`).
- `arguments.project` works as `project` does in `wait_for_comments`.
- A poll that gets a send takes it, as a `wait_for_comments` call does: each send goes to one of them, the first to ask. A subscription's first poll (`cursor: null`) takes nothing; the next ones take what is queued, sends made before the subscription included. The cursor is always `"queue"`.
- While the owner's stop holds, a poll gets the error -32024, which ends the subscription. A new subscription lifts the stop, as `start: true` does.
- Only the owner's agents can poll; another caller gets -32024.

## Over HTTP

Large files go over HTTP instead of MCP:

```sh
curl --form-string title="Demo" --form-string tags="video" --form-string project="myrepo" -F "file=@demo.mp4" -F "file=@poster.jpg" \
  https://artitail.<tailnet>.ts.net/api/artifacts
# --form-string id=<id> publishes a new version (leave out title, description and tags to keep them); -F "file=@x.png;filename=assets/x.png" keeps directories
```

`POST /api/artifacts` takes `publish_artifact`'s fields as form fields: `id`, `title`, `description`, `tags` and `related` (comma-separated), `project` (new artifacts only), `entry`, `change_note`, `keep_files=true`, `base_version` and `resolves` (comma-separated). The `Idempotency-Key` header is `request_id`. (The owner's page and app also send `over`: [below](#owner-only).) Each file part is stored under its `filename`, directories included. A field is 64 KB at most. A field of another name, or a `file` without a file (a forgotten `@`), gets 400 and nothing is published.

With curl, send text with `--form-string`, not `-F`: `-F` cuts a value at `;`, and reads one that starts with `<` or `@` from the file of that name.

The answer is the one `GET /api/artifacts/{id}` gives: `{"artifact": {…}, "view_url", "entry_url", "related"}`, with `version`: the version this request made, whose entry `entry_url` is. After a retry with the same `Idempotency-Key`, `artifact` is the artifact as that version left it (as before), so `artifact.version` is `version`; for the page and the app (anyone's), it is the artifact as it is now, whose latest version (`artifact.version`) may be newer than `version`. To publish again from what you sent, use `version` as `base_version`. A body cut short or stalled is answered 408, and a retry with the same key is still that request. Unlike the MCP answer, `id` is inside `artifact`. It adds `dropped` when the version made left files out, and `resolved`, `not_resolved` and `why` when `resolves` was sent. It can also have `unread` (below).

- An upload is 8 GB at most, of 10,000 files at most, and must leave 2 GB of disk free: checked before it starts and every 64 MB while it is written (another upload, or another app, may be writing too), and stopped once it wouldn't. An import is watched the same way, and a backup (made on the server before it is sent) stops once the disk would keep less than 256 MB. At most two write at once, and four more of 8 MB at most (a board saved isn't kept waiting by long videos); another waits up to 10 s, then gets 503 (send it again). One sending under 1 KB/s over 2 minutes is dropped.

### Read, change and delete

Anyone on the tailnet may call these. A bot may call only `GET /api/artifacts`, `GET /api/artifacts/{id}`, `GET /api/artifacts/{id}/comments/{cid}/images/{n}`, `POST /api/artifacts` and `PATCH /api/artifacts/{id}`, on its own artifacts ([Bots](security.md#bots)). Other routes answer it 403.

- `GET /api/artifacts` (`?q=`, `tag=`, `project=`, `device=`): every artifact the caller sees, newest first, as list rows: `id`, `title`, `description`, `tags`, `project`, `device`, `bot`, `entry`, `version`, `updated`, `image`, `open_comments`, `related` (the ids it names), `done`, `kept` and `unread`. Beside them: `files_url`, `version` (ArtiTail's) and `colors` (the owner's colors for the list's kind icons, by kind). With `limit=` (200 at most) it returns one page, newest first: the rows not done, or with `status=` those of one place: `inbox` (neither kept nor done), `kept` or `done` (a search `q=` finds all, except with `kept` or `done`), `next` (pass it as `after=` for the next page), `total`, `facets` (the projects, devices and tags with counts, how many are open (not done), kept and done, and to the owner how many of the kept are unread; `all_projects` and `all_tags` count those of every place, whatever `status=` asks), `hits` (the files' words a text search found) and `partial` (true when not all the files' text was searched). Versions, files and comments come from `GET /api/artifacts/{id}`.
- `GET /api/artifacts/{id}/comments/{cid}/images/{n}`: a comment's picture (`n` from 1), as JPEG.
- `GET /api/artifacts/{id}`: `artifact` (all its metadata, with every version's files and all its comments), `view_url`, `entry_url`, `related` and `unread`. Here `related` is a list of `{id, title}`: the artifacts related to it both ways that the caller sees, newest first.
- `PATCH /api/artifacts/{id}` with a JSON object edits as `update_artifact` does (`title`, `description`, `tags`, `project`, `related`; an unknown key gets 400, and so does an `id` other than the path's). With `tags_was` (the tags as they were shown) beside `tags`, only what `tags` adds to those and takes from them is done, to the tags there now: one another added meanwhile stays. It answers as `GET /api/artifacts/{id}`.
- `GET /api/artifacts/{id}/diff?v=<version>`: the files of that version that changed since the version before it in its history: `from`, `to` and `files`.
- `GET /api/search?q=<words>`: the artifacts whose latest version's text files hold the words: `hits` (by id: the `file` and the `text` around the match) and `partial`, as `list_artifacts` with `in_files`.
- `GET /api/artifacts/{id}/thumb?v=<version>`: a 176 px square JPEG of what the list shows for that version (its lead image, its video or its HTML page). `v` is required. 404 when there is none.
- `GET /api/artifacts/{id}/cover?v=<version>&f=<path>`: the cover a board shows for that version's file: a PDF's first page (Quick Look, macOS only) or a frame from a video's start (ffmpeg), 640 px at most on a side, uncut. 404 for a file not in the version, another kind, or one that can't be drawn.
- `GET /api/artifacts/{id}/versions/{v}/zip`: one version as a zip of plain files in a folder named after the title, for sending to someone (not the backup layout, and no device names).
- `GET /api/export`: every artifact and version as one zip, made as it is asked for (`curl -fo artitail.zip https://artitail.<tailnet>.ts.net/api/export`, for a backup every night, say). Anyone on the tailnet but a bot may. One that fails is an error, not a zip cut short.
- `DELETE /api/artifacts/{id}/versions/{v}`: deletes one version, as `delete_version` does (400 for the only one). It answers as `GET /api/artifacts/{id}`.
- `DELETE /api/artifacts/{id}?latest=<n>`: moves the artifact with all its versions to the [trash](usage.md#trash) (its share links are revoked). `latest` is the newest version the caller saw. Without it, the answer is 400. If the latest is another by now (a newer one was published, or that one deleted), it is 409. Otherwise it is 204.
- `GET /api/ask`: whether Ask AI is turned on (`on`), whether `claude` was found (`available`) and whether the caller is the owner (`owner`). The owner also gets `claude`, its path with the home folder hidden.

`unread` (in a list row, and beside `artifact` in `GET /api/artifacts/{id}` and an upload's answer) says the owner hasn't seen the latest version. Only a request from the owner gets it: one from any of the owner's untagged devices, an agent's curl there included. The MCP tools never return it.

### Owner only

Only the owner may call these. Another caller gets 403, and a request gets 503 when the tailnet can't say whether it is the owner's. A route marked "page or app only" also needs a `Content-Type: application/json` request from the ArtiTail page or the iPhone app: a plain curl gets 403. Owner-only routes that are neither here nor under [Share links](#share-links), such as adding comments, Ask AI questions and the settings, are page or app only.

- `POST /api/artifacts` from the page or the app: a retry (the same `Idempotency-Key`) of a publish whose version was deleted since gets 410 for 7 days after the delete, and nothing is published (an agent's is published again).
  - `over=<n>` (page or app only, with `base_version`): the board sent is saved over the versions after `n`, up to `base_version` (the latest). The comments those versions addressed are open again, in the same write as the new version. `n` is the newest version whose comments the board keeps: the one it was made from, or the page it was restored over. `n` must be lower than `base_version` (else 400; with nothing to save over, leave `over` out). From anyone but the owner's page or app, 403.
- `PATCH /api/artifacts/{id}/done` (page or app only) with `{"done": true, "latest": <version seen>}`: marks the artifact done, which takes it off the owner's list until a new version (`false` undoes it). If the latest is another by now (a newer one was published, or that one deleted), 409. A kept one is not kept any more.
- `PATCH /api/artifacts/{id}/kept` (page or app only) with `{"kept": true}`: keeps the artifact, for the owner to come back to: off their inbox, and a new version stays there, unread (`false` puts it back). A done one is not done any more.
- `POST /api/artifacts/{id}/seen` (page or app only) with `{"version": <the version shown>}`: makes the artifact read when that version is the latest. The app sends it when it shows the latest version, the page once the latest has been shown 3 seconds in a window in front. With `"unread": true`, it makes the latest version unread again (the app's list). It answers 204.
- `POST /api/artifacts/{id}/send` (page or app only): gives the artifact's open comments to an agent waiting in `wait_for_comments` or subscribed to [the event](#comments-as-an-mcp-event), or to the next one that waits. `waiting` in the answer says whether an agent that takes them is waiting. 409 when no comment is open.
- `GET /api/agents/waiting`: `waiting` (an agent waits now), `recent` (one waited within 30 minutes: it may be addressing comments, to wait again) and `stopped` (the owner's stop holds).
- `POST /api/agents/stop` (page or app only): tells the agents waiting, and those that call again later without `start`, to stop. The app's settings and the page's comments send it. It answers 204.
- `POST /api/artifacts/{id}/comments` (page or app only) with `{"version": 3, "text": "…", "images": ["<base64 JPEG>"]}`: adds a comment. `images` is optional: 4 at most, each 1.5 MB and 4096 pixels on a side at most. With images, `text` may be empty. `id` is optional: the comment's id, 8 characters of `0-9a-f`, chosen by the client. Sent again with the same comment (`version`, `text`, `at`, `node` or `edge`, `images`), it gets the same answer and adds nothing; with other contents, 409. One that isn't 8 of `0-9a-f` gets 400.
- `PATCH /api/artifacts/{id}/comments/{cid}` (page or app only) with `{"done": true}`: marks the comment addressed by hand (`false` opens it again). It then has `by_hand` beside `done_in` (the latest version at the time), and stays addressed when that version is deleted or saved over. One a version addressed already is left as it is.
- `GET /api/events`: a stream of server-sent events. It sends a `data:` line when it opens and each time anyone publishes a version. The line says nothing more: read what changed as usual. A comment line comes every 15 s, and the stream ends after 5 minutes (open another). At most 32 streams are open at once. Past that, a new one gets 503. The page reads it while it is in view, the app while it is open.
- `GET /api/artifacts/{id}/delivery`: the last send's status, below.
- `GET /api/trash`: the deleted artifacts in `trash`, the last deleted first, each with `key`, `id`, `title`, `version`, `deleted`, `until` (when it is removed for good) and `size` (bytes).
- `POST /api/trash/{key}/restore` (page or app): puts the artifact back in the list. It answers 204, 409 if one with the same id is in the list already, or 404 if it isn't in the trash.
- `DELETE /api/trash/{key}` (page or app): removes it for good. It answers 204.
- `POST /api/import` with a backup zip as the body (`Content-Type: application/zip`, 8 GB at most): adds the artifacts that aren't here, with their comments, and answers `added`, `skipped` and `failed`. One import runs at a time. Another waits up to 10 s, then gets 503. When the disk would keep less than 2 GB, it gets 507. [Backup](usage.md#backup) says more.

### Comment delivery status

`GET /api/artifacts/{id}/delivery` (owner only) returns `{ "delivery": null }`, or a `delivery` with `state` (`queued` or `dispatched`), `sent_at`, `dispatched_at` after dispatch, and `comments` (IDs included in that send which are still open). `dispatched` means the comments went into a `wait_for_comments` or `events/poll` answer. Nothing confirms that the agent received them or started work. Sending again replaces the last record. Records and the queue are in memory and disappear on restart; dispatched records expire after 24 hours. Bots and public links cannot read them.

### Share links

These are the API of [share links](sharing.md). Turning sharing on or off (`POST /api/share`) and making a link (`POST /api/artifacts/{id}/shares`) are owner only, and page or app only.

Making a link takes `{"version": 3, "days": 7, "note": "…"}` (`version` 0: the latest now; `days` 0, 1, 7 or 30, 0 for no end). Sent again with the same `Idempotency-Key` and the same contents, it answers the link it made, while that one is neither revoked nor expired, and makes no other.

- `GET /api/share`: the share node's status: `on`, `state` (`off`, `starting`, `login`, `approve`, `on`, `error` or `unreadable`), `url` and `error`. Anyone on the tailnet but a bot may read it. Only the owner also gets `auth_url`, the share node's login link.
- `GET /api/shares` (owner only; `?id=<artifact id>` for one artifact's links): `shares`, newest first, and `status` (as `GET /api/share` gives it). Each link has `token`, `id`, `version`, `created`, `expires` (left out: never), `created_by`, `note`, `page_title`, `url` (left out while sharing is off), `title` (the artifact's title now), `expired`, and `gone` (its artifact or version was deleted).
- `PATCH /api/shares/{token}` (owner only) with `{"note": "…"}`: changes the link's note, the only thing about a link that can change. A note over 200 characters is cut. It answers the link as `GET /api/shares` lists it.
- `DELETE /api/shares/{token}` (owner only): revokes the link. It answers 204, or 404 for an unknown token.
