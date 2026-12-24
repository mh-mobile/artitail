// ==== The viewer's versions, in one place (pure: testdata/viewer.cjs runs this file as it is) ====
// What the viewer shows of artifact a (viewNow, 03-viewer.js, says what is known now). want: the version the address
// asks for (0: the latest's); home: the latest's (bdHome: under a page put over a board or whiteboard, its draft's);
// drawn: the version of a on the screen (0: none of a's; a board's as read, a newer one maybe on its way); inHand: its
// video or sound is in hand, or its page (viewUsed); moved: the address changed since show() last ran; known: the latest there was as the page
// went to its address (viewKnown).
// - held: drawn, at the latest's address, while it isn't the latest's: kept as a newer came (playing, played to its
//   end, a board not read again yet). 完了 and delete go up to it
// - kept: show() keeps it there (in hand, the address the same), the newer one said beside it
// - v: the version show() shows: the one asked for, else the one kept, else the latest's
// - on: the one on the screen: the diff is of it, a comment's moment in it is seen in place
// - upTo: what 完了 and delete (all of it) are up to, the server refusing them if one newer came: the one held; one asked
//   for by its address, the latest known then (one come since is unseen; it may be deleted since, or the page's reading
//   older than the one asked for); else the latest. The app has the same
//   (ios ViewState): testdata/views.json tests both
function viewOf(a, { want = 0, home = a.version, drawn = 0, inHand = false, moved = false, known } = {}) {
  const held = !want && drawn && drawn !== home && a.versions.some(x => x.version === drawn) ? drawn : 0;
  const kept = !!held && inHand && !moved && drawn < a.version, v = want || kept && held || home;
  return { v, held, kept, on: drawn || v, upTo: held || (want ? Math.min(Math.max(known, want), a.version) : a.version) };
}
// A video or sound in hand: begun (playing, or paused past its first second), and not at its end
const viewInHand = m => !!m && (!m.paused || m.currentTime > 1) && !m.ended;
// A page in a frame in hand (d: document): written in (keys.js says so), read just now (a click in it gives it the focus,
// till this window loses it), or said already to have a newer one beside it (its owner opens that)
const viewUsed = (f, d) => !!f && (!!f.held || d.activeElement === f && d.hasFocus());
// The version of a that what show() built (shown: id/version…; id/board, the board as read) has on the screen
const viewDrawn = (a, shown, bd) => { const [id, v] = shown.split("/"); return id !== a.id ? 0 : v === "board" ? bd?.art === a.id && bd.v || 0 : +v || 0; };
// The latest of a (null: none on the page) as the page went to hash, kept till it goes to another
let viewAt = { hash: "", latest: 0 };
function viewKnown(a, hash) {
  if (!a || viewAt.hash !== hash || !viewAt.latest) viewAt = { hash, latest: a?.version || 0 };
  return viewAt.latest;
}
// Whether version v of a, on the screen, is being read: the latest, unread, and the page (d: document) seen and in use
const viewRead = (a, v, d) => !!a?.unread && v === a.version && d.visibilityState === "visible" && d.hasFocus();
// The address that shows version p of a; "" when the page is at it already: what is on the screen is let go of and
// drawn anew (a held one: the latest's instead), as picking it can't move the address
const viewTo = (a, p, home, hash) => { const h = "#" + a.id + (p === home ? "" : "/v" + p); return h === hash ? "" : h; };
