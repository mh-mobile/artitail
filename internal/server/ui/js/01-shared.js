// ==== Shared: focus rings, helpers, icons, state ==== (one script: ui/js's files in their names' order, which is the order they run)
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
const t = (s, ...a) => (JA ? s : EN[s] ?? s).replace("[s]", a[0] === 1 ? "" : "s").replace(/\{(\d)\}/g, (_, i) => a[i]); // [s]: a plural's s, by the first number
// Told to a screen reader, shown nowhere: what a button that says something else came to. In at's dialog, or the one
// open over the page: the rest is out of its reach. Gone again soon, not to be met later by one reading on
function tell(text, at) {
  const box = at?.closest("dialog") || $("dialog[open]:modal") || document.body, p = box.querySelector(":scope > .told") || el("p", { className: "told", role: "status" });
  if (!p.isConnected) box.append(p);
  p.textContent = "";
  clearTimeout(p.timer);
  p.timer = setTimeout(() => { p.textContent = text; p.timer = setTimeout(() => { p.textContent = ""; }, 5000); }, 100); // a change, once it is there: the same words twice, too
}
const copyFrom = (b, text) => navigator.clipboard.writeText(text).then(() => "コピーしました", () => "コピーできませんでした")
  .then(s => { b.textContent = t(s); tell(t(s), b); });
// box's rows (each its rowKey) drawn anew: the keyboard stays on the button it was on. acted: that button changes or
// takes away its row, so it goes on to the same button of the row then in its place, or to none's with no row left;
// off while the request runs, that is waited for. Not after a click (.ptr): the next row's isn't for a Space to press
const ROW_BTNS = ":is(.cm-a, .b) button";
function rowHeld(box, acted) {
  const at = document.activeElement, i = [...box.children].findIndex(r => r.contains(at)), r = box.children[i], nth = q => Math.max(0, [...r.querySelectorAll(q)].indexOf(at));
  if (document.documentElement.classList.contains("ptr")) box.rowAt = null;
  else if (r && box.rowAt?.at !== at) box.rowAt = { at, i, k: !acted && r.rowKey, n: nth("button"), b: nth(ROW_BTNS) };
}
function rowsAnew(box, rows, none) {
  rowHeld(box);
  box.replaceChildren(...rows);
  if (!box.rowAt) return;
  const { i, k, n, b } = box.rowAt, same = k && [...box.children].find(r => r.rowKey === k);
  const bs = (same || box.children[Math.min(i, box.children.length - 1)])?.querySelectorAll(same ? "button" : ROW_BTNS) || [];
  const to = bs.length ? bs[Math.min(same ? n : b, bs.length - 1)] : none;
  if (document.activeElement !== document.body) box.rowAt = null; // gone elsewhere meanwhile
  else if (!to.disabled) { box.rowAt = null; to.focus(); }
}
if (!JA) { // the page's own texts and labels
  document.documentElement.lang = "en";
  const w = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n; (n = w.nextNode());) { const s = n.data.trim(); if (s && !n.parentElement.closest("script, style")) n.data = n.data.replace(s, t(s)); }
  for (const e of document.querySelectorAll("[title], [aria-label], [placeholder]"))
    for (const at of ["title", "aria-label", "placeholder"]) if (e.hasAttribute(at)) e.setAttribute(at, t(e.getAttribute(at)));
}

// Why a request failed, said after what did: no answer (r null; or one that was OK, cut off as it was read), the server's words, or its status when it has none (a
// page of HTML is a proxy's, not its words)
const errWords = (s, status) => (s = s.trim()) && s[0] !== "<" ? s : t("エラー {0}", status);
const whyNot = async r => r && !r.ok ? errWords(await r.text().catch(() => ""), r.status) : t("接続できません");
// fetch, no answer said in the page's words (the browser's are "Load failed"); unheard: it may have been done
const noAnswer = () => Object.assign(new Error(t("接続できません")), { unheard: true });
const cut = e => { throw e.name === "AbortError" ? e : noAnswer(); }; // for an answer's body, too
const halfHeard = () => t("返事が途中で切れました。表示を更新したので、届いたか確かめてください"); // a write answered OK, cut off as it was read: done, most likely
const reach = (u, o) => fetch(u, o).catch(cut);
// The first of files that can't be read any more (deleted, moved or changed since it was picked), by name: a browser
// says no more of it than of a line cut. "": they all can
async function lostFile(files) {
  for (const f of files) try { await f.slice(0, 1).arrayBuffer(); } catch { return f.name; }
  return "";
}
const lostWords = name => t("「{0}」を読めません。選んだあとに、消えたか変わったようです。選び直してください。", name);

