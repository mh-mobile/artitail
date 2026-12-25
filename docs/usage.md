[ArtiTail](../README.md) › Using ArtiTail · [日本語](ja/usage.md)

# Using ArtiTail

## In the app

By hand: the + button in the list (files or photos on iPhone, or paste HTML, SVG or Markdown copied from a chat app, or an image), or drop files or a folder onto the window. The + button's menu also has "New board", which starts a new artifact from an empty board. "Add a version" in the viewer's ⋯ menu adds a version to the artifact shown, from files or a paste. Added by hand, an artifact goes in the project the list shows (none when it shows all). A JPEG, HEIC or WebP photo added on the page goes without where it was taken (its GPS data, which a share link would hand on); a PNG, a video, and what an agent or `curl` publishes keep theirs.

"Edit" in the viewer's ⋯ menu edits the title, tags, description and project ("Open full screen" is there too).

An artifact is in one of three places, shown by the switch under the search field (there once anything has left the inbox):
- **Inbox**: what came, to look at. New artifacts come here.
- **Kept**: what you come back to, or what an agent keeps up to date. "Keep" puts an artifact there. A new version stays there, unread, and "Kept" has a dot while it holds an unread one. If your iPhone gets notifications, it still gets one for the new version.
- **Done**: what you have finished with. "Mark done" puts an artifact there. A new version brings it back to the inbox.

"Don't keep" and "Not done" put it back in the inbox. A search in the inbox finds all three, and marks those that are in Kept or Done. Only the owner moves them. Agents see all of them, with `kept` or `done`.

A dot before the title marks an artifact whose latest version you haven't seen: one an agent, a terminal or someone else published. Opening its latest version on any device clears it on all of them (the others on their next list); only the owner sees the dots. On the web, the dot clears once the latest version has been shown for 3 seconds in a visible, focused window, so an artifact you pass with j or k stays unread. Marked unread on another device afterwards, it stays unread on a page left open on it until you come back to that page. "Mark as unread" in the ⋯ menu puts the dot back and opens the next artifact in the list. "Delete" in the ⋯ menu deletes the version shown, or (if you choose) every version, which goes to the [trash](#trash). "Source" (in the ⋯ menu when the window is narrow) shows the text of an HTML, Markdown, board, whiteboard or SVG artifact (escaped, nothing runs). "Changes since the version before…", the last item of the version menu, lists the files of the version shown that changed since the version before it (the one before in its history: a deleted one is skipped), with the lines that changed in a text file of 1 MB or less (`GET /api/artifacts/{id}/diff?v=` has the list).

If the page closes while you are typing, what you wrote stays in this browser. Pasted text, what you changed in "Edit" and a public link's note are there when you open the same dialog again. The title, tags and project of files you were adding are back when you pick the same files again (the files themselves can't be kept). They go once you add or save, or throw them away with "Cancel".

When a new version of the artifact shown comes, it is shown at once, except over a video or sound that is playing or paused partway, a page you have written something in, or a page you clicked in while that window is in use: those stay, and "New version v… is out" beside them opens the new one. In the iOS app, a video, a sound and a page you have written in stay too.

Keys on the web: outside a text field, j and k (or ↓ and ↑) move through the list. E marks the open artifact done and opens the next one in the list. On a done artifact, E marks it not done. A kept one goes from Kept to Done. U marks the open artifact unread and opens the next one. E and U are the owner's. ⌥E and ⌥U do the same as E and U. They also work from inside an HTML or Markdown page that the viewer shows, unless a bot published one of the artifact's versions. ⌘\ (or Ctrl+\) hides or shows the sidebar. Enter in the search field picks the top suggestion.

The viewer shows the description under the title: two lines, tap for the rest. For the owner, while the page is in view, a version published (on a phone, by an agent, in another tab) appears at once: the list and the open artifact are read again. For anyone else, the page reads the open artifact again every 30 seconds, and the list when the page comes back into view. In one pane (a phone), the viewer has its own reload button.

