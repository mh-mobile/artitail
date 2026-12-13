[ArtiTail](../README.md) › Share links · [日本語](ja/sharing.md)

# Share links

To show one version to someone without Tailscale, turn on Share links in the gear (Settings), then choose "Make a share link" from the viewer's share button.

- Only the owner (the tailnet user ArtiTail's node belongs to) turns sharing on or off and makes links (in the app), and lists, edits and revokes them (in the app or the [API](api.md#share-links)). Other tailnet users get 403, and their app shows no link controls. If ArtiTail's own nodes are tagged ([Protect your other devices](security.md#protect-your-other-devices)), the owner is who the tailnet policy names.
- Each link shows one version only. Later versions don't appear, and other artifacts can't be reached.
- A link serves what its page shows: an HTML or Markdown page or a board with every file of its version (the page may load them; the share dialog says how many), photos with the version's other images (several open as one page, under the title the artifact had when the link was made), anything else (a video, PDF or single image) as that file alone. A poster, notes or source files published beside a video stay private. A shared Markdown page has that title too, and loads no images from other sites (a viewer's visit can't be tracked through them).
- A board's link opens the board drawn, with its images. Every file of its version can be reached through the link, so anyone with the link can also open the owner's handwriting (under `handwriting/`) and pasted pictures (under `images/`).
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
   Many tailnets have `"target": ["autogroup:member"]` there instead, which lets every member's devices serve to the internet; ArtiTail needs it on its share node only. Narrower still: tag that node `tag:artitail-share` and target the tag. The policy in [Protect your other devices](security.md#protect-your-other-devices) does this.
2. Turn sharing on. The first time, the new node needs a login: the settings show a link to it (or give a reusable auth key in `TS_AUTHKEY`; for the brew service, see the README's Quick start).

In `-dev`, links are served on `localhost:8082`.