// Static SVG strings only. Never interpolate artifact data into innerHTML (this is the privileged origin).
const P = 'fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" viewBox="0 0 24 24"';
const ICONS = {
  html: `<svg ${P}><path d="M8 8l-4 4 4 4M16 8l4 4-4 4M13.5 5l-3 14"/></svg>`,
  video: `<svg viewBox="0 0 24 24" fill="currentColor"><path d="M8 5.5v13a1 1 0 0 0 1.5.86l10.4-6.5a1 1 0 0 0 0-1.72L9.5 4.64A1 1 0 0 0 8 5.5z"/></svg>`,
  pdf: `<svg ${P}><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5M9 13h6M9 17h4"/></svg>`,
  image: `<svg ${P}><rect x="3" y="4" width="18" height="16" rx="3"/><circle cx="9" cy="10" r="1.8"/><path d="M21 16l-5-5-9 9"/></svg>`,
  audio: `<svg ${P}><path d="M4 10v4M8 7v10M12 4v16M16 7v10M20 10v4"/></svg>`,
  doc: `<svg ${P}><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5M8.5 17v-5l2 2.5 2-2.5v5M16 12v5m-1.5-1.5L16 17l1.5-1.5"/></svg>`,
  whiteboard: `<svg ${P}><rect x="3" y="4" width="18" height="16" rx="3"/><path d="M7 14.5c1.5-3 3-4.5 4-3.5s-.5 3 1 3.5 2.5-2.5 5-4"/></svg>`,
  board: `<svg ${P}><rect x="3" y="4" width="8" height="6" rx="1.5"/><rect x="13" y="14" width="8" height="6" rx="1.5"/><path d="M11 7h3a3 3 0 0 1 3 3v4"/></svg>`,
  file: `<svg ${P}><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/></svg>`,
  reload: `<svg ${P}><path d="M20 11a8 8 0 1 0-2.3 5.7M20 4v7h-7"/></svg>`,
  open: `<svg ${P}><path d="M14 4h6v6M20 4l-9 9M18 14v4a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h4"/></svg>`,
  trash: `<svg ${P}><path d="M4 7h16M10 11v6M14 11v6M6 7l1 12a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2l1-12M9 7V4h6v3"/></svg>`,
  back: `<svg ${P}><path d="M15 5l-7 7 7 7"/></svg>`,
  up: `<svg ${P}><path d="M5 15l7-7 7 7"/></svg>`,
  down: `<svg ${P}><path d="M5 9l7 7 7-7"/></svg>`,
  next: `<svg ${P}><path d="M9 5l7 7-7 7"/></svg>`,
  side: `<svg ${P}><rect x="3" y="4" width="18" height="16" rx="3"/><path d="M9.5 4v16"/></svg>`,
  fit: `<svg ${P}><path d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5"/></svg>`,
  all: `<svg ${P}><rect x="4" y="4" width="6.5" height="6.5" rx="1.5"/><rect x="13.5" y="4" width="6.5" height="6.5" rx="1.5"/><rect x="4" y="13.5" width="6.5" height="6.5" rx="1.5"/><rect x="13.5" y="13.5" width="6.5" height="6.5" rx="1.5"/></svg>`,
  sparkle: `<svg ${P}><path d="M11 3.5l1.9 5.1 5.1 1.9-5.1 1.9L11 17.5l-1.9-5.1L4 10.5l5.1-1.9z"/><path d="M18.5 14.5l.8 2.2 2.2.8-2.2.8-.8 2.2-.8-2.2-2.2-.8 2.2-.8z"/></svg>`,
  search: `<svg ${P}><circle cx="11" cy="11" r="7"/><path d="M20 20l-3.5-3.5"/></svg>`,
  add: `<svg ${P}><path d="M12 5v14M5 12h14"/></svg>`,
  newver: `<svg ${P}><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5M12 11v6M9 14h6"/></svg>`,
  gear: `<svg ${P}><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/></svg>`,
  share: `<svg ${P}><path d="M12 15V3M8 7l4-4 4 4M7 11H6a2 2 0 0 0-2 2v6a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-6a2 2 0 0 0-2-2h-1"/></svg>`,
  edit: `<svg ${P}><path d="M4 20h4L19 9a2.8 2.8 0 0 0-4-4L4 16z"/><path d="M13.5 6.5l4 4"/></svg>`,
  bot: `<svg ${P}><rect x="4" y="8" width="16" height="12" rx="3"/><path d="M12 4v4M9 13v1.5M15 13v1.5"/></svg>`,
  more: `<svg viewBox="0 0 24 24" fill="currentColor"><circle cx="5" cy="12" r="1.7"/><circle cx="12" cy="12" r="1.7"/><circle cx="19" cy="12" r="1.7"/></svg>`,
  unread: `<svg ${P}><rect x="3" y="5" width="18" height="14" rx="2"/><path d="M3 7l9 6 9-6"/></svg>`,
  check: `<svg ${P}><circle cx="12" cy="12" r="9"/><path d="M8 12.5l2.7 2.7L16 9.8"/></svg>`,
  keep: `<svg ${P}><path d="M7 4h10a1 1 0 0 1 1 1v15l-6-4.5L6 20V5a1 1 0 0 1 1-1z"/></svg>`,
  undo: `<svg ${P}><path d="M9 14L4 9l5-5"/><path d="M4 9h10.5a5.5 5.5 0 0 1 0 11H11"/></svg>`,
  redo: `<svg ${P}><path d="M15 14l5-5-5-5"/><path d="M20 9H9.5a5.5 5.5 0 0 0 0 11H13"/></svg>`,
  comment: `<svg ${P}><path d="M5 5h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-7l-4.5 3.5V17H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2z"/></svg>`,
};
// Esc in dialog d asks f instead of closing it. At the key: Chrome closes a dialog at an Esc pressed again after one
// refused, with no cancel event to refuse. The event too, for what closes one without a key (Android's back).
// Heard on the window: the button pressed, turned off while it is sent, leaves the focus to the page, outside the dialog.
// Closed, it isn't the dialog's: its field keeps focus till Chrome's next frame, and an Esc then is for 全画面 or the board
const escs = new WeakMap(); // dialog → f
addEventListener("keydown", e => {
  if (e.key !== "Escape" || e.isComposing || e.keyCode === 229) return;
  const f = escs.get(e.target.closest?.("dialog[open]") || [...document.querySelectorAll("dialog[open]:modal")].at(-1)); // a second one is put in after the first
  if (f) { e.preventDefault(); f(); }
}, true);
function onEsc(d, f) {
  escs.set(d, f);
  d.addEventListener("cancel", e => { if (e.target === d) { e.preventDefault(); f(); } }); // not a file input's in it
}
// e's children made anew only when what they say (k) changed: show() runs at every refresh, and a button made again loses
// the keyboard's focus
function refill(e, k, kids) {
  if (e.said === (k = JSON.stringify(k))) return;
  e.said = k;
  e.replaceChildren(...kids());
}
const icon = name => { const s = el("span", { className: "ic" }); s.innerHTML = ICONS[name]; return s; };
for (const [sel, name] of [["#gear", "gear"], ["#add", "add"], ["#addv", "newver"], ["#reload", "reload"], ["#vreload", "reload"], ["#full", "open"], ["#share", "share"], ["#srcm", "html"], ["#edit", "edit"], ["#unr", "unread"], ["#del", "trash"], ["#more", "more"], ["#ask", "sparkle"], ["#cmt", "comment"], ["#cm-pic", "image"], ["#ai-min", "down"], ["#back", "back"], ["#side", "side"]]) $(sel).prepend(icon(name)); // before a label (the ⋯ menu's)
$("[data-icon=search]").innerHTML = ICONS.search;