Send or save: the share button in the viewer offers the version's files. On iPhone they go to the share sheet (AirDrop, Messages, Save to Files or Photos); elsewhere they download. A page with its pictures, or files in folders, goes as one zip (a folder named after the title); otherwise the files go to the share sheet as they are. Downloaded, or opened in Safari, several files are always one zip. Over 100 MB, iPhone opens the file (or that zip) in Safari to share from there.

Icon colors: in Settings, the owner picks each kind's color (HTML, video, audio, PDF, Markdown, board, image, other files) for the list's icons; Reset puts the default back. They are kept on the server (`.settings.json` in the data folder), so every device shows them.

When a version has a change note, the viewer shows it as "Changes in this version". Picking an older version shows that version's own note.

## Projects, devices and search

Projects: an agent files each new artifact under the repository it works in (the main checkout's folder name, the same from every worktree). The list has a project picker (all, each project, no project); it remembers your choice on that device. A new version never moves an artifact; "Edit" (or `update_artifact`) does. Names differing only in case are one project, named in the picker as a person spelled it (a bot's spelling never renames yours).

Devices: under the project picker, a device picker (all, or each tailnet device that first published something, with counts) keeps the list to one device's artifacts, such as Grok Bot's. It shows once there are two or more devices and remembers your choice on that device, like the project picker.

Search: plain text looks in titles, descriptions, tags, the project, the kind and the file name. A search of two to 100 characters also looks in the text of each latest version: pages (not their scripts or styles), Markdown, boards, code, subtitles, and `.txt`, JSON, YAML, TOML and CSV files. A phrase is found as it reads on the page: partly in bold, in a link, or broken over two lines. Each search reads the first 8 MB of each file, and 512 MB at most in all (half of it for what is past the first 512 KB of long files). Files past that total are not read, nor what is left after 20 seconds. A row found by its text shows the words found under it. `list_artifacts` does the same with `in_files`; over HTTP, `GET /api/search?q=`. `#text` lists only artifacts with a tag containing it, and `@text` only those first published from a device whose name contains it (`@grok`), in any case. Both suggest what matches above the rows: tap a tag to add it, or a device to pick it in the device menu (which names it `@name`). Nothing matching means no rows.

## Backup

The gear (Settings) exports every artifact and version as a zip, and imports one. From ArtiTail added to an iPhone's home screen, export in Safari instead: iOS saves no file there. Only the owner can import. Exporting there needs about as much free disk as the artifacts take.

- Importing adds the artifacts that aren't here and leaves the ones that are as they are, whole: a version deleted here doesn't come back from the zip (to restore the zip's copy instead, delete the artifact here first; versions published since go to the trash with it). Each artifact goes in only if it leaves 2 GB of disk free.
- A file kept into later versions (`keep_files`) is in the zip once per version, so the zip can be larger than the disk the artifacts take; imported, it is one file again (a hard link), as it was.
- If an artifact or version can't be read, or an artifact's folder has files but no `meta.json`, the export fails and names it. The log at start names such a folder too. An artifact whose `meta.json` can't be read isn't listed (its files are still there): the log names it at start and daily, and the export names it too.
- To repair such an artifact, move its folder (`data/<id>`) out of the data folder, then import a backup or put it back from the trash. Until then both say which folder to move. Its share links are gone afterwards: make new ones.
- If you put back an older `meta.json` (from Time Machine, say) instead, the versions it doesn't list aren't removed: at the next start, or the next publish to that artifact, each is renamed `data/<id>/v<N>.unlisted` and the log says so. Publish its files again to have them back, or delete that folder. Until then a backup leaves it out, and the log names it at start and daily.
- `artitail -export x.zip` in a terminal works even while the service runs (`-` for stdout). It writes `x.zip.<n>.part` beside the target and puts it in place only once whole. It never overwrites, and an interrupted run leaves only the `.part` file. Written to the disk the artifacts are on, it stops once that would keep less than 256 MB. With `-`, the zip goes to stdout as it is made, so part of it is already written when something can't be read. The exit code is then 1 and stderr says what is missing. Don't keep that zip. The zip holds no tailnet keys.
- A zip over 8 GB can't be sent to the app: stop the service (`brew services stop artitail`) and run `artitail -import x.zip` (it exits with an error if an artifact wasn't added).
- Over HTTP, one import runs at a time: one that can't get its turn within 10 s gets 503 and is asked to send again. An import stops when the client goes away; artifacts already added stay.

