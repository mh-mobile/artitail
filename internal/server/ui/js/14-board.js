// ==== Boards (.canvas): drawn here, moved around and zoomed; on the latest version, edited and saved ====
// A board is anyone's on the tailnet, and this is the trusted origin: its text goes in as text, its ids and keys
// stay in Maps (never an element's id, a selector or markup), a color is a color, a picture a file of its version,
// a link http(s) only. Nothing here makes markup from a string (ui_test.go looks).
const BOARD_PRESETS = { 1: "#e5484d", 2: "#f76b15", 3: "#e2a336", 4: "#30a46c", 5: "#0ea5b7", 6: "#8b5cf6" };
const BOARD_NAMES = ["赤", "オレンジ", "黄", "緑", "水色", "紫"];
const boardColor = c => typeof c !== "string" ? "" : Object.hasOwn(BOARD_PRESETS, c) ? BOARD_PRESETS[c] : /^#[0-9a-f]{6}$/i.test(c) ? c : "";
const isNum = v => typeof v === "number" && Number.isFinite(v);
// A file node's picture: an image of the version, by its path from the version's top (as the app's picture())
const boardPic = f => typeof f === "string" && !!f && !f.startsWith("/") && !f.split("/").includes("..") && kind(f) === "画像" && !/\.svg$/i.test(f);
// A picture on the board: an image, or the owner's handwriting (ink, 15-ink.js)
const bdPicLike = f => boardPic(f) || boardInk(f);
// A node's path as the server cleans it (store.BoardFile): "" for one outside the version or a dot name
const bdPath = f => {
  if (typeof f !== "string" || !f) return "";
  const p = [], q = f.replace(/\\/g, "/");
  if (q.startsWith("/")) return "";
  for (const s of q.split("/")) {
    if (s === "" || s === ".") continue;
    if (s !== "..") p.push(s);
    else if (!p.length) return "";
    else p.pop();
  }
  const c = p.join("/");
  return c.startsWith(".") || c.includes("/.") ? "" : c;
};
// The version of vs a file a draft shows is brought back from: the one it was restored from (r), or the newest with it
const bdFrom = (vs, r, f) => { const have = (vs || []).filter(x => x.files?.includes(f)).map(x => x.version); return have.includes(r) ? r : Math.max(0, ...have); };
// The version a file the board drawn shows is read from: the one drawn, or a restored draft's (この版に戻す) for one
// the latest left out (handwriting edited since)
const bdVerOf = f => {
  const has = v => cur?.id === bd.art && cur.versions?.find(x => x.version === v)?.files?.includes(f), r = bdOnLatest() && bd.draft?.restored;
  return r && !has(bd.dataV) && cur?.id === bd.art && bdFrom(cur.versions, r, f) || bd.dataV;
};
// A file node's other file, in the version drawn: opened in a tab, Markdown and boards as pages (as board.go links it)
const bdFileURL = n => {
  const f = n?.type === "file" ? bdPath(n.file) : "";
  if (!f || bdPicLike(f) || !cur?.versions?.find(v => v.version === bdVerOf(f))?.files?.includes(f)) return "";
  return fileURL(bd.art, bdVerOf(f), f) + (/\.(md|markdown|canvas)$/i.test(f) ? "?render" : "");
};
// A file node's name as shown: one put here (このボードに置く) without the folder of its own (files/<id>/)
const bdName = f => String(f ?? "").replace(/^files\/[0-9a-f]{16}\//, "");
const httpURL = s => { try { const u = new URL(s); return /^https?:$/.test(u.protocol) && u.host ? u.href : ""; } catch { return ""; } };
const svgEl = (tag, attrs) => { const e = document.createElementNS("http://www.w3.org/2000/svg", tag); for (const k in attrs) e.setAttribute(k, attrs[k]); return e; };
// Keys in order, two spaces: one text for one board (compared, kept and saved; as edit_board writes it)
const canon = v => JSON.stringify(v, (_, x) => x && typeof x === "object" && !Array.isArray(x) ? Object.fromEntries(Object.keys(x).sort().map(k => [k, x[k]])) : x, 2);
const bdNewID = () => [...crypto.getRandomValues(new Uint8Array(8))].map(b => b.toString(16).padStart(2, "0")).join("");
const bdNode = (b, nid) => (b.nodes || []).find(n => n?.id === nid);
const bdLine = (b, lid) => lid != null && (b.edges || []).find(e => e?.id === lid);
const bdWords = n => String((n?.type === "group" ? n.label : n?.type === "file" ? [n.label, n.file].filter(x => typeof x === "string").join(" ") : n?.text ?? n?.url) ?? "").trim();
// A file node's name on its card: the one given it (名前), else its file's (without the extension)

// The board shown: art (its artifact), name (its path), v (the version shown), latest, read (that version as
// read), draft ({base, name, board}: the owner's edits, kept in this browser till saved or thrown away), data
// (what is drawn: the draft on the latest version, else read; dataV: the version it was made from), at and els
// (its nodes and their elements by id), view, sel, many (nodes selected together, more than one: moved, colored or
// deleted as one), lasso (囲む: a drag around nodes asked for), joining, line (a line selected, by its id), cutting
// (線を外す: a line to click asked for), past (undo), saved (a version just saved), writing
// (a note being written: ends it, keep or not), busy (being saved), later (a version came while a note was written
// or moved). A draft's was: the board it was made from, as text (none in one kept before it was there).
let bd = null, bdSeq = 0;
const bdKey = art => "artitail.board." + art;
// Writes that failed stay in memory across board switches. null means a removal still needs to be written.
const bdUnstored = new Map();
function bdStore(art, draft) {
  if (bdStale.has(art)) return; // another tab's now
  bdUnstored.set(art, draft);
  try {
    if (draft) localStorage.setItem(bdKey(art), JSON.stringify(draft));
    else localStorage.removeItem(bdKey(art));
    bdUnstored.delete(art);
  } catch {} // keep the latest edit (or removal), and show a retry until it really reaches storage
}
function bdRetryStorage() {
  if (bd && bdUnstored.has(bd.art)) bdStore(bd.art, bdUnstored.get(bd.art));
  if (bd) bdBars();
}
addEventListener("beforeunload", e => {
  if ([...bdUnstored.values()].some(d => d != null)) { e.preventDefault(); e.returnValue = ""; }
});
// Another tab wrote the draft (or save) of the board or whiteboard shown here (or kept as its source is shown: parked): this
// one writes it no more, which would put its own over that, and says so (a reload goes on from there). By id, kept till
// then (inkStore writes none of it)
const bdStale = new Set(), bdOf = key => /^artitail\.(?:board|ink)\.([^.]+)/.exec(key || "")?.[1];
addEventListener("storage", e => {
  if (!bdOf(e.key)) return; // a comment's or a question's words
  const id = bdOf(e.key), here = box => box.isConnected || box === parked?.box && shown.startsWith(id + "/") && shown.endsWith("/src"), ink = inkOn?.id === id && here(inkOn.box);
  if (bdStale.has(id) || !(ink ? inkOn.stale : bd?.art === id && here(bd.box))) return; // a whiteboard only looked at: nothing to stop
  bdStale.add(id);
  if (ink) inkOn.stale();
  else if (bd.writing || bd.drag || bd.rewire || bd.link) { bd.later = true; bdBars(); } // drawn once it's done
  else bdShow();
});

// Called by show() each time with the board's artifact and version; fresh: asked to read it again (更新)
async function board(a, ver, fresh) {
  const same = bd?.box.isConnected && bd.art === a.id; // the same board: where it was looked at stays
  if (same) Object.assign(bd, { latest: bdHome(a), newest: a.version, want: ver.version });
  if (same) bdAgain();
  if (same && !fresh && bd.v === ver.version) { bdSeq++; bdMarks(); return bdBars(); } // not a read asked for before
  if (!same) bd?.writing?.(true); // another board: a note being written on this one is kept first
  const seq = ++bdSeq, url = fileURL(a.id, ver.version, ver.entry);
  if (!same) $("#body").replaceChildren(el("div", { className: "empty", textContent: t("読み込み中…") }));
  const r = await fetch(url).catch(() => null), text = r?.ok ? await r.text().catch(() => null) : null;
  const came = text != null, read = came ? boardRead(text) : null, why = came ? "" : await whyNot(r);
  if (seq !== bdSeq || shown !== a.id + "/board") return; // another was asked for meanwhile
  if (!came && same) { // not read (offline): the board as it is, its draft (a note written meanwhile, too) and one being written; read at the next show()
    return bd.writing || bd.drag || bd.rewire || bd.link ? bdBars() : bdShow();
  }
  if (!read) {
    bd?.writing?.(true);
    bd = null;
    if (!came) return $("#body").replaceChildren(unreadHere(why, bdLoad(a.id), show));
    // one this page can't draw: the server's page of it, as before
    const f = el("iframe", { src: url + "?render", title: a.title });
    f.setAttribute("sandbox", "allow-popups allow-popups-to-escape-sandbox");
    return $("#body").replaceChildren(f);
  }
  if (!same) {
    bd = { art: a.id, latest: bdHome(a), newest: a.version, want: ver.version, view: { x: 0, y: 0, k: 1 }, past: [], next: [], saved: 0, draft: bdLoad(a.id) };
    bdMount();
  }
  Object.assign(bd, { v: ver.version, name: ver.entry, read });
  if (bd.writing || bd.drag || bd.rewire || bd.link) { bd.later = true; return bdBars(); } // drawn once it's done: it goes on what it was begun on
  bdShow();
  if (!same) { bdFit(); bdAgain(); }
  if ($("#ai").open && $("#ai").dataset.mode === "cm") renderCm(); // its comments say what they are about, from it
}

// A board or whiteboard not read, in its place: a draft of it is said to be there still. again: asked for at the next refresh, too
const unreadHere = (why, draft, again) => el("div", { className: "empty" }, el("div", { textContent: t("読み込めませんでした：") + why }),
  draft ? el("div", { textContent: t("下書きは残っています") }) : "", el("button", { type: "button", className: "openbtn", textContent: t("もう一度"), onclick: () => again() }));

// The board's JSON, if it is one: an object with lists of nodes and edges (each node is checked as it is drawn)
function boardRead(text) {
  try {
    const d = JSON.parse(text);
    if (!d || typeof d !== "object" || Array.isArray(d)) return null;
    for (const k of ["nodes", "edges"]) if (d[k] != null && !Array.isArray(d[k])) return null; // null: none, as the server reads it
    return d;
  } catch { return null; }
}
function bdLoad(art) {
  if (bdUnstored.has(art)) return bdUnstored.get(art);
  try {
    const d = JSON.parse(localStorage.getItem(bdKey(art)));
    if (d?.files !== undefined) { // one the server would refuse dropped (the board stays; it can be put again), the others kept
      d.files = d.files && typeof d.files === "object" && !Array.isArray(d.files) ? Object.fromEntries(Object.entries(d.files).filter(([k, v]) => bdFilesOK({ [k]: v }))) : {};
      if (!Object.keys(d.files).length) delete d.files;
    }
    return d && Number.isInteger(d.base) && (d.top === undefined || Number.isInteger(d.top)) && (d.restored === undefined || Number.isInteger(d.restored)) && typeof d.name === "string" && ["undefined", "string"].includes(typeof d.was) && ["undefined", "string"].includes(typeof d.sent) && boardRead(JSON.stringify(d.board)) ? d : null;
  } catch { return null; }
}

// A draft's pictures (pasted here, till saved with it): by path in the version, each a data: URL of an image
const bdPicURL = s => typeof s === "string" && /^data:image\/(png|jpeg|webp|gif);base64,[A-Za-z0-9+/]*={0,2}$/.test(s);
// …or of handwriting written here: its strokes (15-ink.js), as the server would read them
const bdInkOwn = new Map(); // read once: a board is drawn again at each change
const bdInkOf = s => {
  if (!bdInkOwn.has(s)) {
    if (bdInkOwn.size >= 50) bdInkOwn.delete(bdInkOwn.keys().next().value);
    bdInkOwn.set(s, bdInkParse(s));
  }
  return bdInkOwn.get(s);
};
const bdInkParse = s => { try { return typeof s === "string" && /^data:application\/json;base64,[A-Za-z0-9+/]*={0,2}$/.test(s) ? inkRead(new TextDecoder().decode(Uint8Array.from(atob(s.slice(29)), c => c.charCodeAt(0)))) : null; } catch { return null; } };
const bdFilesOK = f => !!f && typeof f === "object" && !Array.isArray(f) && Object.entries(f).every(([k, v]) => boardPic(k) && bdPicURL(v) || boardInk(k) && !!bdInkOf(v));
// The pictures board b shows, of those given
const bdShown = (b, files) => Object.fromEntries(Object.entries(files || {}).filter(([f]) => (b.nodes || []).some(n => n?.file === f || n?.background === f)));

// The version a board's draft is shown on: the latest, or while the latest isn't a board (a page an agent put over it)
// the board the draft was made from, so it can still be saved (over the page: the conflict review says so) or
// discarded; the newest board for a draft whose base is gone
function bdHome(a) {
  const k = kind(a.versions.find(x => x.version === a.version)?.entry), d = k !== "ボード" && bdLoad(a.id);
  if (!d) return k !== "ボード" && k !== "ホワイトボード" && inkHome(a) || a.version; // a whiteboard's too
  const boards = a.versions.filter(x => kind(x.entry) === "ボード").map(x => x.version);
  return boards.includes(d.base) ? d.base : boards.length ? Math.max(...boards) : a.version;
}
// On the latest version: the one asked for (while it is read, or can't be, what is shown is edited as the draft it is,
// on the version it was made from)
const bdOnLatest = () => bd.want === bd.latest;
// A draft shown under a page (bdHome): it stays till saved or thrown away, its board the base's again too
const bdUnderPage = () => bd.newest > bd.latest;
// What is drawn: the draft on the latest version, else the version as read. Not while a note is being written: drawn
// anew, what is written in it would go. It goes on what it was begun on, with what else is done there meanwhile (a touch
// elsewhere doesn't end it), and is drawn as it ends
function bdShow() {
  const d = bdOnLatest() && bd.draft;
  if (bd.writing) {
    const mine = bd.draft; // its own, at an address whose version isn't the latest any more, too
    if ((mine ? mine.base : bd.v) === bd.dataV) bd.data = mine ? mine.board : bd.read;
    bdIndex();
    for (const [id, e] of bd.els) if (bd.at.has(id)) bdPlace(e, bd.at.get(id)); // where they are now: a move taken back
    bdEdges();
    bdMarks(); // the dots a move took off
    bd.later = true;
    return bdBars();
  }
  bd.data = d ? d.board : bd.read;
  bd.dataV = d ? d.base : bd.v;
  bdDraw();
  bdBars();
}
const bdIdle = at => at === document.body || at?.id === "vt" || bd.box.contains(at); // the focus on nothing else (a phone puts it on the title as it opens one)
const bdEditable = () => bdOnLatest() && !bd.busy && !bdStale.has(bd.art);

// The draft as it is now (before: the board before this change, when there is none): none when it is the board it
// was made from again, or the version shown (one that came meanwhile, too: nothing to save)
// pics: every picture pasted on this board while it is open (till saved), so an undo (that takes one off) can be done
// again. undone: the draft undone back to the version, that a redo brings back on the version it was made from (not a
// newer one come meanwhile, which its save would overwrite unasked)
function bdKeep(b, before, added) {
  const from = bd.draft || bd.undone;
  bd.draft = bdDraftOf(from, b, before, added);
  bd.undone = bd.draft ? null : from;
  bd.saved = 0;
  if (!bd.draft) bd.past = [];
  bdStore(bd.art, bd.draft);
}
// The draft (or none) that board b makes of the one there was (from), if any
function bdDraftOf(from, b, before, added) {
  const base = from?.base ?? bd.dataV, was = from ? from.was : before, c = canon(b), rec = bdRec(bd.art);
  // the pictures it shows, and those a save not answered yet sends again (as it was)
  const pool = Object.assign(bd.pics ||= {}, bd.draft?.files, added), files = { ...rec && bdShown(JSON.parse(rec.text), pool), ...bdShown(b, pool) };
  // a save not answered (ponytail: sent, v0.106's): it may be saved, and then this takes it back
  return !bdUnderPage() && !rec && !from?.sent && (c === was || c === canon(bd.read)) ? null : { base, name: from?.name ?? bd.name, board: b, was, ...from?.top ? { top: from.top } : {}, ...from?.restored ? { restored: from.restored } : {}, ...from?.sent ? { sent: from.sent, over: from.over } : {}, ...Object.keys(files).length ? { files } : {} };
}
// One change, as one undo step (anyway: a note written, kept on the board it was begun on though another version
// was asked for meanwhile, in the address)
// files: pictures it puts on the board (bdKeep)
function bdEdit(f, anyway, files) {
  if (!anyway && !bdEditable()) return;
  const before = canon(bd.data), b = structuredClone(bd.data);
  f(b);
  bdCommit(before, b, files);
}
function bdCommit(before, b, files) {
  if (canon(b) !== before) {
    bd.next = []; bd.undone = null; // a new change: what was undone can't be done again
    bd.past.push(before);
    if (bd.past.length > 100) bd.past.shift();
    bdKeep(b, before, files);
  }
  bdShow();
}
function bdUndo() {
  if (!bd.past.length || !bdEditable()) return;
  bd.next.push(canon(bd.data));
  bdKeep(JSON.parse(bd.past.pop()));
  bdShow();
}
// What was undone, done again (⌘⇧Z): undone back to the version itself, the draft (and its undo) comes back
function bdRedo() {
  if (!bd.next.length || !bdEditable()) return;
  const now = canon(bd.data);
  bd.past.push(now);
  bdKeep(JSON.parse(bd.next.pop()), now);
  bdShow();
}
// The version shown (an older one, as read) made the latest's draft, to edit and save as a new version (restored:
// that version, whose files the board shows that the latest left out, such as handwriting edited since, are sent
// with it; bdSave). Over a
// page, it is the draft of the version itself: drawn with its pictures, and saved over the page with them (bdConflict);
// top: that page (the comments done up to it stay done, the banner says the draft is from the old version)
function bdRestore() {
  if (bd.draft || bd.v !== bd.want) return;
  const top = cur?.versions?.find(x => x.version === bd.newest), page = top && kind(top.entry) !== "ボード";
  bd.draft = { base: page ? bd.v : bd.latest, ...page ? { top: top.version } : { restored: bd.v }, name: bd.name, board: structuredClone(bd.read) };
  bdStore(bd.art, bd.draft);
  bd.past = []; bd.next = [];
  location.hash = bd.art;
}
function bdDiscard() {
  bd.draft = null;
  bdStore(bd.art, null);
  inkStore(bdRecKey(bd.art), null); // a save not answered: let go (made, it is a version)
  Object.assign(bd, { past: [], next: [], sel: null, joining: null, many: new Set(), lasso: false });
  bdShow();
  if (bdUnderPage()) show(); // the page, at once
}

function bdMount() {
  const box = el("div", { className: "board", tabIndex: 0, role: "group", ariaLabel: t("ボード") }), plane = el("div", { className: "plane" });
  const zb = (label, kid, f) => el("button", { type: "button", className: "iconbtn", title: label, ariaLabel: label, onclick: f }, kid);
  const mid = () => [box.clientWidth / 2, box.clientHeight / 2];
  const top = el("div", { className: "bar", hidden: true }), tools = el("div", { className: "tools" });
  const search = bdFindMount();
  box.append(plane, el("div", { className: "board-head" }, search.panel, top), tools, el("div", { className: "zoom" },
    zb(t("ボード内を検索"), icon("search"), bdFindOpen),
    zb(t("拡大"), "+", () => bdZoom(...mid(), 1.25)), zb(t("全体を表示"), icon("fit"), bdFit), zb(t("縮小"), "−", () => bdZoom(...mid(), 1 / 1.25))));
  Object.assign(bd, { box, plane, top, tools, search, ids: new WeakMap(), lines: new WeakMap(), many: new Set() });
  $("#body").replaceChildren(box);
  // Moving around: a drag on the board (one finger), the wheel or two fingers on a trackpad; zoom: a pinch, ⌘ or ctrl
  // with the wheel; a double click fits it. On the latest version a node is selected, moved (its corner: resized)
  // and written (a double click); with shift, a click adds a node or takes it away, and a drag on the board (or any
  // drag after 囲む) selects the nodes it goes around
  const at = e => { const r = box.getBoundingClientRect(); return [e.clientX - r.left, e.clientY - r.top]; };
  const down = new Map(); // pointers down: where each is
  let pan = null, pinch = null, pen = null; // pen: the pencil down (its pointer)
  // The two fingers down move and zoom from where they are now
  const pinched = () => { const [p, q] = [...down.values()]; pinch = { d: Math.hypot(p[0] - q[0], p[1] - q[1]), m: [(p[0] + q[0]) / 2, (p[1] + q[1]) / 2] }; };
  // What the touch in hand began, let go: a move under way is taken back, a line being drawn goes
  const drop = () => {
    pan?.lasso?.remove();
    box.classList.remove("panning");
    bdCancelReconnect();
    const moved = bd.drag?.moved, was = moved && bd.drag.before;
    bd.link?.path.remove();
    pan = pinch = bd.drag = bd.link = null;
    if (moved) bd.data = JSON.parse(was);
    if (moved || bd.later) { bd.later = false; bdShow(); }
  };
  box.addEventListener("pointerdown", e => {
    if (e.button !== 0 || e.target.closest(".zoom, .bar, .tools, .board-search, textarea")) return;
    // As a whiteboard's (15-ink.js): the hand on the glass is let be while the pencil is down, and the pencil wins over
    // a hand that landed first
    if (pen !== null && e.pointerType !== "pen") return;
    if (e.pointerType === "pen") { if (down.size) { drop(); down.clear(); } pen = e.pointerId; }
    down.set(e.pointerId, at(e));
    if (down.size === 2) { drop(); return pinched(); } // a second finger: a pinch
    if (down.size > 2) return;
    const endpoint = e.target.closest(".endpoint");
    if (endpoint && bd.line != null && bdEditable()) {
      bd.rewire = { pointer: e.pointerId, lid: bd.line, end: endpoint.dataset.end, start: at(e), point: null };
      e.preventDefault();
      return void box.setPointerCapture(e.pointerId);
    }
    const dot = e.target.closest(".dot");
    if (dot && bd.sel && bdEditable()) { // a line drawn from the node selected: to another, or to a new note where it ends
      bd.link = { pointer: e.pointerId, from: bd.sel, side: dot.dataset.side, start: at(e), path: svgEl("path", { class: "draft", fill: "none" }) };
      bd.svg.append(bd.link.path);
      return void box.setPointerCapture(e.pointerId);
    }
    const nid = bd.ids.get(e.target.closest(".n"));
    if (bdEditable() && (bd.lasso || e.shiftKey && nid === undefined)) { // around nodes: they are selected
      pan = { pointer: e.pointerId, from: at(e), moved: false, add: e.shiftKey, lasso: el("div", { className: "lasso", hidden: true }) };
      return void box.append(pan.lasso);
    }
    if (nid !== undefined && bdEditable()) {
      if (e.shiftKey) { // one more, or one fewer
        const now = new Set(bd.many.size ? bd.many : [bd.sel].filter(Boolean));
        if (!now.delete(nid)) now.add(nid);
        return bdPick([...now]);
      }
      if (bd.joining) return void (pan = { pointer: e.pointerId, from: at(e), view: { ...bd.view }, moved: false, join: nid }); // つなぐ: the other end, if it is a click (not a pinch, nor a palm)
      const many = bd.many.has(nid); // all of them move
      if (!many && bd.sel !== nid) bdSelect(nid);
      bd.drag = { pointer: e.pointerId, from: at(e), size: !!e.target.closest(".handle"), nid, ids: many ? [...bd.many] : [nid], moved: false };
      return;
    }
    pan = { pointer: e.pointerId, from: at(e), view: { ...bd.view }, moved: false, line: bdEditable() ? bd.lines.get(e.target) : undefined };
  });
  box.addEventListener("pointermove", e => {
    if (!down.has(e.pointerId)) return;
    if (e.buttons === 0) return up(e); // let go of outside, not seen here: nothing sticks to the pointer
    down.set(e.pointerId, at(e));
    const [x, y] = at(e);
    if (pinch && down.size === 2) {
      const [p, q] = [...down.values()], d = Math.hypot(p[0] - q[0], p[1] - q[1]), m = [(p[0] + q[0]) / 2, (p[1] + q[1]) / 2];
      bdView(bd.view.x + m[0] - pinch.m[0], bd.view.y + m[1] - pinch.m[1], bd.view.k);
      bdZoom(...m, d / (pinch.d || d));
      pinch = { d, m };
    } else if (bd.rewire?.pointer === e.pointerId) {
      bd.rewire.point = [(x - bd.view.x) / bd.view.k, (y - bd.view.y) / bd.view.k];
      bdEdges();
    } else if (bd.link?.pointer === e.pointerId) {
      const l = bd.link, n = bd.at.get(l.from), { x: vx, y: vy, k } = bd.view;
      if (!n) return;
      const [px, py] = bdSidePoint(n, l.side), qx = (x - vx) / k, qy = (y - vy) / k;
      l.path.setAttribute("d", `M${px} ${py}L${qx.toFixed(1)} ${qy.toFixed(1)}`);
    } else if (bd.drag?.pointer === e.pointerId) {
      const g = bd.drag, dx = (x - g.from[0]) / bd.view.k, dy = (y - g.from[1]) / bd.view.k;
      if (!g.moved) {
        if (Math.hypot(x - g.from[0], y - g.from[1]) <= 3) return;
        g.moved = true;
        g.before = canon(bd.data);
        bd.data = structuredClone(bd.data); // moved in place till it ends: one undo step
        bdIndex();
        for (const d of bd.plane.querySelectorAll(".dot")) d.remove(); // where it was: back when it ends
        box.setPointerCapture(e.pointerId);
        const n = bd.at.get(g.nid);
        if (!n) return void (bd.drag = null);
        g.start = [n.width, n.height];
        const moving = new Set(); // each once: a group takes what is in it
        for (const o of g.ids.map(id => bd.at.get(id)).filter(Boolean)) for (const m of bd.at.values()) if (m === o || o.type === "group" && bdInside(m, o)) moving.add(m);
        g.moving = [...moving].map(m => [m, m.x, m.y]);
        // to snap to: the sides and middles of the others; from: those of what is dragged
        const others = [...bd.at.values()].filter(m => !moving.has(m)), ms = [...moving];
        g.xs = others.flatMap(m => [m.x, m.x + m.width / 2, m.x + m.width]);
        g.ys = others.flatMap(m => [m.y, m.y + m.height / 2, m.y + m.height]);
        g.box = [Math.min(...ms.map(m => m.x)), Math.min(...ms.map(m => m.y)), Math.max(...ms.map(m => m.x + m.width)), Math.max(...ms.map(m => m.y + m.height))];
      }
      if (g.size) {
        const n = bd.at.get(g.nid);
        Object.assign(n, { width: Math.max(60, Math.round(g.start[0] + dx)), height: Math.max(40, Math.round(g.start[1] + dy)) });
        bdPlace(bd.els.get(n.id), n);
        bdEdges();
      } else {
        const s = e.altKey ? {} : bdSnap(g, dx, dy); // ⌥: where it is let go
        for (const [m, x0, y0] of g.moving) {
          Object.assign(m, { x: Math.round(x0 + dx + (s.x?.v || 0)), y: Math.round(y0 + dy + (s.y?.v || 0)) });
          bdPlace(bd.els.get(m.id), m);
        }
        bdEdges();
        const { y: vy, x: vx, k } = bd.view, w = box.clientWidth, h = box.clientHeight;
        if (s.x) bd.svg.append(svgEl("path", { class: "guide", d: `M${s.x.at} ${-vy / k}V${(h - vy) / k}` }));
        if (s.y) bd.svg.append(svgEl("path", { class: "guide", d: `M${-vx / k} ${s.y.at}H${(w - vx) / k}` }));
      }
    } else if (pan?.pointer === e.pointerId) {
      const dx = x - pan.from[0], dy = y - pan.from[1];
      // Captured only once it moves: a click on a link in a node still opens it
      if (!pan.moved && Math.hypot(dx, dy) > 3) { pan.moved = true; box.setPointerCapture(e.pointerId); if (!pan.lasso) box.classList.add("panning"); }
      if (pan.moved && pan.lasso) {
        pan.to = [x, y];
        pan.lasso.hidden = false;
        Object.assign(pan.lasso.style, { left: Math.min(x, pan.from[0]) + "px", top: Math.min(y, pan.from[1]) + "px", width: Math.abs(dx) + "px", height: Math.abs(dy) + "px" });
      } else if (pan.moved) bdView(pan.view.x + dx, pan.view.y + dy, pan.view.k);
    }
  });
  const up = e => {
    down.delete(e.pointerId);
    if (pen === e.pointerId) pen = null;
    if (down.size < 2) pinch = null; else if (down.size === 2) pinched(); // one of three gone: from the two left
    if (bd.rewire?.pointer === e.pointerId) {
      const g = bd.rewire, [x, y] = at(e);
      const target = e.type === "pointerup" && Math.hypot(x - g.start[0], y - g.start[1]) > 3 &&
        bdReconnectTarget(g.lid, g.end, (x - bd.view.x) / bd.view.k, (y - bd.view.y) / bd.view.k);
      bd.rewire = null;
      if (target) bdEdit(b => bdReconnect(b, g.lid, g.end, target.id, target.side));
      bd.later = false;
      bdShow();
      return;
    }
    if (bd.link?.pointer === e.pointerId) {
      const l = bd.link;
      bd.link = null;
      l.path.remove();
      if (e.type === "pointerup") bd.writing?.(true); // a note being written: kept first, as the line may begin another
      const later = bd.later; // a version came meanwhile: drawn now, with the line
      bd.later = false;
      if (e.type !== "pointerup" || !bd.at.has(l.from)) return void (later && bdShow());
      let to = bd.ids.get(document.elementFromPoint(e.clientX, e.clientY)?.closest(".n"));
      const g = bd.at.get(to);
      if (g?.type === "group" && bdInside(bd.at.get(l.from), g)) to = undefined; // room in its own group: a new note there
      const [x, y] = at(e);
      if (to !== undefined && to !== l.from) bdJoin(l.from, to, l.side);
      else if (to === undefined && Math.hypot(x - l.start[0], y - l.start[1]) > 8) bdJoinNew(l.from, l.side, (x - bd.view.x) / bd.view.k, (y - bd.view.y) / bd.view.k); // not a click on it
      else if (later) bdShow();
      return;
    }
    if (bd.drag?.pointer === e.pointerId) {
      const g = bd.drag;
      bd.drag = null;
      if (g.moved) bdCommit(g.before, bd.data);
      else if (g.ids.length > 1 && e.type === "pointerup") bdSelect(g.nid); // a click on one of them: that one
      if (bd.later) { bd.later = false; bdShow(); }
    }
    if (pan?.lasso && pan.pointer === e.pointerId) {
      pan.lasso.remove();
      if (pan.moved && e.type === "pointerup") {
        const { x, y, k } = bd.view, [a, b] = [pan.from, pan.to];
        const r = { x: (Math.min(a[0], b[0]) - x) / k, y: (Math.min(a[1], b[1]) - y) / k, width: Math.abs(a[0] - b[0]) / k, height: Math.abs(a[1] - b[1]) / k };
        bdPick([...(pan.add ? bd.many.size ? bd.many : [bd.sel].filter(Boolean) : []), ...bdAround(r)]);
      }
      pan = null;
    } else if (pan?.pointer === e.pointerId) {
      if (!pan.moved && e.type === "pointerup") { // a click on a line: it is selected; on the board: nothing is
        if (pan.join !== undefined) {
          const from = bd.joining, nid = pan.join;
          bd.joining = null;
          if (from && from !== nid) bdEdit(b => { if (!(b.edges || []).some(x => x?.fromNode === from && x?.toNode === nid)) (b.edges ||= []).push({ id: bdNewID(), fromNode: from, toNode: nid }); });
          bdSelect(nid);
        } else if (pan.line !== undefined) bdPickLine(pan.line);
        else if (bd.sel || bd.many.size || bd.joining || bd.line != null || bd.cutting) { bd.joining = null; bdSelect(null); }
      }
      pan = null;
      box.classList.remove("panning");
    }
  };
  box.addEventListener("pointerup", up);
  box.addEventListener("pointercancel", up);
  // the pointer lost (no pointerup to end it): a line, a joining or a drag ends there, not left on (a paste waits for it)
  // Lost by the board itself: a finger is captured by the note it lands on, which loses it as the board takes it (a drag begins)
  box.addEventListener("lostpointercapture", e => { if (e.target === box && [bd.rewire, bd.link, bd.drag].some(g => g?.pointer === e.pointerId)) up(e); });
  box.addEventListener("wheel", e => {
    if (e.target.closest("textarea, .board-search")) return;
    e.preventDefault();
    bdCancelReconnect();
    const px = e.deltaMode === 1 ? 16 : 1; // lines (Firefox)
    // A trackpad's pinch comes as ctrl + wheel, a little at a time; a mouse's notch (100) as a quarter
    if (e.ctrlKey || e.metaKey) bdZoom(...at(e), Math.exp(-Math.max(-25, Math.min(25, e.deltaY * px)) * 0.01));
    else bdView(bd.view.x - e.deltaX * px, bd.view.y - e.deltaY * px, bd.view.k);
  }, { passive: false });
  let gs = 1; // Safari's own pinch
  box.addEventListener("gesturestart", e => { e.preventDefault(); if (pen === null) bdCancelReconnect(); gs = 1; });
  box.addEventListener("gesturechange", e => { // on a phone, with the pointers' pinch: once; not a hand's under the pencil
    e.preventDefault();
    if (pen === null) { bdCancelReconnect(); if (!pinch) bdZoom(...at(e), e.scale / gs); }
    gs = e.scale;
  });
  box.addEventListener("dblclick", e => {
    const lid = bd.lines.get(e.target);
    if (lid !== undefined) return void (bdEditable() && bdWrite(null, false, lid)); // a line: its words
    const nid = bd.ids.get(e.target.closest(".n"));
    if (nid !== undefined) { if (bdEditable()) bdWrite(nid); }
    else if (!e.target.closest(".zoom, .bar, .tools, .board-search, textarea")) bdFit();
  });
}

// Search the board currently drawn, including unsaved edits or an old version. This never selects or edits it.
function bdFindMount() {
  const input = el("input", { type: "search", value: "", placeholder: t("ボード内を検索"), ariaLabel: t("ボード内を検索"), autocomplete: "off" });
  const count = el("span", { className: "find-count", role: "status", ariaLive: "polite", ariaAtomic: "true" });
  const button = (label, text, onclick) => el("button", { type: "button", className: "iconbtn", title: t(label), ariaLabel: t(label), textContent: text, onclick });
  const prev = button("前の検索結果", "↑", () => bdFindMove(-1)), next = button("次の検索結果", "↓", () => bdFindMove(1));
  const panel = el("div", { className: "board-search", hidden: true, role: "search", ariaLabel: t("ボード内を検索") },
    input, count, prev, next, button("検索を閉じる", "✕", bdFindClose));
  input.addEventListener("input", () => { bd.search.current = null; bdFindUpdate(true); });
  panel.addEventListener("keydown", e => {
    e.stopPropagation(); // the library's j/k and e/u shortcuts must not navigate or mark artifacts here
    if (e.isComposing || e.keyCode === 229) return;
    if (e.key === "Escape") { e.preventDefault(); bdFindClose(); }
    else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "f") { e.preventDefault(); input.focus(); input.select(); }
    else if (e.key === "Enter" && e.target === input) { e.preventDefault(); bdFindMove(e.shiftKey ? -1 : 1); }
  });
  return { panel, input, count, prev, next, hits: [], current: null };
}
function bdFindOpen() {
  if (bd.drag || bd.link) return;
  bd.writing?.(true);
  bdCancelReconnect();
  bd.search.panel.hidden = false;
  bdFindUpdate();
  bd.search.input.focus();
  bd.search.input.select();
}
function bdFindClose() {
  bd.search.panel.hidden = true;
  bdFindUpdate();
  bd.box.focus();
}
function bdFindUpdate(go = false) {
  const s = bd.search, fold = text => text.normalize("NFKC").toLowerCase();
  const q = s.panel.hidden ? "" : fold(s.input.value.trim());
  s.hits = q ? [...bd.at.values()].filter(n => {
    const text = n.type === "link" ? n.url : bdWords(n); // a file's: its name too
    return fold(String(text ?? "")).includes(q);
  }).map(n => n.id) : [];
  if (!s.hits.includes(s.current)) s.current = s.hits[0] ?? null;
  const matches = new Set(s.hits);
  for (const [id, node] of bd.els) {
    node.classList.toggle("found", matches.has(id));
    node.classList.toggle("found-current", id === s.current);
  }
  const label = !q ? "" : s.hits.length ? t("{0} / {1} 件", s.hits.indexOf(s.current) + 1, s.hits.length) : t("見つかりません");
  if (s.count.textContent !== label) s.count.textContent = label;
  s.prev.disabled = s.next.disabled = !s.hits.length;
  if (go && s.current !== null && !bd.drag && !bd.link && !bd.rewire) bdFitTo([bd.at.get(s.current)]);
}
function bdFindMove(step) {
  const s = bd.search;
  bdFindUpdate();
  if (!s.hits.length) return;
  s.current = s.hits[(s.hits.indexOf(s.current) + step + s.hits.length) % s.hits.length];
  bdFindUpdate(true);
}

