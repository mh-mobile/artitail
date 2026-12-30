// ==== List: projects, devices, search, tags, rows ====
// The server narrows the list (GET /api/artifacts?limit=, list.go) and sends it 50 at a time: all is what's read of it,
// newest first, more read as the list's end comes in sight (next: where the next page starts). facets: what the
// pickers offer, counted over every artifact of the status shown.
const PAGE = 50;
let listShown = ""; // the list whose rows are shown: its filters, as asked (any case: apply spells the project as the server does)
let loadSeq = 0, all = [], sugs = [], next = "", total = 0, facets = null;
let listCtl = new AbortController(); // the reads of the list (load) and its pages (more) under way: a newer read stops them
const picked = new Set();
// Project filter: "" all, NONE no project (a name can't hold a newline), else that project. Device filter: "" all, else
// the device that first published it (a row's device). Both remembered on this device.
// where: the place shown. An artifact is in one: the inbox (一覧), those kept to come back to (ストック) or the done ones (完了)
const NONE = "\n";
let proj = "", dev = "", where = "inbox", loaded = false;
try { proj = localStorage.getItem("artitail.project") || ""; dev = localStorage.getItem("artitail.device") || ""; } catch {}
function setProj(p) { proj = p; try { localStorage.setItem("artitail.project", p); } catch {} load(true); }
function setDev(d) { dev = d; try { localStorage.setItem("artitail.device", d); } catch {} load(true); }
const placeOf = a => a.done ? "done" : a.kept ? "kept" : "inbox";
for (const w of ["inbox", "kept", "done"]) $("#p-" + w).addEventListener("click", () => { where = w; $("#items").scrollTop = 0; load(true); });
// "tailscale_archifact" → TA, "sharp-vision" → SV, "artitail" → AR, "図解" → 図
function projBadge(p) {
  const w = p.split(/[-_.\s]+/).filter(Boolean);
  const t = w.length > 1 ? [...w[0]][0] + [...w[1]][0] : [...p].slice(0, /^[\x21-\x7e]/.test(p) ? 2 : 1).join("");
  let h = 0;
  for (const c of p.toLowerCase()) h = (h * 31 + c.codePointAt(0)) % 360;
  const b = el("span", { className: "proj", textContent: t.toUpperCase(), title: p });
  b.style.setProperty("--h", h);
  b.setAttribute("aria-hidden", "true");
  return b;
}
// As the server compares what is searched (store.Fold): any case, a full-width space as any other
const folded = s => s.toLowerCase().replace(/\s+/g, " ").trim();
// Names differing only in case are one project, as the server finds them (?project=)
const inProj = a => !proj || (proj === NONE ? !a.project : (a.project || "").toLowerCase() === proj.toLowerCase());
const inDev = a => !dev || a.device === dev;
// After an upload or a move, keep the artifact in sight: switch to its project, device and status if the filters hide
// it, and drop the tags and the search that would (a search only as its fields are: a hit in its files is lost)
const follow = a => {
  const r = a && brief(a);
  if (!r) return;
  if ([...picked].some(tag => !(r.tags || []).includes(tag))) picked.clear();
  const raw = folded($("#q").value), by = raw[0], q = raw.replace(/^[#@] ?/, ""); // as list.go's matches
  const fields = by === "#" ? r.tags || [] : by === "@" ? [r.device] : [r.title, r.description, ...(r.tags || []), kind(r.entry), EN[kind(r.entry)], r.project, r.entry];
  if (q && !fields.some(f => folded(f || "").includes(q))) $("#q").value = "";
  if (!inDev(r)) { dev = r.device || ""; try { localStorage.setItem("artitail.device", dev); } catch {} }
  if (!inProj(r)) { proj = r.project || NONE; try { localStorage.setItem("artitail.project", proj); } catch {} }
  if (where !== "inbox" || !$("#q").value.trim()) where = placeOf(r); // a search in the inbox finds all three
  load(true);
};
// A menu opens under its button (fixed: the popover is in the top layer, outside the list's layout)
for (const [btn, pop] of [["#proj", "#projm"], ["#dev", "#devm"]]) $(pop).addEventListener("beforetoggle", e => {
  if (e.newState !== "open") return;
  const b = $(btn).getBoundingClientRect();
  Object.assign($(pop).style, { left: b.left + "px", top: b.bottom + 4 + "px", minWidth: b.width + "px" });
});
// A filter menu (project, device): the button shows the choice cur with its count; the menu "" (all) and keys, with
// their counts (n; "" counts every one of the status shown), and set picks one
function menu(btn, pop, cur, keys, n, badge, label, set) {
  const count = k => k ? n.get(k) || 0 : facets?.all || 0;
  pop.replaceChildren(...["", ...keys].map(k => {
    const b = el("button", { type: "button", onclick: () => { pop.hidePopover(); set(k); } },
      badge(k), el("span", { textContent: label(k) }), el("span", { className: "n", textContent: count(k) }));
    b.setAttribute("aria-pressed", String(k === cur));
    if (k === cur) b.setAttribute("aria-current", "true");
    return b;
  }));
  btn.replaceChildren(badge(cur), el("span", { className: "pl", textContent: t("{0}（{1}）", label(cur), count(cur)) }), icon("down"));
}
function clearTags() { picked.clear(); load(true); }
function pickTag(t) { picked.add(t); $("#q").value = ""; load(true); }
function pickSug([t, , by]) { if (by === "@") { $("#q").value = ""; setDev(t); } else pickTag(t); }
// A project's name as the server spells it (a person's spelling, not a bot's): the filter, the rows and the pickers say it one way
let spell = new Map();
const spelled = p => spell.get(p.toLowerCase()) ?? p;
// The search typed: the suggestions at once, the rows once typing pauses
// (not while a word is still being converted: once it is, compositionend)
let typeTimer = 0;
function typed(e) { apply(); clearTimeout(typeTimer); if (!e?.isComposing) typeTimer = setTimeout(() => load(true), 300); }
// Shows what's read: the pickers, the suggestions and the rows (nothing is asked of the server here)
function apply() {
  const raw = folded($("#q").value);
  // "#foo" looks for tags only, "@foo" for the device that first published it
  const by = /^[#@]/.test(raw) ? raw[0] : "", q = raw.replace(/^[#@] ?/, "");
  const f = facets || { all: 0, projects: [], no_project: 0, devices: [], tags: [], open: 0, done: 0, kept: 0 };
  spell = new Map(f.projects.map(x => [x.name.toLowerCase(), x.name]));
  if (proj && proj !== NONE) proj = spelled(proj);
  const pn = new Map([...f.projects.map(x => [x.name, x.n]), [NONE, f.no_project]]), dn = new Map(f.devices.map(x => [x.name, x.n]));
  const names = f.projects.map(x => x.name);
  if (proj && proj !== NONE && !pn.has(proj)) names.push(proj); // picked, with none of this status: still shown, as 0
  $("#proj").hidden = !names.length && !proj && !f.no_project;
  const allBadge = () => el("span", { className: "proj blank" }, icon("all"));
  menu($("#proj"), $("#projm"), proj, [...names, NONE], pn, p => p === NONE ? el("span", { className: "proj none" }) : p ? projBadge(p) : allBadge(),
    p => p === NONE ? t("プロジェクトなし") : p || t("すべてのプロジェクト"), setProj);
  // Under it, the devices: only with two or more to pick from (all from one Mac: nothing to narrow)
  const devs = f.devices.map(x => x.name);
  if (dev && !dn.has(dev)) devs.push(dev);
  $("#dev").hidden = devs.length < 2 && !dev;
  menu($("#dev"), $("#devm"), dev, devs, dn, d => d ? projBadge(d) : allBadge(), d => d ? "@" + d : t("すべての端末"), setDev); // "@": as the search picks one
  // The three places, once anything is out of the inbox
  $("#places").hidden = !f.done && !f.kept && where === "inbox";
  for (const [w, name, n] of [["inbox", "一覧", f.open - f.kept], ["kept", "ストック", f.kept], ["done", "完了", f.done]]) {
    const fresh = w === "kept" && f.kept_unread || 0, b = $("#p-" + w);
    b.setAttribute("aria-pressed", String(w === where));
    refill(b, [n, fresh], () => [el("span", { textContent: t(name) }), el("span", { className: "n", textContent: n }),
      ...(fresh ? [el("span", { className: "unread", role: "img", ariaLabel: t("未読 {0}", fresh), title: t("未読 {0}", fresh) })] : [])]);
  }
  items = all;
  // Suggestions: tags, or with "@" the devices (picking one sets the device picker)
  const m = new Map((by === "@" ? f.devices : f.tags).map(x => [x.name, x.n]));
  sugs = raw ? [...m.keys()].filter(k => (by === "@" ? k !== dev : !picked.has(k)) && folded(k).includes(q))
    .map(k => [k, m.get(k), by === "@" ? "@" : "#"]) : [];
  $("#tags").hidden = !picked.size;
  $("#tags").replaceChildren(...[...picked].map(tag => {
    const b = el("button", { onclick: () => { picked.delete(tag); load(true); } }, el("span", { textContent: "#" + tag }), el("b", { textContent: "×" }));
    b.setAttribute("aria-label", t("#{0} の絞り込みを解除", tag));
    return b;
  }));
  render(); show();
}
// Words in the artifacts' text (pages, Markdown, code, subtitles) the server found for the search hitQ: shown under
// their rows while that's still what's typed
let hits = new Map(), hitQ = "", partial = false; // partial: not all the files were read for it
// The list's page for these filters: from its start (after ""), limit rows
function listURL(after, limit) {
  const p = new URLSearchParams({ limit });
  p.set("status", where);
  if (proj) p.set("project", proj);
  if (dev) p.set("device", dev);
  for (const tag of picked) p.append("tag", tag);
  if ($("#q").value.trim()) p.set("q", $("#q").value.trim());
  if (after) p.set("after", after);
  return "/api/artifacts?" + p;
}
// The words found, the query marked (as text: the artifact's words never become markup here)
function hitLine(h, q) {
  const parts = h.text.split(new RegExp("(" + q.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + ")", "i"));
  return el("div", { className: "hit", title: h.file }, ...parts.map((s, i) => i % 2 ? el("mark", { textContent: s }) : s));
}
// Reads the list again: from its start, as far as it was read (fresh: the filters changed, its first page. true: not
// the event of a click that calls this)
async function load(fresh) {
  const seq = ++loadSeq, q = $("#q").value.trim();
  listCtl.abort();
  const { signal } = listCtl = new AbortController();
  const list = listURL("", PAGE).toLowerCase();
  let why = "";
  try {
    const r = await fetch(listURL("", fresh === true ? PAGE : Math.min(200, Math.max(PAGE, all.length))), { signal });
    if (!r.ok) throw new Error(why = t("一覧を読み込めませんでした：") + await whyNot(r));
    const j = await r.json();
    if (seq !== loadSeq) return; // a newer refresh started; its result wins
    listed = seq;
    filesURL = j.files_url; all = j.artifacts.map(readHere); next = j.next || ""; total = j.total; facets = j.facets;
    hits = new Map(Object.entries(j.hits || {})); hitQ = folded(q); partial = !!j.partial;
    loaded = true; $("#ver-app").textContent = j.version || ""; newVersion(j.version);
    kindColors = j.colors || {}; paintKinds();
    if (all.some(x => x.id === gone)) gone = ""; // back (a backup read in): it opens again
    for (const k of failedLeads) leads.delete(k); // thumbnails that failed get another try
    failedLeads.clear();
    const open = parseHash().id;
    if (open && gone !== open) fetchOne(open); // the one open as it is now (or deleted elsewhere)
    if (aiSt === false) aiStatus(); // the first try failed: until then no comments, AI に聞く or share links
    offline("list");
  } catch {
    if (seq !== loadSeq) return;
    // Keep showing what we had; no answer: the usual cause is Tailscale being off on this device.
    offline("list", why || unreached());
    return;
  }
  apply();
  // Another list (a place, a filter, a search): from its newest, not from as far down as the one before was. On a phone
  // the list is hidden under the artifact open, and what is hidden doesn't scroll: shown for that, before anything is drawn
  if (list === listShown) return;
  listShown = list;
  $("#list").style.display = "flex"; $("#items").scrollTop = 0; $("#list").style.display = "";
}
// The next page, once the list's end comes in sight (listed: the read whose rows are shown. One under way: its rows
// first, then their next page)
let reading = false, listed = 0;
async function more() {
  if (!next || reading || listed !== loadSeq) return;
  reading = true;
  const seq = loadSeq;
  const r = await fetch(listURL(next, PAGE), { signal: listCtl.signal }).catch(() => null);
  const j = r?.ok ? await r.json().catch(() => null) : null;
  reading = false;
  if (seq !== loadSeq) return; // read anew meanwhile (this stopped): its own end asks for its next page
  if (!j) return void setTimeout(reobserve, 5000); // failed: asked again while the end is in sight (its observer says nothing more)
  const have = new Set(all.map(a => a.id));
  all = all.concat(j.artifacts.filter(a => !have.has(a.id)).map(readHere));
  next = j.next || "";
  for (const [k, v] of Object.entries(j.hits || {})) hits.set(k, v);
  partial ||= !!j.partial;
  apply();
}
const ends = new IntersectionObserver(es => { if (es.some(e => e.isIntersecting)) more(); }, { rootMargin: "400px" });
const reobserve = () => { ends.disconnect(); if (next) ends.observe($("#items").lastElementChild); }; // the row 読み込み中…
// While the banner shows, the list is read again every 5 s and when the device says it is online, until that works:
// the 30 s refresh runs only with an artifact open, and coming back to the app reads it only once
let retry = 0;
// A page left open across an upgrade runs the old script: the server's build it came with (ui.go puts it in), and
// another in an answer offers a reload (not in the app's web view, which the app loads again itself)
const pageVer = document.documentElement.dataset.build;
function newVersion(v) {
  $("#newver").hidden = !v || v === pageVer || document.body.classList.contains("embed");
}
$("#newver button").addEventListener("click", () => location.reload());
// Why the list, or the artifact open (one), couldn't be read (none: it was): the banner says it, the list's first.
// The list is asked for again every 5 s, which asks for the one open too; the one alone with the page's refresh (05-keys.js)
const unread = { list: "", one: "" }, unreached = () => t("サーバーに接続できません。Tailscale の接続を確認してください。");
function offline(what, why = "") {
  unread[what] = why;
  const s = unread.list || unread.one, at = $("#offline span");
  if (at.textContent !== s) at.textContent = s; // read aloud once
  $("#offline").hidden = !s;
  clearTimeout(retry);
  if (unread.list) retry = setTimeout(load, 5000);
}
addEventListener("online", () => { if (!$("#offline").hidden) load(); });
// A whole artifact as a list row, its keys in the server's order (05-keys.js compares the two as text) (what listRowOf in api.go makes of it: the image it leads with is leadImage's)
const brief = m => ({ id: m.id, title: m.title, description: m.description || undefined, tags: m.tags, project: m.project || undefined,
  device: m.versions[0].created_by || undefined, bot: m.versions[0].bot || undefined, entry: m.entry,
  version: m.version, updated: m.updated, image: leadOf(m), open_comments: (m.comments || []).filter(c => !c.done_in).length || undefined, related: m.related, done: m.done || undefined, kept: m.kept || undefined,
  unread: m.unread || undefined });
// The image a row leads with, as store.LeadImage picks it. A board's: the first picture it shows (its nodes in order: a
// file's, a group's background), as the row read of this version says, or the board just saved here
function leadOf(m) {
  if (kind(m.entry) !== "ボード") return kind(m.entry) === "画像" ? m.entry : m.files.find(f => kind(f) === "画像");
  const row = all.find(x => x.id === m.id && x.version === m.version), fold = f => f.normalize("NFC").toLowerCase();
  if (row) return row.image;
  const shows = bd?.art === m.id && bd.v === m.version && bd.read?.nodes?.flatMap(n => [bdPath(n.file), bdPath(n.background)]) || [];
  for (const f of shows) { const g = f && m.files.find(g => fold(g) === fold(f)); if (g && kind(g) === "画像") return g; }
}
// Unread: the owner hasn't seen the latest version. Seen here (markSeen), it stays read even in a list read before
// the server heard (seenV: id → the version seen)
// Till the server says it is read: unread again after that, the owner said so (未読に戻す, on another device)
const seenV = new Map();
const readHere = row => {
  if (!row.unread) { if (row.version >= seenV.get(row.id)) seenV.delete(row.id); return row; }
  return seenV.get(row.id) >= row.version ? { ...row, unread: undefined } : row;
};
async function markSeen(a) {
  if (seenV.get(a.id) >= a.version) return;
  seenV.set(a.id, a.version);
  const r = await fetch(`/api/artifacts/${encodeURIComponent(a.id)}/seen`, { method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ version: a.version }) }).catch(() => null);
  if (!r?.ok) { seenV.delete(a.id); seenAt.said = ""; return; } // tried again on the next look
  if (cur?.id === a.id && cur.version === a.version) cur.unread = false;
  const i = all.findIndex(x => x.id === a.id);
  if (i >= 0 && all[i].unread) { all[i] = readHere(all[i]); apply(); }
  if (a.kept) load(); // how many of them are unread
}
async function markUnread(a) {
  seenV.delete(a.id);
  const r = await fetch(`/api/artifacts/${encodeURIComponent(a.id)}/seen`, { method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ unread: true }) }).catch(() => null);
  if (!r?.ok) return alert(r ? await whyNot(r) : t("送れませんでした"));
  const i = all.findIndex(x => x.id === a.id);
  if (i >= 0) { all[i] = { ...all[i], unread: true }; apply(); }
  if (a.kept) load();
}
// A write's answer is the artifact as it is now: shown at once, even if the list refresh after it fails
let puts = 0; // writes answered: a read sent before one may be older than it (fetchOne)
function put(a) {
  puts++;
  // The answer's artifact doesn't say unread (the server says it beside it, to the owner): as it was here
  if (a.unread === undefined) a.unread = (cur?.id === a.id ? cur : all.find(x => x.id === a.id))?.unread;
  if (a.id === parseHash().id) cur = a;
  const i = all.findIndex(x => x.id === a.id), row = brief(a);
  if (placeOf(row) !== where && !$("#q").value.trim()) { if (i >= 0) all.splice(i, 1); } // moved: off this list
  else if (i < 0) all.unshift(row); else all[i] = row;
  apply();
}