## Trash

An artifact deleted with all its versions stays in the trash for 30 days. **Trash** in Settings puts it back with its versions and comments. It is the owner's only. After 30 days it is removed for good.

- Its share links stop working when it is deleted, and stay so if it is put back: make new ones.
- One version deleted on its own doesn't go there, and can't be brought back.
- What is in the trash still takes disk. To free it, use **Delete for good** or **Empty trash**.
- An exported zip leaves the trash out. On the disk it is `data/.trash`.

## Moving to another Mac

Moving the state folder (`~/Library/Application Support/artitail`) whole keeps the artifacts, comments, share links, notifications and the address. The iPhone app and your agents go on as they are set up.

1. On the old Mac, stop ArtiTail and pack the folder into one file. After `brew services stop` it doesn't start at the next login either.
   ```sh
   brew services stop artitail
   tar -C ~/Library/Application\ Support -czf ~/Desktop/artitail.tgz artitail
   ```
2. Move `artitail.tgz` to the new Mac's desktop (AirDrop, an external disk). It holds the nodes' keys: give it to no one.
3. On the new Mac, log in to Tailscale, install ArtiTail, and unpack the file before starting it. If the new Mac already has an `artitail` folder there, move that one away first.
   ```sh
   brew install mh-mobile/tap/artitail
   tar -C ~/Library/Application\ Support -xzf ~/Desktop/artitail.tgz
   brew services start artitail
   ```
4. Open the usual address and check that the list is there. Then delete `artitail.tgz` on both Macs.

