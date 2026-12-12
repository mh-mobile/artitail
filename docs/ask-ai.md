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
- Or have it wait for them: ask your agent to wait for comments (the skill below, or `wait_for_comments` called in a loop), then press "Send to your waiting agent" in the comments (the iPhone app, or the page). The agent gets the artifact's id within a moment, reads the open comments and publishes the next version. If no agent that takes it is waiting, the app says so; the next one that waits gets them. To stop the waiting, press "Stop it waiting": in the iPhone app's Settings (which also shows whether an agent is waiting), or in the page's comments. It stops the agents waiting and those that would wait again after addressing comments; to have one wait again, ask it. Each send goes to one agent: one waiting for the artifact's project (the skill passes the repository it works in), or for any (only while none of its project waits); one with no project goes to any. Two agents waiting in one repository: either gets it. Only the owner's agents can wait; a restart of ArtiTail forgets what was sent and not yet taken (the comments stay open, to send again).
- Only the owner writes them: through the app, or (marking done) an agent on the owner's own device, or a bot on an artifact it made (it made the version that addresses them; it can't add one). Another tailnet user can't add one or mark one done, because the agent that reads them acts with its tools. Like the artifact itself, anyone on the tailnet can read them, so don't put secrets in them.
- Up to 100 per artifact, 1000 characters each. They're kept in `meta.json` and in backups; importing from the app keeps them only for the owner. A backup's comments reach your agent, so import only zips you made.

### After sending comments

The comments panel shows the last send as Queued or Dispatched, with its time. Dispatched means prepared for the agent's response; receipt and work are unconfirmed. Comments added after sending have no such label. Sending again replaces the status. Requests copied by hand or sent through other apps are not tracked.

Status refreshes about every five seconds while the panel is visible. Restarting loses the queue and status, but keeps the comments so they can be sent again. Dispatched records last up to 24 hours and are hidden when all their comments are addressed or deleted. An unrelated new version does not clear them.

If a version has a change note, the viewer and its addressed comments show it. Comments can also be marked addressed by hand: read the note as a description of the version, not a guarantee that the agent addressed that comment.
