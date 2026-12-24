// ==== Ink (.ink): whiteboards, and the owner's handwriting on a board ====
// Freehand strokes as JSON (store.ParseInk): read here only as the server checks it, drawn with createElementNS and
// numbers, a color only a color. Ids stay in Maps, never an element's id or a selector. Nothing here makes markup
// from a string (ui_test.go looks).
const INK_ID = /^[A-Za-z0-9_-]{1,64}$/, INK_KEYS = "color id points tool width";
const INK_WIDTHS = [2, 4, 8], INK_ERASER = 14; // the eraser's radius, in screen pixels
// A file of ink: its path, as boardPic's
const boardInk = f => typeof f === "string" && !!f && !f.startsWith("/") && !f.split("/").includes("..") && /\.ink$/i.test(f);

// The strokes of a .ink file ({id, tool, color, width, pts: [[x, y], …]}), or null for one the server would refuse
function inkRead(text) {
  try {
    if (typeof text !== "string" || text.length > 4 << 20) return null; // store.InkMax (a byte a character at least)
    const d = JSON.parse(text), ids = new Set();
    if (!d || typeof d !== "object" || Array.isArray(d) || d.ink !== 1 || Object.keys(d).some(k => k !== "ink" && k !== "strokes")) return null;
    const list = d.strokes === undefined ? [] : d.strokes;
    if (!Array.isArray(list) || list.length > 20000) return null;
    let n = 0;
    return list.map(s => {
      if (!s || typeof s !== "object" || Object.keys(s).sort().join(" ") !== INK_KEYS) throw 0;
      const { id, tool, color, width, points: p } = s;
      if (typeof id !== "string" || !INK_ID.test(id) || ids.has(id) || !["pen", "marker"].includes(tool) || color !== "ink" && !boardColor(color)) throw 0;
      if (!isNum(width) || width < 0.5 || width > 200 || !Array.isArray(p) || p.length < 2 || p.length % 2 || (n += p.length / 2) > 500000) throw 0;
      if (!p.every(v => isNum(v) && Math.abs(v) <= 1e6)) throw 0;
      ids.add(id);
      const pts = [];
      for (let i = 0; i < p.length; i += 2) pts.push([p[i], p[i + 1]]);
      return { id, tool, color, width, pts };
    });
  } catch { return null; }
}
// The file of strokes, their numbers as they are: one drawn here is to a tenth of a pixel already (inkR), one not
// touched as it came
const inkR = v => Math.round(v * 10) / 10 || 0, inkRP = ([x, y]) => [inkR(x), inkR(y)];
const inkText = strokes => JSON.stringify({ ink: 1, strokes: strokes.map(s => ({ id: s.id, tool: s.tool, color: s.color, width: s.width, points: s.pts.flat() })) }) + "\n";
const inkDataURL = strokes => "data:application/json;base64," + btoa(inkText(strokes)); // the text is ASCII: ids, names, numbers
// The box the strokes take, their widths and 16 around (as store.InkBounds: a board's node maps it onto its own)
function inkBounds(strokes) {
  let a = Infinity, b = Infinity, c = -Infinity, d = -Infinity;
  for (const s of strokes) for (const [x, y] of s.pts) { const r = s.width / 2; a = Math.min(a, x - r); b = Math.min(b, y - r); c = Math.max(c, x + r); d = Math.max(d, y + r); }
  return a === Infinity ? { x: 0, y: 0, w: 1, h: 1 } : { x: a - 16, y: b - 16, w: c - a + 32, h: d - b + 32 };
}
// A curve through the points' midpoints (as store.inkPath)
function inkD(pts) {
  const f = v => v.toFixed(1);
  if (pts.length === 1) return `M${f(pts[0][0])} ${f(pts[0][1])}l0 0`;
  let d = `M${f(pts[0][0])} ${f(pts[0][1])}`;
  for (let i = 1; i < pts.length - 1; i++) d += `Q${f(pts[i][0])} ${f(pts[i][1])} ${f((pts[i][0] + pts[i + 1][0]) / 2)} ${f((pts[i][1] + pts[i + 1][1]) / 2)}`;
  return d + `L${f(pts.at(-1)[0])} ${f(pts.at(-1)[1])}`;
}
// One stroke's path: ink in the text's color (dark on paper, light on a dark screen), a marker see-through
function inkPath(s) {
  const p = svgEl("path", { d: inkD(s.pts), fill: "none", "stroke-width": s.width, "stroke-linecap": "round", "stroke-linejoin": "round" });
  p.style.stroke = s.color === "ink" ? "var(--fg)" : boardColor(s.color);
  if (s.tool === "marker") p.setAttribute("stroke-opacity", "0.35");
  return p;
}
// An svg of the strokes, its view their bounds (a board's handwriting, filled in when its file comes)
function inkPicture(strokes) {
  const b = inkBounds(strokes), svg = svgEl("svg", { viewBox: `${b.x} ${b.y} ${b.w} ${b.h}`, preserveAspectRatio: "none", class: "inkpic" });
  svg.append(...strokes.map(inkPath));
  return svg;
}