- Never run it on both Macs at once: they share the nodes' keys, so neither may be reachable, and what is published to one doesn't show on the other. The old Mac's folder can stay a while as a spare.
- For Ask AI, install Claude Code on the new Mac too and log in. Video thumbnails need `ffmpeg`.
- To move the artifacts alone, [export and import](#backup) them. Share links, the phones told of new versions, the trash and the settings don't come along, and the new Mac starts as another ArtiTail.

## Tailscale key expiry

The keys of nodes without a tag expire (after 180 days, by Tailscale's default). ArtiTail can't be reached from then on until they log in again (for `artitail-share`, share links alone stop). When under 30 days are left, the settings on the web and in the app say so (to the owner), and so does the log. To turn expiry off, open Machines in the Tailscale admin console and choose Disable key expiry from the … menu of `artitail`, `artitail-files` and `artitail-share`.

## Sounds

A sound (`.mp3`, `.m4a`, `.wav`, `.aac`) shows its script under the player when the version has one: a `.md` or `.txt` file with the sound's own name, or with `script`, `transcript`, `narration`, `台本` or `原稿` in its name, or else the only text file there. A line starting `Name: ` shows who says it. In the iOS app the sentence being said is marked, and a tap on one plays from it ([how](ios.md)).

## Thumbnails

Video thumbnails are rendered once per version with `ffmpeg` if it is on `PATH` (optional; without it the list shows the video's first frame in the browser). ffmpeg may run only the decoders for H.264, HEVC, VP8, VP9, AV1, MPEG-4, ProRes and Motion JPEG, on frames up to 8192×8192 pixels; a video in another codec gets no thumbnail. Photos (PNG, JPEG, GIF) get small list thumbnails made in Go, turned upright by their EXIF orientation; other images show the original. A whiteboard's thumbnail is drawn in Go from its strokes. A board's is of the first picture it shows (in its nodes' order), and it has none if it shows none. An HTML page with no image gets a thumbnail of the page as macOS's Quick Look (`qlmanage`) draws it: without JavaScript and loading nothing (only its own styles, and images and fonts embedded in it as `data:`), so a page that builds itself with scripts looks bare or blank.

## Markdown

A `.md` file opens rendered (GitHub-flavored; raw HTML is dropped, relative images and `.md` links work, ```` ```mermaid ```` blocks become diagrams). A version's entry page has the artifact's title. Headings get GitHub-style ids (`## 概要` is `#概要`), so a table of contents works.

Each render runs in a child process. A file whose render is too slow (5 s), too large (over 500,000 table cells, 512 MB of memory or 16 MB of HTML) or crashes is shown as source, and tried again after 10 minutes. A file over 2 MB is neither rendered nor shown as source.

## Boards

A `.canvas` file is a board (a whiteboard) in [JSON Canvas 1.0](https://jsoncanvas.org/spec/1.0/): notes, images and links on a plane, joined by arrows. By default, a board is the entry of its version, even when the version also has pages (`index.html` too), videos or images, because a board shows those files. An `entry` given when publishing wins. With `keep_files` and no `entry`, the entry of the version before stays.

The page draws it itself, fitted to the view: drag (or scroll, two fingers on a trackpad) to move around, pinch (or ⌘/ctrl with the wheel) or the − and + buttons to zoom, double-click empty space (or click "Show all", or press 0) to see all of it; a version published meanwhile is drawn where you are looking. Opened on its own ("Open full screen", share links) it is a page without scripts, fitted to the width (down to 40% of the board's size; past that it scrolls).

A note's text is shown as written, not as Markdown. The viewer makes a heading's line bold, puts a bullet on a list's lines, and cuts off a long text in its box. The page without scripts shows the text raw, and a long text scrolls in its box. A file node shows a file of the same version, by its path from the version's top. In the viewer, an image is an image. Any other file (an SVG too) of the version drawn is a card: its name (the one given it with "Name" on the node selected, else its file's name without folders or extension) and kind, under a cover for a PDF (its first page) or a video (a frame from its start). The server makes a PDF's cover with Quick Look and a video's with ffmpeg, so a PDF has none off macOS and a video none without ffmpeg. The card, and "Open" for the node selected, open the file in a new tab (a Markdown file or a board as a page). A path that isn't a file of the version drawn shows as text. In the page without scripts, an SVG is an image too, and any other file is a link to it. A link node is a link only for `http` and `https`.

A board that can't be drawn is refused when published, saying why: not a JSON object in UTF-8, a key in another case (`ID` for `id`) or given twice in one object, more than 256 keys in an object, nesting over 64 levels, a number too large for a double (`1e400`), half of a `\u` surrogate pair, a node or edge id missing or used twice, over 2,000 nodes or 4,000 edges, a node without a size (a width and a height above 0) or with a position, width or height past 1,000,000 pixels, a color that isn't `"1"`–`"6"` or `#RRGGBB`, or over 2 MB. Unknown keys and node types, numbers with fractions and an edge to a node not there are kept (an unknown node is drawn as an empty box, such an edge not at all).

On the web, the magnifying-glass button (or ⌘F / Ctrl+F while the board has focus), and in the iOS app the magnifying glass among the board's tools, search note text, group names, URLs and file names, ignoring case and full-width/half-width differences. Matches are highlighted and counted. Use the ↑ / ↓ buttons or Shift+Enter / Enter in the search field to move between matches (on iOS, the ⌃ / ⌄ buttons or the keyboard's search key); Esc (on iOS, ✕) closes search. It searches the board currently displayed, including unsaved drafts and older versions, without changing its contents or editing selection.

When a web save conflicts, review changes from the draft's base version to the latest version and to your draft side by side. Nodes and edges are compared by ID: additions, deletions, content, movement, size, connections, appearance and stacking order. Items changed on both sides are marked; expand an item to read its before/after values. That mark does not necessarily mean the changes contradict each other, and changes are not merged automatically. "Save over it" replaces the whole board with the draft, using the exact version reviewed as its condition; a newer publish causes another conflict. Failed reads leave the draft intact and offer retry. If there is nothing to compare (the base version gone both locally and in published history, or no board newer than the base under a page), it says so and "Save over it" saves without the comparison. The contents of separate files, such as images, are not compared.

A new version that leaves out a file of the last one that one of its boards still shows (the owner's handwriting, say) is refused: send the board with `keep_files`, or send that file too. The other way round, a board sent with `keep_files` doesn't carry on a file under `handwriting/` it no longer shows (handwriting edited or deleted): the versions before keep it. A version that sends no board (its board kept) keeps them all.

On the latest version of a board, the page edits it. Edits go into a draft, and "Save" makes the draft a new version.

- Select: click a node to select it. Shift-click adds a node to the selection or takes it out. To select several nodes at once, Shift-drag from empty space, or click "Select area" and drag around them. The drag selects each node it touches, and a group only when the whole group is inside it. "Open" opens the address of a selected link node, or the file of a selected file node.
- Move and resize: drag a node to move it. A group takes what is in it, and nodes selected together move together. A dragged node snaps to the sides and middles of the other nodes, and a red line shows where. Hold ⌥ to put it exactly where you let go. Drag the corner of the selected node to resize it.
- Write: double-click a note or a group to write it, or select it and click "Write" or press Enter. ⌘↩ or a click elsewhere keeps the text. Esc puts the text back. To write a line's label, select the line and click "Words" or press Enter, or double-click the line.
- Add notes: "Add note" adds a note in the middle of what is seen. Tab adds the next note to the right of the selected node (or of the note being written), joined to it, below the notes already joined there.
- Connect: select a node, click "Join", then click the other node. An arrow joins them. You can also drag one of the dots beside the selected node onto another node to join them from that side, or onto empty space for a new note there, joined, to write at once.
- Change a line: click a line to select it. Handles show at both ends. Drag either handle to another node or to another side of the same node, and the line keeps its label, color and arrows. An empty drop or an interruption keeps the original connection. One undo takes back the entire reconnect. A selected line gets no arrow, one arrow or two (⇄ turns it round), and a color. "Remove" or the Delete key removes the line. "Remove a line", on a node that has lines, asks you to click the line, which selects it.
- Color and delete: the color buttons color the selected nodes. "Delete" or the Delete key deletes them.
- Several nodes at once: "Duplicate" (⌘D) copies the selected nodes with the lines between them. "Group" (⌘G) puts a group around them (a node within 20 of them is taken in too) and lets you write its name. "Align" shows when two or more nodes are selected. It lines them up (left, center, right, top, middle, bottom) or spreads them evenly.
- Paste and drop: text pasted (⌘V) becomes a note in the middle of what is seen. A web address alone becomes a link. A picture pasted (a screenshot, say) goes there too, and a picture dropped onto the board goes where it is dropped. The page makes a picture 1600 px at most on its longer side. It keeps the picture in the draft in this browser, and saves it with the board under `images/`. Each picture takes up to 1.5 million characters of the browser's storage, so only a few fit before a save (one or two in Safari). A GIF of up to about 1 MB is put as it is and keeps moving; a larger one becomes a still picture, and the page says so.
- Put files on the board: drop other files (a PDF, a video, a page) onto the board, and the add dialog offers "Put on this board". They are saved at once as a new version, with your draft: each file goes under `files/` in a folder of its own (one of the same name never replaces another) and a file node for it goes where you dropped. A file put there stays in later versions, even after its node is deleted. It is offered only on the latest version of your board, and not for a folder. With a draft, the draft has to be made from that version. If another version was saved meanwhile, nothing is put. The iPhone app has no way to put files yet.
- Keys: ⌘A selects all. ⇧1 shows all, and ⇧2 shows the selected nodes. The arrow keys move the selected nodes by 1, or by 10 with ⇧. Esc deselects.
- Undo and redo: ⌘Z undoes. ↪ (⌘⇧Z, ⌘Y) does it again.
- Draft: this browser keeps the draft until you save it or throw it away ("Discard draft"). If local draft storage fails, a warning offers "Retry local save". Edits stay in memory while the page is open, and the retry writes the latest changes. Closing the page before the warning clears may lose edits or bring back an older draft.
- Save: "Save" (⌘S) makes a new version and keeps its other files. If another version came out meanwhile (an agent's, the phone's), the draft says so, and saving asks first with the review described above. Saved over, that version stays among the versions. When the owner saves, comments that the versions saved over marked done are open again.
- Older versions: an older version picked from the version menu is shown as it was. With no draft, "Restore this version" makes that version the draft. With a draft, the button is not shown, and the bar says which version the draft is on.
- A page as the latest version: if the latest version is a page (an agent's), a draft is shown on its board, not on the page (the page is in the version menu). A board restored there is that version's own draft, with its pictures. Saving it shows the review, compared with the newest board under the page, and then saves over the page. The comments done up to that page stay done.

"Handwriting" opens the whiteboard's editor (below) on the board. What you are writing is kept in the browser: if the page closes, open it again and go on ("Cancel" throws it away). Done, the strokes are kept as a `.ink` file under `handwriting/` and shown in a file node, in the text's color. Select it and "Edit handwriting" opens it again; done, it is written as a new file (a version's files never change) and the node moves so the strokes left as they were stay where they were. Handwriting from before (a PNG under `handwriting/`) is an image: delete it and write it again. The iOS app draws and edits boards natively too (see [iOS app](ios.md)). Agents change a board with `edit_board` (see [API](api.md)).

## Whiteboards

A `.ink` file is a whiteboard: freehand strokes, as JSON (`{"ink":1,"strokes":[{"id":"s1","tool":"pen","color":"ink","width":4,"points":[0,0,40,10]}]}`: tool `pen` or `marker`, drawn see-through; color `ink`, the text's color, dark on paper and light on a dark screen, `"1"`–`"6"` (a board's) or `#RRGGBB`; width 0.5 to 200; points x, y pairs). "New whiteboard" in the add menu starts an empty one. The latest version is drawn on where it is shown: pen, marker, eraser (whole strokes, or only what it passes over), "Select area" (select strokes to move, duplicate, recolor or delete), "Move", colors, three widths, undo (⌘Z), redo (⇧⌘Z) and "Clear all", two fingers or the wheel to move and zoom, and −, "Fit" and + at the top right. Keys: hold Space to move the board while you do, Delete deletes the strokes selected. In the editor for a board's handwriting, P, M, E, L and H also pick the pen, marker, eraser, "Select area" and "Move". "Save" saves it as a new version, and you go on drawing with the tools and the view as they were. What is drawn and not saved is kept in the browser as a draft till then, so a page closed by mistake opens on it again; "Discard changes" throws it away. If another version was saved meanwhile, the two are merged when no stroke was changed on both sides; else you are asked before overwriting it. If the latest version became a page or the like while you have a draft, the draft is shown on the version it was made from, with a note above that a new version is out; if it became another `.ink` file, you open the draft or discard it first. An older version is only looked at; "Draw from this version" starts a draft from it on the latest.

The server checks a `.ink` file on publish, as a board's: only those keys (no more), ids of `A-Z a-z 0-9 _ -` (64 at most) given once, 20,000 strokes and 500,000 points at most, coordinates within 1,000,000, 4 MB at most. It draws it as SVG (`?render`, the page without scripts and share links) and as a picture for the list's thumbnail, Ask AI and agents (`get_artifact`).
