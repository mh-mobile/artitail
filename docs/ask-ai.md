[ArtiTail](../README.md) › Ask AI and comments · [日本語](ja/ask-ai.md)

# Ask AI and comments

## Ask AI about an artifact

The sparkle button in the viewer opens a panel where you ask about the version you're looking at; the answer streams in as it's written. It's answered by Claude Code on the Mac that runs ArtiTail (`claude -p`, signed in with your own Claude subscription). ArtiTail only starts the unmodified CLI and never handles its login. Turn it on in settings (off by default).

- Only the owner can use it: the tailnet user that ArtiTail's node belongs to. Not other tailnet members, not share links, not agents over MCP. Once ArtiTail's nodes are tagged, the owner is who the tailnet policy names (see [Protect your other devices](security.md#protect-your-other-devices)).
- The artifact is untrusted (anyone on the tailnet can publish), so claude runs with no tools, MCP servers, plugins, hooks, CLAUDE.md or commands (`--tools "" --safe-mode --strict-mcp-config --setting-sources ""` …), in a new empty folder each time, with only `HOME`, `USER`, `LOGNAME`, `PATH`, `LANG` and `DISABLE_AUTOUPDATER` set. An answer over 16 MB is stopped. ArtiTail stops it if it starts with any tool or tries to call one. Instructions inside the artifact are treated as data.
- What it sees: the entry file (an image up to 3.75 MB or a PDF up to 20 MB; HTML and SVG without big scripts, styles and embedded files), the version's other text files (`.tsx`, `.js`, `.md`, `.json`, `.vtt` … up to 40 KB each; not HTML, SVG or CSS), sharing 100 KB of text with the entry, and the title, description, tags and file names. Of a video, only the frame at the moment you ask about (made with `ffmpeg`, if installed; the video pauses while you type) and its subtitles first: publish the code it was made from, a script or subtitles with it. All of it goes to Anthropic through your Claude Code.
- The answer is shown as plain text: no Markdown, links or images, so nothing in it can load a URL.
- One question at a time, 2 minutes each; closing the panel or switching artifacts stops it. A new version arriving while you follow the latest keeps the panel: the answer under way finishes, a line says the talk so far was about the old version, and the next question is about the new one, without the earlier turns. Questions, answers and claude's error output aren't saved or logged.
- `claude` is looked for on `PATH`, then `~/.local/bin`, Homebrew and `/usr/local/bin`; `-claude /path/to/claude` sets it.

## Comments for the next version

The speech-bubble button in the viewer (owner only, like Ask AI) keeps notes for the next version: "make this text bigger", and for a video, at the moment you're watching. The badge counts the open ones; the list shows them too.

- Your agent reads them with `get_artifact` (open comments only) and publishes the next version with `resolves` set to the comment ids it handled (`-F resolves=<id>,<id>` over HTTP). Those are marked done in that version, in the same write. Ids not marked come back in `not_resolved`, with the reason for each in `why` (unknown id, done before, or a device that may not mark them).
- The agent doesn't pick comments up by itself: when you want it to act, send it the request from the comments panel. On iPhone the button is "Send a request for your agent" and opens the share sheet; elsewhere it is "Copy a request for your agent", to paste into Claude Code. On an artifact a Grok bot published (its name starts with `grokbot`), "Ask Grok Bot" also opens Grok Bot's app with the request typed in, not sent; in the iPhone app, on one a Muse bot published (`muse`), "Copy the request and open Muse" copies it and opens Muse's app, to paste it there (Muse takes no text in its link).
- Only the owner writes them: through the app, or (marking done) an agent on the owner's own device, or a bot on an artifact it made (it made the version that addresses them; it can't add one). Another tailnet user can't add one or mark one done, because the agent that reads them acts with its tools. Like the artifact itself, anyone on the tailnet can read them, so don't put secrets in them.
- Up to 100 per artifact, 1000 characters each. They're kept in `meta.json` and in backups; importing from the app keeps them only for the owner. A backup's comments reach your agent, so import only zips you made.

## Have it fixed

"Have it fixed" in the comments panel has the claude on the Mac that runs ArtiTail revise the page along the open comments and publish it as a new version, without you going to the Mac. Owner only, and only while Ask AI is on (it uses that setting).

- claude runs without tools, as for Ask AI. All it can give back is a list of "replace this text with that", the ids of the comments it handled, and those it skipped with why. ArtiTail applies them to the page and publishes a new version that keeps the other files (`KeepFiles`), made by `claude`, unread, with the usual notification.
- Anyone on the tailnet (bots too) can publish an artifact, so one may carry text meant to steer claude (prompt injection). claude is told that only your comments are requests and that the title, the file name and the content are data (fenced with markers that change each time). It can still be steered, so ArtiTail stops edits that could send something out:
  - Edits that add an address (a link, an image, a stylesheet…) that neither the page nor your comments had, or that add or change a script, an event attribute, a form, an embed, a `<meta http-equiv>`, an attribute a framework the page loads acts on (`x-init`, `@click`, `hx-get`, `data-*`…), a `{{ }}` or a mermaid diagram, or that add something CSS loads, or, on a page with a script, add or change text it could make into markup or a link (a piece of text with a `<` or a `{{`, a new address, a comment), make no version; the panel says why. Both versions are read as a browser reads them before they are compared. Ask your agent for those.
  - A version claude made loads only from ArtiTail itself and the common CDNs (cdnjs, jsDelivr, unpkg, Tailwind, jQuery, Plotly, Google Fonts). If the version before used images or APIs elsewhere, they don't show in claude's.
  - In the iOS app, a page claude revised (or a version after it) opens another site only after you tap Open on a prompt that shows its whole address.
  - Edits that change nothing, that lack a `new` (which would delete text), or whose result is too large are stopped too.
- Earlier versions stay. If you don't like it, delete the new version.
- It works on a page whose entry is HTML, Markdown or SVG, UTF-8; not on videos, PDFs or images. claude is given 200 KB at most: only when the page doesn't fit, it leaves out the bytes of embedded images first (the tag, type and alt text stay), then, if still needed, large library scripts and long SVG paths. Edits touching what was left out are stopped.
- claude gets the whole entry, its file name, the title and the open comments; they go to Anthropic through your Claude Code.
- One at a time, 5 minutes at most, never alongside Ask AI; taps from two devices at once run it once. When the replacements don't fit the page or the versions changed meanwhile, no version is made and the panel says why. The result shows while its version is the latest, and is kept in the server's memory only (a restart forgets it).