// Distance from p to the segment a–b
function inkSeg(p, a, b) {
  const dx = b[0] - a[0], dy = b[1] - a[1], l = dx * dx + dy * dy;
  const t0 = l ? Math.max(0, Math.min(1, ((p[0] - a[0]) * dx + (p[1] - a[1]) * dy) / l)) : 0;
  return Math.hypot(p[0] - a[0] - t0 * dx, p[1] - a[1] - t0 * dy);
}
const inkHits = (s, p, r) => s.pts.length === 1 ? Math.hypot(p[0] - s.pts[0][0], p[1] - s.pts[0][1]) <= r + s.width / 2 : s.pts.some((q, i) => i && inkSeg(p, s.pts[i - 1], q) <= r + s.width / 2);
// Fewer points, the line kept within eps (Ramer–Douglas–Peucker, without recursion)
function inkSimplify(pts, eps) {
  if (pts.length < 3) return pts;
  const keep = new Uint8Array(pts.length), stack = [[0, pts.length - 1]];
  keep[0] = keep[pts.length - 1] = 1;
  while (stack.length) {
    const [i, j] = stack.pop();
    let far = 0, at = -1;
    for (let k = i + 1; k < j; k++) { const d = inkSeg(pts[k], pts[i], pts[j]); if (d > far) { far = d; at = k; } }
    if (far > eps) { keep[at] = 1; stack.push([i, at], [at, j]); }
  }
  return pts.filter((_, i) => keep[i]);
}
// The part of s under the eraser at p (a circle of r, and the stroke's half width) cut out: each segment cut where it
// enters the circle's inside and where it leaves, what is left in pieces (each a stroke of its own, a new id). Its
// points stay; two at most are added a cut. Missed (only touched, on its edge): s itself.
function inkCut(s, p, r) {
  if (s.pts.length === 1) return []; // a dot hit
  const rr = r + s.width / 2, out = [];
  let run = [], cut = false;
  const end = () => { if (run.length > 1) out.push({ ...s, id: bdNewID(), pts: run }); run = []; };
  for (let i = 1; i < s.pts.length; i++) {
    const a = s.pts[i - 1], b = s.pts[i], dx = b[0] - a[0], dy = b[1] - a[1], fx = a[0] - p[0], fy = a[1] - p[1];
    const A = dx * dx + dy * dy, B = 2 * (fx * dx + fy * dy), C = fx * fx + fy * fy - rr * rr, disc = B * B - 4 * A * C;
    const at = t0 => inkRP([a[0] + dx * t0, a[1] + dy * t0]);
    const t1 = A && disc > 0 ? (-B - Math.sqrt(disc)) / (2 * A) : 0, t2 = A && disc > 0 ? (-B + Math.sqrt(disc)) / (2 * A) : 0; // in, out
    if (!A ? C >= 0 : disc <= 0 || t2 <= 0 || t1 >= 1) { // outside, but for its ends on the edge
      if (A) { if (!run.length) run.push(a); run.push(b); }
      continue;
    }
    cut = true;
    if (t1 > 0) { if (!run.length) run.push(a); run.push(at(t1)); } // goes in
    end();
    if (t2 < 1) run = [at(t2), b]; // comes out
  }
  if (!cut) return [s];
  end();
  return out;
}
const inkInside = (p, poly) => {
  let c = false;
  for (let i = 0, j = poly.length - 1; i < poly.length; j = i++)
    if ((poly[i][1] > p[1]) !== (poly[j][1] > p[1]) && p[0] < (poly[j][0] - poly[i][0]) * (p[1] - poly[i][1]) / (poly[j][1] - poly[i][1]) + poly[i][0]) c = !c;
  return c;
};

