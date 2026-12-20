[ArtiTail](../README.md) › Access, bots and security · [日本語](ja/security.md)

# Access, bots and security

## Hosts

- `https://artitail.<tailnet>.ts.net`: UI (two panes on wide or unfolded screens), JSON API, and MCP at `/mcp`. Its port 80 only sends `http://artitail/…` (MagicDNS's short name, which has no certificate) on to the same path here.
- `https://artitail-files.<tailnet>.ts.net`: artifact files on a separate origin. HTML runs sandboxed (iframe without `allow-same-origin` and a CSP `sandbox` header), so it can't reach the app. Its pages load and send over TLS only (`default-src https: wss:` and its own origin, inline code, `data:` and `blob:`; forms to `https:`): a page can't reach a server on `http://localhost` or the local network of the device it's viewed on. Over TLS it can (an API, a CDN, another tailnet site), and a link or popup it opens isn't limited. An artifact's files can be read by scripts of its own pages and by the app, not by another artifact's page nor another site's, even one that knows its id (a read is let through only from a page of the same artifact: Safari names the page to this host, and Chrome and Firefox, which don't, show it at an address with a key of its own, `/<id>~<key>/v<n>/…`, new each time ArtiTail starts). A script file is the exception: a page that knows its address can run it, and so learn what it sets. Range requests work, so video seeks on iOS. A board (`.canvas`) and a whiteboard or handwriting (`.ink`) are checked on publish and drawn by the server without scripts: a whiteboard's SVG holds only numbers and the colors it was checked for, under `default-src 'none'`.

## Who may do what