// The view: a board's point p is at p × k + (x, y) in the box
function bdView(x, y, k) {
  Object.assign(bd.view, { x, y, k });
  bd.plane.style.transform = `translate(${x}px, ${y}px) scale(${k})`;
  bd.plane.style.setProperty("--k", k); // outlines and the corner to resize keep their size on the screen
}
function bdZoom(sx, sy, f) {
  const { x, y, k } = bd.view, k2 = Math.min(4, Math.max(0.05, k * f));
  bdView(sx - (sx - x) * k2 / k, sy - (sy - y) * k2 / k, k2);
}
// All of it (the nodes selected: ⇧2) in sight, at its own size at most
function bdFit() { bdFitTo([...bd.at.values()]); }
function bdFitTo(ns) {
  const W = bd.box.clientWidth, H = bd.box.clientHeight;
  if (!ns.length) return bdView(W / 2, H / 2, 1);
  const x0 = Math.min(...ns.map(n => n.x)), y0 = Math.min(...ns.map(n => n.y));
  const w = Math.max(...ns.map(n => n.x + n.width)) - x0, h = Math.max(...ns.map(n => n.y + n.height)) - y0;
  const k = Math.min(1, (W - 80) / w, (H - 80) / h);
  bdView((W - w * k) / 2 - x0 * k, (H - h * k) / 2 - y0 * k, Math.max(0.05, k));
}