// Strokes on a plane that moves and zooms (a finger or two, the wheel, a trackpad's pinch); not readOnly: drawn on
// with the tool set (pen, marker, eraser by stroke or part, lasso, hand). change(strokes) after each change. at: the
// view it begins at (none: all of it fitted).
function inkPlane(host, strokes, { readOnly = false, change = () => {}, at = null } = {}) {
  const P = { tool: "pen", color: "ink", width: 4, erase: "stroke", strokes, past: [], next: [], sel: new Set(), view: { x: 0, y: 0, k: 1 } };
  const svg = svgEl("svg", { class: "inkplane" }), world = svgEl("g", {}), lines = svgEl("g", {}), over = svgEl("g", {});
  world.append(lines, over);
  svg.append(world);
  if (readOnly) svg.dataset.tool = "hand";
  const ring = el("div", { className: "inkring", hidden: true });
  host.append(svg, ring);
  const draw = () => { lines.replaceChildren(...P.strokes.map(inkPath)); marks(); };
  const view = () => { P.placed = true; world.setAttribute("transform", `translate(${P.view.x} ${P.view.y}) scale(${P.view.k})`); marks(); P.onview?.(P.view.k); };
  const toPlane = (cx, cy) => { const r = svg.getBoundingClientRect(); return [(cx - r.left - P.view.x) / P.view.k, (cy - r.top - P.view.y) / P.view.k]; };
  const zoom = (f, cx, cy) => {
    const r = svg.getBoundingClientRect(), px = cx - r.left, py = cy - r.top, k = Math.min(8, Math.max(0.1, P.view.k * f));
    P.view = { x: px - (px - P.view.x) * k / P.view.k, y: py - (py - P.view.y) * k / P.view.k, k };
    view();
  };
  const fit = () => {
    const r = svg.getBoundingClientRect();
    if (!P.strokes.length) { P.view = { x: r.width / 2, y: r.height / 2, k: 1 }; return view(); }
    const b = inkBounds(P.strokes), k = Math.min(2, Math.max(0.1, Math.min(r.width / b.w, r.height / b.h)));
    P.view = { k, x: r.width / 2 - (b.x + b.w / 2) * k, y: r.height / 2 - (b.y + b.h / 2) * k };
    view();
  };
  // The strokes selected (lasso): a dashed box around them
  function marks() {
    over.querySelectorAll(".selbox").forEach(e => e.remove());
    const sel = P.strokes.filter(s => P.sel.has(s.id));
    if (!sel.length) return P.onsel?.(null);
    const b = inkBounds(sel), k = P.view.k;
    over.append(svgEl("rect", { class: "selbox", x: b.x + 8, y: b.y + 8, width: b.w - 16, height: b.h - 16, fill: "none", stroke: "var(--accent-fg)", "stroke-width": 1.5 / k, "stroke-dasharray": `${5 / k} ${4 / k}` }));
    P.onsel?.(b);
  }
  const commit = before => {
    P.past.push(before);
    if (P.past.length > 200) P.past.shift();
    P.next = [];
    draw(); change(P.strokes);
  };
  const undo = () => { if (!P.past.length) return; P.next.push(P.strokes); P.strokes = P.past.pop(); P.sel.clear(); draw(); change(P.strokes); };
  const redo = () => { if (!P.next.length) return; P.past.push(P.strokes); P.strokes = P.next.pop(); P.sel.clear(); draw(); change(P.strokes); };
  const edit = f => { const before = P.strokes; P.strokes = f(P.strokes.map(s => ({ ...s }))); commit(before); };

  const down = new Map();
  let act = null, space = false;
  // What the touch in hand began, let go: its line not drawn, what it erased back
  const drop = () => {
    if (act?.el) act.el.remove();
    if (act?.kind === "erase" && act.changed || act?.kind === "move" && act.moved) { P.strokes = act.before; draw(); }
    if (act?.kind === "lasso") { P.sel = act.was; marks(); }
    act = null;
  };
  // The eraser from where it was to w, in steps of half its size: a quick swipe skips nothing between
  const eraseTo = w => {
    const r = INK_ERASER / P.view.k, from = act.last || w, n = Math.min(100, Math.ceil(Math.hypot(w[0] - from[0], w[1] - from[1]) / (r / 2)));
    for (let i = 1; i <= Math.max(1, n); i++) eraseAt([from[0] + (w[0] - from[0]) * i / Math.max(1, n), from[1] + (w[1] - from[1]) * i / Math.max(1, n)]);
    act.last = w;
  };
  const eraseAt = w => {
    const r = INK_ERASER / P.view.k;
    const next = P.erase === "part" ? P.strokes.flatMap(s => inkHits(s, w, r) ? inkCut(s, w, r) : [s]) : P.strokes.filter(s => !inkHits(s, w, r));
    if (next.length !== P.strokes.length || next.some((s, i) => s !== P.strokes[i])) { P.strokes = next; act.changed = true; draw(); }
  };
  // The two fingers down move and zoom from where they are now
  const pinch = () => {
    const [a, b] = [...down.values()];
    act = { kind: "pinch", d: Math.hypot(a[0] - b[0], a[1] - b[1]), c: [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2] };
  };
  let began = 0;
  svg.addEventListener("pointerdown", e => {
    if (e.button > 1) return; // a right click (its menu may keep its end)
    const pen = e.pointerType === "pen";
    if (!pen && act?.pen) return; // the hand on the glass while the pencil writes
    if (pen) { drop(); down.clear(); } // the pencil wins: over a hand that landed first, or a finger whose end never came
    // A touch that lands after a line has begun (the side of the hand) is let be: a pinch's two fingers come together
    if (act && act.kind !== "pinch" && act.kind !== "pan" && e.timeStamp - began > 150) return;
    if (!down.size) began = e.timeStamp;
    svg.setPointerCapture(e.pointerId);
    down.set(e.pointerId, [e.clientX, e.clientY]);
    if (down.size === 2) { drop(); return pinch(); } // two fingers: move and zoom; a line the first began is let go
    if (down.size > 2) return;
    const w = toPlane(e.clientX, e.clientY), tool = readOnly || space || e.button === 1 ? "hand" : P.tool;
    if (tool === "hand") act = { kind: "pan", last: [e.clientX, e.clientY] };
    else if (tool === "pen" || tool === "marker") {
      P.sel.clear(); marks();
      const s = { id: bdNewID(), tool, color: P.color, width: tool === "marker" ? P.width * 4.5 : P.width, pts: [w] };
      act = { kind: "draw", s, el: inkPath(s) };
      over.append(act.el);
    } else if (tool === "eraser") { act = { kind: "erase", before: P.strokes, changed: false }; eraseTo(w); }
    else if (tool === "lasso") {
      const sel = P.strokes.filter(s => P.sel.has(s.id)), b = sel.length && inkBounds(sel);
      if (b && w[0] > b.x && w[0] < b.x + b.w && w[1] > b.y && w[1] < b.y + b.h) act = { kind: "move", from: w, before: P.strokes, moved: false };
      else {
        const was = new Set(P.sel);
        P.sel.clear(); marks();
        act = { kind: "lasso", was, pts: [w], el: svgEl("path", { fill: "none", stroke: "var(--accent-fg)", "stroke-width": 1.5 / P.view.k, "stroke-dasharray": `${4 / P.view.k} ${4 / P.view.k}` }) };
        over.append(act.el);
      }
    }
    if (act) Object.assign(act, { pen, touch: e.pointerType === "touch" });
  });
  svg.addEventListener("pointermove", e => {
    if (!readOnly && P.tool === "eraser") {
      const r = host.getBoundingClientRect();
      Object.assign(ring.style, { left: e.clientX - r.left + "px", top: e.clientY - r.top + "px", width: INK_ERASER * 2 + "px", height: INK_ERASER * 2 + "px" });
      ring.hidden = false;
    }
    if (!down.has(e.pointerId) || !act) return;
    down.set(e.pointerId, [e.clientX, e.clientY]);
    if (act.kind === "pinch") {
      if (down.size !== 2) return;
      const [a, b] = [...down.values()], d = Math.hypot(a[0] - b[0], a[1] - b[1]), c = [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2];
      P.view.x += c[0] - act.c[0]; P.view.y += c[1] - act.c[1];
      zoom(d / act.d, c[0], c[1]);
      Object.assign(act, { d, c });
      return;
    }
    if (act.kind === "pan") { P.view.x += e.clientX - act.last[0]; P.view.y += e.clientY - act.last[1]; act.last = [e.clientX, e.clientY]; return view(); }
    for (const c of e.getCoalescedEvents?.() || [e]) {
      const w = toPlane(c.clientX, c.clientY);
      if (act.kind === "draw") { const l = act.s.pts.at(-1); if (Math.hypot(w[0] - l[0], w[1] - l[1]) * P.view.k > 1.5) act.s.pts.push(w); }
      else if (act.kind === "erase") eraseTo(w);
      else if (act.kind === "lasso") act.pts.push(w);
    }
    if (act.kind === "draw") act.el.setAttribute("d", inkD(act.s.pts));
    else if (act.kind === "lasso") act.el.setAttribute("d", "M" + act.pts.map(p => p.join(" ")).join("L") + "Z");
    else if (act.kind === "move") {
      const w = toPlane(e.clientX, e.clientY), dx = w[0] - act.from[0], dy = w[1] - act.from[1];
      act.from = w; act.moved = true;
      P.strokes = P.strokes.map(s => P.sel.has(s.id) ? { ...s, pts: s.pts.map(([x, y]) => inkRP([x + dx, y + dy])) } : s);
      draw();
    }
  });
  const up = e => {
    if (!down.delete(e.pointerId) || !act) return; // a touch let be ends nothing
    if (act.kind === "pinch") { if (!down.size) act = null; else if (down.size === 2) pinch(); return; } // one of three gone: from the two left
    const a = act;
    act = null;
    if (a.kind === "draw") { a.el.remove(); a.s.pts = inkSimplify(a.s.pts, 0.35 / P.view.k).map(inkRP); const before = P.strokes; P.strokes = [...P.strokes, a.s]; commit(before); }
    else if (a.kind === "erase" && a.changed) commit(a.before);
    else if (a.kind === "move" && a.moved) commit(a.before);
    else if (a.kind === "lasso") {
      a.el.remove();
      if (a.pts.length > 2) for (const s of P.strokes) if (s.pts.some(p => inkInside(p, a.pts))) P.sel.add(s.id);
      marks();
    }
  };
  svg.addEventListener("pointerup", up);
  svg.addEventListener("pointercancel", e => { // taken by the system (iOS: the palm): nothing drawn, erased or moved
    if (act && act.kind !== "pinch" && act.kind !== "pan" && down.has(e.pointerId)) { down.delete(e.pointerId); drop(); } else up(e);
  });
  // No finger left on the glass: none is held, though iOS may not have said one went (a pinch then never ended, a line
  // went on). What a mouse or the pencil holds ends with its own pointer's end.
  const fingers = () => !act || act.kind === "pinch" || act.touch;
  svg.addEventListener("touchend", e => { if (!e.touches.length && fingers()) { for (const pointerId of [...down.keys()]) up({ pointerId }); down.clear(); act = null; } });
  svg.addEventListener("touchcancel", e => { if (!e.touches.length && fingers()) { down.clear(); drop(); } });
  svg.addEventListener("touchstart", e => e.preventDefault(), { passive: false }); // no text selection or loupe from a stroke (iOS)
  svg.addEventListener("pointerleave", () => { ring.hidden = true; });
  svg.addEventListener("wheel", e => {
    e.preventDefault();
    if (e.ctrlKey || e.metaKey) zoom(Math.exp(-e.deltaY / 200), e.clientX, e.clientY); // a trackpad's pinch comes as ctrl+wheel
    else { P.view.x -= e.deltaX; P.view.y -= e.deltaY; view(); }
  }, { passive: false });
  let gz = 1; // Safari's own pinch
  svg.addEventListener("gesturestart", e => { e.preventDefault(); gz = 1; });
  svg.addEventListener("gesturechange", e => { e.preventDefault(); if (!act) zoom(e.scale / gz, e.clientX, e.clientY); gz = e.scale; }); // on a phone the pointers zoom (once), or a touch is let be
  draw();
  if (at) { P.view = { ...at }; view(); } else requestAnimationFrame(fit);
  return {
    P, fit, undo, redo, draw, zoom, edit,
    set tool(t0) { P.tool = t0; P.sel.clear(); ring.hidden = true; marks(); svg.dataset.tool = t0; },
    // Space held moves the plane; let go of elsewhere (another window), its keyup never comes here
    hold: on => { space = on; if (on) addEventListener("blur", () => { space = false; }, { once: true }); },
    get drawing() { return !!act; },
    get marking() { return act?.kind === "draw" || !!(act?.changed || act?.moved); }, // not looked around in, or nothing rubbed out yet
    reset: ss => { Object.assign(P, { strokes: ss, past: [], next: [] }); P.sel.clear(); draw(); }, // others' strokes: no undo back past them
    deleteSel: () => edit(ss => ss.filter(s => !P.sel.has(s.id))),
    duplicateSel: () => {
      const ids = new Set();
      edit(ss => [...ss, ...ss.filter(s => P.sel.has(s.id)).map(s => { const n = { ...s, id: bdNewID(), pts: s.pts.map(([x, y]) => inkRP([x + 24, y + 24])) }; ids.add(n.id); return n; })]);
      P.sel = ids; marks();
    },
    colorSel: c => edit(ss => ss.map(s => P.sel.has(s.id) ? { ...s, color: c } : s)),
  };
}

