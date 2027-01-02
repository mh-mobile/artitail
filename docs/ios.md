[ArtiTail](../README.md) › iPhone app · [日本語](ja/ios.md)

# iPhone app

`ios/` has a SwiftUI app for iPhone (and an unfolded iPhone Duo or an iPad: the list and the artifact side by side). It isn't on the App Store; build it yourself with Xcode. It reaches ArtiTail over Tailscale, as Safari does: turn Tailscale on, then type the address on first launch. **Settings** › **Connect an agent** has the commands for your agents, with this address, to copy.

The app keeps these on the phone:

- The address you typed.
- The thumbnails and photos it has shown, so they aren't sent again. They are in the app's cache, 500 MB at most, not backed up and unreadable while the phone is locked.
- For the widget, the titles and thumbnails of the last few artifacts.
- Comments (with their pictures) and Ask AI questions you haven't sent, per server and not backed up.
- What you typed in the add and edit sheets and haven't added or saved: pasted text, the title, tags and project of files you were adding (back when you pick the same files again; the files themselves aren't kept), and what you changed in **Edit**. Per server and not backed up.
- Board drafts and the videos and audio saved for offline. Both are kept per server and not backed up.
- When each sentence of a sound's script is said (the times only), in the app's cache.
- Whiteboard drafts, and handwriting on a board you are still writing, in the storage of the app's web view.
- The project and the device picked in the list's filters.

The app doesn't keep pages or the list. **Settings** › **Connect to another ArtiTail** leaves the server and deletes everything in that list from the phone. That includes board and whiteboard drafts you haven't saved. Nothing on the server is deleted.

## What it does

Version change notes and a comment's **Queued** or **Dispatched** status are shown as on the web. **Dispatched** does not confirm receipt or work begun.

