[ArtiTail](../README.md) › iPhone app · [日本語](ja/ios.md)

# iPhone app

`ios/` has a SwiftUI app for iPhone (and an unfolded iPhone Duo or an iPad: the list and the artifact side by side). It isn't on the App Store; build it yourself with Xcode. It reaches ArtiTail over Tailscale, as Safari does: turn Tailscale on, then type the address on first launch (on the phone the app keeps that, the thumbnails and photos it has shown, so they aren't sent again, and the widget the last few artifacts' titles and thumbnails. The images are in the app's cache, 500 MB at most, not backed up and unreadable while the phone is locked; pages and the list aren't kept. Leaving the server deletes all of it). Settings › Connect an agent has the commands for your agents, with this address, to copy.

## What it does

Version change notes and Queued/Dispatched comment status are shown as on the web. Dispatched does not confirm receipt or work begun.

- The list by day: search by fields and by the files' text, `#tag` and `@device` in the search, a row's tag tapped, projects and devices in the filter menu.
- The artifact: pages and Markdown in a web view that keeps nothing between artifacts, videos in the system player with picture in picture, PDFs, photos; its versions, description and related artifacts.
- Adding (+: photos and videos, files, or HTML, SVG or Markdown pasted) as a new artifact or a new version; editing the title, description, tags and project; deleting; the changes since the version before (the last item of the version menu).
- Ask AI about the version shown (and the scene of a video).
- Saving a video for offline (その他 › オフライン用に保存): it plays from the phone, and from 保存した動画 in the list when the server can't be reached. Kept per server, not backed up; the system goes on saving it with the app in the background or closed (not after it is swiped away in the app switcher).
- Boards (`.canvas`), drawn by the app: drag to move around, pinch to zoom, double-tap to see all of it. On the latest version: + adds a note; the Handwriting button opens white paper to write on with a finger or Apple Pencil (the tool palette has undo, an eraser and colors), and Done puts it on the board as an image (`handwriting/…png`, saved with the board; to change it, delete it and write it again); tap a node to select it, then drag it to move it (a group takes what is in it; a drag elsewhere moves the board), drag its corner to resize it, tap it again to write it; color it, join it to another with an arrow (つなぐ, then the other node), remove an arrow, delete it; drag a dot beside the node selected onto another node to join them from that side, or onto empty space for a new note there, joined, to write at once; 複製 copies it (or those selected, with the lines between them); グループにする puts a group around those selected, its name to write; 整列 lines them up or spreads them evenly; 次のメモ adds a note to the right of the one selected, joined, below the ones already joined there, to write at once; select a line to show handles at both ends, then drag either handle to another node or another side of the same node, keeping its label, color and arrows (an empty drop or interruption keeps the original connection; undo takes back the entire reconnect); a line selected gets no arrow, one or two (向きを逆に turns it round) and a color; ↩ undoes, やり直す does it again. Save makes a new version (its other files kept); "Tell in a comment" then asks your agent. The draft stays until saved or thrown away, the app closed and opened again too; if local draft storage fails, a warning offers Retry local save. Edits stay in memory while open, and retry writes the latest changes. Closing before the warning clears may lose edits or bring back an older draft; an older version picked from the version menu shows that version as it was, and この版に戻す makes it the draft. If the latest is a page (an agent's), a draft is shown on its board, not the page (the page is in the version menu); a board restored there is that version's own draft, with its pictures, and saving it shows the review, compared with the newest board under the page, to save over the page (the comments done up to it stay done). If a version comes out meanwhile (an agent's), Save opens a change review. Expand each node or edge ID to see additions, deletions, content, movement/size, connections, and other fields before and after, separately from the persisted base to latest and to your draft. “Changed in both” identifies overlap, not necessarily a contradiction. There is no automatic merge: overwrite saves your entire draft against the exact reviewed version, and another intervening version requires a new review. If there is nothing to compare (the base deleted, or no newer board under a page), it says so and overwrite saves without the comparison; an unreadable version keeps the draft for retry or cancel. Saved-over versions remain in history.
- Marking an artifact done: swipe its row, or ⋯ in the artifact. "Done" under the filters shows them and brings one back.
- Marking an artifact unread again, or read: swipe its row the other way (the owner's).
- Going through the unread (the owner's: the stacked cards button at the top of the list): one card at a time. Swipe right or tap Done to mark it done, swipe left or tap Later to leave it unread (read on its page too), or tap the card to read it, with the same two buttons by the page. ↩ takes the last one back.
- The owner's comments (on a board, select one note or line before opening them and the comment is about it; tap its label to show it on the board): tap a comment's circle to mark it addressed, swipe or long-press one to delete it, and send your agent the request to address them. "Send to your waiting agent" gives them straight to an agent waiting for comments (`wait_for_comments`).
- On an unfolded iPhone Duo the artifact's buttons sit in the column at the side, and pages run under them.
- Share links and settings are on the web page: an artifact's ⋯ → Open on the Web. The web settings show the address to type on first launch.

## Share sheet

From other apps, the share sheet's "ArtiTail" adds what's shared (photos and videos, files from Files, HTML, SVG or Markdown text) as a new artifact: check its title and tap Add.

- A link alone (what a chat app's share button sends) can't be added: there is nothing behind it to fetch.
- Photos go as JPEG; a video goes as Photos gives it (often HEVC). A big video is sent while the sheet stays open: closing it stops the upload.
- The extension reads the address the app saved, from a keychain group the two share (the team's development profile covers it: no App Group or App ID to make).

## Widget

The home screen widget "Recent artifacts" (small, medium, large) shows the newest open ones, with thumbnails of photos, videos and pages; tap one to open it in the app.

- It reads the server itself: every 15 minutes, and when the app goes to the background or the share sheet adds one.
- With the tailnet out of reach it keeps the last ones read, marked with a crossed-out Wi-Fi.
- Its titles and pictures are hidden while the phone is locked.

## Notifications

While the app is open on the owner's iPhone, a version published (on the Mac, by an agent, on another phone) appears at once: the list and the artifact open are read again. The owner's iPhone is told of each new artifact and new version (not of what it published itself), through Apple's push service.

- Apple is given only the artifact's id, the version and "New artifact" or "New version". The phone reads the title and the thumbnail over the tailnet before the notification shows (with Tailscale off it shows without them), and tapping it opens the artifact.
- To turn them on, make an APNs key on the Apple developer site (Keys → Apple Push Notifications service), put the `AuthKey_<key id>.p8` it gives you in the state folder (`-state`: `~/Library/Application Support/artitail` on a Mac, `~/.config/artitail` on Linux; `chmod 600`) and restart the service. The app asks once whether to allow notifications.
- With no key nothing is sent (the dev server never sends).
- The server must be ArtiTail 0.81.0 or later: the app sends its bundle id when it registers, and an older server refuses that registration.
- Building the app with notifications needs Xcode signed in to the developer account (an App ID with Push Notifications is made for it).

## Build

```sh
brew install xcodegen
cd ios && xcodegen        # makes ArtiTail.xcodeproj from project.yml
printf 'DEVELOPMENT_TEAM = <your team id>\nARTITAIL_ID = <your bundle id>\n' > Config/Local.xcconfig   # not committed
open ArtiTail.xcodeproj   # run on your phone
```

`ARTITAIL_ID` is the bundle id to build under, such as `com.example.artitail`: Apple keeps each bundle id to the team that registered it, so yours can't be this repository's (`io.github.mh-mobile.artitail`, used when it's left out). The extensions and the keychain group the app shares with them follow it (`<id>.share`, `<id>.widget`, `<id>.notify`, `<id>.shared`), and the app tells the server its id when it registers for notifications, so they are sent to your build (with a server of 0.81.0 or later: see [Notifications](#notifications)).

The app sends `Artitail-App: 1`, which the server takes as its page for what only the page does (comments, as the browser's `Sec-Fetch-Site: same-origin`). Another site's page can't send that header (it would need CORS).