// Where a selection's buttons go (w × h, centred on x), in a stage of W × H: above it, else below it, else over it; in
// the stage, not under what is at its top (to over: 保存, 変更を捨てる, the zoom) or bottom (from under: the tools). box:
// the selection's top and bottom there.
function inkSelAt({ x, top, bottom }, w, h, { W, over, under }) {
  const gap = 8, lo = over + gap, hi = under - gap - h;
  const y = top - gap - h >= lo ? Math.min(top - gap - h, hi) : bottom + gap <= hi ? Math.max(bottom + gap, lo) : lo;
  return { x: Math.max(w / 2 + gap, Math.min(W - w / 2 - gap, x)), y };
}

// The tools over the strokes, in body: pen … hand, colors, widths, undo, redo and 全部消す below; 複製 … over a selection;
// the zoom (as a percentage) at the top right. change(strokes) after each change. keys(e, letters): a key pressed (letters: P M E L H
// pick a tool, not where E is the app's 完了). was: the P of the ones before, on the same whiteboard: its tool, color,
// width and view kept.
function inkTools(body, strokes, change, was) {
  const stage = el("div", { className: "inkstage" });
  const p = inkPlane(stage, strokes, { change: ss => { change(ss); bars(); }, at: was?.placed && was.view }); // not painted yet (a tab behind): nowhere to stay
  if (was) Object.assign(p.P, { color: was.color, width: was.width, erase: was.erase });
  const btn = (label, f, cls = "", tip = label) => el("button", { type: "button", className: cls, textContent: label, title: tip, ariaLabel: tip, onclick: f });
  const tools = el("div", { className: "inktools", role: "toolbar", ariaLabel: t("道具") });
  const sub = el("div", { className: "inksub", hidden: true });
  const sel = el("div", { className: "inksel", hidden: true },
    btn(t("複製"), () => p.duplicateSel()), btn(t("色を変える"), () => p.colorSel(p.P.color)), btn(t("削除"), () => p.deleteSel(), "danger"));
  p.P.onsel = b => {
    sel.hidden = !b;
    if (!b) return;
    const { x, y, k } = p.P.view, s = stage.getBoundingClientRect(), r = sel.getBoundingClientRect();
    const tops = [...body.querySelectorAll(".inksave, .inkzoom")].map(e => e.getBoundingClientRect().bottom - s.top);
    const at = inkSelAt({ x: (b.x + b.w / 2) * k + x, top: b.y * k + y, bottom: (b.y + b.h) * k + y }, r.width, r.height,
      { W: s.width, over: Math.max(0, ...tops), under: tools.getBoundingClientRect().top - s.top });
    Object.assign(sel.style, { left: at.x + "px", top: at.y + "px" });
  };
  const tool = (name, label) => btn(label, () => { p.tool = name; bars(); }, "tool", label);
  const toolBtns = { pen: tool("pen", t("ペン")), marker: tool("marker", t("マーカー")), eraser: tool("eraser", t("消しゴム")), lasso: tool("lasso", t("囲む")), hand: tool("hand", t("動かす")) };
  const sws = [["ink", t("インク")], ...Object.entries(BOARD_PRESETS).map(([c], i) => [c, t(BOARD_NAMES[i])])].map(([c, label]) => {
    const s = btn("", () => { p.P.color = c; if (!["pen", "marker"].includes(p.P.tool)) p.tool = "pen"; bars(); }, "sw", label);
    s.style.setProperty("--sw", c === "ink" ? "var(--fg)" : BOARD_PRESETS[c]);
    s.dataset.c = c;
    return s;
  });
  const wds = INK_WIDTHS.map(w => { const b = btn("", () => { p.P.width = w; bars(); }, "wd", t("太さ {0}", w)); b.append(el("span", { style: `height:${Math.max(2, w)}px` })); b.dataset.w = w; return b; });
  const undo = btn("", () => p.undo(), "iconbtn", t("取り消し")), redo = btn("", () => p.redo(), "iconbtn", t("やり直す"));
  undo.append(icon("undo")); redo.append(icon("redo"));
  const clear = btn("", () => { if (p.P.strokes.length && confirm(t("全部消しますか？"))) p.edit(() => []); }, "tool clear", t("全部消す")); // ↩ brings them back
  clear.append(icon("trash"), el("span", { textContent: t("全部消す") })); // on a phone its picture alone
  const erases = [["stroke", t("線ごと消す")], ["part", t("なぞった所だけ消す")]].map(([m, label]) => { const b = btn(label, () => { p.P.erase = m; bars(); }); b.dataset.m = m; return b; });
  sub.append(...erases);
  tools.append(...Object.values(toolBtns), el("span", { className: "sep" }), ...sws, el("span", { className: "sep" }), ...wds, el("span", { className: "sep" }), undo, redo, clear);
  const foot = el("div", { className: "inkfoot" }, sub, tools); // the tools in as many rows as they need, 消しゴム's own above them
  const pct = el("span", { className: "pct", textContent: "100%" });
  p.P.onview = k => { pct.textContent = Math.round(k * 100) + "%"; };
  function bars() {
    const lit = (b, on) => { b.classList.toggle("on", on); b.ariaPressed = String(on); };
    for (const [n, b] of Object.entries(toolBtns)) lit(b, p.P.tool === n);
    for (const s of sws) lit(s, s.dataset.c === p.P.color);
    for (const w of wds) lit(w, +w.dataset.w === p.P.width);
    for (const b of erases) lit(b, b.dataset.m === p.P.erase);
    sub.hidden = p.P.tool !== "eraser";
    undo.disabled = !p.P.past.length; redo.disabled = !p.P.next.length; clear.disabled = !p.P.strokes.length;
  }
  body.append(stage, sel, foot,
    el("div", { className: "inkzoom" }, btn("−", () => { const r = stage.getBoundingClientRect(); p.zoom(0.8, r.left + r.width / 2, r.top + r.height / 2); }, "", t("縮小")),
      pct, btn("+", () => { const r = stage.getBoundingClientRect(); p.zoom(1.25, r.left + r.width / 2, r.top + r.height / 2); }, "", t("拡大")),
      btn(t("全体"), () => p.fit(), "", t("全体を表示"))));
  const keys = (e, letters) => {
    if (e.target.closest?.("input, textarea, select")) return;
    const k = e.key.toLowerCase(), mod = e.metaKey || e.ctrlKey;
    if (mod && k === "z") { e.preventDefault(); e.shiftKey ? p.redo() : p.undo(); }
    else if (!mod && (e.key === "Backspace" || e.key === "Delete") && p.P.sel.size) { e.preventDefault(); p.deleteSel(); }
    else if (e.key === " " && !e.repeat && (body.contains(e.target) || !e.target.closest?.("button"))) { e.preventDefault(); p.hold(true); } // a button's elsewhere is its own (a link has none)
    else if (letters && !mod && { p: 1, m: 1, e: 1, l: 1, h: 1 }[k]) { p.tool = { p: "pen", m: "marker", e: "eraser", l: "lasso", h: "hand" }[k]; bars(); }
  };
  if (was) pct.textContent = Math.round(was.view.k * 100) + "%";
  p.tool = was?.tool || "pen";
  bars();
  return { p, keys, btn, bars };
}