const KINDS = { HTML: ["html", "#ff6b3d"], 動画: ["video", "#8b5cf6"], 音声: ["audio", "#ec4899"], PDF: ["pdf", "#e5484d"], Markdown: ["doc", "#3b82f6"], ボード: ["board", "#f59e0b"], ホワイトボード: ["whiteboard", "#14b8a6"], 画像: ["image", "#30a46c"], ファイル: ["file", "#8e8e93"] };
const kind = f => /\.html?$/i.test(f) ? "HTML" : /\.(mp4|mov|m4v|webm)$/i.test(f) ? "動画" : /\.(mp3|m4a|wav|aac)$/i.test(f) ? "音声" : /\.pdf$/i.test(f) ? "PDF" : /\.(md|markdown)$/i.test(f) ? "Markdown" : /\.canvas$/i.test(f) ? "ボード" : /\.ink$/i.test(f) ? "ホワイトボード" : /\.(png|jpe?g|gif|webp|svg|heic|heif|avif)$/i.test(f) ? "画像" : "ファイル";
// The text read aloud in a sound, among its version's files: the one named as the sound or as a script, else the only
// text there is (the app's scriptFile)
const scriptFile = (files, sound) => {
  const stem = f => f.split("/").pop().replace(/\.[^.]*$/, "").toLowerCase(), texts = files.filter(f => /\.(md|markdown|txt)$/i.test(f));
  return texts.find(f => stem(f) === stem(sound)) || texts.find(f => /(^|[^a-z])(script|transcript|narration)([^a-z]|$)|台本|原稿/.test(stem(f))) || (texts.length === 1 ? texts[0] : null);
};
// Its lines, "Name: words" split ([who, words]; a heading has no words), Markdown's marks off
const scriptLines = s => s.slice(0, 200_000).split(/\r?\n/).map(l => l.replaceAll("**", "").trim()).filter(l => /[^-*_]/.test(l)).map(l => {
  const h = l.match(/^#{1,6}\s+(.+)$/), m = l.match(/^([^:：]{0,19}[^:：\p{Nd}\s])[:：]\s*([^/\s].*)$/u);
  return h ? [h[1], ""] : m ? [m[1], m[2]] : ["", l];
});
// A file as a link to open it (a kind the viewer doesn't show, or a photo this browser can't draw, such as HEIC off Apple)
const fileLink = (url, name, k = "ファイル") => el("div", { className: "empty" }, capsule(k), el("a", { href: url, textContent: name, target: "_blank", rel: "noopener", style: "color:var(--link)" }));
// Each kind's color is a variable of the page: the owner's (settings, kindColors) or KINDS', and a change repaints every icon
let kindColors = {};
function paintKinds() { for (const [i, c] of Object.values(KINDS)) document.documentElement.style.setProperty("--k-" + i, kindColors[i] || c); }
paintKinds();
const capsule = k => { const c = el("div", { className: "lead cap" }, icon(KINDS[k][0])); c.style.setProperty("--k", `var(--k-${KINDS[k][0]})`); return c; };

const rtf = new Intl.RelativeTimeFormat(LANG, { numeric: "auto" });
// A list row's: beside a title of two lines, "59m ago" leaves it the room "59 minutes ago" takes
const rtfNarrow = new Intl.RelativeTimeFormat(LANG, { numeric: "auto", style: "narrow" });
function ago(iso, f = rtf) {
  const s = (Date.now() - new Date(iso)) / 1000;
  if (s < 60) return t("たった今");
  if (s < 3600) return f.format(-Math.floor(s / 60), "minute");
  if (s < 86400) return f.format(-Math.floor(s / 3600), "hour");
  if (s < 7 * 86400) return f.format(-Math.floor(s / 86400), "day");
  return dayOf(iso);
}
// A day, its year said when it isn't this one's
const dayOf = (iso, month = "short") => { const d = new Date(iso); return d.toLocaleDateString(LANG, { month, day: "numeric", ...d.getFullYear() !== new Date().getFullYear() && { year: "numeric" } }); };
function group(iso) {
  const day = d => new Date(d).setHours(0, 0, 0, 0);
  const n = Math.round((day(Date.now()) - day(iso)) / 86400000);
  return t(n <= 0 ? "今日" : n === 1 ? "昨日" : n < 7 ? "7日以内" : "それ以前");
}

let filesURL = "", items = [], shown = "", srcFor = "", pinTried = "";
let rel = { id: "", rows: [] }; // the open artifact's related ones, as the server said (fetchOne)
let seenAt = { k: "", t: 0, said: "" }; // the unread one being looked at (id/version), since when; said: read already, in this look
// The artifact being viewed, whole (versions, files, comments: fetchOne). The list holds only rows of them.
let cur = null;
// AI に聞く (see aiAsk): status from the server (null: not known yet, false: asking failed), the version the talk
// is about, its turns, the running answer
let aiSt = null, aiFor = "", aiHist = [], aiCtl = null;
let gone = ""; // an artifact found deleted elsewhere (fetchOne): not asked for again