// The nodes that can be drawn, by id (the first of two with one)
function bdIndex() {
  const ok = n => n && typeof n === "object" && typeof n.id === "string" && isNum(n.x) && isNum(n.y) && isNum(n.width) && isNum(n.height) && n.width > 0 && n.height > 0;
  bd.at = new Map();
  for (const n of bd.data.nodes || []) if (ok(n) && !bd.at.has(n.id)) bd.at.set(n.id, n);
}
// The nodes (groups under the edges, the others over them, each in the file's order: back to front) and the edges
function bdDraw() {
  bdIndex();
  const nodes = [...bd.at.values()];
  bd.els = new Map();
  bd.svg = svgEl("svg", { class: "edges", "aria-hidden": "true" });
  if (!bdLine(bd.data, bd.line)) bd.line = null;
  bd.plane.replaceChildren(...nodes.filter(n => n.type === "group").map(bdFace), bd.svg, ...nodes.filter(n => n.type !== "group").map(bdFace));
  bdEdges();
  bdView(bd.view.x, bd.view.y, bd.view.k);
  const many = [...bd.many].filter(id => bd.at.has(id)); // gone (undone, or another version): one left is the one selected
  bd.many = new Set(many.length > 1 ? many : []);
  if (many.length === 1) bd.sel = many[0];
  if (!bd.at.has(bd.sel)) bd.sel = null;
  if (!bd.at.has(bd.joining)) bd.joining = null;
  bdMarks();
  bdFindUpdate();
}

