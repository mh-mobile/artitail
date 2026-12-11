[ArtiTail](../README.md) › Using ArtiTail · [日本語](ja/usage.md)

# Using ArtiTail

## In the app

By hand: the + button in the list (files or photos on iPhone, or paste HTML, SVG or Markdown copied from a chat app, or an image), or drop files or a folder onto the window. "Add a version" in the viewer's ⋯ menu adds a version to the artifact shown, the same two ways. Added by hand, an artifact goes in the project the list shows (none when it shows all). "Edit" in the viewer's ⋯ menu edits the title, tags, description and project ("Open full screen" is there too). "Mark done" beside "Source" marks the artifact done: it leaves the list, and "Done" under the filters shows the done ones (a search finds them too, marked Done). "Not done" brings it back; a new version brings it back by itself. Agents still see it, with `done`. A dot before the title marks an artifact whose latest version you haven't seen: one an agent, a terminal or someone else published. Opening its latest version on any device clears it on all of them (the others on their next list); only the owner sees the dots. "Delete" in the ⋯ menu deletes the version shown, or (if you choose) every version. "Source" shows the text of an HTML, Markdown or SVG artifact (escaped, nothing runs). "Changes since the version before…", the last item of the version menu, lists the files of the version shown that changed since the version before it (the one before in its history: a deleted one is skipped), with the lines that changed in a text file of 1 MB or less (`GET /api/artifacts/{id}/diff?v=` has the list).

The viewer shows the description under the title: two lines, tap for the rest. While the page is in view, a version published (on a phone, by an agent, in another tab) appears at once: the list and the open artifact are read again. In one pane (a phone), the viewer has its own reload button.

Send or save: the share button in the viewer offers the version's files. On iPhone they go to the share sheet (AirDrop, Messages, Save to Files or Photos); elsewhere they download. A page with its pictures, or files in folders, goes as one zip (a folder named after the title); otherwise the files go to the share sheet as they are. Downloaded, or opened in Safari, several files are always one zip. Over 100 MB, iPhone opens the file (or that zip) in Safari to share from there.

Icon colors: in Settings, the owner picks each kind's color (HTML, video, PDF, Markdown, image, other files) for the list's icons; Reset puts the default back. They are kept on the Mac (`.settings.json` in the data folder), so every device shows them.

## Projects, devices and search

Projects: an agent files each new artifact under the repository it works in (the main checkout's folder name, the same from every worktree). The list has a project picker (all, each project, no project); it remembers your choice on that device. A new version never moves an artifact; "Edit" (or `update_artifact`) does. Names differing only in case are one project, named in the picker as a person spelled it (a bot's spelling never renames yours).

Devices: under the project picker, a device picker (all, or each tailnet device that first published something, with counts) keeps the list to one device's artifacts, such as Grok Bot's. It shows once there are two or more devices and remembers your choice on that device, like the project picker.

Search: plain text looks in titles, descriptions, tags, the project, the kind and the file name, and (two to 100 characters) in the text of each latest version: pages (not their scripts or styles), Markdown, code and subtitles, 512 KB of each file, read at each search. A row found by its text shows the words found under it. `list_artifacts` does the same with `in_files`; over HTTP, `GET /api/search?q=`. `#text` lists only artifacts with a tag containing it, and `@text` only those first published from a device whose name contains it (`@grok`), in any case. Both suggest what matches above the rows: tap a tag to add it, or a device to pick it in the device menu (which names it `@name`). Nothing matching means no rows.

## Backup

The gear (Settings) exports every artifact and version as a zip, and imports one (the owner only). Exporting there needs about as much free disk as the artifacts take.

- Importing adds the artifacts that aren't here and leaves the ones that are as they are, whole: a version deleted here doesn't come back from the zip (to restore the zip's copy instead, delete the artifact here first; versions published since go with it). Each artifact goes in only if it leaves 2 GB of disk free.
- A file kept into later versions (`keep_files`) is in the zip once per version, so the zip can be larger than the disk the artifacts take; imported, it is one file again (a hard link), as it was.
- If an artifact or version can't be read, or an artifact's folder has files but no `meta.json`, the export fails and names it. The log at start names such a folder too.
- `artitail -export x.zip` in a terminal works even while the service runs (`-` for stdout). It writes `x.zip.<n>.part` beside the target and puts it in place only once whole. It never overwrites, and an interrupted run leaves only the `.part` file. With `-`, what was written is already out when something can't be read: the exit code is 1 and stderr says what is missing, so don't keep that zip. The zip holds no tailnet keys.
- A zip over 8 GB can't be sent to the app: stop the service (`brew services stop artitail`) and run `artitail -import x.zip` (it exits with an error if an artifact wasn't added).
- Over HTTP, one import runs at a time: one that can't get its turn within 10 s gets 503 and is asked to send again. An import stops when the client goes away; artifacts already added stay.