// The editor: the whole window, strokes drawn on till 完了 (done(strokes): saved, true; else it stays open) or
// キャンセル (asked first if anything changed): a board's handwriting. draft: the key what is drawn is kept under in this
// browser till either (the page dropped meanwhile: opened again, it goes on from there)
function inkEdit(strokes, { title, done, draft, closed }) {
  const d = el("dialog", { className: "inked" }), body = el("div", { className: "inkbody", tabIndex: -1, autofocus: true }); // the keys are its own from the start, not キャンセル's
  body.setAttribute("role", "group"); body.setAttribute("aria-label", title);
  const start = inkText(strokes), key = draft && "artitail.hand." + draft;
  let busy = false, unkept = false;
  const { p, keys, btn } = inkTools(body, key && inkRead(inkKept(key)?.text) || strokes, ss => {
    const text = key && inkText(ss);
    if (!key || inkStore(key, text === start ? null : { text }) || text === start || unkept) return;
    unkept = true; // held here, and leaving asked about (beforeunload, which iOS doesn't): said once, as on a whiteboard
    alert(t("このブラウザに下書きを残せません。閉じる前に保存してください。"));
  });
  const ok = btn(t("完了"), async () => {
    if (busy) return;
    if (!inkRead(inkText(p.P.strokes))) return alert(t("線か点が多すぎて保存できません（線は 20000 本、点は 50 万個まで）"));
    busy = body.inert = true; ok.textContent = t("保存中…"); tell(t("保存中…"), d); ok.disabled = true; // nothing drawn while it is sent
    const saved = await done(p.P.strokes).catch(e => { alert(t("保存できませんでした：{0}", e.message)); return false; });
    busy = body.inert = false; ok.textContent = t("完了"); ok.disabled = false;
    if (saved) { if (key) inkStore(key, null); d.close(); }
  }, "go");
  const cancel = () => {
    if (busy) return;
    if (inkText(p.P.strokes) !== start && !confirm(t("書いたものを捨てますか？"))) return;
    if (key) inkStore(key, null);
    d.close();
  };
  onEsc(d, cancel);
  d.addEventListener("close", () => { d.remove(); closed?.(); });
  d.append(el("div", { className: "inktop" }, btn(t("キャンセル"), cancel), el("b", { textContent: title }), ok), body);
  d.addEventListener("keydown", e => { if (!busy) keys(e, true); });
  d.addEventListener("keyup", e => { if (e.key === " ") p.hold(false); });
  document.body.append(d);
  d.showModal();
  return d;
}