function bdFace(n) {
  const e = el("div", { className: "n" + (n.type === "group" ? " g" : n.type === "file" ? " f" : "") });
  bdPlace(e, n);
  const c = boardColor(n.color);
  if (c) e.style.setProperty("--c", c);
  const own = f => bdOnLatest() && bd.draft?.files?.[f]; // pasted, not saved yet
  const pic = f => el("img", { src: own(f) || fileURL(bd.art, bdVerOf(f), f), alt: "", loading: "lazy", draggable: false });
  switch (n.type) {
    case "group":
      if (boardPic(n.background)) e.append(Object.assign(pic(n.background), { className: "bg" }));
      if (typeof n.label === "string") e.append(el("b", { textContent: n.label }));
      break;
    case "file": {
      if (boardInk(n.file)) { e.append(bdInkFace(n.file, own(n.file))); break; }
      const u = !boardPic(n.file) && bdFileURL(n);
      e.append(boardPic(n.file) ? Object.assign(pic(n.file), { alt: n.file }) : u ? bdCard(n, u) : el("span", { textContent: n.label?.trim?.() || bdName(n.file) }));
      break;
    }
    case "link": {
      const u = httpURL(n.url);
      e.append(u ? el("a", { href: u, target: "_blank", rel: "noopener noreferrer", textContent: n.url, draggable: false }) : el("span", { textContent: String(n.url ?? "") }));
      break;
    }
    default: e.append(...bdText(n.text)); // a note, and a kind this page doesn't know (its box)
  }
  bd.els.set(n.id, e);
  bd.ids.set(e, n.id);
  return e;
}
// A file node's card (a file of the version drawn, not a picture): its cover (a PDF's first page, a video's first
// frame, the server's: none where it can't make one, as on Linux), its name and its kind
const bdTitle = n => typeof n.label === "string" && n.label.trim() ? n.label.trim() : bdPath(n.file).split("/").pop().replace(/(.)\.[^.]+$/, "$1") || bdName(n.file); // no path of a version: as written
const bdNoCover = new Map(); // covers that failed, when: not asked for again at each redraw, but after a minute (the server restarting)
const bdCover = f => /\.pdf$/i.test(f) || kind(f) === "動画";
function bdCard(n, u) {
  const f = bdPath(n.file), k = kind(f), ext = f.match(/\.([^./]+)$/)?.[1].toUpperCase();
  const ic = icon(KINDS[k][0]);
  ic.style.setProperty("--k", `var(--k-${KINDS[k][0]})`);
  const src = `/api/artifacts/${encodeURIComponent(bd.art)}/cover?v=${bdVerOf(f)}&f=${encodeURIComponent(f)}&k=1`; // k: browsers' copies, if covers change
  return el("a", { className: "card", href: u, target: "_blank", rel: "noopener noreferrer", draggable: false },
    ...bdCover(f) && !(Date.now() - bdNoCover.get(src) < 60e3) ? [el("img", { className: "cover", alt: "", loading: "lazy", draggable: false, src,
      onerror: e => { bdNoCover.set(src, Date.now()); e.target.remove(); } })] : [],
    el("span", { className: "meta" }, ic, el("span", {}, el("b", { textContent: bdTitle(n) }),
      el("small", { textContent: k === "ファイル" && ext ? ext : t(k) }))));
}
const bdPlace = (e, n) => Object.assign(e.style, { left: n.x + "px", top: n.y + "px", width: n.width + "px", height: n.height + "px" });
// A note's Markdown as the app shows it: a heading's line bold, a list's lines with bullets, the rest as written
const bdText = s => String(s ?? "").split("\n").flatMap((l, i) => {
  const x = /^#{1,6}\s+/.test(l) ? el("b", { textContent: l.replace(/^#{1,6}\s+/, "") }) : l.replace(/^\s*[-*+]\s+/, "• ");
  return i ? ["\n", x] : [x];
});

// An edge: from the middle of one side to another's, leaving and arriving square to them; sides not given are those
// that face each other (as board.go and the app draw it)
function bdCurve(a, fs, b, ts) {
  if (!fs || !ts) {
    const dx = b.x + b.width / 2 - (a.x + a.width / 2), dy = b.y + b.height / 2 - (a.y + a.height / 2);
    let s = "bottom", z = "top";
    if (Math.abs(dx) > Math.abs(dy)) { s = "right"; z = "left"; if (dx < 0) [s, z] = [z, s]; }
    else if (dy < 0) [s, z] = [z, s];
    fs ||= s; ts ||= z;
  }
  const side = (r, s) => s === "top" ? [r.x + r.width / 2, r.y, 0, -1] : s === "bottom" ? [r.x + r.width / 2, r.y + r.height, 0, 1]
    : s === "left" ? [r.x, r.y + r.height / 2, -1, 0] : [r.x + r.width, r.y + r.height / 2, 1, 0];
  const [px, py, nx, ny] = side(a, fs), [qx, qy, mx, my] = side(b, ts), k = Math.max(40, Math.hypot(qx - px, qy - py) / 3);
  return { px, py, nx, ny, qx, qy, mx, my, c1x: px + nx * k, c1y: py + ny * k, c2x: qx + mx * k, c2y: qy + my * k };
}
function bdEdges() {
  const out = [], f = v => v.toFixed(1);
  const head = (x, y, dx, dy, col) => { // an arrowhead pointing (dx, dy), its tip at (x, y)
    const p = svgEl("path", { d: `M${f(x)} ${f(y)}L${f(x - dx * 14 - dy * 7)} ${f(y - dy * 14 + dx * 7)}L${f(x - dx * 14 + dy * 7)} ${f(y - dy * 14 - dx * 7)}Z` });
    p.style.fill = col;
    return p;
  };
  for (const e of bd.data.edges || []) {
    const a = bd.at.get(e?.fromNode), b = bd.at.get(e?.toNode);
    if (!a || !b) continue; // a node it names isn't there: nothing to draw it between
    const c = bdEdgeCurve(e), col = boardColor(e.color) || "var(--edge)";
    const p = svgEl("path", { d: `M${f(c.px)} ${f(c.py)}C${f(c.c1x)} ${f(c.c1y)} ${f(c.c2x)} ${f(c.c2y)} ${f(c.qx)} ${f(c.qy)}`, fill: "none", "stroke-width": "2.5" });
    p.style.stroke = col;
    if (e.id === bd.line && bd.line != null || bd.many.has(e.fromNode) || bd.many.has(e.toNode)) p.classList.add("on"); // to a node selected with others: moved (stretched) or deleted with it
    const hit = svgEl("path", { d: p.getAttribute("d"), class: "hit" }); // wider than it, to click
    bd.lines.set(hit, e.id);
    out.push(p, hit);
    if (e.toEnd !== "none") out.push(head(c.qx, c.qy, -c.mx, -c.my, col));
    if (e.fromEnd === "arrow") out.push(head(c.px, c.py, -c.nx, -c.ny, col));
    if (typeof e.label === "string" && e.label) out.push(Object.assign(svgEl("text", { x: f((c.px + 3 * c.c1x + 3 * c.c2x + c.qx) / 8), y: f((c.py + 3 * c.c1y + 3 * c.c2y + c.qy) / 8) }), { textContent: e.label }));
  }
  bd.svg.replaceChildren(...out);
  bdEndpoints();
}

// Reconnect in place: a rejected drop never deletes the original line or its metadata.
function bdReconnect(b, lid, end, nid, side) {
  const e = bdLine(b, lid);
  if (!e || !["from", "to"].includes(end) || !Object.hasOwn(bdOpposite, side) || !bdNode(b, nid)) return false;
  const from = end === "from" ? nid : e.fromNode, to = end === "to" ? nid : e.toNode;
  if (from === to || !bdNode(b, from) || !bdNode(b, to) ||
      (from !== e.fromNode || to !== e.toNode) && (b.edges || []).some(x => x?.id !== lid && x?.fromNode === from && x?.toNode === to)) return false;
  e[end + "Node"] = nid; e[end + "Side"] = side;
  return true;
}
function bdReconnectTarget(lid, end, x, y) {
  const ns = [...bd.at.values()], ordered = [...ns.filter(n => n.type === "group"), ...ns.filter(n => n.type !== "group")];
  const inside = (n, m) => x >= n.x - m && x <= n.x + n.width + m && y >= n.y - m && y <= n.y + n.height + m;
  const n = ordered.findLast(n => inside(n, 0)) || ordered.findLast(n => inside(n, 22 / bd.view.k));
  if (!n) return null;
  const side = [["top", Math.abs(y - n.y)], ["right", Math.abs(x - n.x - n.width)], ["bottom", Math.abs(y - n.y - n.height)], ["left", Math.abs(x - n.x)]].sort((a, b) => a[1] - b[1])[0][0];
  const probe = { nodes: bd.data.nodes, edges: (bd.data.edges || []).map(e => ({ ...e })) };
  return bdReconnect(probe, lid, end, n.id, side) ? { id: n.id, side } : null;
}
function bdEdgeCurve(e) {
  const a = bd.at.get(e.fromNode), b = bd.at.get(e.toNode), g = bd.rewire;
  if (!g?.point || g.lid !== e.id) return bdCurve(a, e.fromSide, b, e.toSide);
  const [x, y] = g.point, target = bdReconnectTarget(g.lid, g.end, x, y);
  if (target) return g.end === "from" ? bdCurve(bd.at.get(target.id), target.side, b, e.toSide)
    : bdCurve(a, e.fromSide, bd.at.get(target.id), target.side);
  const c = bdCurve(a, e.fromSide, b, e.toSide);
  if (g.end === "from") Object.assign(c, { px: x, py: y, c1x: x, c1y: y });
  else Object.assign(c, { qx: x, qy: y, c2x: x, c2y: y });
  return c;
}
function bdEndpoints() {
  for (const d of bd.plane.querySelectorAll(".endpoint")) d.remove();
  const g = bd.rewire, target = g?.point && bdReconnectTarget(g.lid, g.end, ...g.point);
  for (const [id, el] of bd.els) el.classList.toggle("drop", id === target?.id);
  const e = bdLine(bd.data, bd.line);
  if (!e || !bdEditable() || !bd.at.has(e.fromNode) || !bd.at.has(e.toNode)) return;
  const c = bdEdgeCurve(e);
  for (const [end, x, y] of [["from", c.px, c.py], ["to", c.qx, c.qy]]) {
    const label = t(end === "from" ? "始点をドラッグして移す" : "終点をドラッグして移す");
    const d = el("div", { className: "endpoint", title: label });
    Object.assign(d.style, { left: x + "px", top: y + "px" });
    d.dataset.end = end;
    bd.plane.append(d);
  }
}
function bdCancelReconnect() {
  if (!bd?.rewire) return;
  bd.rewire = null; bd.later = false; bdShow();
}

// m inside g (a group takes it along)
const bdInside = (m, g) => m.x >= g.x && m.y >= g.y && m.x + m.width <= g.x + g.width && m.y + m.height <= g.y + g.height;
// The nodes a rectangle (on the board) goes around: a note it touches, a group wholly in it (not the one it is drawn in)
const bdAround = r => [...bd.at.values()].filter(n => n.type === "group" ? bdInside(n, r)
  : n.x < r.x + r.width && r.x < n.x + n.width && n.y < r.y + r.height && r.y < n.y + n.height).map(n => n.id);

// The node selected (its corner to resize it), and the one an arrow goes from
function bdSelect(nid) {
  bd.sel = nid;
  if (bd.many.size) { bd.many = new Set(); bdEdges(); }
  bd.lasso = false;
  bd.cutting = false;
  if (bd.line != null) { bd.line = null; bdEdges(); }
  bdMarks();
  bdBars();
}
// A line selected (its words written, or taken off), as a node is
// Nodes selected together; one alone is the node selected
function bdPick(ids) {
  const s = [...new Set(ids)].filter(id => bd.at.has(id));
  bdSelect(s.length === 1 ? s[0] : null);
  if (s.length > 1) { bd.many = new Set(s); bdMarks(); bdEdges(); bdBars(); }
}
function bdPickLine(lid) {
  const again = bd.line === lid; // not drawn again: a double click's second goes to the same line
  Object.assign(bd, { sel: null, many: new Set(), lasso: false, joining: null, cutting: false, line: lid });
  bdMarks();
  if (!again) bdEdges();
  bdBars();
}
function bdMarks() {
  cmOnShow(); // a comment written now goes on the node (line) selected
  bdEndpoints();
  bd.box.classList.toggle("edit", bdOnLatest());
  bd.plane.querySelector(".handle")?.remove();
  for (const d of bd.plane.querySelectorAll(".dot")) d.remove();
  const n = bd.sel && bdEditable() && bd.at.get(bd.sel);
  if (n) for (const side of ["top", "right", "bottom", "left"]) { // drawn from: a line to another node, or a new note
    const [x, y] = bdSidePoint(n, side), d = el("div", { className: "dot " + side, title: t("ドラッグしてつなぐ") });
    Object.assign(d.style, { left: x + "px", top: y + "px" });
    d.dataset.side = side;
    bd.plane.append(d);
  }
  for (const [nid, e] of bd.els) {
    e.classList.toggle("sel", nid === bd.sel || bd.many.has(nid));
    e.classList.toggle("join", nid === bd.joining);
  }
  if (bd.sel && bdEditable()) bd.els.get(bd.sel)?.append(el("div", { className: "handle", title: t("大きさを変える") }));
}

