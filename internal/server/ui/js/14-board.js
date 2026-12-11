// ==== Boards (.canvas): drawn here, moved around and zoomed ====
// A board is anyone's on the tailnet, and this is the trusted origin: its text goes in as text, its ids and keys
// stay in Maps (never an element's id, a selector or markup), a color is a color, a picture a file of its version,
// a link http(s) only. Nothing here makes markup from a string (ui_test.go looks).
const BOARD_PRESETS = { 1: "#e5484d", 2: "#f76b15", 3: "#e2a336", 4: "#30a46c", 5: "#0ea5b7", 6: "#8b5cf6" }; // red … purple
const boardColor = c => typeof c === "string" ? BOARD_PRESETS[c] || (/^#[0-9a-f]{6}$/i.test(c) ? c : "") : "";
const isNum = v => typeof v === "number" && Number.isFinite(v);
// A file node's picture: an image of the version, by its path from the version's top (as the app's picture())
const boardPic = f => typeof f === "string" && !!f && !f.startsWith("/") && !f.split("/").includes("..") && kind(f) === "画像" && !/\.svg$/i.test(f);
const httpURL = s => { try { const u = new URL(s); return /^https?:$/.test(u.protocol) && u.host ? u.href : ""; } catch { return ""; } };
const svgEl = (tag, attrs) => { const e = document.createElementNS("http://www.w3.org/2000/svg", tag); for (const k in attrs) e.setAttribute(k, attrs[k]); return e; };

let bd = null, bdSeq = 0; // the board shown: its artifact, version, data, elements and view

// Called by show() each time with the board's artifact and version; fresh: asked to read it again (更新)
async function board(a, ver, fresh) {
  const same = bd?.box.isConnected && bd.art === a.id; // the same board: where it was looked at stays
  if (same && !fresh && bd.v === ver.version) return;
  const seq = ++bdSeq, url = fileURL(a.id, ver.version, ver.entry);
  if (!same) $("#body").replaceChildren(el("div", { className: "empty", textContent: t("読み込み中…") }));
  let data = null;
  try {
    const r = await fetch(url);
    if (r.ok) data = boardRead(await r.text());
  } catch {}
  if (seq !== bdSeq || shown !== a.id + "/board") return; // another was asked for meanwhile
  if (!data) { // one this page can't draw: the server's page of it, as before
    bd = null;
    const f = el("iframe", { src: url + "?render", title: a.title });
    f.setAttribute("sandbox", "allow-popups allow-popups-to-escape-sandbox");
    return $("#body").replaceChildren(f);
  }
  if (!same) {
    bd = { art: a.id, view: { x: 0, y: 0, k: 1 } };
    bdMount();
  }
  Object.assign(bd, { v: ver.version, data });
  bdDraw();
  if (!same) bdFit();
}

// The board's JSON, if it is one: an object with lists of nodes and edges (each node is checked as it is drawn)
function boardRead(text) {
  try {
    const d = JSON.parse(text);
    if (!d || typeof d !== "object" || Array.isArray(d)) return null;
    for (const k of ["nodes", "edges"]) if (d[k] !== undefined && !Array.isArray(d[k])) return null;
    return d;
  } catch { return null; }
}

function bdMount() {
  const box = el("div", { className: "board", tabIndex: 0 }), plane = el("div", { className: "plane" });
  const zb = (label, text, f) => el("button", { type: "button", className: "iconbtn", title: label, ariaLabel: label, onclick: f }, text);
  const mid = () => [box.clientWidth / 2, box.clientHeight / 2];
  box.append(plane, el("div", { className: "zoom" },
    zb(t("縮小"), "−", () => bdZoom(...mid(), 1 / 1.25)), zb(t("全体を表示"), icon("fit"), bdFit), zb(t("拡大"), "+", () => bdZoom(...mid(), 1.25))));
  Object.assign(bd, { box, plane });
  $("#body").replaceChildren(box);
  // Moving around: a drag (one finger), the wheel or two fingers on a trackpad; zoom: a pinch, ⌘ or ctrl with the
  // wheel; a double click fits it
  const at = e => { const r = box.getBoundingClientRect(); return [e.clientX - r.left, e.clientY - r.top]; };
  const down = new Map(); // pointers down: where each is
  let pan = null, pinch = null;
  box.addEventListener("pointerdown", e => {
    if (e.button !== 0 || e.target.closest(".zoom")) return;
    down.set(e.pointerId, at(e));
    if (down.size === 2) { const [p, q] = [...down.values()]; pinch = { d: Math.hypot(p[0] - q[0], p[1] - q[1]), m: [(p[0] + q[0]) / 2, (p[1] + q[1]) / 2] }; pan = null; }
    else pan = { pointer: e.pointerId, from: at(e), view: { ...bd.view }, moved: false };
  });
  box.addEventListener("pointermove", e => {
    if (!down.has(e.pointerId)) return;
    down.set(e.pointerId, at(e));
    if (pinch && down.size === 2) {
      const [p, q] = [...down.values()], d = Math.hypot(p[0] - q[0], p[1] - q[1]), m = [(p[0] + q[0]) / 2, (p[1] + q[1]) / 2];
      bdView(bd.view.x + m[0] - pinch.m[0], bd.view.y + m[1] - pinch.m[1], bd.view.k);
      bdZoom(...m, d / (pinch.d || d));
      pinch = { d, m };
    } else if (pan?.pointer === e.pointerId) {
      const [x, y] = at(e), dx = x - pan.from[0], dy = y - pan.from[1];
      // Captured only once it moves: a click on a link in a node still opens it
      if (!pan.moved && Math.hypot(dx, dy) > 3) { pan.moved = true; box.setPointerCapture(e.pointerId); box.classList.add("panning"); }
      if (pan.moved) bdView(pan.view.x + dx, pan.view.y + dy, pan.view.k);
    }
  });
  const up = e => {
    down.delete(e.pointerId);
    if (down.size < 2) pinch = null;
    if (pan?.pointer === e.pointerId) { pan = null; box.classList.remove("panning"); }
  };
  box.addEventListener("pointerup", up);
  box.addEventListener("pointercancel", up);
  box.addEventListener("wheel", e => {
    e.preventDefault();
    const px = e.deltaMode === 1 ? 16 : 1; // lines (Firefox)
    // A trackpad's pinch comes as ctrl + wheel, a little at a time; a mouse's notch (100) as a quarter
    if (e.ctrlKey || e.metaKey) bdZoom(...at(e), Math.exp(-Math.max(-25, Math.min(25, e.deltaY * px)) * 0.01));
    else bdView(bd.view.x - e.deltaX * px, bd.view.y - e.deltaY * px, bd.view.k);
  }, { passive: false });
  let gs = 1; // Safari's own pinch
  box.addEventListener("gesturestart", e => { e.preventDefault(); gs = 1; });
  box.addEventListener("gesturechange", e => { e.preventDefault(); bdZoom(...at(e), e.scale / gs); gs = e.scale; });
  box.addEventListener("dblclick", e => { if (!e.target.closest(".n, .zoom")) bdFit(); });
}

// The view: a board's point p is at p × k + (x, y) in the box
function bdView(x, y, k) {
  Object.assign(bd.view, { x, y, k });
  bd.plane.style.transform = `translate(${x}px, ${y}px) scale(${k})`;
}
function bdZoom(sx, sy, f) {
  const { x, y, k } = bd.view, k2 = Math.min(4, Math.max(0.05, k * f));
  bdView(sx - (sx - x) * k2 / k, sy - (sy - y) * k2 / k, k2);
}
// All of it in sight, at its own size at most
function bdFit() {
  const ns = [...bd.at.values()], W = bd.box.clientWidth, H = bd.box.clientHeight;
  if (!ns.length) return bdView(W / 2, H / 2, 1);
  const x0 = Math.min(...ns.map(n => n.x)), y0 = Math.min(...ns.map(n => n.y));
  const w = Math.max(...ns.map(n => n.x + n.width)) - x0, h = Math.max(...ns.map(n => n.y + n.height)) - y0;
  const k = Math.min(1, (W - 80) / w, (H - 80) / h);
  bdView((W - w * k) / 2 - x0 * k, (H - h * k) / 2 - y0 * k, Math.max(0.05, k));
}

// The nodes (groups under the edges, the others over them, each in the file's order: back to front) and the edges
function bdDraw() {
  const d = bd.data, ok = n => n && typeof n === "object" && typeof n.id === "string" && isNum(n.x) && isNum(n.y) && isNum(n.width) && isNum(n.height) && n.width > 0 && n.height > 0;
  const nodes = (d.nodes || []).filter(ok);
  bd.at = new Map();
  for (const n of nodes) if (!bd.at.has(n.id)) bd.at.set(n.id, n);
  bd.els = new Map();
  bd.svg = svgEl("svg", { class: "edges", "aria-hidden": "true" });
  bd.plane.replaceChildren(...nodes.filter(n => n.type === "group").map(bdFace), bd.svg, ...nodes.filter(n => n.type !== "group").map(bdFace));
  bdEdges();
  bdView(bd.view.x, bd.view.y, bd.view.k);
}

function bdFace(n) {
  const e = el("div", { className: "n" + (n.type === "group" ? " g" : n.type === "file" ? " f" : "") });
  bdPlace(e, n);
  const c = boardColor(n.color);
  if (c) e.style.setProperty("--c", c);
  const pic = f => el("img", { src: fileURL(bd.art, bd.v, f), alt: "", loading: "lazy", draggable: false });
  switch (n.type) {
    case "group":
      if (boardPic(n.background)) e.append(Object.assign(pic(n.background), { className: "bg" }));
      if (typeof n.label === "string") e.append(el("b", { textContent: n.label }));
      break;
    case "file": e.append(boardPic(n.file) ? Object.assign(pic(n.file), { alt: n.file }) : el("span", { textContent: String(n.file ?? "") })); break;
    case "link": {
      const u = httpURL(n.url);
      e.append(u ? el("a", { href: u, target: "_blank", rel: "noopener noreferrer", textContent: n.url, draggable: false }) : el("span", { textContent: String(n.url ?? "") }));
      break;
    }
    default: e.append(...bdText(n.text)); // a note, and a kind this page doesn't know (its box)
  }
  bd.els.set(n.id, e);
  return e;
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
    const c = bdCurve(a, e.fromSide, b, e.toSide), col = boardColor(e.color) || "var(--edge)";
    const p = svgEl("path", { d: `M${f(c.px)} ${f(c.py)}C${f(c.c1x)} ${f(c.c1y)} ${f(c.c2x)} ${f(c.c2y)} ${f(c.qx)} ${f(c.qy)}`, fill: "none", "stroke-width": "2.5" });
    p.style.stroke = col;
    out.push(p);
    if (e.toEnd !== "none") out.push(head(c.qx, c.qy, -c.mx, -c.my, col));
    if (e.fromEnd === "arrow") out.push(head(c.px, c.py, -c.nx, -c.ny, col));
    if (typeof e.label === "string" && e.label) out.push(Object.assign(svgEl("text", { x: f((c.px + 3 * c.c1x + 3 * c.c2x + c.qx) / 8), y: f((c.py + 3 * c.c1y + 3 * c.c2y + c.qy) / 8) }), { textContent: e.label }));
  }
  bd.svg.replaceChildren(...out);
}

// +, − and 0 zoom while a board is shown (not while writing anywhere, nor over a dialog)
addEventListener("keydown", e => {
  if (!bd?.box.isConnected || e.metaKey || e.ctrlKey || e.altKey || $("dialog[open]:modal") || /^(INPUT|SELECT|TEXTAREA)$/.test(document.activeElement?.tagName)) return;
  const mid = [bd.box.clientWidth / 2, bd.box.clientHeight / 2];
  const f = { "+": () => bdZoom(...mid, 1.25), "=": () => bdZoom(...mid, 1.25), "-": () => bdZoom(...mid, 1 / 1.25), "0": bdFit }[e.key];
  if (f) { e.preventDefault(); f(); }
});
