<p align="center"><img src="docs/logo.png" width="128" height="128" alt="ArtiTail"></p>

# ArtiTail

[日本語](README.ja.md)

**A private home for everything your AI agents create.**

- It lives on your tailnet only: HTML pages, videos, audio, PDFs, slides, Markdown and boards stay on your own Mac, and nothing is public unless you make a share link.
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

## Quick start

1. In the Tailscale admin console, enable **MagicDNS** and **HTTPS Certificates**.
2. Install and start ArtiTail on your Mac:
   ```sh
   brew install mh-mobile/tap/artitail
   brew services start artitail   # runs at login; log: $(brew --prefix)/var/log/artitail.log
   ```
   The log prints a login URL, and after you open it, a second one for the files node. To use a reusable auth key instead, run `launchctl setenv TS_AUTHKEY <key>` before `brew services start` (the service doesn't read your shell's variables), and `launchctl unsetenv TS_AUTHKEY` once it has joined. Node state is kept in `~/Library/Application Support/artitail`: it holds private keys, so don't commit it.
3. Connect your agent (user scope, so every repository's agent has it; Settings › Connect an agent shows these with your address):
   ```sh
   claude mcp add --scope user --transport http artitail https://artitail.<tailnet>.ts.net/mcp   # Claude Code
   codex mcp add artitail --url https://artitail.<tailnet>.ts.net/mcp                            # Codex
   npx skills add mh-mobile/artitail   # optional: how to make artifacts and answer comments
   ```
4. Open `https://artitail.<tailnet>.ts.net` on your Mac or iPhone. On a device in the tailnet, `artitail/` in the address bar goes there too (MagicDNS's short name; Safari needs the `/`).
5. (Optional, recommended) In Settings › Protect your other devices, set up the tailnet policy that stops ArtiTail's keys, if they leak, from reaching your other devices. If you use bots, also narrow what they reach ([Access, bots and security](docs/security.md)).

Upgrade: `brew upgrade artitail`, then `brew services restart artitail`.

On Linux, build it from source as [Development › Linux](docs/development.md#linux) describes.

## What it does

- **Browse**: a list by day, narrowed by project, device or tag, and searched by title or by the files' text; every version, the changes between two, and three places: the inbox, what you keep to come back to, and what is done. [Using ArtiTail](docs/usage.md)
- **Publish from agents** over MCP or HTTP; with `base_version`, a new version doesn't overwrite one published meanwhile. [Agents and the API](docs/api.md)
- **Boards** (notes, images and links joined by arrows, in JSON Canvas) that you edit on the web and in the iPhone app, and agents change with `edit_board`. [Boards](docs/usage.md#boards)
- **Whiteboards**: freehand strokes you draw, erase and edit again, versioned like the rest; the same editor writes a board's handwriting. Agents see them as pictures. [Whiteboards](docs/usage.md#whiteboards)
- **iPhone app**: the list and the viewer, boards with handwriting, the unread one card at a time, videos saved for offline, the share sheet, a home screen widget and notifications. [iPhone app](docs/ios.md)
- **Ask AI** about what you're looking at, and leave **comments** for the next version, which you can send to an agent waiting for them. [Ask AI and comments](docs/ask-ai.md)
- **Share links** show one version to someone without Tailscale. [Share links](docs/sharing.md)
- **Backup** to a zip, and import it again. [Backup](docs/usage.md#backup)
- **Access** is the tailnet; tagged devices are bots that see only their own. [Access, bots and security](docs/security.md)

Building from source, the code map and releases: [Development](docs/development.md).

## Third-party

`internal/server/ui/vendor/mermaid-12.3.0.min.js.gz` is [Mermaid](https://github.com/mermaid-js/mermaid) 12.3.0 (MIT, see `internal/server/ui/vendor/mermaid-LICENSE`; bundled libraries' notices are kept inside the file). It is loaded only by rendered Markdown pages that contain a ```` ```mermaid ```` block.