## Thumbnails

Video thumbnails are rendered once per version with `ffmpeg` if it is on `PATH` (optional; without it the list shows the video's first frame in the browser). ffmpeg may run only the decoders for H.264, HEVC, VP8, VP9, AV1, MPEG-4, ProRes and Motion JPEG, on frames up to 8192×8192 pixels; a video in another codec gets no thumbnail. Photos (PNG, JPEG, GIF) get small list thumbnails made in Go, turned upright by their EXIF orientation; other images show the original. An HTML page with no image gets a thumbnail of the page as macOS's Quick Look (`qlmanage`) draws it: without JavaScript and loading nothing (only its own styles, and images and fonts embedded in it as `data:`), so a page that builds itself with scripts looks bare or blank.

## Markdown

A `.md` file opens rendered (GitHub-flavored; raw HTML is dropped, relative images and `.md` links work, ```` ```mermaid ```` blocks become diagrams). A version's entry page has the artifact's title. Headings get GitHub-style ids (`## 概要` is `#概要`), so a table of contents works.

Each render runs in a child process. A file whose render is too slow (5 s), too large (over 500,000 table cells, 512 MB of memory or 16 MB of HTML) or crashes is shown as source, and tried again after 10 minutes. A file over 2 MB is neither rendered nor shown as source.

## Boards

A `.canvas` file is a board (a whiteboard) in [JSON Canvas 1.0](https://jsoncanvas.org/spec/1.0/): notes, images and links on a plane, joined by arrows. It is the entry of its version even beside pages (`index.html` too), videos and images: a board shows those. The page draws it itself, fitted to the view: drag (or scroll, two fingers on a trackpad) to move around, pinch (or ⌘/ctrl with the wheel) or the − and + buttons to zoom, double-click empty space (or ⤢, or 0) to see all of it; a version published meanwhile is drawn where you are looking. Opened on its own (全画面で開く, share links) it is a page without scripts, fitted to the width (down to 40% of the board's size; past that it scrolls). A note's text is shown as written, not as Markdown (a heading's line bold, a list's lines with bullets; a long one is cut off in its box, or scrolls in the page without scripts); a file node shows a file of the same version, by its path from the version's top (an image as an image, another as a link to it); a link node is a link only for `http` and `https`. A board that can't be drawn is refused when published, saying why: not a JSON object in UTF-8, a key in another case (`ID` for `id`) or given twice in one object, more than 256 keys in an object, nesting over 64 levels, a number too large for a double (`1e400`), half of a `\u` surrogate pair, a node or edge id missing or used twice, over 2,000 nodes or 4,000 edges, a node without a size or past 1,000,000 pixels, a color that isn't `"1"`–`"6"` or `#RRGGBB`, or over 2 MB. Unknown keys and node types, numbers with fractions and an edge to a node not there are kept (an unknown node is drawn as an empty box, such an edge not at all).

A new version that leaves out a file of the last one that one of its boards still shows (the owner's handwriting, say) is refused: send the board with `keep_files`, or send that file too.

On its latest version the page edits it: click a node to select it, drag it to move it (a group takes what is in it), drag its corner to resize it, double-click it (or 書く, or Enter) to write it (⌘↩ or a click elsewhere keeps the text, Esc puts it back); メモを追加 adds a note in the middle of what is seen; color it, join it to another with an arrow (つなぐ, then the other node), remove an arrow (線を外す), delete it (削除, or Delete); ⌘Z undoes. The draft is kept in this browser until saved or thrown away; 保存 (⌘S) makes a new version (its other files kept), and if one came out meanwhile (an agent's, the phone's) the draft says so and saving asks first: saved over, that version stays among the versions. An older version picked from the version menu is shown as it was. Handwriting is written in the iOS app (with a finger or Apple Pencil, kept as a PNG under `handwriting/`), which draws and edits boards natively too (see [iOS app](ios.md)); agents change one with `edit_board` (see [API](api.md)).