// Three ways merged: base (the version the draft was made from), mine (the draft), theirs (the latest). Each stroke
// is touched (added, removed or changed) on one side at most, or put the same on both (mine, saved before), else null
// (asked). The result: theirs, less what I removed, mine where I changed or added; mine as it is when it has all they did.
function inkMerge(base, mine, theirs) {
  const map = l => new Map(l.map(s => [s.id, JSON.stringify(s)])), B = map(base), M = map(mine), T = map(theirs);
  const touched = X => new Set([...B.keys(), ...X.keys()].filter(id => B.get(id) !== X.get(id)));
  const tm = touched(M), tt = touched(T);
  if ([...tt].every(id => M.get(id) === T.get(id))) return mine;
  if ([...tm].some(id => tt.has(id) && (!M.has(id) || M.get(id) !== T.get(id)))) return null;
  const mine1 = new Map(mine.map(s => [s.id, s]));
  return [...theirs.filter(s => !tm.has(s.id) || mine1.has(s.id)).map(s => tm.has(s.id) ? mine1.get(s.id) : s), ...mine.filter(s => !B.has(s.id) && !T.has(s.id))];
}

// Drafts this browser refused to keep (storage full, or off): held here till the page goes, asked about then
const inkUnstored = new Map();
function inkStore(key, d) { // d null: removed. False: only held here, or not at all (another tab's now: bdStale)
  if (bdStale.has(bdOf(key))) return false;
  inkUnstored.set(key, d);
  inkTell(key, d);
  try { if (d) localStorage.setItem(key, JSON.stringify(d)); else localStorage.removeItem(key); inkUnstored.delete(key); return true; } catch { return false; }
}
// The app (its web view) told whether a whiteboard has a draft, and of what: an agent's page over it, the app shows the
// draft (as bdHome does), with no page of ours open to ask. Once for each change, not for each stroke
let inkTold = "";
function inkTell(key, d) {
  const id = /^artitail\.ink\.([^.]+)$/.exec(key)?.[1], app = globalThis.webkit?.messageHandlers?.artitail;
  const what = { draft: id, base: d?.base ?? null, entry: d?.entry ?? null }, now = JSON.stringify(what);
  if (!id || !app || now === inkTold) return;
  inkTold = now;
  app.postMessage(what);
}
const inkHas = key => { if (inkUnstored.has(key)) return !!inkUnstored.get(key); try { return !!localStorage.getItem(key); } catch { return false; } };
function inkKept(key) {
  if (inkUnstored.has(key)) return inkUnstored.get(key);
  try { return JSON.parse(localStorage.getItem(key)); } catch { return null; }
}
addEventListener("beforeunload", e => { if ([...inkUnstored.values()].some(Boolean)) { e.preventDefault(); e.returnValue = ""; } });
let inkOn = null; // the whiteboard shown: its artifact, box, plane, version, whether it is being saved, and its keys let go (off)

// A whiteboard's save sent and not answered yet: {key, base, text: the strokes sent, over; mine: the draft's, when
// what was sent is them merged with another's}, as a board's (bdRec)
const inkRecKey = id => "artitail.ink." + id + ".save";
// The draft of whiteboard id kept in this browser: the version and file it was made from, and its strokes; null: none
function inkDraft(id) {
  const k = inkKept("artitail.ink." + id), strokes = k && Number.isInteger(k.base) && typeof k.entry === "string" && inkRead(k.text);
  return strokes ? { base: k.base, entry: k.entry, text: k.text, strokes, same: k.same === true } : null;
}
// The version a whiteboard's draft is shown on while the latest is no whiteboard (a page an agent put over it): the
// one it was made from, else the newest of its file; none: 0
function inkHome(a) {
  const d = inkDraft(a.id), vs = d ? a.versions.filter(x => x.entry === d.entry).map(x => x.version) : [];
  return vs.includes(d?.base) ? d.base : vs.at(-1) || 0;
}

