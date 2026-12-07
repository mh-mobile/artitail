// ==== List: projects, devices, search, tags, rows ====
// all: every artifact's row (listRow in api.go); items: all narrowed by the search text and picked tags (client-side, one fetch).
let loadSeq = 0, all = [], sugs = [];
const picked = new Set();
// Project filter: "" all, NONE no project (a name can't hold a newline), else that project. Device filter: "" all, else
// the device that first published it (a row's device). Both remembered on this device.
const NONE = "\n";
let proj = "", dev = "", loaded = false;
try { proj = localStorage.getItem("artitail.project") || ""; dev = localStorage.getItem("artitail.device") || ""; } catch {}
function setProj(p) { proj = p; try { localStorage.setItem("artitail.project", p); } catch {} apply(); }
function setDev(d) { dev = d; try { localStorage.setItem("artitail.device", d); } catch {} apply(); }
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
// Names differing only in case are one project, as the server finds them (?project=)
const inProj = a => !proj || (proj === NONE ? !a.project : (a.project || "").toLowerCase() === proj.toLowerCase());
const inDev = a => !dev || a.device === dev;
// After an upload or a move, keep the artifact in sight: switch to its project and device if the filters hide it
const follow = a => {
  const r = a && brief(a);
  if (r && !inDev(r)) setDev(r.device || "");
  if (r && !inProj(r)) setProj(r.project || NONE);
};
// A menu opens under its button (fixed: the popover is in the top layer, outside the list's layout)
for (const [btn, pop] of [["#proj", "#projm"], ["#dev", "#devm"]]) $(pop).addEventListener("beforetoggle", e => {
  if (e.newState !== "open") return;
  const b = $(btn).getBoundingClientRect();
  Object.assign($(pop).style, { left: b.left + "px", top: b.bottom + 4 + "px", minWidth: b.width + "px" });
});
// A filter menu (project, device): the button shows the choice cur with its count; the menu "" (all) and keys, with
// their counts (n), and set picks one
function menu(btn, pop, cur, keys, n, badge, label, set) {
  const count = k => k ? n.get(k) || 0 : all.length;
  pop.replaceChildren(...["", ...keys].map(k => {
    const b = el("button", { type: "button", onclick: () => { pop.hidePopover(); set(k); } },
      badge(k), el("span", { textContent: label(k) }), el("span", { className: "n", textContent: count(k) }));
    b.setAttribute("aria-pressed", String(k === cur));
    if (k === cur) b.setAttribute("aria-current", "true");
    return b;
  }));
  btn.replaceChildren(badge(cur), el("span", { className: "pl", textContent: t("{0}（{1}）", label(cur), count(cur)) }), icon("down"));
}
function clearTags() { picked.clear(); apply(); }
function pickTag(t) { picked.add(t); $("#q").value = ""; apply(); }
function pickSug([t, , by]) { if (by === "@") { $("#q").value = ""; setDev(t); } else pickTag(t); }
// A project's name as apply last found it spelled (the filter, the rows and the pickers all say it one way)
let spell = new Map();
const spelled = p => spell.get(p.toLowerCase())?.project ?? p;
function apply() {
  const raw = $("#q").value.trim().toLowerCase();
  // "#foo" looks for tags only, "@foo" for the device that first published it; plain text also searches titles,
  // descriptions, the kind (PDF, 画像…) and the entry's file name.
  const by = /^[#@]/.test(raw) ? raw[0] : "", q = by ? raw.slice(1) : raw;
  // A project is named as a person spelled it, if one did: a bot's spelling (store.go projectSpelling) never takes it over
  spell = new Map();
  for (const a of all) if (a.project) { const k = a.project.toLowerCase(), s = spell.get(k); if (!s || s.bot && !a.bot) spell.set(k, a); }
  const pname = p => p ? spelled(p) : NONE;
  if (proj) proj = pname(proj);
  const pn = new Map(), dn = new Map();
  for (const a of all) {
    pn.set(pname(a.project), (pn.get(pname(a.project)) || 0) + 1);
    if (a.device) dn.set(a.device, (dn.get(a.device) || 0) + 1);
  }
  if (loaded && proj && !pn.has(proj)) { proj = ""; try { localStorage.setItem("artitail.project", ""); } catch {} } // its last artifact went
  if (loaded && dev && !dn.has(dev)) { dev = ""; try { localStorage.setItem("artitail.device", ""); } catch {} }
  const names = [...pn.keys()].filter(p => p !== NONE).sort((x, y) => x.localeCompare(y, "ja"));
  $("#proj").hidden = !names.length && !proj;
  const allBadge = () => el("span", { className: "proj blank" }, icon("all"));
  menu($("#proj"), $("#projm"), proj, [...names, NONE], pn, p => p === NONE ? el("span", { className: "proj none" }) : p ? projBadge(p) : allBadge(),
    p => p === NONE ? t("プロジェクトなし") : p || t("すべてのプロジェクト"), setProj);
  // Under it, the devices: only with two or more to pick from (all from one Mac: nothing to narrow)
  const devs = [...dn.keys()].sort((x, y) => x.localeCompare(y, "ja"));
  $("#dev").hidden = devs.length < 2 && !dev;
  menu($("#dev"), $("#devm"), dev, devs, dn, d => d ? projBadge(d) : allBadge(), d => d ? "@" + d : t("すべての端末"), setDev); // "@": as the search picks one
  items = all.filter(a => inProj(a) && inDev(a) && [...picked].every(tag => (a.tags || []).includes(tag)) &&
    (!q || (by === "#" ? (a.tags || []).some(tag => tag.toLowerCase().includes(q)) : by === "@" ? (a.device || "").toLowerCase().includes(q)
      : [a.title, a.description || "", (a.tags || []).join(" "), t(kind(a.entry)), a.entry, a.project || ""].join("\n").toLowerCase().includes(q) || hitQ === q && hits.has(a.id))));
  const n = new Map();
  for (const a of all) for (const tag of a.tags || []) n.set(tag, (n.get(tag) || 0) + 1);
  // Suggestions: tags, or with "@" the devices (picking one sets the device picker)
  const m = by === "@" ? dn : n;
  sugs = raw ? [...m.keys()].filter(k => (by === "@" ? k !== dev : !picked.has(k)) && k.toLowerCase().includes(q))
    .sort((x, y) => m.get(y) - m.get(x) || x.localeCompare(y, "ja")).map(k => [k, m.get(k), by === "@" ? "@" : "#"]) : [];
  $("#tags").hidden = !picked.size;
  $("#tags").replaceChildren(...[...picked].map(tag => {
    const b = el("button", { onclick: () => { picked.delete(tag); apply(); } }, el("span", { textContent: "#" + tag }), el("b", { textContent: "×" }));
    b.setAttribute("aria-label", t("#{0} の絞り込みを解除", tag));
    return b;
  }));
  render(); show();
}
// Words in the artifacts' text (pages, Markdown, code, subtitles): the server reads their files, once typing pauses.
// The hits are of hitQ: another query's never pick rows.
let hits = new Map(), hitQ = "", hitSeq = 0, hitTimer = 0, hitStop = null;
function findText(again) {
  clearTimeout(hitTimer);
  hitStop?.abort(); // the server stops reading for a search no one waits for
  const q = $("#q").value.trim().toLowerCase(), seq = ++hitSeq;
  if (/^[#@]/.test(q) || [...q].length < 2) { if (hitQ) { hits = new Map(); hitQ = ""; apply(); } return; }
  if (q === hitQ && !again) return;
  hitTimer = setTimeout(async () => {
    hitStop = new AbortController();
    const r = await fetch("/api/search?q=" + encodeURIComponent(q), { signal: hitStop.signal }).catch(() => null);
    const j = r?.ok ? await r.json().catch(() => null) : null;
    if (seq !== hitSeq || !j) return; // typed on since, or failed: the list's own matches stay
    hits = new Map(Object.entries(j.hits || {})); hitQ = q; apply();
  }, 300);
}
// The words found, the query marked (as text: the artifact's words never become markup here)
function hitLine(h, q) {
  const parts = h.text.split(new RegExp("(" + q.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + ")", "i"));
  return el("div", { className: "hit", title: h.file }, ...parts.map((s, i) => i % 2 ? el("mark", { textContent: s }) : s));
}
async function load() {
  const seq = ++loadSeq;
  try {
    const r = await fetch("/api/artifacts");
    if (!r.ok) throw new Error(r.status);
    const j = await r.json();
    if (seq !== loadSeq) return; // a newer refresh started; its result wins
    filesURL = j.files_url; all = j.artifacts; loaded = true; $("#ver-app").textContent = j.version || "";
    kindColors = j.colors || {}; paintKinds();
    if (all.some(x => x.id === gone)) gone = ""; // back (a backup read in): it opens again
    for (const k of failedLeads) leads.delete(k); // thumbnails that failed get another try
    failedLeads.clear();
    const open = parseHash().id;
    if (open && gone !== open) fetchOne(open); // the one open as it is now (or deleted elsewhere)
    if (aiSt === false) aiStatus(); // the first try failed: until then no comments, AI に聞く or share links
    if (hitQ) findText(true); // new versions' text
    offline(false);
  } catch {
    if (seq !== loadSeq) return;
    // Keep showing what we had; the usual cause is Tailscale being off on this device.
    offline(true);
    return;
  }
  apply();
}
// While the banner shows, the list is read again every 5 s and when the device says it is online, until that works:
// the 30 s refresh runs only with an artifact open, and coming back to the app reads it only once
let retry = 0;
function offline(on) {
  $("#offline").hidden = !on;
  clearTimeout(retry);
  if (on) retry = setTimeout(load, 5000);
}
addEventListener("online", () => { if (!$("#offline").hidden) load(); });
// A whole artifact as a list row (what listRowOf in api.go makes of it: the image it leads with is leadImage's)
const brief = m => ({ id: m.id, title: m.title, description: m.description || undefined, tags: m.tags, project: m.project || undefined,
  device: m.versions[0].created_by || undefined, bot: m.versions[0].bot || undefined, entry: m.entry,
  version: m.version, updated: m.updated, image: kind(m.entry) === "画像" ? m.entry : m.files.find(f => kind(f) === "画像"), open_comments: (m.comments || []).filter(c => !c.done_in).length || undefined });
// A write's answer is the artifact as it is now: shown at once, even if the list refresh after it fails
let puts = 0; // writes answered: a read sent before one may be older than it (fetchOne)
function put(a) {
  puts++;
  if (a.id === parseHash().id) cur = a;
  const i = all.findIndex(x => x.id === a.id);
  if (i < 0) all.unshift(brief(a)); else all[i] = brief(a);
  apply();
}

const fileURL =(id, version, f) => `${filesURL}/${id}/v${version}/${f.split("/").map(encodeURIComponent).join("/")}`;

// Leading visual: an image file in the artifact (e.g. a poster), else the video's first frame, else a kind capsule.
// ponytail: no previews of HTML pages; add generated ones (headless) if they matter.
// Reuse leading visuals across refreshes: recreating a <video> thumbnail makes iOS reload it and sometimes paint nothing.
const leads = new Map(), failedLeads = new Set(), leadTries = new Map();
function lead(a) {
  const key = a.id + "/" + a.version;
  if (!leads.has(key)) leads.set(key, makeLead(a));
  return leads.get(key);
}
function makeLead(a) {
  const img = a.image;
  // Neither drew (offline, say): made again after the next list read (back online), not at every render (a keystroke);
  // twice at most, as a broken file never draws
  const forget = () => {
    const k = a.id + "/" + a.version, n = (leadTries.get(k) || 0) + 1;
    leadTries.set(k, n);
    if (n <= 2) failedLeads.add(k);
  };
  if (img) {
    // The server's small still of it (thumb.go), not a photo of several MB; a kind it can't read (WebP, HEIC…) 404s: the file itself
    // k=3: not the URL a browser kept an old still under (of the video before photos had them; of image-2 before 0.35)
    const i = el("img", { src: `/api/artifacts/${a.id}/thumb?v=${a.version}&k=3`, alt: "", loading: "lazy" });
    i.onerror = () => { i.onerror = () => { i.remove(); forget(); }; i.src = fileURL(a.id, a.version, img); };
    return el("div", { className: "lead" }, i);
  }
  if (kind(a.entry) === "動画") {
    // Server-rendered still (cached forever per version). Without ffmpeg on the server it 404s; fall back to the video's first frame.
    const box = el("div", { className: "lead" });
    const img = el("img", { src: `/api/artifacts/${a.id}/thumb?v=${a.version}&k=3`, alt: "", loading: "lazy" });
    img.onerror = () => img.replaceWith(el("video", { src: fileURL(a.id, a.version, a.entry) + "#t=0.1", muted: true, playsInline: true, preload: "metadata", onerror: forget }));
    box.append(img);
    return box;
  }
  return capsule(kind(a.entry));
}

// Row tags: the first two, then "+N" that unfolds the rest in place (rows keep one height).
// Pills sit inside the row's link: stop both the bubbling and the navigation.
const stop = f => e => { e.preventDefault(); e.stopPropagation(); f(e); };
// Tapped things that aren't buttons (a pill in a row's link, a photo): Tab reaches them, Enter or Space works them
// (and not the link around them)
const pressable = (e, f) => {
  e.tabIndex = 0;
  e.setAttribute("role", "button");
  e.addEventListener("keydown", k => { if (k.key === "Enter" || k.key === " ") { k.preventDefault(); k.stopPropagation(); f(); } });
  return e;
};
const botMark = () => { const b = icon("bot"); b.classList.add("botm"); b.title = t("ボット（タグ付きの端末）が公開しました"); b.setAttribute("role", "img"); b.setAttribute("aria-label", t("ボット")); return b; };
const tagPill = tag => pressable(el("span", { className: "pill tag", textContent: tag, title: t("#{0} で絞り込み", tag), onclick: stop(() => pickTag(tag)) }), () => pickTag(tag));
// All the tags, whole; fitTags hides those past the row's end and counts them in "+N", which shows them all
function tagPills(tags) {
  if (!tags.length) return [];
  const pills = tags.map(tagPill);
  const unfold = () => {
    const next = pills.find(p => p.hidden), had = document.activeElement === more;
    more.parentElement.classList.add("open"); pills.forEach(p => p.hidden = false); more.remove();
    if (had) next?.focus(); // the key that unfolded stays in the row, not back at the page's top
  };
  const more = pressable(el("span", { className: "pill tag more", title: t("残りのタグを表示"), onclick: stop(unfold) }), unfold);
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

// Rebuilt only on load (not on selection) so video thumbnails aren't refetched.
function render() {
  const rows = [];
  if (sugs.length) rows.push(el("li", { className: "group", textContent: t(sugs[0][2] === "@" ? "端末" : "タグ") }),
    ...sugs.map(sg => el("li", { className: "sug" }, el("button", { onclick: () => pickSug(sg) },
      el("span", { className: "h", textContent: sg[2] }), el("span", { textContent: sg[0] }), el("span", { className: "n", textContent: sg[1] })))));
  let g = "";
  const hq = hitQ === $("#q").value.trim().toLowerCase() ? hitQ : "";
  for (const a of items) { // server sorts newest first, so groups come out in order
    if (group(a.updated) !== g) rows.push(el("li", { className: "group", textContent: g = group(a.updated) }));
    rows.push(el("li", {}, el("a", { href: "#" + a.id },
      lead(a),
      el("div", { className: "info" },
        // the time beside the title only: the line under it is all the row's width
        el("div", { className: "tl" }, el("div", { className: "t", textContent: a.title }), el("span", { className: "when", textContent: ago(a.updated, rtfNarrow) })),
        el("div", { className: "m" }, // the open comments first: a long row cuts off its end
          ...((n => n ? [el("span", { className: "cmn", title: t("未対応のコメント {0}", n) }, icon("comment"), String(n))] : [])(a.open_comments)),
          ...(!proj && a.project ? [projBadge(spelled(a.project)), el("span", { className: "pn", textContent: spelled(a.project) })] : []),
          // with a device picked every row is from it: the mark would say nothing
          ...(a.bot && !dev ? [botMark()] : []),
          el("span", { textContent: `${t(kind(a.entry))}${a.version > 1 ? " · v" + a.version : ""}` }), ...tagPills(a.tags || [])),
        ...(hq && hits.has(a.id) ? [hitLine(hits.get(a.id), hq)] : [])))));
  }
  if (!items.length && !sugs.length) rows.push(el("li", { className: "empty" }, capsule("ファイル"),
    el("div", { textContent: t($("#q").value.trim() ? "見つかりません" : picked.size ? "このタグの成果物はありません"
      : proj && dev ? "このプロジェクトにこの端末の成果物はありません" : proj ? "このプロジェクトの成果物はありません" : "エージェントに publish_artifact を頼むと、ここに並びます") })));
  $("#items").replaceChildren(...rows);
  fitTags();
}