const fileURL =(id, version, f) => `${filesURL}/${id}/v${version}/${f.split("/").map(encodeURIComponent).join("/")}`;

// Leading visual: an image file in the artifact (e.g. a poster), else the video's first frame, else the page as
// drawn on the Mac (thumb.go), else a kind capsule.
// Reuse leading visuals across refreshes: recreating a <video> thumbnail makes iOS reload it and sometimes paint nothing.
// The newest asked for last: past what the list holds (500 at least), the oldest are let go. By the image too: a board's
// row written here (fetchOne) before the list brought the picture it leads with has none
const leads = new Map(), failedLeads = new Set(), leadTries = new Map();
const leadKey = a => a.id + "/" + a.version + (a.image ? "/" + a.image : "");
function lead(a) {
  const key = leadKey(a), l = leads.get(key) ?? makeLead(a);
  leads.delete(key);
  leads.set(key, l);
  for (const k of leads.keys()) { if (leads.size <= Math.max(500, items.length)) break; leads.delete(k); leadTries.delete(k); }
  return l;
}
function makeLead(a) {
  const img = a.image;
  // Neither drew (offline, say): made again after the next list read (back online), not at every render (a keystroke);
  // twice at most, as a broken file never draws
  const forget = () => {
    const k = leadKey(a), n = (leadTries.get(k) || 0) + 1;
    leadTries.set(k, n);
    if (n <= 2) failedLeads.add(k);
  };
  if (img) {
    // The server's small still of it (thumb.go), not a photo of several MB; a kind it can't read (WebP, HEIC…) 404s: the file itself
    // k=4: not the URL a browser kept an old still under (of the video before photos had them; of image-2 before 0.35;
    // of a board's first image by name, before its first picture shown)
    const i = el("img", { src: `/api/artifacts/${a.id}/thumb?v=${a.version}&k=4`, alt: "", loading: "lazy" });
    i.onerror = () => { i.onerror = () => { i.remove(); forget(); }; i.src = fileURL(a.id, a.version, img); };
    return el("div", { className: "lead" }, i);
  }
  if (kind(a.entry) === "ホワイトボード") { // the server's still of it (thumb.go), else its drawing
    const i = el("img", { src: `/api/artifacts/${a.id}/thumb?v=${a.version}&k=4`, alt: "", loading: "lazy" });
    i.onerror = () => { i.onerror = () => { i.remove(); forget(); }; i.src = fileURL(a.id, a.version, a.entry) + "?render"; };
    return el("div", { className: "lead" }, i);
  }
  if (kind(a.entry) === "動画") {
    // Server-rendered still (cached forever per version). Without ffmpeg on the server it 404s; fall back to the video's first frame.
    const box = el("div", { className: "lead" });
    const img = el("img", { src: `/api/artifacts/${a.id}/thumb?v=${a.version}&k=4`, alt: "", loading: "lazy" });
    img.onerror = () => img.replaceWith(el("video", { src: fileURL(a.id, a.version, a.entry) + "#t=0.1", muted: true, playsInline: true, preload: "metadata", onerror: forget }));
    box.append(img);
    return box;
  }
  if (kind(a.entry) === "HTML") {
    const box = el("div", { className: "lead" }), img = el("img", { src: `/api/artifacts/${a.id}/thumb?v=${a.version}&k=4`, alt: "", loading: "lazy" });
    // None (no qlmanage on the server, a page it couldn't draw, or no answer): the icon, also when the list is drawn again
    img.onerror = () => { const c = capsule("HTML"); leads.set(leadKey(a), c); box.replaceWith(c); forget(); };
    box.append(img);
    return box;
  }
  return capsule(kind(a.entry));
}