Access control is the tailnet: anyone who can reach the nodes can read, publish and delete, and export backups (a bot only reads and publishes its own, see [Bots](#bots)). Restrict it with tailnet ACLs if needed. Some things are the owner's alone (the tailnet user ArtiTail's node belongs to, or once it is tagged, who the policy names):
- [share links](sharing.md), and [Ask AI and comments](ask-ai.md)
- sending comments to a waiting agent: `wait_for_comments`, the `comments.sent` event (`events/poll`), the delivery status, and seeing whether an agent waits or stopping it
- marking an artifact done, read or unread
- the stream of new versions (`/api/events`)
- setting the list's icon colors, and registering an iPhone for push notifications
- the settings of [Protect your other devices](#protect-your-other-devices)
- importing a backup, and the [trash](usage.md#trash) (deleting isn't: anyone who reaches ArtiTail can)

[Owner only](api.md#owner-only) and [Share links](api.md#share-links) list the owner-only routes a script can call. The others are page or app only.

Each version records who published it (`created_by`, from Tailscale WhoIs; publishing clients can't set it, but a restored backup keeps what its zip says).
The UI page runs under a strict CSP (its one inline script pinned by hash, no framing), and every host answers only to its own host name.

## Bots

A tailnet device that joined with a tag is a bot: Grok Bot as `tag:grokbot`, say, or Muse once you tag it in the admin console. Both join as your own device unless tagged, and an untagged one counts as the owner (another member's untagged device is neither a bot nor the owner). When the tailnet can't say which device asks (no WhoIs answer), every request to the API, MCP and the files gets 503 "try again". The page itself still loads, and tries again by itself. Such a request counts neither as a bot nor as a person. Each request is looked up once, so it is one device throughout.

Whether a request is the owner's is asked of the tailnet too. When that lookup fails, the owner-only routes answer 503 the same way, not "owner only". Everywhere else, the request counts as not the owner's: over MCP, `wait_for_comments` refuses it ("only the owner's agents…"), and over MCP or HTTP, a publish's `resolves` marks nothing, and `why` gives the reason for a caller that isn't the owner. `unread` is left out too.

- A bot may publish new artifacts, and list, read, edit and publish new versions of the ones it made. Over MCP it may call `publish_artifact`, `patch_artifact`, `edit_board`, `update_artifact`, `list_artifacts` and `get_artifact`. Over HTTP it may call `GET /api/artifacts`, `GET /api/artifacts/{id}`, `GET /api/artifacts/{id}/comments/{cid}/images/{n}`, `POST /api/artifacts` and `PATCH /api/artifacts/{id}`. Every other route answers it 403. The creator is recorded by node identity (the device's stable ID, which outlives renames). Artifacts from before this, and ones restored from a backup, belong to no bot.
- A bot may not delete, comment, share, use Ask AI, or import or export backups. It also can't get a version's diff, a thumbnail or a version's zip, or use `GET /api/search`. It can search the text of its own artifacts with `list_artifacts`' `in_files` or `GET /api/artifacts?q=`.
- What a bot made stays its own to read, also the versions you publish of it later and your open comments on it, with their pictures. A bot is told no device names but its own: those of your versions and comments are left out.
- A version a bot published is marked with a robot in the list (left out while the list is narrowed to that bot) and "bot" in the viewer: the device name next to it is whatever the bot calls itself.
- Bots are bounded. All of them together make one upload and two MCP calls at a time (more wait up to 10 s, then get 503). A bot's upload is 1 GB at most, and each bot's artifacts take 4 GB of disk at most, every version counted (a file kept into a later version with `keep_files` counts once, as it takes the room once; what you deleted, still in the trash, doesn't count): past that, it publishes nothing until you delete some.
- In the tailnet ACL, allow bots only the app host on port 443. The files host keeps a bot to its own artifacts too, but has nothing a bot needs.
  ```json
  "acls": [
    {"action": "accept", "src": ["tag:grokbot"], "dst": ["<app host IP or hosts alias>:443"]}
  ]
  ```
  Rules add up: a `"src": ["*"]` rule would still let the bot reach everything. With this ACL, `files_url` and `entry_url` don't open for a bot, nor does the artifact at `view_url`; `get_artifact`'s `text` is what it reads, and the comments' pictures come from the app host. To let a bot open its own artifacts' file URLs, also allow it the files host on port 443.

## Protect your other devices

ArtiTail's nodes join the tailnet as your devices, so they can reach everything your devices can. Their keys are in `~/Library/Application Support/artitail` (`-state`): anyone who copies that folder (a backup, another app, malware) can join as ArtiTail and reach your other devices, such as another Mac's file sharing or SSH. To keep that to ArtiTail alone, tag its nodes. This is optional; installing doesn't need it.

Settings › Protect your other devices shows whether each node is tagged, and the steps:
1. Copy the policy shown there and add it in Access controls in the admin console. It makes `tag:artitail` and `tag:artitail-share` yours, names you the owner (the `github.com/mh-mobile/artitail/cap/owner` capability: a tagged node belongs to no user), allows Funnel on the share node only, and keeps ArtiTail's tags out of every rule's `src`, so they reach nothing. Rules add up: a rule whose `src` is `"*"` (the default policy has one, in `acls` or `grants`) would still let them reach everything, so replace its `"*"` with the list the policy shows: `autogroup:member` (every member's devices, not only yours) and the tags of the other tagged devices ArtiTail sees, which keep what they had. Its `tests` are checked when you save; a policy that doesn't save changes nothing.
2. In Machines, tag `artitail` and `artitail-files` with `tag:artitail`, and `artitail-share` with `tag:artitail-share` (it joins the first time share links are turned on, asking for `tag:artitail-share` itself once `artitail` is tagged). Tag after the policy is saved: a tagged node with no owner in the policy lets no one use the owner's things until it is.
3. If share links are on, turn them off and on again. When every node shows "Tagged", the steps are done. Settings shows only the tags, not whether the policy is in effect; the policy saving (its `tests` passing) is what checks that.

- A node once tagged asks for its tags again whenever it logs in (the tags are kept in `artitail-tags` in its folder): without that, one whose key expired would log in again as your device. If its tags are gone anyway, the settings and the log say so. To undo this, see [Going back](#going-back).
- Tagged nodes' keys don't expire by default. That keeps ArtiTail running unattended; a leaked key works until you delete the machine.
- Tagging stops ArtiTail from reaching your devices. It doesn't stop someone holding its keys from being ArtiTail: your browser, iPhone and agents would go on talking to them (an agent could be sent false tools or pages, a backup imported there would be theirs). The same folder holds the APNs key, and `data/` (with the share links) is under it.

### Going back

The admin console can't take every tag off a device: a tagged node becomes yours again only by logging in again as you.
1. Stop ArtiTail: `brew services stop artitail`.
2. Delete its three machines in the admin console (Machines).
3. Delete `artitail-tags` in each node's folder (`artitail`, `artitail-files`, `artitail-share` under `~/Library/Application Support/artitail`): otherwise the next login asks for the tags again, and the policy still gives them.
4. Start it again (`brew services start artitail`) and open the login links in the log, as when it was installed.
5. Then take out of the policy what was added: the owner capability's grant, the two tags in `tagOwners`, the share tag's entry in `nodeAttrs`, and the `tests`. Put `"*"` back in `src` if you had it.
6. The share node now logs in as you, so it needs the Funnel rule for your login from the setup of [share links](sharing.md) (step 1). Add it if the policy has none. Then, if share links are on, turn them off and on again.

Artifacts, versions, comments, share links (their tokens) and the iPhones told of new artifacts are in `data/` and stay as they were. The addresses stay the same as long as the old machines are deleted first (otherwise the new ones are named `artitail-1` and so on). The iPhone app and `claude mcp add` need nothing.

### If the state folder leaks

If ArtiTail's state folder may have leaked:
1. Delete its three machines in the admin console (Machines). This stops the keys at once.
2. Stop ArtiTail: `brew services stop artitail`.
3. Delete `tailscaled.state` in each node's folder (`artitail`, `artitail-files` and `artitail-share` in `~/Library/Application Support/artitail`). It holds the keys that leaked: with it left there, your next login would let the same keys in again, the copy's too. Delete the `certs` folder beside it as well (the keys of the https certificates). Leave `artitail-tags` there if there is one: the new node asks for the same tag.
4. Revoke the APNs key on the Apple Developer site (Keys), if you put one there, and take the old `AuthKey_….p8` out of the folder as you put a new one in.
5. Start it with `brew services start artitail`. It joins as new nodes, through the login links in the log.
6. Revoke share links you no longer trust (Settings).

To keep the folder out of copies: `tmutil addexclusion ~/Library/Application\ Support/artitail` (Time Machine; back up artifacts with [Export](usage.md#backup) instead), and FileVault on.