// What a comment's node or line is, in board b (the one drawn): its kind and its first words
function bdSpot(c, b = bd?.box.isConnected && bd.art === cur?.id ? bd.data : null) {
  const short = w => (w = w.split("\n")[0].trim()).length > 24 ? w.slice(0, 24) + "…" : w;
  if (c.edge) { const e = b && bdLine(b, c.edge), w = typeof e?.label === "string" ? short(e.label) : ""; return w ? t("線「{0}」", w) : t("線"); }
  const n = b && bdNode(b, c.node), w = n ? short(n.type === "file" && !bdPicLike(n.file) ? bdTitle(n) : bdWords(n)) : "";
  if (!n) return t("ボードの要素");
  const kind = t(n.type === "group" ? "グループ" : n.type === "file" ? "ファイル" : n.type === "link" ? "リンク" : "メモ");
  return w ? t("{0}「{1}」", kind, w) : kind;
}
// A comment's node or line in sight, and selected where it can be (the latest version); false: the board drawn hasn't it
function bdFocus(c) {
  if (!bd?.box.isConnected || bd.art !== cur?.id) return false;
  const e = c.edge && bdLine(bd.data, c.edge), ns = (c.edge ? e ? [e.fromNode, e.toNode] : [] : [c.node]).map(id => bd.at.get(id)).filter(Boolean);
  if (!ns.length) return false;
  bdFitTo(ns);
  if (bdEditable()) c.edge ? bdPickLine(c.edge) : bdSelect(c.node);
  return true;
}

// A note's text (a group's label) written over it: ⌘↩ or a click elsewhere keeps it, Esc puts it back. It goes on
// the board as it was when the writing began: a version come meanwhile (with no draft) doesn't take it, and the
// draft says the other is there. added: a note just added, taken back if nothing is written in it. lid: a line's
// words instead (written in the middle of it; none: no words)
function bdWrite(nid, added, lid) {
  if (!bdEditable() || bd.writing) return;
  let box, was, set, file = false;
  if (lid !== undefined) {
    const e = bdLine(bd.data, lid), a = e && bd.at.get(e.fromNode), b = e && bd.at.get(e.toNode);
    if (!a || !b) return;
    const c = bdCurve(a, e.fromSide, b, e.toSide), mx = (c.px + 3 * c.c1x + 3 * c.c2x + c.qx) / 8, my = (c.py + 3 * c.c1y + 3 * c.c2y + c.qy) / 8;
    box = { x: mx - 120, y: my - 26, width: 240, height: 52 };
    was = typeof e.label === "string" ? e.label : "";
    set = (x, v) => { const m = bdLine(x, lid); if (m) { if (v.trim()) m.label = v; else delete m.label; } };
  } else {
    const n = bd.at.get(nid);
    file = n?.type === "file" && !bdPicLike(n.file);
    if (!n || !["text", "group"].includes(n.type) && !file) return;
    const key = n.type === "text" ? "text" : "label"; // a file's: the name on its card, none for its file's
    box = file ? { x: n.x, y: n.y + Math.max(0, n.height - 52), width: n.width, height: Math.min(52, n.height) } : n;
    was = typeof n[key] === "string" ? n[key] : "";
    set = (x, v) => { const m = bdNode(x, nid); if (!m) return; if (file && !v.trim()) delete m.label; else m[key] = file ? v.trim().replace(/\s*\n\s*/g, " ") : v; }; // a name: one line
  }
  const ta = el("textarea", { className: "write", value: was, ariaLabel: t(lid !== undefined ? "線の文字" : bd.at.get(nid)?.type === "file" ? "名前" : "メモ"), spellcheck: false });
  bdPlace(ta, box);
  bd.plane.append(ta);
  ta.focus();
  // What is written so far, in the draft this browser keeps (not on the board, where it goes as one change at the end):
  // iOS drops a page in the background without a word to it
  let timer = 0, noted = false;
  const note = () => {
    clearTimeout(timer);
    if (bd?.writing !== end) return;
    const b = structuredClone(bd.data);
    set(b, ta.value);
    noted = true;
    bdStore(bd.art, ta.value === was ? bd.draft : bdDraftOf(bd.draft, b, canon(bd.data)));
    bdBars(); // says when it can't be
  };
  const hide = () => { if (document.visibilityState === "hidden") note(); };
  document.addEventListener("visibilitychange", hide);
  // Kept on what is drawn, though another version was asked for meanwhile
  const end = keep => {
    if (bd.writing !== end) return;
    bd.writing = null;
    clearTimeout(timer);
    document.removeEventListener("visibilitychange", hide);
    ta.remove();
    if (added && !ta.value.trim()) { // nothing written in it: not left empty
      const top = bd.past.at(-1);
      if (top && !bdNode(JSON.parse(top), nid)) bdKeep(JSON.parse(bd.past.pop()));
      else bdEdit(b => { b.nodes = (b.nodes || []).filter(x => x?.id !== nid); }, true);
      bd.sel = null;
    } else if (keep && ta.value !== was) bdEdit(b => set(b, ta.value), true);
    if (noted) bdStore(bd.art, bd.draft); // put back (Esc, or as it was): what was noted goes too
    bd.later = false;
    bdShow();
    bd.box.focus({ preventScroll: true });
  };
  bd.writing = end;
  ta.addEventListener("keydown", e => {
    e.stopPropagation(); // the page's keys are for the page, not for what is written
    if (e.isComposing || e.keyCode === 229) return; // a word being converted (IME): its Esc and ↩ are its own
    const mod = e.metaKey || e.ctrlKey;
    if (e.key === "Escape") { e.preventDefault(); end(false); }
    else if (e.key === "Enter" && (mod || file)) { e.preventDefault(); end(true); } // a file's name: ↩ alone
    else if (e.key === "s" && mod) { e.preventDefault(); end(true); bdSave(); }
    else if (e.key === "Tab" && !e.shiftKey && !mod && lid === undefined && bd.at.get(nid)?.type === "text") { e.preventDefault(); end(true); if (bd.at.has(nid)) bdNext(nid); } // left empty: taken back, none after it
  });
  ta.addEventListener("input", () => { clearTimeout(timer); timer = setTimeout(note, 1000); });
  ta.addEventListener("blur", () => end(true));
}

// A note in the middle of what is seen, to write at once
function bdAdd() {
  const nid = bdNewID(), k = bd.view.k;
  const cx = (bd.box.clientWidth / 2 - bd.view.x) / k, cy = (bd.box.clientHeight / 2 - bd.view.y) / k;
  bdEdit(b => { (b.nodes ||= []).push({ id: nid, type: "text", text: "", x: Math.round(cx - 130), y: Math.round(cy - 60), width: 260, height: 120 }); });
  bdSelect(nid);
  bdWrite(nid, true);
}
// Handwriting: the editor (15-ink.js) on a new one (nid null), or on node nid's; done, its strokes are a new file
// (handwriting/<id>.ink, a file a version never changes) the node shows, placed so the strokes kept stay where
// they were: its scale the same, its box moved by how much the strokes' box moved. A new one: in the middle,
// 480 px across at most.
// done on the board it was opened on: its node as it is then (moved or resized meanwhile), or a new one when that
// node is gone or shows another file now.
async function bdInk(nid) {
  const n = nid && bdNode(bd.data, nid), art = bd.art;
  let strokes = [];
  if (n) {
    strokes = bdInkOf(bd.draft?.files?.[n.file]) || await bdInkRead(bd.art, bdVerOf(n.file), n.file);
    if (!strokes) return alert(t("この手書きを読み込めませんでした"));
  }
  const was = inkBounds(strokes);
  inkEdit(strokes, { title: t("手書き"), draft: art + "/" + (n?.file || ""), closed: () => bd?.art === art && bdBars(), done: async ss => {
    if (bd?.art !== art) { alert(t("ボードが替わったため、ここには置けません。")); return false; }
    if (bdStale.has(art)) { alert(t("別のタブでこの下書きが変わったので、このタブでは置けません。書いた線は残っています。ページを再読み込みして「続きを書く」を押してください。")); return false; }
    if (!bdEditable()) { alert(t("いまはこのボードを編集できません。最新の版で、保存が終わってから完了を押してください。")); return false; }
    const m0 = n && bdNode(bd.data, n.id), on = m0?.type === "file" && m0.file === n.file ? m0 : null;
    if (!ss.length) { if (on) bdDelete(on.id); return true; }
    const f = "handwriting/" + bdNewID() + ".ink", now = inkBounds(ss), id = on?.id || bdNewID(), k = bd.view.k;
    const s = on ? on.width / was.w : Math.min(1, 480 / Math.max(now.w, now.h));
    const x = on ? on.x + (now.x - was.x) * s : (bd.box.clientWidth / 2 - bd.view.x) / k - now.w * s / 2;
    const y = on ? on.y + (now.y - was.y) * s : (bd.box.clientHeight / 2 - bd.view.y) / k - now.h * s / 2;
    bdEdit(b => {
      const m = on ? bdNode(b, on.id) : ((b.nodes ||= []).push({ id, type: "file" }), b.nodes.at(-1));
      if (m) Object.assign(m, { file: f, x: Math.round(x), y: Math.round(y), width: Math.max(1, Math.round(now.w * s)), height: Math.max(1, Math.round(now.h * s)) });
    }, false, { [f]: inkDataURL(ss) });
    bdSelect(id);
    return true;
  } });
}
// Handwriting begun on this board and never finished (the page closed meanwhile): the node whose it is, null for a new
// one, undefined for none
function bdHand() {
  const has = f => inkHas("artitail.hand." + bd.art + "/" + f);
  const n = (bd.data.nodes || []).find(n => n?.type === "file" && typeof n.file === "string" && boardInk(n.file) && has(n.file));
  return n ? n.id : has("") ? null : undefined;
}
// Handwriting's strokes as saved (a version's file never changes: read once; the last 200 kept)
const bdInks = new Map();
function bdInkRead(art, v, f) {
  const k = art + "/" + v + "/" + f;
  if (bdInks.size >= 200 && !bdInks.has(k)) bdInks.delete(bdInks.keys().next().value);
  if (!bdInks.has(k)) bdInks.set(k, fetch(fileURL(art, v, f)).then(r => r.ok ? r.text() : null).then(x => x == null ? null : inkRead(x)).catch(() => null)
    .then(ss => { if (!ss) bdInks.delete(k); return ss; }));
  return bdInks.get(k);
}
// The strokes' picture, a copy of the one made the first time (their paths are most of what drawing a board takes)
const bdInkMade = new WeakMap();
function bdInkDrawn(ss) {
  if (!bdInkMade.has(ss)) bdInkMade.set(ss, inkPicture(ss));
  return bdInkMade.get(ss).cloneNode(true);
}
// A handwriting node's face: its strokes drawn in the text's color (own: written here, not saved yet); one of many
// points the server's picture of it (on paper), not as many paths on the board
// ponytail: a cap a file, not a board's; add one if boards of many heavy handwritings come
const BD_INK_POINTS = 5000;
function bdInkFace(f, own) {
  const box = el("div", { className: "ink" }), ss = own && bdInkOf(own), art = bd.art, v = bdVerOf(f);
  const face = x => x.reduce((n, s) => n + s.pts.length, 0) > BD_INK_POINTS ? el("img", { src: fileURL(art, v, f) + "?render", alt: "" }) : bdInkDrawn(x);
  if (ss) box.append(bdInkDrawn(ss));
  else bdInkRead(art, v, f).then(x => box.replaceChildren(x ? face(x) : el("span", { textContent: bdName(f) })));
  return box;
}
// The middle of a node's side
const bdSidePoint = (n, side) => side === "top" ? [n.x + n.width / 2, n.y] : side === "bottom" ? [n.x + n.width / 2, n.y + n.height]
  : side === "left" ? [n.x, n.y + n.height / 2] : [n.x + n.width, n.y + n.height / 2];
const bdOpposite = { top: "bottom", bottom: "top", left: "right", right: "left" };
// A line from a node's side to another node (not again, the same way)
function bdJoin(from, to, side) {
  bdEdit(b => { if (!(b.edges || []).some(x => x?.fromNode === from && x?.toNode === to)) (b.edges ||= []).push({ id: bdNewID(), fromNode: from, fromSide: side, toNode: to }); });
  bdSelect(to);
}
// A new note where a line from a node's side ended (its near side there), joined to it, being written: taken back
// with its line if nothing is written
function bdJoinNew(from, side, x, y) {
  const nid = bdNewID(), w = 260, h = 120;
  const [nx, ny] = side === "right" ? [x, y - h / 2] : side === "left" ? [x - w, y - h / 2] : side === "top" ? [x - w / 2, y - h] : [x - w / 2, y];
  bdEdit(b => {
    (b.nodes ||= []).push({ id: nid, type: "text", text: "", x: Math.round(nx), y: Math.round(ny), width: w, height: h });
    (b.edges ||= []).push({ id: bdNewID(), fromNode: from, fromSide: side, toNode: nid, toSide: bdOpposite[side] });
  });
  bdSelect(nid);
  bdWrite(nid, true);
}
// The next note from a node (Tab): to its right, joined, being written; below the ones already joined on that side
function bdNext(from) {
  const n = bd.at.get(from);
  if (!n || !bdEditable()) return;
  const right = n.x + n.width, after = (bd.data.edges || []).filter(e => e?.fromNode === from).map(e => bd.at.get(e.toNode)).filter(m => m && m.x >= right);
  bdJoinNew(from, "right", right + 80, after.length ? Math.max(...after.map(m => m.y + m.height)) + 40 + 60 : n.y + n.height / 2);
}
function bdUnjoin(lid) {
  bdEdit(b => { b.edges = (b.edges || []).filter(e => e?.id !== lid); });
  bdSelect(null);
}
function bdDelete(...ids) {
  const gone = new Set(ids);
  bdEdit(b => {
    b.nodes = (b.nodes || []).filter(n => !gone.has(n?.id));
    if (b.edges) b.edges = b.edges.filter(e => !gone.has(e?.fromNode) && !gone.has(e?.toNode));
  });
  bdSelect(null);
}