// A whiteboard (an artifact whose entry is .ink): drawn on where it is shown, as the latest version (under a page put
// over it, its draft: inkHome); 保存 makes a new version of it, and it is drawn on still. What is drawn and not saved is
// kept in this browser (a draft) till then, or 変更を捨てる; a draft of another file (an agent's version renamed it) is
// opened here or thrown away first. An older version is only looked at; この版から書く makes it the draft.
async function whiteboard(a, ver) {
  const key = "artitail.ink." + a.id, at = shown;
  let hv = parseHash().v || 0;
  const url = v => fileURL(a.id, v.version, v.entry);
  $("#full").href = url(ver) + "?render";
  // Another version of the one shown: that one stays till this is read and a line being drawn on it ends
  const on = inkOn?.id === a.id && inkOn.box.isConnected ? inkOn : null, sending = on?.busy;
  if (!on) $("#body").replaceChildren(el("div", { className: "empty", textContent: t("読み込み中…") }));
  const r = await fetch(url(ver)).catch(() => null), text = r?.ok ? await r.text().catch(() => null) : null, why = text == null ? await whyNot(r) : "";
  while (shown === at && on?.box.isConnected && (on.busy || on.p.drawing)) await new Promise(r => setTimeout(r, 100));
  if (shown !== at || sending && on.box.isConnected && on.v === ver.version) return; // another was asked for meanwhile, or it is the one just saved there
  if (text == null) { // not read (offline): asked for again at the next refresh, or here
    shown = "";
    if (on && !hv && on.save) return; // the one drawn on stays (not one only looked at: it isn't the one asked for)
    return $("#body").replaceChildren(unreadHere(why, inkDraft(a.id), () => { shown = ""; show(); }));
  }
  inkOn?.off(); inkOn = null;
  const strokes = inkRead(text);
  if (!strokes) return $("#body").replaceChildren(fileLink(url(ver) + "?source", ver.entry, "ホワイトボード"));
  const box = el("div", { className: "inkv" }), home = bdHome(a);
  let kept = inkDraft(a.id);
  if (kept?.same && kept.base < ver.version && home === ver.version && home === a.version) inkStore(key, kept = null); // nothing drawn: kept only while a page was over it
  inkTell(key, kept);
  const again = () => { shown = ""; show(); };
  const only = (...bar) => { // looked at, not drawn on
    const stage = el("div", { className: "inkstage" }), p = inkPlane(stage, strokes, { readOnly: true });
    box.append(stage, el("div", { className: "inkbar" }, ...bar, el("button", { type: "button", onclick: () => p.fit(), textContent: t("全体") })));
    inkOn = { id: a.id, box, p, v: ver.version, off() {} };
    $("#body").replaceChildren(box);
  };
  if (ver.version !== home) {
    const write = el("button", { type: "button", className: "go", textContent: t("この版から書く"), onclick: () => {
      if (inkDraft(a.id) && !confirm(t("今の下書きを、この版の線で置き換えますか？"))) return;
      inkStore(inkRecKey(a.id), null);
      if (!inkStore(key, { base: a.version, entry: ver.entry, text: inkText(strokes) })) alert(t("このブラウザに下書きを残せません。閉じる前に保存してください。"));
      globalThis.webkit?.messageHandlers?.artitail?.postMessage("latest"); // the app picks the latest too
      location.hash = a.id;
    } });
    const top = a.versions?.find(v => v.version === a.version);
    return only(...top?.entry === ver.entry ? [write] : []);
  }
  if (kept && kept.entry !== ver.entry) return only( // drawn on now, it would be written over
    el("span", { textContent: t("{0} の下書きが残っています", kept.entry) }),
    el("button", { type: "button", className: "go", textContent: t("下書きを開く"), onclick: () => { const k = inkDraft(a.id); inkStore(inkRecKey(a.id), null); if (k) inkStore(key, { base: k.base, entry: ver.entry, text: k.text }); again(); } }), // as it is now (another tab's too)
    el("button", { type: "button", textContent: t("下書きを捨てる"), onclick: () => { if (confirm(t("書いたものを捨てますか？"))) { inkStore(inkRecKey(a.id), null); inkStore(key, null); again(); } } }));
  // from: the version the strokes were made from (base, as read: a draft's is read again on a conflict)
  const from = kept ? { base: kept.base, strokes: kept.base === ver.version ? strokes : null } : { base: ver.version, strokes };
  const body = el("div", { className: "inkbody" }), me = inkOn = { id: a.id, box, v: ver.version, busy: false };
  let orig = inkText(strokes), unkept = false, drafted = !!kept;
  // A page is over it: its draft stays till saved or thrown away, as saved again too (bdUnderPage), or the page would take its place, and the undo with it
  const under = () => cur?.id === a.id && cur.version > me.v && kind(cur.versions.find(x => x.version === cur.version)?.entry) !== "ホワイトボード";
  const keep = ss => {
    if (bdStale.has(a.id)) return; // another tab's: nothing said of storage
    const text = inkText(ss);
    drafted = text !== orig || from.base !== me.v || under() || !!inkKept(inkRecKey(a.id)); // drawn back to what is saved: no draft (but a save not answered: it may be saved, and then this takes it back)
    if (!inkStore(key, drafted ? { base: from.base, entry: ver.entry, text, ...text === orig && from.base === me.v && !inkKept(inkRecKey(a.id)) ? { same: true } : {} } : null) && drafted && !unkept) { // held here: kept through a version coming
      alert(t("このブラウザに下書きを残せません。閉じる前に保存してください。"));
      unkept = true;
    }
    state();
  };
  const { p, keys, btn, bars } = inkTools(body, kept?.strokes || strokes, keep, on?.p.P);
  me.p = p;
  // The first line in hand: the app told as it is drawn, not as it ends, or a page come meanwhile would be put over it there
  // (here show() waits). Once it moves (a pinch's first finger is let go before), and as it is let go with nothing kept
  body.addEventListener("pointermove", () => { if (p.marking && !drafted && !bdStale.has(a.id)) inkTell(key, { base: from.base, entry: ver.entry }); });
  for (const ev of ["pointerup", "pointercancel", "touchend", "touchcancel"]) body.addEventListener(ev, () => { if (!p.marking && !drafted) inkTell(key, inkDraft(a.id)); });
  const save = me.save = btn(t("保存"), () => saveBy(() => inkSave(a.id, ver.entry, from, p.P.strokes)), "go");
  async function saveBy(send, auto) { // auto: only the save sent before
    if (me.busy || !drafted) return;
    if (!inkRead(inkText(p.P.strokes))) return alert(t("線か点が多すぎて保存できません（線は 20000 本、点は 50 万個まで）"));
    me.busy = body.inert = true; save.textContent = t("保存中…"); tell(t("保存中…")); // nothing drawn while it is sent
    const sent = inkText(p.P.strokes), saved = await send().catch(e => { if (!auto || !inkKept(inkRecKey(a.id))) saveFailed(e, !inkUnstored.has(key)); return null; }); // auto, not heard: kept still
    const dropped = saved && inkKept(key)?.text === sent; // not one drawn meanwhile (a version came, and it was drawn on again)
    if (dropped) inkStore(key, null);
    const here = box.isConnected && parseHash().id === a.id && (parseHash().v || 0) === hv;
    if (dropped && here) { // drawn on still, as the version saved: its tools, view and undo as they were
      const v = saved.version;
      Object.assign(from, { base: v, strokes: saved.strokes });
      orig = inkText(saved.strokes); me.v = v; drafted = false;
      if (orig !== sent) p.reset(saved.strokes); // merged with another's
      shown = `${a.id}/${v}/${v}`; // what show() calls it (03-viewer.js): not built again
      $("#full").href = url({ version: v, entry: ver.entry }) + "?render";
      bars(); state();
    } else if (dropped && !box.isConnected && parseHash().id === a.id) shown = ""; // shown again meanwhile from that draft: built again
    me.busy = false; body.inert = bdStale.has(a.id); save.textContent = t("保存");
    if (!saved) return;
    tell(t("v{0} を保存しました", saved.version));
    const app = globalThis.webkit?.messageHandlers?.artitail;
    app?.postMessage("saved"); // the app (its web view) reads the new version
    if (here && hv) { hv = 0; location.hash = a.id; app?.postMessage("latest"); } // saved from #id/vN: the one saved. Not from another looked at now
    put(saved.artifact); // shown once, as the latest (show())
  }
  const toss = btn(t("変更を捨てる"), () => {
    if (me.busy || !confirm(t("書いたものを捨てますか？"))) return;
    inkStore(inkRecKey(a.id), null);
    inkStore(key, null);
    again();
  });
  function state() { save.disabled = !drafted || bdStale.has(a.id); toss.hidden = !drafted || bdStale.has(a.id); }
  me.stale = () => { // another tab wrote its draft: looked at only, till reloaded (bdStale)
    body.inert = true; state();
    box.append(el("div", { className: "inkbar", role: "status" }, el("span", { textContent: t("別のタブでこの下書きが変わりました。このタブでは編集できません。") }),
      el("button", { type: "button", textContent: t("再読み込み"), onclick: () => location.reload() })));
  };
  state();
  body.append(el("div", { className: "inksave" }, toss, save));
  box.append(body);
  $("#body").replaceChildren(box);
  if (bdStale.has(a.id)) me.stale(); // built again (a version came): still another tab's
  const down = e => { if (box.isConnected && !me.busy && !bdStale.has(a.id) && !$("dialog[open]:modal")) keys(e, false); };
  const up = e => { if (e.key === " ") p.hold(false); };
  addEventListener("keydown", down);
  addEventListener("keyup", up);
  me.off = () => { removeEventListener("keydown", down); removeEventListener("keyup", up); };
  // A save whose answer wasn't heard, and a version newer than its base: that one, maybe. Sent again as it was, as a
  // board's is (bdAgain): made, it is the draft, saved. Drawn on since: left for 保存, which goes on from it
  const rec = inkKept(inkRecKey(a.id));
  if (rec && kept && a.version > rec.base && kept.text === (rec.mine || rec.text) && !bdStale.has(a.id)) await saveBy(() => inkSend(a.id, ver.entry, rec), true);
}
// rec (inkRecKey's) sent, or sent again as it was: the artifact, the version it made and its strokes; null (409): it
// never was made, and another came. Refused otherwise, thrown. Answered, it is kept no more (408: its body cut short on
// the way, not answered; the server's error neither)
async function inkSend(id, name, rec) {
  const rk = inkRecKey(id), fd = new FormData();
  for (const [k, x] of [["id", id], ["entry", name], ["keep_files", "true"], ["base_version", String(rec.base)], ...rec.over ? [["over", String(rec.over)]] : []]) fd.append(k, x);
  fd.append("file", new Blob([rec.text], { type: "application/json" }), name);
  const r = await reach("/api/artifacts", { method: "POST", headers: { "Idempotency-Key": rec.key }, body: fd }), j = r.ok ? await r.json().catch(cut) : null; // cut off: sent again
  if (r.status < 500 && r.status !== 408 && inkKept(rk)?.key === rec.key) inkStore(rk, null);
  if (j) return { artifact: j.artifact, version: j.version, strokes: inkRead(rec.text) };
  if (r.status === 409) return null;
  throw new Error(await whyNot(r));
}
// Saved as a new version of from.base; one saved meanwhile (409) is merged with when nothing is touched by both
// (from.strokes: base's, read here when not given), else the owner says (overwrite it, or keep editing). Each save is
// kept (inkRecKey) till it is answered, and sent again as it was: a lost answer is answered then with the version it
// made, merged with as another's is when drawn on since. The artifact, the version saved and its strokes, else null.
async function inkSave(id, name, from, mine) {
  const rk = inkRecKey(id), send = rec => inkSend(id, name, rec);
  const read = async (u, gone) => { // read whole, or it isn't known what they changed: said, saved again later. gone: null once deleted
    const r = await reach(u);
    if (!r.ok && !(gone && r.status === 404)) throw new Error(t("読み込めませんでした") + ` (HTTP ${r.status})`);
    return r.ok ? r : null;
  };
  const post = (base, ss, over) => { // mine: the draft, when what is sent is it merged
    const rec = { key: bdNewID(), base, text: inkText(ss), ...over ? { over } : {}, ...ss !== mine ? { mine: inkText(mine) } : {} };
    inkStore(rk, rec);
    return send(rec);
  };
  const rec = inkKept(rk);
  let made = rec && await send(rec);
  if (made && inkText(mine) === (rec.mine || rec.text)) return made; // not drawn on since
  if (!rec && (made = await post(from.base, mine))) return made;
  // Another's came (409); or mine was made, and drawn on since: the latest has it, merged with from the draft it was sent from
  if (made) inkStore(rk, rec); // till what goes on from it is sent: the latest not read, it is sent again
  const m = (await (await read("/api/artifacts/" + encodeURIComponent(id))).json().catch(cut)).artifact, v = m?.version, top = m?.versions?.find(x => x.version === v);
  const theirs = top?.entry === name ? inkRead(await (await read(fileURL(id, v, name))).text().catch(cut)) : null;
  const base = theirs && (made ? inkRead(rec.mine || rec.text) : from.strokes || inkRead(await (await read(fileURL(id, from.base, name), true))?.text().catch(cut) ?? ""));
  let ss = base && inkMerge(base, mine, theirs), over = 0;
  if (ss && inkText(ss) === inkText(theirs)) { // the latest has all of mine: saved before (v0.106's save, its answer lost), nothing to save again
    if (made) inkStore(rk, null);
    return { artifact: m, version: v, strokes: theirs };
  }
  if (!ss) {
    if (!confirm(t("ほかで新しい版 v{0} が保存されています。この下書きで上書きしますか？", v))) return null;
    ss = mine; over = from.base < v && (!aiSt || aiSt.owner) ? from.base : 0; // the comments done in those saved over: open again
  }
  if (!(made = await post(v, ss, over))) throw new Error(t("保存する間に新しい版が出ました"));
  return made;
}
