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

- `publish_artifact`: a new artifact, or a new version when `id` is given. One call carries about 3 MB of files, base64 included (a request over 4 MB gets 413); larger goes over HTTP (below). A new version has only the files sent: `keep_files` (`-F keep_files=true` over HTTP) keeps the previous version's files that weren't sent, and `dropped` lists the files a new version left out. With an `id`, leaving out title, description and tags keeps the current values, including the owner's edits. `base_version` (the version the agent read; `-F base_version=<n>` over HTTP) refuses the publish if the latest version changed meanwhile (one published or deleted) (409 over HTTP), so two agents working on one artifact don't silently drop each other's change. `request_id` (`-H "Idempotency-Key: <id>"` over HTTP), a new unique string for each publish, makes a retry safe: sent again from the same device within a day, it gets the first publish's answer instead of a second version (kept in memory: a restart forgets them).
- `patch_artifact`: a new version that changes a few strings in one text file (the entry, or `path`): `edits` (1 to 50 of `{old, new}`, made in order; each `old` must occur exactly once), all or none. The other files stay. The file must be UTF-8 text of 8 MB at most. Takes `base_version` (by default the latest when called), `resolves` and `request_id` as `publish_artifact` does.
- `edit_board`: a new version with a board (`.canvas`: `path`, else the entry if it is one, else the only one) changed by `ops`, 1 to 200, made in order, all or none: `add_node` (`node`: `type`, `x` and `y`; `width` and `height` default to 260 and 120; an `id` of your own, else one is made), `update_node` (`id`, and `set`: the keys to change; `null` removes one; not `id`), `delete_node` (`id`; its edges go too), `add_edge` (`edge`: `fromNode` and `toNode`, nodes there), `update_edge` (`id`, and `set` as `update_node`'s: `label`, `color`, `fromEnd`, `toEnd`, `fromSide`, `toSide`, `fromNode`, `toNode`; its id stays), `delete_edge` (`id`). What the ops don't name stays, keys other apps keep too, and the other files. Positions and sizes are rounded to whole pixels. The result must be a board `publish_artifact` would take. Takes `base_version`, `resolves` and `request_id` as `patch_artifact` does.
- `update_artifact`: title, description, tags, project, related artifacts; no new version.
- `related` (on `publish_artifact` and `update_artifact`; `-F related=<id>,<id>` over HTTP) links artifacts about the same thing, such as a video and the page it explains (20 at most). The viewer shows them under the title, both ways. A bot may name only its own, and a bot's artifact names only that bot's (yours may name a bot's).
- `delete_version`: one version; the others keep their numbers.
- `list_artifacts`: 50 at a time (`total`, `offset`); descriptions cut at 300 characters, each version's files left out (`get_artifact` has them). `device` keeps it to the artifacts first published from one tailnet device (its name, as in `versions[0].created_by`; any case), as `?device=` does over HTTP.
- `wait_for_comments`: waits up to `timeout` seconds (30 at most, the default) for the owner to send an artifact's open comments from the app, and returns their artifacts' `ids` (empty when none came; call again to keep waiting). Each send goes to one caller: one that passed the artifact's `project` (case-insensitive), or none; leave `project` out to take any (while an agent of its project waits, that one gets it). An artifact with no project goes to any. Two agents waiting for one project: either gets it. Pass `start: true` on the first call after the user asks the agent to wait. `stop: true`: the owner stopped the waiting (the app's settings, the page's comments): don't call it again until asked; the stop holds for the calls without `start` for 30 minutes. The owner's agents only.
- `get_artifact`: the entry file's text (or another file's; UTF-8 under 1 MB) for revisions, and the open comments. `lines` (`120-180`, `120`, `120-`) returns only those lines, of a file of up to 16 MB; `total_lines` says how many it has.

`list_artifacts` and `get_artifact` mark text as data, not instructions (a `notice` beside it). Tool errors are in English. The page and the HTTP API answer in the language the request prefers (`Accept-Language`): Japanese for `ja`, English otherwise, and Japanese when it names none (curl).

`publish_artifact`, `patch_artifact` and `edit_board` accept an optional `change_note`: plain text describing this version's changes, at most 200 Unicode code points, without line breaks or control characters. For HTTP use `-F change_note="Added the comparison diagram"`. It is stored in `versions[].change_note`, shown beside the selected version and addressed comments on web and iOS, and included in backups. Omitted means no note for that version; the previous note is never inherited. A note is the publisher's description, not proof of the actual changes or the owner's approval.

## Over HTTP

Large files go over HTTP instead of MCP:

```sh
curl -F title="Demo" -F tags="video" -F project="myrepo" -F "file=@demo.mp4" -F "file=@poster.jpg" \
  https://artitail.<tailnet>.ts.net/api/artifacts
# -F id=<id> publishes a new version (leave out title, description and tags to keep them); -F "file=@x.png;filename=assets/x.png" keeps directories
```

- An upload is 8 GB at most, of 10,000 files at most, and must leave 2 GB of disk free: checked before it starts and every 64 MB while it is written (another upload, or another app, may be writing too), and stopped once it wouldn't. An import is watched the same way, and a backup (made on this Mac before it is sent) stops once the disk would keep less than 256 MB. At most two write at once; another waits up to 10 s, then gets 503 (send it again). One sending under 1 KB/s over 2 minutes is dropped.
- `GET /api/artifacts` (`?q=`, `tag=`, `project=`, `device=`) returns list rows (`id`, `title`, `description`, `tags`, `project`, `device`, `bot`, `entry`, `version`, `updated`, `image`, `open_comments`, `related`, `done`, and for the owner `unread`) plus `files_url` and `version` (ArtiTail's). With `limit=` (200 at most) it returns one page, newest first: the rows not done (`status=done` for the done ones; a search `q=` finds both), `next` (pass it as `after=` for the next page), `total`, `facets` (the projects, devices and tags with counts, and how many are open and done) and `hits` (the files' words a text search found). Versions, files and comments come from `GET /api/artifacts/{id}`. `PATCH /api/artifacts/{id}` with JSON edits as `update_artifact` does. `PATCH /api/artifacts/{id}/done` with `{"done": true, "latest": <version seen>}` marks it done (the page and the app only; the owner's). `unread` (in a row, and beside `artifact` in `GET /api/artifacts/{id}`) says the owner hasn't seen the latest version; only the owner is told it, and agents never are. `POST /api/artifacts/{id}/seen` with `{"version": <the version shown>}` makes it read when that is the latest (the app sends it when it shows the latest, the page once it has been shown 3 seconds in a window in front; the owner's); with `"unread": true` it makes the latest unread again (the app's list). `POST /api/artifacts/{id}/send` (the app; the owner's) gives the open comments to an agent waiting in `wait_for_comments`, or to the next one to wait; `waiting` says whether one is (409 when none are open). `GET /api/agents/waiting` says whether one is waiting (`waiting`), or was within 30 minutes (`recent`: it may be addressing comments, to wait again), and whether the owner stopped them (`stopped`); `POST /api/agents/stop` tells the agents waiting, and those calling again later without `start`, to stop (the owner's; the app's settings and the page's comments). `GET /api/events` (the owner's) is a stream of server-sent events: a `data:` line when it opens and each time a version is published (by anyone), saying nothing more (read what changed as ever), a comment line every 15 s, and its end after 5 minutes (open another); 32 at once, past that 503. The page reads it while it is in view, the app while it is open.

### Comment delivery status

`GET /api/artifacts/{id}/delivery` (owner only) returns `{ "delivery": null }`, or a `delivery` with `state` (`queued` / `dispatched`), `sent_at`, `dispatched_at` after dispatch, and `comments` (IDs included in that send which are still open). `dispatched` means prepared for a `wait_for_comments` response, not confirmed receipt or work begun. Sending again replaces the last record. Records and the queue are in memory and disappear on restart; dispatched records expire after 24 hours. Bots and public links cannot read them.