// The nodes selected again, a little lower right, with the lines between them (⌘D): the copies selected
function bdDuplicate() {
  const ids = new Set(bd.many.size ? bd.many : [bd.sel].filter(Boolean)), copy = new Map();
  if (!ids.size) return;
  bdEdit(b => {
    for (const n of [...b.nodes || []]) if (n && ids.has(n.id) && !copy.has(n.id) && isNum(n.x) && isNum(n.y)) {
      copy.set(n.id, bdNewID());
      b.nodes.push({ ...structuredClone(n), id: copy.get(n.id), x: n.x + 30, y: n.y + 30 });
    }
    for (const e of [...b.edges || []]) if (e && copy.has(e.fromNode) && copy.has(e.toNode))
      b.edges.push({ ...structuredClone(e), id: bdNewID(), fromNode: copy.get(e.fromNode), toNode: copy.get(e.toNode) });
  });
  bdPick([...copy.values()]);
}
// What is dragged (g, moved by dx, dy) snapped to another node: a side or the middle of it within 6 px (on the screen)
// of one of its own; for each way, how much more (v) and where it lines up (at)
function bdSnap(g, dx, dy) {
  const near = 6 / bd.view.k, [x0, y0, x1, y1] = g.box;
  const fit = (lo, hi, d, to) => {
    let best;
    for (const a of [lo, (lo + hi) / 2, hi]) for (const b of to) { const v = b - (a + d); if (Math.abs(v) <= near && (!best || Math.abs(v) < Math.abs(best.v))) best = { v, at: b }; }
    return best;
  };
  return { x: fit(x0, x1, dx, g.xs), y: fit(y0, y1, dy, g.ys) };
}
// A group around the nodes selected (20 out from them: a node that close is taken in too), its name being written.
// Before the first group selected (under it), else last: over a group it is in (notes are over all groups anyway)
function bdGroup() {
  const ns = [...bd.many.size ? bd.many : [bd.sel]].map(id => bd.at.get(id)).filter(Boolean), gid = bdNewID();
  if (!ns.length) return;
  const x = Math.min(...ns.map(n => n.x)) - 20, y = Math.min(...ns.map(n => n.y)) - 20;
  const w = Math.max(...ns.map(n => n.x + n.width)) + 20 - x, h = Math.max(...ns.map(n => n.y + n.height)) + 20 - y;
  const ids = new Set(ns.map(n => n.id));
  bdEdit(b => {
    const i = (b.nodes ||= []).findIndex(n => n?.type === "group" && ids.has(n.id));
    b.nodes.splice(i < 0 ? b.nodes.length : i, 0, { id: gid, type: "group", label: "", x: Math.round(x), y: Math.round(y), width: Math.round(w), height: Math.round(h) });
  });
  bdSelect(gid);
  bdWrite(gid);
}
// The nodes selected lined up (left, center, right, top, middle, bottom) or spread evenly (h, v) within what they
// cover, a group with what is in it; one in a group selected goes with it
const BOARD_ALIGN = [["left", "左揃え"], ["center", "左右中央"], ["right", "右揃え"], ["top", "上揃え"], ["middle", "上下中央"], ["bottom", "下揃え"], ["h", "横に等間隔"], ["v", "縦に等間隔"]];
function bdAlign(how) {
  bdEdit(b => {
    const ns = (b.nodes || []).filter(n => n && isNum(n.x) && isNum(n.y) && isNum(n.width) && isNum(n.height)), sel = ns.filter(n => bd.many.has(n.id));
    const top = sel.filter(n => !sel.some(g => g !== n && g.type === "group" && bdInside(n, g)));
    if (top.length < 2) return;
    const L = Math.min(...top.map(n => n.x)), R = Math.max(...top.map(n => n.x + n.width)), T = Math.min(...top.map(n => n.y)), B = Math.max(...top.map(n => n.y + n.height));
    const d = new Map();
    if (how === "h" || how === "v") {
      const [pos, len, lo, hi] = how === "h" ? ["x", "width", L, R] : ["y", "height", T, B];
      const s = [...top].sort((a, c) => a[pos] - c[pos]), gap = (hi - lo - s.reduce((t, n) => t + n[len], 0)) / (s.length - 1);
      let at = lo;
      for (const n of s) { const v = Math.round(at - n[pos]); d.set(n, how === "h" ? [v, 0] : [0, v]); at += n[len] + gap; }
    } else for (const n of top) d.set(n, { left: [L - n.x, 0], center: [Math.round((L + R - n.width) / 2 - n.x), 0], right: [R - n.width - n.x, 0],
      top: [0, T - n.y], middle: [0, Math.round((T + B - n.height) / 2 - n.y)], bottom: [0, B - n.height - n.y] }[how]);
    const moves = new Map(); // planned on where they were
    for (const [o, v] of d) for (const m of ns) if (m === o || o.type === "group" && bdInside(m, o)) moves.set(m, v);
    for (const [m, [dx, dy]] of moves) { m.x += dx; m.y += dy; }
  });
}
// The nodes selected moved by (dx, dy) (the arrow keys; a group takes what is in it), one undo step each
function bdNudge(dx, dy) {
  const ids = new Set(bd.many.size ? bd.many : [bd.sel]);
  bdEdit(b => {
    const ns = (b.nodes || []).filter(n => n && isNum(n.x) && isNum(n.y) && isNum(n.width) && isNum(n.height)), moving = new Set();
    for (const o of ns.filter(n => ids.has(n.id))) for (const m of ns) if (m === o || o.type === "group" && bdInside(m, o)) moving.add(m);
    for (const m of moving) { m.x += dx; m.y += dy; }
  });
}

// A board as sent: a new version of art over base (refused if another came since), its other files kept, with the
// pictures pasted on it (files: a draft's)
function bdForm(art, name, base, board, files) {
  const fd = new FormData();
  for (const [k, v] of [["id", art], ["entry", name], ["keep_files", "true"], ["base_version", String(base)]]) fd.append(k, v);
  fd.append("file", new Blob([canon(board) + "\n"], { type: "application/json" }), name);
  for (const [f, url] of Object.entries(bdShown(board, files))) {
    const [head, data] = url.split(","), bin = atob(data);
    fd.append("file", new Blob([Uint8Array.from(bin, ch => ch.charCodeAt(0))], { type: head.slice(5, -7) }), f);
  }
  return fd;
}
// A save sent and not answered yet, kept in this browser beside the draft (its own key: a tab of an older page,
// rewriting the draft, can't take it off) till it is: {key: its Idempotency-Key, name, text: the board sent, base:
// its base_version, over, extra: [path, version] of other versions' files sent with it}. Sent again it is the same
// request, which the server answers with the version it made, or makes once
const bdRecKey = art => bdKey(art) + ".save";
const bdRec = art => inkKept(bdRecKey(art));
// rec as it is sent: the board, its pictures (the draft's: kept there till it is answered) and the files it carries.
// Sent again (again), a file whose version was deleted since is read from another that has it, as the artifact is now
// (the save before may have made one: the same bytes, the same request); none has it: the save is let go (said), the
// draft kept
async function bdBody(art, rec, again) {
  const now = bd?.art === art ? bd : null, fd = bdForm(art, rec.name, rec.base, JSON.parse(rec.text), { ...now?.pics, ...(now ? now.draft : bdLoad(art))?.files });
  if (rec.over) fd.append("over", String(rec.over));
  for (const [f, v] of rec.extra || []) {
    let r = await reach(fileURL(art, v, f));
    if (again && r.status === 404) {
      const a = await reach("/api/artifacts/" + encodeURIComponent(art), { cache: "no-store" });
      if (!a.ok) throw new Error(await whyNot(a));
      const o = bdFrom((await a.json().catch(cut)).artifact.versions?.filter(x => x.version !== v), v, f);
      if (o) r = await reach(fileURL(art, o, f));
      if (r.status === 404) {
        if (bdRec(art)?.key === rec.key) inkStore(bdRecKey(art), null);
        throw new Error(t("{0} の入った版が削除されたので、この保存は送り直せません。下書きは残っています", f));
      }
    }
    if (!r.ok) throw new Error(t("{0} を読み込めませんでした（HTTP {1}）", f, r.status));
    fd.append("file", await r.blob().catch(cut), f);
  }
  return fd;
}
// rec sent (fd: as built; none: built again, a retry): true, the version it made settles the draft; false (409), it never
// was made; null, another send of it was answered first. Refused otherwise (410: what it made was deleted since), what to
// say is thrown. Answered (below 500), it is kept no more; no answer (408 too: its body cut short on the way), or the
// server's error (5xx): kept, to send again
async function bdSend(art, rec, fd) {
  const r = await reach("/api/artifacts", { method: "POST", headers: { "Idempotency-Key": rec.key }, body: fd || await bdBody(art, rec, true) });
  const j = r.ok ? await r.json().catch(cut) : null; // cut off: kept, too
  if (bdRec(art)?.key !== rec.key) return j && put(j.artifact), null;
  if (r.status < 500 && r.status !== 408) inkStore(bdRecKey(art), null);
  if (j) return bdSaved(art, rec, j.artifact, j.version), true;
  if (r.status === 409) return false;
  throw new Error(await whyNot(r));
}
// A save that failed, said; not heard: the draft is there still (if this browser keeps it), and 保存 sends no second one
const saveFailed = (e, kept) => alert(t("保存できませんでした：{0}", e.message) + (e.unheard && kept ? "\n" + t("下書きは残っています。つながったら、もう一度「保存」を押してください（二重には保存されません）。") : ""));
// Saved as a new version of the one it was made from (its other files kept); refused (409) if another came since,
// till the owner says to save over it (over: the latest they were told of). The comments the versions saved over
// addressed are open again, in the same write (over: the newest whose comments it keeps).
// auto: only the save sent before, as a newer version came (bdAgain)
async function bdSave(over, carry = [], auto) { // carry: files of the draft's base to send with it (over a page)
  if (!auto) bd?.writing?.(true); // what is being written goes with it
  const b = bd, d = bd?.draft, art = bd?.art;
  if (!d || bd.busy || bdStale.has(art) || !over && !bdOnLatest()) return; // over: from the dialog
  bd.busy = true;
  Object.assign(bd, { sel: null, many: new Set(), lasso: false });
  bdMarks();
  bdBars();
  let conflict = false;
  try {
    // Sent before, and no answer heard: sent again as it was, it is what the draft goes on from, or a draft still (409:
    // never made, and another came since). Done on it since: that, as a new save on it
    const rec = bdRec(art), go = () => !auto && bd === b && bd.draft ? bdSave() : undefined;
    if (!rec && d.sent && await bdLegacy(art, d)) return go();
    if (rec) {
      const got = await bdSend(art, rec);
      if (got) return go();
      conflict = got === false;
    } else if (!auto) {
      // A restored board's files the version saved over doesn't have (handwriting edited since: not kept), from it
      const vs = (cur?.id === art && cur.versions) || [], has = vs.find(v => v.version === (over || d.base))?.files || [];
      const back = d.restored ? Object.keys(bdShown(d.board, Object.fromEntries(vs.flatMap(v => v.files || []).map(f => [f, 1]))))
        .filter(f => f !== d.name && !d.files?.[f] && !has.includes(f) && !carry.includes(f)) : [];
      const n = Math.max(d.base, d.top ?? 0), base = over || d.base; // over: only the owner's (else 403: said); none when nothing is saved over
      const rec = { key: bdNewID(), name: d.name, text: canon(d.board), base, ...n < base && (!aiSt || aiSt.owner) ? { over: n } : {},
        extra: [...carry.map(f => [f, d.base]), ...back.map(f => [f, bdFrom(vs, d.restored, f)])] };
      const fd = await bdBody(art, rec);
      inkStore(bdRecKey(art), rec); // kept before it goes: the page may be closed meanwhile
      const got = await bdSend(art, rec, fd);
      if (got) return;
      conflict = got === false;
    }
  } catch (e) {
    if (auto && (bdRec(art) || b.draft?.sent)) b.asked = 0; // not heard: sent again as the next refresh comes
    else saveFailed(e, !bdUnstored.has(art)); // 410: what it made deleted since, said
  }
  if (bd !== b) return;
  bd.busy = false;
  bdShow();
  if (conflict && !auto) { fetchOne(art); bdConflict(); } // the draft line learns of the newer version; the review reads its own
  else if (!conflict && !auto) bdAgain(); // its version may have been told of while the answer was waited for
}
// A newer version came, and a save of this draft's was never answered: that one, maybe. Sent again as it was, it can
// only be answered with what it made (said then as a save, not as another's version) or refused, never make one unasked.
// Once for each newer one, when nothing is being done on the board
function bdAgain() {
  const b = bd, rec = bdRec(b.art), from = rec ? rec.base : b.draft?.sent && (b.draft.over || b.draft.base); // ponytail: sent, v0.106's
  if (!from || b.newest <= from || b.asked === b.newest || b.busy || b.writing || b.drag || b.rewire || b.link || !bdOnLatest()) return; // an older one looked at: left there
  b.asked = b.newest;
  return bdSave(0, [], true);
}
// The board sent (rec.text) is version v of m: settled, even when another board is shown now. Edited since, that goes
// on as a draft of v; what it shows again that v hasn't (handwriting taken off, then back by undo) is of the version it was made from.
function bdSaved(art, rec, m, v) {
  bdInkOwn.clear(); // the handwriting sent is the version's now (bdInks)
  const sent = JSON.parse(rec.text), current = bd?.art === art ? bd.draft : bdLoad(art);
  // the pictures sent are in the version now; one pasted since stays the draft's
  const there = [...m.versions?.find(x => x.version === v)?.files || [], ...Object.keys(bdShown(sent, current?.files))];
  const files = Object.fromEntries(Object.entries(current?.files || {}).filter(([f]) => !there.includes(f)));
  const more = current && canon(current.board) !== rec.text ? { base: v, name: rec.name, board: current.board, was: rec.text, restored: current.restored ?? current.base, ...Object.keys(files).length ? { files } : {} } : null;
  bdStore(art, more);
  if (bd?.art !== art) return;
  bd.busy = false;
  bdSeq++;
  for (const f of there) delete bd.pics?.[f]; // in the version now: not to be sent again
  Object.assign(bd, { draft: more, undone: null, past: more ? bd.past : [], next: more ? bd.next : [], saved: v });
  // The version saved is the draft as sent: drawn at once, not read again (nor one asked for before). One that came after
  // it: read as any newer one is (put → show → board); till then (offline: maybe never) drawn under the draft is the one
  // saved, not the one before it
  if (v === m.version) Object.assign(bd, { v, latest: v, newest: v, want: v, name: rec.name, read: sent });
  else if (bdOnLatest() && bd.v < v) Object.assign(bd, { v, name: rec.name, read: sent });
  put(m); // the list and the viewer
  if (parseHash().id === art && parseHash().v) location.hash = art; // saved from #id/vN: the one saved, not vN
  bdShow();
}
// ponytail: a draft v0.106 sent (sent: the board, with no key) whose answer was lost: the version after its base that is
// that board to the letter is its save (settled: true); none, a draft as any (sent let go). Saved over others' (over: the
// latest it was told of), the comments done in those are opened again, as v0.106 did once it was saved. Throws when that
// can't be told now. Delete it, and sent in bdLoad, bdKeep and bdAgain, in the release after the one that keeps keys.
async function bdLegacy(art, d) {
  const get = async u => { const r = await reach(u, { cache: "no-store" }); if (!r.ok) throw new Error(await whyNot(r)); return r; };
  let m = (await (await get("/api/artifacts/" + encodeURIComponent(art))).json().catch(cut)).artifact;
  for (const v of m.versions || []) if (v.version > (d.over || d.base) && v.entry === d.name && canon(boardRead(await (await get(fileURL(art, v.version, v.entry))).text().catch(cut))) === d.sent) {
    for (const c of d.over && m.comments || []) if (!c.by_hand && c.done_in > Math.max(d.base, d.top || 0) && c.done_in <= d.over) {
      const x = await fetch(`/api/artifacts/${encodeURIComponent(art)}/comments/${encodeURIComponent(c.id)}`,
        { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ done: false }) }).catch(() => null);
      m = (x?.ok && (await x.json().catch(() => null))?.artifact) || m;
    }
    return bdSaved(art, { name: d.name, text: d.sent }, m, v.version), true;
  }
  const now = bd?.art === art ? bd.draft : bdLoad(art);
  if (now?.sent) { delete now.sent; delete now.over; bdStore(art, now); }
  return false;
}