- The list by day: search by fields and by the files' text, `#tag` and `@device` in the search, a row's tag tapped, projects and devices in the filter menu.
- The artifact: pages and Markdown in a web view that keeps nothing between artifacts, videos and audio (`.mp3`, `.m4a`, `.wav`, `.aac`) in the system player (picture in picture for a video; audio plays on with the screen locked, and shows [its script](usage.md#sounds) under the buttons; one still on its way says so, and played meanwhile it begins as it comes), PDFs, photos; its versions, description and related artifacts.
- A sound with a script: the sentence being said is marked and kept in view, and a tap on one plays from it. The script needs no times: the phone listens to the sound itself (Apple's on-device speech recognition; the sound is sent nowhere) and matches what it hears to the script, once for each version. The first time in a language, iOS may download its speech model from Apple. Where the language isn't supported, or the script isn't the sound's, the script is shown without marks.
- Adding: the list's **Add** (+) takes photos and videos, files, or pasted HTML, SVG, Markdown or an image, as a new artifact. Its **New board** makes an empty board, and **New whiteboard** an empty whiteboard. An artifact's **More** (⋯) › **Add a version** takes the same, except a new board or whiteboard, as a new version or a new artifact. A PNG, GIF, WebP or JPEG photo goes in its own type, and any other (HEIC, RAW, TIFF) as a JPEG (a file chosen from Files goes as it is); one that can't be read (from iCloud, say) is left out, and said by its place among those picked (from Files, by its name; a folder shown as a file, such as `.rtfd`, can't be added either).
- Sharing, editing the title, description, tags and project, and deleting (**More** (⋯)); the changes since the version before (the last item of the version menu).
- Ask AI about the version shown (and the scene of a video).
- Saving a video or audio for offline (**More** (⋯) › **Save for offline**): it plays from the phone, and from **Saved videos and audio** in the list when the server can't be reached. Kept per server, not backed up; the system goes on saving it with the app in the background or closed (not after it is swiped away in the app switcher).
- Boards (`.canvas`): the app draws them itself and edits the latest version. See [Boards](#boards).
- Whiteboards (`.ink`): the same editor as the web, drawn on where it is shown with a finger or Apple Pencil (see [Whiteboards](usage.md#whiteboards)). **Save** saves a new version; a draft not saved stays in the app till then. If the latest version became a page or the like meanwhile, the draft is shown, on the version it was made from, and the top says a new version is out: **Open** shows it, and the version menu brings you back to the draft.
- The three places (the owner's; see [Using ArtiTail](usage.md)): the switch under the title shows the **Inbox**, **Kept** (with a dot while it holds an unread one) or **Done**. It is there once anything has left the inbox. Swipe a row left to move it: in the inbox a full swipe marks it done, in the other two it puts it back in the inbox. The other places are beside it, and in the row's long-press menu. On an artifact's screen, the check mark at the top marks it done (again: back in the inbox), and **More** (⋯) has **Keep**.
- Marking an artifact unread again, or read (the owner's): swipe its row right.
- Going through the unread (the owner's: **Go through unread**, the stacked cards button at the top of the list): the inbox's, one card at a time. Swipe right or tap **Done** to mark it done. Tap **Kept** to keep it. Swipe left or tap **Later** to leave it unread, even if you read it on its page. Tap the card to read it: its page has the same three buttons in the bottom bar. **Undo** (↩) takes the last one back.
- The owner's comments (on a board, select one note or line before opening them and the comment is about it; tap its label to show it on the board): tap a comment's circle to mark it addressed, swipe or long-press one to delete it, and send your agent the request to address them. The picture button attaches up to 4 pictures from your photos, and **Paste** appears while a picture is copied. **Send to your waiting agent** gives them straight to an agent waiting for comments (`wait_for_comments`).
- On an unfolded iPhone Duo the artifact's buttons sit in the column at the side, and pages run under them.
- Settings: the server's address, **Open on the Web**, **Connect an agent**, **Notifications** (it opens the system's settings for them), the app's version, and **Connect to another ArtiTail**. For the owner, it also shows whether an agent is waiting for comments, with **Stop the waiting agent** while an agent waits or waited within 30 minutes (see [Comments for the next version](ask-ai.md#comments-for-the-next-version)). The owner also has the **[Trash](usage.md#trash)**, which puts deleted artifacts back (swipe or long-press one to delete it for good), and is told at the top when the server's [Tailscale keys](usage.md#tailscale-key-expiry) are about to expire.
- Only on the web page: share links, backup (export and import), turning Ask AI on, icon colors, and **Protect your other devices**. **Open on the Web** is in Settings and in an artifact's **More** (⋯) menu, and opens the page in Safari's view over the app. The web settings show the address to type on first launch.

## Boards

The app draws boards (`.canvas`) itself and edits the latest version. Most of the board's tools are icons with no text. This section calls each tool by the name that VoiceOver reads for it.

- **Files.** A file node of the version shown that isn't a picture is a card with its name and kind (**Name** gives it another name; left empty, its file's, without folders or extension), under a cover for a PDF (its first page) or a video (a frame from its start), as on the web.
- **Moving around.** Drag to move the board, pinch to zoom, double-tap to see all of it. **Find in board** outlines the nodes that match what you type and brings them into view one at a time, on an older version too.
- **Notes and handwriting.** **Add a note** (+) adds a note. **Handwriting** opens the whiteboard's editor, the web's, to write on with a finger or Apple Pencil. **Done** puts the handwriting on the board (`handwriting/…ink`, saved with the board). Select it and tap **Edit handwriting** to change it: the strokes you kept stay where they were. Handwriting from before (`.png`) stays an image.
- **One node.** Tap a node to select it, then drag it to move it. A group takes what is in it, and a drag elsewhere moves the board. Drag its corner to resize it. Tap it again, or tap **Write**, to write it. **Color** colors it, **Open** opens a link node's address in Safari. For a file node whose file is in the version shown and isn't a picture, it opens the file in the app: a page, a PDF, an SVG, a Markdown file or a board as a page, a video in the player, and any other file with **Open or share**. **Delete** deletes it.
- **Connecting.** **Connect**, then a tap on the other node, joins the two with an arrow. A dot beside the selected node, dragged onto another node, joins them from that side. Dragged onto empty space, it makes a new note there, joined, to write at once. **Next note** adds a note to the right of the selected one, joined, below the ones already joined there, to write at once.
- **Lines.** Tap a line to select it (a node's **Remove a line** asks for that tap). Handles show at both ends. Drag either handle to another node or another side of the same node, and the line keeps its label, color and arrows. An empty drop or an interruption keeps the original connection, and undo takes back the entire reconnect. **Label** writes the line's label. **Arrows** gives it no arrow, one or two, and **Reverse direction** turns a single arrow round. **Color** colors it, and **Remove** takes it off.
- **Several nodes.** **Select area**, then a drag around nodes, selects them together. A tap on a node then adds it or takes it out. A drag on one moves them all, and **Color** and **Delete** act on all of them. **Duplicate** copies them with the lines between them. **Group** puts a group around them, its name to write. **Align** lines them up or spreads them evenly. **Group** and **Align** need several nodes selected. **Duplicate** also works on one.
- **Undo and save.** **Undo** takes back a change, and **Redo** does it again. **Save** makes a new version (its other files kept). After a save, **Tell in a comment** opens the comments, to ask your agent.
- **Drafts.** An edit makes a draft, which the phone keeps until you save it or throw it away (**More** in the draft's bar › **Throw the draft away**). The draft is still there after the app is closed and opened again. Drafts are kept per server and not backed up, and **Settings** › **Connect to another ArtiTail** deletes them. An artifact deleted for good (not in the Trash either) takes its draft and its unsent comment with it. If local draft storage fails, a warning offers **Retry local save**. Edits stay in memory while the app is open, and the retry writes the latest changes. Closing the app before the warning clears may lose edits or bring back an older draft.
- **A save not answered.** If a save's answer doesn't come back (the connection drops, the app is closed), the draft stays. **Save** sends the same save again, and the server makes its version only once (ArtiTail 0.107 and later): what you changed since goes on from that version, which isn't taken for another's to review. If that version was deleted meanwhile, it isn't made again: the app says so, and the draft stays to save anew. A comment, and what is added from the app or the share sheet, are sent again the same way.
- **Older versions.** An older version picked from the version menu is shown as it was, and **Restore this version** makes it the draft. The button is there only when there is no draft, so save the draft or throw it away first.
- **A page as the latest version.** If the latest is a page (an agent's), a draft is shown on the board it was made from, not on the page. The page is in the version menu. A board restored there is that version's own draft, with its pictures. Saving it shows the review, compared with the newest board under the page, to save over the page. The comments done up to the page stay done.
- **The change review.** If a version comes out while you edit (an agent's), **Save** opens **Review changes**. It lists the changes from the base version to the latest, and from the base version to your draft, separately. Expand a node or an edge to see additions, deletions, content, movement and size, connections, and other fields, before and after. **Changed in both** marks an overlap, not necessarily a contradiction.
- **Saving over.** Nothing is merged automatically. **Save over it** saves your entire draft over the exact version reviewed, and another version that comes meanwhile needs a new review. When the owner saves, the comments that the saved-over versions addressed are open again. Saved-over versions remain in history. If there is nothing to compare (the base deleted, or no newer board under a page), the review says so and **Save over it** saves without the comparison. If a version can't be read, the draft is kept, to retry or cancel.

## Share sheet

From other apps, the share sheet's **ArtiTail** adds what's shared (photos and videos, files from Files, HTML, SVG or Markdown text) as a new artifact: check its title and tap **Add**. It takes up to 50 photos, 10 videos or 50 files at a time; with more selected, iOS doesn't list ArtiTail in the sheet.

- A link alone (what a chat app's share button sends) can't be added: there is nothing behind it to fetch.
- A HEIC or HEIF photo is converted to JPEG. Other photos (PNG, GIF, WebP, JPEG) and videos go as they are, so a video from Photos is often HEVC. A photo goes without where it was taken (its GPS data, which a share link would hand on), as it does from the app: the rest of its metadata, such as its orientation, stays. (A WebP or a RAW can't be written without it: with a location, it goes as a JPEG, 4096 pixels at most on a side.) A RAW or a TIFF without one goes as it is from here, and most browsers don't show it: iOS gives the sheet too little memory to convert it. Picked as a photo in the app's **Add**, it goes as a JPEG. A video keeps its location. A big video is sent while the sheet stays open: closing it stops the upload.
- One that can't be read (from iCloud, say) is left out, its place said, and the others can be added.
- The extension reads the address the app saved, from a keychain group the two share (the team's development profile covers it: no App Group or App ID to make).

## Widget

The home screen widget **Recent artifacts** (small, medium, large) shows the newest in the inbox, with thumbnails of photos, videos and pages; tap one to open it in the app.

- It reads the server itself: every 15 minutes, and when the app goes to the background or the share sheet adds one.
- With the tailnet out of reach it keeps the last ones read, marked with a crossed-out Wi-Fi.
- Its titles and pictures are hidden while the phone is locked.

## Notifications

While the app is open on the owner's iPhone, a version published (on the web page, by an agent, on another phone) appears at once: the list and the artifact open are read again. The owner's iPhone is told of each new artifact and new version (not of what it published itself), through Apple's push service.

- Apple is given only the artifact's id, the version and "New artifact" or "New version". The phone reads the title and the thumbnail over the tailnet before the notification shows (with Tailscale off it shows without them), and tapping it opens the artifact. It goes from the Notification Center once that version is read (on another device: as the app is next opened), or the artifact is marked done or deleted from the app.
- To turn them on, make an APNs key on the Apple developer site (Keys → Apple Push Notifications service), put the `AuthKey_<key id>.p8` it gives you in the state folder (`-state`: `~/Library/Application Support/artitail` on a Mac, `~/.config/artitail` on Linux; `chmod 600`) and restart the service. The app asks once whether to allow notifications. A key that can’t be read turns only notifications off (the log says why). The app’s Settings shows オン (On) only when this Mac does tell the phone.
- With no key nothing is sent (the dev server never sends).
- The server must be ArtiTail 0.81.0 or later: the app sends its bundle id when it registers, and an older server refuses that registration.
- Xcode, signed in to the developer account, makes an App ID with Push Notifications for the app. Every build needs one, with or without a key on the server (see [Build](#build)).

## Links open in the app

A link to your ArtiTail's page (`https://artitail.<tailnet>.ts.net/#<id>`, the `view_url` an agent gives), tapped in another app such as Messages, Slack or Claude, opens that artifact in the app (a universal link), at that version if the link ends in `/v<n>`. Typed in Safari, or tapped in the page itself, it stays in Safari.

- Write your ArtiTail's address in `Config/Local.xcconfig` as `ARTITAIL_HOST = artitail.<tailnet>.ts.net` before you build (see [Build](#build)).
- On the iPhone, turn on Settings › Developer › Associated Domains Development, once. Apple's servers can't reach a tailnet, so the phone reads the server's `/.well-known/apple-app-site-association` itself, which iOS allows only for development builds with this switch on.
- The server names in that file the apps registered for [notifications](#notifications), so it needs an APNs key, and the app opened once since. With none it answers 404, and links stay in Safari.
- The server must be ArtiTail 0.93.0 or later.

## Build

The app runs on iOS 26.0 or later and is written in Swift 6, so it needs Xcode 26 or later. Every build has the Push Notifications entitlement (`aps-environment`). To run it on a phone, the team that signs it must be able to use Push Notifications. A paid Apple Developer Program team can, and a free personal team can't.

```sh
brew install xcodegen
cd ios && xcodegen        # makes ArtiTail.xcodeproj from project.yml
printf 'DEVELOPMENT_TEAM = <your team id>\nARTITAIL_ID = <your bundle id>\nARTITAIL_HOST = artitail.<tailnet>.ts.net\n' > Config/Local.xcconfig   # not committed
open ArtiTail.xcodeproj   # run on your phone
```

Each build takes its version from git (the scheme's pre-action writes `Config/Build.xcconfig`, which isn't committed). The build number is the number of commits, and the version is the latest release tag. Settings shows both, as in `0.106.0 (512)`. Built without git, the version is 0.1.0 and the build number is 1.

`ARTITAIL_ID` is the bundle id to build under, such as `com.example.artitail`: Apple keeps each bundle id to the team that registered it, so yours can't be this repository's (`io.github.mh-mobile.artitail`, used when it's left out). The extensions and the keychain group the app shares with them follow it (`<id>.share`, `<id>.widget`, `<id>.notify`, `<id>.shared`), and the app tells the server its id when it registers for notifications, so they are sent to your build (with a server of 0.81.0 or later: see [Notifications](#notifications)).

The app sends the header `Artitail-App` with its build number. The server accepts some requests, such as comments, only from its own page or from the app. A browser marks the page's requests with `Sec-Fetch-Site: same-origin`, and the app marks its requests with this header. Another site's page can't send the header (it would need CORS, which the server doesn't answer).