// Row tags: the first two, then "+N" that unfolds the rest in place (rows keep one height).
// A photo tapped, which is no button: Tab reaches it, Enter or Space works it
const pressable = (e, f) => {
  e.tabIndex = 0;
  e.setAttribute("role", "button");
  e.addEventListener("keydown", k => { if (k.key === "Enter" || k.key === " ") { k.preventDefault(); f(); } });
  return e;
};
const botMark = () => { const b = icon("bot"); b.classList.add("botm"); b.title = t("ボット（タグ付きの端末）が公開しました"); b.setAttribute("role", "img"); b.setAttribute("aria-label", t("ボット")); return b; };
const tagPill = tag => el("button", { type: "button", className: "pill tag", textContent: tag, title: t("#{0} で絞り込み", tag), onclick: () => pickTag(tag) });
// All the tags, whole; fitTags hides those past the row's end and counts them in "+N", which shows them all
function tagPills(tags) {
  if (!tags.length) return [];
  const pills = tags.map(tagPill);
  const unfold = () => {
    const next = pills.find(p => p.hidden), had = document.activeElement === more;
    more.parentElement.classList.add("open"); pills.forEach(p => p.hidden = false); more.remove();
    if (had) next?.focus(); // the key that unfolded stays in the row, not back at the page's top
  };
  const more = el("button", { type: "button", className: "pill tag more", title: t("残りのタグを表示"), onclick: unfold });
  return [...pills, more];
}
// Reads every row first, then writes: two layouts for the whole list, not one per tag
function fitTags() {
  const rows = [...document.querySelectorAll("#items .m:not(.open)")].map(m => ({ m, more: m.querySelector(".more"), tags: [...m.querySelectorAll(".tag:not(.more)")] })).filter(r => r.more);
  // measured with the project name whole (.fit): it gives way only when not even "+N" fits beside it
  for (const r of rows) { r.m.classList.add("fit"); r.tags.forEach(p => p.hidden = false); r.more.hidden = false; r.more.textContent = "+" + r.tags.length; }
  for (const r of rows) { // positions, so gaps and margins count as laid out
    const end = r.m.getBoundingClientRect().right, x = [...r.tags, r.more].map(e => e.getBoundingClientRect().left);
    const mw = r.more.getBoundingClientRect().width;
    let n = r.tags.length;
    if (r.tags.at(-1).getBoundingClientRect().right > end) for (n = 0; n < r.tags.length && x[n + 1] + mw <= end; n++);
    r.n = r.m.clientWidth ? n : r.tags.length; // a hidden list (a phone showing the viewer) is fitted when it shows
  }
  for (const r of rows) { r.m.classList.remove("fit"); r.tags.forEach((p, i) => p.hidden = i >= r.n); r.more.hidden = r.n === r.tags.length; r.more.textContent = "+" + (r.tags.length - r.n); }
}
let itemsW = 0;
new ResizeObserver(([e]) => { if (e.contentRect.width !== itemsW) { itemsW = e.contentRect.width; fitTags(); } }).observe($("#items"));