// Where the board can be edited, said on another version: its draft's, the latest, or none (a page: this one restored)
function bdWhere() {
  if (bd.draft) return t("下書きは v{0} にあります", bd.latest);
  const top = cur?.versions?.find(x => x.version === bd.latest);
  return top && kind(top.entry) !== "ボード" ? t("この版に戻すと編集できます") : t("最新の版（v{0}）で編集できます", bd.latest);
}

// The draft (from which version, whether another came since, its save) or the version just saved; under it, what can
// be done: to the node selected, or a note added
function bdBars() {
  const b = (text, f, cls = "", more = {}) => el("button", { type: "button", className: cls, textContent: text, onclick: f, ...more });
  const tip = text => ({ title: text, ariaLabel: text });
  const pick = (on, text, f, cls = "", more = {}) => b(text, f, [cls, on && "on"].filter(Boolean).join(" "), { ariaPressed: String(on), ...more }); // one of several: whether it is the one
  const d = bd.draft, latest = bdOnLatest(), top = [], tools = [], stale = bdStale.has(bd.art);
  if (d && latest) {
    const newer = bd.newest > (d.top ?? d.base); // newest: the latest, a page too (restored over a page: that one was there)
    top.push(el("div", { className: "what" }, el("b", { textContent: t("下書き") }),
      el("span", { className: newer ? "newer" : "", textContent: newer ? t("新しい版 v{0} が出ています", bd.newest) : t("v{0} から", d.base) })),
      el("button", { type: "button", className: "iconbtn undo", onclick: bdUndo, ...tip(t("取り消し")) }, icon("undo")),
      el("button", { type: "button", className: "iconbtn redo", onclick: bdRedo, ...tip(t("やり直す")) }, icon("redo")),
      b(t("下書きを捨てる"), () => confirm(t("下書きを捨てますか？")) && bdDiscard(), "", { disabled: bd.busy || stale }),
      b(t(bd.busy ? "保存中…" : "保存"), () => bdSave(), "go", { disabled: bd.busy || stale }));
  } else if (latest && bd.next.length) top.push(el("button", { type: "button", className: "redo", onclick: bdRedo }, icon("redo"), " " + t("やり直す"))); // undone back to the version: still there to do again
  else if (bd.saved) {
    top.push(el("span", { className: "ok", textContent: t("v{0} を保存しました", bd.saved) }),
      b(t("コメントで伝える"), () => $("#cmt").click()), b("✕", () => { bd.saved = 0; bdBars(); }, "iconbtn", tip(t("閉じる"))));
  }
  const hand = latest && !bd.busy && !$("dialog.inked") ? bdHand() : undefined;
  if (hand !== undefined) top.push(el("div", { className: "draft-warning", role: "status" },
    el("span", { textContent: t("書きかけの手書きがあります") }), b(t("続きを書く"), () => bdInk(hand))));
  if (stale) top.push(el("div", { className: "draft-warning", role: "status" },
    el("span", { textContent: t("別のタブでこの下書きが変わりました。このタブでは編集できません。") }), b(t("再読み込み"), () => location.reload())));
  if (bdUnstored.has(bd.art)) top.push(el("div", { className: "draft-warning", role: "status" },
    el("span", { textContent: t("このブラウザに下書きの変更を保存できていません。ページを閉じると、編集内容が失われたり、古い下書きが戻る場合があります。") +
      (bd.draft?.files ? t("貼った画像で容量が足りないのかもしれません。保存すると空きます。") : "") }),
    b(t("端末保存を再試行"), bdRetryStorage)));
  const n = bd.sel && bd.at.get(bd.sel), many = [...bd.many].map(id => bd.at.get(id)).filter(Boolean), line = bdLine(bd.data, bd.line);
  const colors = (ns, list = "nodes") => { // one color (なし: none) for them all (nodes, or a line); on: the one they all have
    const now = ns.every(m => m.color === ns[0].color) ? ns[0].color : undefined, ids = new Set(ns.map(m => m.id));
    const color = c => bdEdit(x => { for (const m of x[list] || []) if (m && ids.has(m.id)) { if (c) m.color = c; else delete m.color; } });
    return el("span", { className: "colors", role: "group", ariaLabel: t("色") },
      pick(now == null && ns.every(m => m.color == null), t("なし"), () => color("")),
      ...Object.entries(BOARD_PRESETS).map(([c, hex], i) => {
        const s = pick(now === c, "", () => color(c), "sw", tip(t(BOARD_NAMES[i])));
        s.style.setProperty("--sw", hex);
        return s;
      }));
  };
  if (!latest) tools.push(el("span", { textContent: bdWhere() }),
    ...!d && bd.v === bd.want ? [b(t("この版に戻す"), bdRestore)] : []);
  else if (bd.busy || stale) tools.push(...bd.busy ? [el("span", { textContent: t("保存中…") })] : []);
  else if (bd.joining) tools.push(el("span", { textContent: t("つなぐ先をクリック") }), b(t("やめる"), () => { bd.joining = null; bdMarks(); bdBars(); }));
  else if (bd.cutting) tools.push(el("span", { textContent: t("外す線をクリック") }), b(t("やめる"), () => { bd.cutting = false; bdBars(); }));
  else if (bd.lasso) tools.push(el("span", { textContent: t("囲むところをドラッグ") }), b(t("やめる"), () => { bd.lasso = false; bdBars(); }));
  else if (many.length) tools.push(b("✕", () => bdSelect(null), "iconbtn", tip(t("選択をやめる"))), el("span", { textContent: t("{0} 個", many.length) }),
    colors(many), b(t("複製"), bdDuplicate, "", tip(t("複製（⌘D）"))), b(t("グループにする"), bdGroup, "", tip(t("グループにする（⌘G）"))),
    el("select", { className: "align", ariaLabel: t("整列"), onchange: e => { const v = e.target.value; e.target.value = ""; bdAlign(v); } },
      el("option", { value: "", textContent: t("整列"), disabled: true, selected: true }), ...BOARD_ALIGN.map(([v, name]) => el("option", { value: v, textContent: t(name) }))),
    b(t("削除"), () => bdDelete(...many.map(m => m.id)), "danger"));
  else if (line) {
    // Its ends: no arrow, one (at the end it goes to), both; or the other way round
    const ends = (from, to) => bdEdit(x => { const m = bdLine(x, bd.line); if (!m) return; if (from === "arrow") m.fromEnd = from; else delete m.fromEnd; if (to === "none") m.toEnd = to; else delete m.toEnd; });
    const both = line.fromEnd === "arrow", none = !both && line.toEnd === "none";
    // the other way round: the nodes at its ends swapped (its arrow then at the other one)
    const turn = () => bdEdit(x => { const m = bdLine(x, bd.line); if (!m) return; [m.fromNode, m.toNode, m.fromSide, m.toSide] = [m.toNode, m.fromNode, m.toSide, m.fromSide];
      for (const k of ["fromSide", "toSide"]) if (m[k] === undefined) delete m[k]; });
    tools.push(b("✕", () => bdSelect(null), "iconbtn", tip(t("選択をやめる"))),
      el("span", { textContent: t("両端をドラッグして移動") }),
      b(t("文字"), () => bdWrite(null, false, bd.line)),
      el("span", { className: "colors", role: "group", ariaLabel: t("矢印") },
        pick(none, "—", () => ends("none", "none"), "", tip(t("矢印なし"))),
        pick(!none && !both, "→", () => ends("none", "arrow"), "", tip(t("片方に矢印"))),
        pick(both, "↔", () => ends("arrow", "arrow"), "", tip(t("両方に矢印")))),
      ...!none && !both ? [b("⇄", turn, "", tip(t("向きを逆に")))] : [],
      colors([line], "edges"), b(t("外す"), () => bdUnjoin(bd.line), "danger"));
  }
  else if (n) {
    tools.push(b("✕", () => bdSelect(null), "iconbtn", tip(t("選択をやめる"))));
    if (n.type === "text" || n.type === "group") tools.push(b(t("書く"), () => bdWrite(n.id)));
    if (n.type === "file" && !bdPicLike(n.file)) tools.push(b(t("名前"), () => bdWrite(n.id)));
    if (n.type === "file" && boardInk(n.file)) tools.push(b(t("手書きを編集"), () => bdInk(n.id)));
    const u = n.type === "link" ? httpURL(n.url) : bdFileURL(n);
    if (u) tools.push(el("a", { className: "btn", href: u, target: "_blank", rel: "noopener noreferrer", textContent: t("開く") }));
    tools.push(colors([n]));
    tools.push(b(t("つなぐ"), () => { bd.joining = n.id; bd.sel = null; bdMarks(); bdBars(); }));
    tools.push(b(t("複製"), bdDuplicate, "", tip(t("複製（⌘D）"))));
    if ((bd.data.edges || []).some(e => e && (e.fromNode === n.id || e.toNode === n.id))) // which one: clicked on the board
      tools.push(b(t("線を外す"), () => { bd.cutting = true; bdBars(); }));
    tools.push(b(t("削除"), () => bdDelete(n.id), "danger"));
  } else tools.push(b(t("囲む"), () => { bd.lasso = true; bdBars(); }, "", tip(t("囲んで選ぶ（Shift＋ドラッグでも）"))),
    b(t("手書き"), () => bdInk(null)),
    el("button", { type: "button", className: "go", onclick: bdAdd }, icon("add"), t("メモを追加")));
  // Put in again only when what they show changes: a menu open stays open, and a click that ends the writing of a
  // note (its blur redraws) still lands on what it was pressed on
  const k1 = JSON.stringify([hand === undefined ? 0 : [hand], stale, bdUnstored.has(bd.art), d && latest && [d.base, bd.latest, bd.newest, !!bd.busy, !!d.files], !d && latest && bd.next.length > 0, bd.saved]);
  const k2 = JSON.stringify([latest || [!!d, bd.latest, bd.v === bd.want], !!bd.busy, stale, bd.joining, !!bd.cutting, !!bd.lasso, many.map(m => [m.id, m.color]), line && [line.id, line.fromEnd, line.toEnd, line.color], n && [n.id, n.type, n.color, n.type === "link" ? httpURL(n.url) : bdFileURL(n)],
    n && (bd.data.edges || []).some(e => e && (e.fromNode === n.id || e.toNode === n.id))]);
  if (k1 !== bd.k1) { bd.k1 = k1; bd.top.replaceChildren(...top); bd.top.hidden = !top.length; }
  const told = bd.busy ? t("保存中…") : bd.saved ? t("v{0} を保存しました", bd.saved) : "";
  if (told !== (bd.told || "")) { bd.told = told; if (told) tell(told); }
  const undo = bd.top.querySelector(".undo"); // set in place: the first edit doesn't put the bar in again
  if (undo) undo.disabled = !bd.past.length || !!bd.busy;
  const redo = bd.top.querySelector(".redo");
  if (redo) redo.disabled = !bd.next.length || !!bd.busy;
  if (k2 !== bd.k2) { bd.k2 = k2; bd.tools.replaceChildren(...tools); }
}

