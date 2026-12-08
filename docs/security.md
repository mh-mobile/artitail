[ArtiTail](../README.md) › Access, bots and security · [日本語](ja/security.md)

# Access, bots and security

## Hosts

- `https://artitail.<tailnet>.ts.net`: UI (two panes on wide or unfolded screens), JSON API, and MCP at `/mcp`.
- `https://artitail-files.<tailnet>.ts.net`: artifact files on a separate origin. HTML runs sandboxed (iframe without `allow-same-origin` and a CSP `sandbox` header), so it can't reach the app. An artifact's files can be read by scripts of its own pages and by the app, not by another artifact's page nor another site's, even one that knows its id (a page sends its address to this host only, `Referrer-Policy: same-origin`, and a read is let through only from an address under the same artifact). Range requests work, so video seeks on iOS.

## Who may do what

Access control is the tailnet: anyone who can reach the nodes can read, publish and delete, and export and import backups (a bot only reads and publishes its own, see [Bots](#bots)). Restrict it with tailnet ACLs if needed. Some things are the owner's alone (the tailnet user ArtiTail's node belongs to): [share links](sharing.md), [Ask AI and comments](ask-ai.md).
Each version records who published it (`created_by`, from Tailscale WhoIs; publishing clients can't set it, but a restored backup keeps what its zip says).
The UI page runs under a strict CSP (its one inline script pinned by hash, no framing), and every host answers only to its own host name.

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