// The rows' times, said anew in place as the page stays shown (05-keys.js); a day gone by, the list drawn again under its days
let rowTimes = []; // [its place, the time, the day it is under]
function listTimes() {
  if (rowTimes.some(([, at, g]) => group(at) !== g)) return void (render(), mark());
  for (const [w, at] of rowTimes) { const s = ago(at, rtfNarrow); if (w.textContent !== s) w.textContent = s; }
}
// Rebuilt only on load (not on selection) so video thumbnails aren't refetched.
function render() {
  const rows = [];
  rowTimes = [];
  if (sugs.length) rows.push(el("li", { className: "group", textContent: t(sugs[0][2] === "@" ? "端末" : "タグ") }),
    ...sugs.map(sg => el("li", { className: "sug" }, el("button", { onclick: () => pickSug(sg) },
      el("span", { className: "h", textContent: sg[2] }), el("span", { textContent: sg[0] }), el("span", { className: "n", textContent: sg[1] })))));
  let g = "";
  const hq = hitQ === folded($("#q").value) ? hitQ : "";
  for (const a of items) { // server sorts newest first, so groups come out in order
    if (group(a.updated) !== g) rows.push(el("li", { className: "group", textContent: g = group(a.updated) }));
    const when = el("span", { className: "when", textContent: ago(a.updated, rtfNarrow) });
    rowTimes.push([when, a.updated, g]);
    const link = el("a", { href: "#" + a.id }, el("div", { className: "t", textContent: a.title }));
    // The link is over all of the row but its tags and marks: a mark clicked (it is over the link, to say what it is) goes there too
    rows.push(el("li", { className: "row", onclick: e => { if (!e.target.closest("a, .tag")) link.dispatchEvent(new MouseEvent("click", e)); }, // ⌘ and all
      onauxclick: e => { if (e.button === 1 && !e.target.closest("a, .tag")) open(link.href); } },
      lead(a),
      el("div", { className: "info" },
        // the time beside the title only: the line under it is all the row's width
        el("div", { className: "tl" }, ...(a.unread ? [el("span", { className: "unread", role: "img", ariaLabel: t("未読"), title: t("未読") })] : []),
          link, when),
        el("div", { className: "m" }, // the open comments first: a long row cuts off its end
          ...((n => n ? [el("span", { className: "cmn", role: "img", ariaLabel: t("未対応のコメント {0}", n), title: t("未対応のコメント {0}", n) }, icon("comment"), String(n))] : [])(a.open_comments)),
          ...(!proj && a.project ? [projBadge(spelled(a.project)), el("span", { className: "pn", textContent: spelled(a.project) })] : []),
          // with a device picked every row is from it: the mark would say nothing
          ...(a.bot && !dev ? [botMark()] : []),
          el("span", { textContent: `${t(kind(a.entry))}${a.version > 1 ? " · v" + a.version : ""}` }),
          ...(where === "inbox" && placeOf(a) !== where ? [el("span", { className: "pill donem", textContent: t(a.done ? "完了" : "ストック") })] : []), // found by a search
          ...tagPills(a.tags || [])),
        ...(hq && hits.has(a.id) ? [hitLine(hits.get(a.id), hq)] : []))));
  }
  if (!items.length && !sugs.length && loaded) rows.push(el("li", { className: "empty" }, capsule("ファイル"),
    el("div", { textContent: t($("#q").value.trim() ? "見つかりません" : picked.size ? "このタグの成果物はありません"
      : proj && dev ? "このプロジェクトにこの端末の成果物はありません" : proj ? "このプロジェクトの成果物はありません" : dev ? "この端末の成果物はありません"
      : where === "done" ? "完了にした成果物はありません" : where === "kept" ? "ストックした成果物はありません" : facets?.done || facets?.kept ? "一覧に成果物はありません。ほかはストックか完了にあります" : "エージェントに publish_artifact を頼むと、ここに並びます") })));
  if (next) rows.push(el("li", { className: "end", textContent: t("読み込み中…") })); // in sight: the next page
  else if (partial && hq) rows.push(el("li", { className: "end", textContent: t("ファイルの中身は一部だけを探しました。プロジェクトやタグで絞ると、もっと探せることがあります。") }));
  $("#items").replaceChildren(...rows);
  reobserve();
  fitTags();
}