// Keys while a board is shown (not while writing anywhere, nor over a dialog, nor one taken already: the Esc that
// closed a dialog, onEsc): + − 0 zoom (⇧1 all, ⇧2 the nodes selected), Delete deletes the node (nodes) selected, ↩
// writes it, Esc lets it go, the arrows move it (⇧: 10), ⌘Z undoes (⌘⇧Z, ⌘Y: again), ⌘S saves, ⌘D duplicates, ⌘G
// groups, ⌘A selects all, Tab adds the next note (as it does while one is written)
addEventListener("keydown", e => {
  if (!bd?.box.isConnected || e.defaultPrevented || e.altKey || $("dialog[open]:modal") || /^(INPUT|SELECT|TEXTAREA)$/.test(document.activeElement?.tagName)) return;
  if (bd.rewire) { e.preventDefault(); if (e.key === "Escape") bdCancelReconnect(); return; }
  if (bd.drag?.moved) return void e.preventDefault(); // one under the finger: saved, undone or deleted now, it would be drawn where it was
  const mid = [bd.box.clientWidth / 2, bd.box.clientHeight / 2], mod = e.metaKey || e.ctrlKey;
  const at = document.activeElement, here = bdIdle(at); // not a button elsewhere (AI に聞く)
  if (bd.search.panel.contains(at)) return; // search buttons keep their normal keyboard behavior
  const del = here && bdEditable() && (bd.line != null ? () => bdUnjoin(bd.line) : bd.many.size ? () => bdDelete(...bd.many) : bd.sel && (() => bdDelete(bd.sel)));
  const sel = here && bdEditable() && (bd.sel || bd.many.size), step = e.shiftKey ? 10 : 1;
  const f = mod ? { z: e.shiftKey ? bd.next.length && bdRedo : bd.past.length && bdUndo, y: bd.next.length && bdRedo, s: bd.draft && bdOnLatest() && (() => bdSave()),
      f: here && bdFindOpen, d: sel && bdDuplicate, g: sel && bdGroup, a: here && bdEditable() && bd.at.size && (() => bdPick([...bd.at.keys()])) }[e.key.toLowerCase()]
    : e.shiftKey && e.code === "Digit1" ? bdFit
    : e.shiftKey && e.code === "Digit2" ? (bd.sel || bd.many.size) && (() => bdFitTo([...bd.many.size ? bd.many : [bd.sel]].map(id => bd.at.get(id)).filter(Boolean)))
    : {
      ArrowLeft: sel && (() => bdNudge(-step, 0)), ArrowRight: sel && (() => bdNudge(step, 0)), ArrowUp: sel && (() => bdNudge(0, -step)), ArrowDown: sel && (() => bdNudge(0, step)),
      "+": () => bdZoom(...mid, 1.25), "=": () => bdZoom(...mid, 1.25), "-": () => bdZoom(...mid, 1 / 1.25), "0": bdFit,
      Escape: (bd.sel || bd.many.size || bd.lasso || bd.joining || bd.line != null || bd.cutting) && (() => { bd.joining = null; bdSelect(null); }),
      Delete: del, Backspace: del,
      Tab: !e.shiftKey && (at === document.body || at === bd.box) && bdEditable() && bd.sel && (() => bdNext(bd.sel)), // not on a button: Tab goes on to the next
      Enter: here && !/^(BUTTON|A)$/.test(at?.tagName) && (bd.line != null ? () => bdWrite(null, false, bd.line) : bd.sel && (() => bdWrite(bd.sel))), // a button's ↩ is its own
    }[e.key];
  if (f) { e.preventDefault(); f(); }
});
// Text pasted on a board (nothing being written, no dialog): a note of it in the middle of what is seen; one web
// address alone, a link to it; a picture, a file node of it (bdPaste)
addEventListener("paste", e => {
  const at = document.activeElement;
  if (!bd?.box.isConnected || bd.writing || !bdEditable() || $("dialog[open]:modal") || bd.search.panel.contains(at) || !bdIdle(at) || /^(INPUT|SELECT|TEXTAREA)$/.test(at?.tagName)) return;
  const pic = [...e.clipboardData?.files || []].find(f => f.type.startsWith("image/"));
  if (pic) { e.preventDefault(); return void bdPaste(pic); }
  const s = e.clipboardData?.getData("text/plain")?.trim(), u = s && !/\s/.test(s) && httpURL(s);
  if (!s) return;
  e.preventDefault();
  const nid = bdNewID(), k = bd.view.k, cx = (bd.box.clientWidth / 2 - bd.view.x) / k, cy = (bd.box.clientHeight / 2 - bd.view.y) / k;
  bdEdit(b => { (b.nodes ||= []).push({ id: nid, ...u ? { type: "link", url: u } : { type: "text", text: s }, x: Math.round(cx - 130), y: Math.round(cy - 60), width: 260, height: 120 }); });
  bdSelect(nid);
});
// Pictures dropped on a board being edited: each one pasted where it was dropped (a little apart). Anything else
// dropped, or a drop beside the board, is added as files are (10-add.js); dropped on the board, where (bdDropAt, on
// the board) for the dialog's このボードに置く.
let bdDropAt = null;
function bdDrop(e) {
  const files = [...e.dataTransfer.files], r = bd?.box.getBoundingClientRect();
  bdDropAt = null;
  if (!bd?.box.isConnected || !bdOnLatest() || !files.length) return false;
  const x = e.clientX - r.left, y = e.clientY - r.top;
  if (x < 0 || y < 0 || x > r.width || y > r.height) return false;
  if (files.some(f => !f.type.startsWith("image/"))) {
    bdDropAt = [(x - bd.view.x) / bd.view.k, (y - bd.view.y) / bd.view.k];
    return false;
  }
  files.forEach((f, i) => bdPaste(f, [x + i * 24, y + i * 24]));
  return true;
}
// このボードに置く: offered for files dropped on board id, shown and editable on the latest version (a draft made from it),
// none in a folder (one folder dropped: ask leaves it out by its title)
const bdCanPut = (list, id) => !!bdDropAt && !!bd?.box.isConnected && bd.art === id && bdEditable() && !bdUnderPage() &&
  bd.dataV === bd.latest && !bdRec(id) && list.every(x => !x.name.includes("/"));
// The board with the files put on it, sent at once with its draft (pictures too): each file in files/<id>/ (one of the
// same name never replaces another), a file node where they were dropped (a little apart)
function bdPutForm(list) {
  bd.writing?.(true); // a note being written goes with it
  const d = bd.draft, board = structuredClone(bd.data), [x, y] = bdDropAt, ids = [], sent = [];
  for (const [i, { file, name }] of list.entries()) {
    // ", \ and control characters: sent otherwise (escaped, or a folder), the node would miss its file
    const id = bdNewID(), f = "files/" + id + "/" + name.normalize("NFC").replace(/["\\\x00-\x1f\x7f]/g, "_");
    const [w, h] = /\.pdf$/i.test(f) ? [220, 300] : kind(f) === "動画" ? [320, 230] : [260, 120]; // its card: a PDF's cover is tall
    (board.nodes ||= []).push({ id, type: "file", file: f, x: Math.round(x - w / 2 + i * 24), y: Math.round(y - h / 2 + i * 24), width: w, height: h });
    ids.push(id);
    sent.push([file, f]);
  }
  const fd = bdForm(bd.art, d?.name ?? bd.name, bd.dataV, board, d?.files);
  for (const [file, f] of sent) fd.append("file", file, f);
  return { fd, board, ids, files: d?.files, name: d?.name ?? bd.name, was: JSON.stringify(bd.data) };
}
// A put whose dialog was closed once it was sent: the board still as sent (not edited since), so its draft may go
const bdPutUnchanged = (art, p) => bd?.art === art && JSON.stringify(bd.data) === p.was;
// Put: version v of m is the board as sent, its draft in it (the dialog kept it from changing meanwhile)
function bdPutDone(art, { artifact: m, version: v }, p) {
  bdStore(art, null);
  if (bd?.art !== art) return put(m);
  bdSeq++; // drawn at once, not read again; one that came after it is read as any newer one is
  for (const f in p.files || {}) delete bd.pics?.[f];
  if (parseHash().id === art && parseHash().v) location.hash = art; // put from #id/vN (the latest): the one saved, not vN
  Object.assign(bd, { draft: null, undone: null, past: [], next: [], saved: v }, v === m.version && { name: p.name, v, latest: v, newest: v, want: v, read: p.board });
  put(m); // the list and the viewer
  bdShow();
  bdPick(p.ids);
}
const dataURL = b => new Promise((ok, no) => Object.assign(new FileReader(), { onload: e => ok(e.target.result), onerror: no }).readAsDataURL(b));
// A picture made smaller, drawn anew: tries are [longest side, quality], each in turn till its data: URL has most
// characters or fewer. WebP where webp and the browser makes it, else JPEG, on white. url "": not a picture this browser
// reads; big: too much at every try.
async function shrunkPic(file, tries, most, webp) {
  let url = "", img;
  try {
    img = await createImageBitmap(file);
    for (const [max, q] of tries) {
      const k = Math.min(1, max / Math.max(img.width, img.height));
      const c = Object.assign(document.createElement("canvas"), { width: Math.round(img.width * k), height: Math.round(img.height * k) });
      const g = c.getContext("2d");
      const blob = type => new Promise(r => c.toBlob(r, type, q));
      g.drawImage(img, 0, 0, c.width, c.height);
      let b = webp ? await blob("image/webp") : null;
      if (b?.type !== "image/webp") { g.globalCompositeOperation = "destination-over"; g.fillStyle = "#fff"; g.fillRect(0, 0, c.width, c.height); b = await blob("image/jpeg"); }
      url = await dataURL(b);
      if (url.length <= most) break;
    }
  } catch { url = ""; }
  if (!bdPicURL(url)) return { url: "" };
  return url.length > most ? { url: "", big: true } : { url, w: img.width, h: img.height };
}
// A picture pasted: made 1600 px across at most (WebP, or JPEG where the browser can't make WebP) so the draft
// stays small enough for this browser's storage, put in the middle of what is seen (or at, where it was dropped),
// 480 across at most, selected. It goes in images/ with the board when saved.
async function bdPaste(file, at) {
  const art = bd.art;
  // ponytail: a picture's data: URL in the draft in localStorage (about 5M characters for this site): 1.5M at most,
  // so two or three fit (one or two in Safari, which counts two bytes a character once the board has Japanese in it); IndexedDB if more are wanted before a save. A detailed photo made JPEG (Safari makes no
  // WebP) can be more at 1600 px: once more, smaller
  // A GIF as it is, to keep moving; one too large for that is said to be a still
  const gif = file.type === "image/gif", whole = gif && file.size <= 1.1e6 && await createImageBitmap(file).then(async i => ({ url: await dataURL(file), w: i.width, h: i.height })).catch(() => null);
  const { url, w, h, big } = whole || await shrunkPic(file, [[1600, 0.85], [1100, 0.75]], 1.5e6, true);
  if (big) return alert(t("画像が大きすぎます"));
  if (!url) return alert(t("この画像は貼り付けられません"));
  if (gif && !whole) alert(t("この GIF は大きいので、動かない画像にして置きます。"));
  // a save (and the review of its conflict), a drag or a line being joined goes on first (drawing the picture would
  // end it, or change the draft under the review); a note being written is kept
  while (bd?.art === art && (bd.busy || bd.drag || bd.rewire || bd.link || $("dialog[open]:modal"))) await new Promise(r => setTimeout(r, 100));
  if (bd?.art !== art || !bd.box.isConnected) return; // another board meanwhile, or the page (its draft thrown away)
  bd.writing?.(true);
  if (!bdOnLatest()) return alert(bdWhere()); // an older version shown meanwhile
  if (!bdEditable()) return alert(t("この画像は貼り付けられません"));
  const nid = bdNewID(), f = "images/" + nid + (whole ? ".gif" : url.startsWith("data:image/webp") ? ".webp" : ".jpg"), s = Math.min(1, 480 / Math.max(w, h));
  const [px, py] = at || [bd.box.clientWidth / 2, bd.box.clientHeight / 2], k = bd.view.k, cx = (px - bd.view.x) / k, cy = (py - bd.view.y) / k;
  bdEdit(b => { (b.nodes ||= []).push({ id: nid, type: "file", file: f, x: Math.round(cx - w * s / 2), y: Math.round(cy - h * s / 2), width: Math.max(1, Math.round(w * s)), height: Math.max(1, Math.round(h * s)) }); }, false, { [f]: url });
  bdSelect(nid);
}

// Leaving (reload, closed, another artifact) with a note being written: kept in the draft
for (const ev of ["pagehide", "hashchange"]) addEventListener(ev, () => bd?.writing?.(true));
