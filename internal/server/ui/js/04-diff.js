// ==== Diff: the version shown against the one before it in its history ====
// The server says which files changed; the text of a changed one is compared here, line by line
const TEXTY = /\.(html?|css|m?js|cjs|jsx|tsx?|mdx?|markdown|canvas|txt|json|ya?ml|toml|py|go|rs|swift|sh|srt|vtt|csv|svg|xml)$/i;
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
const STATUS = { changed: "変更", added: "新規", removed: "削除された" };
let diffSeq = 0; // the last asked for: an answer that comes late isn't put in another's dialog
async function openDiff() {
  const a = cur, ver = a && a.versions.find(x => x.version === viewNow(a).on); // the one on the screen
  if (!ver) return;
  $("#df-what").textContent = t("読み込み中…");
  $("#df-list").replaceChildren();
  $("#df").showModal();
  const seq = ++diffSeq;
  const r = await fetch(`/api/artifacts/${a.id}/diff?v=${ver.version}`).catch(() => null);
  const j = r?.ok ? await r.json().catch(() => null) : null;
  const why = j ? "" : r ? t("差分を読み込めませんでした：") + await whyNot(r) : unreached();
  if (seq !== diffSeq || cur?.id !== a.id) return; // another version's, or artifact; cur itself is replaced by each refresh
  if (!j) return void ($("#df-what").textContent = why);
  const order = ["changed", "added", "removed", "same"], files = j.files.sort((x, y) => order.indexOf(x.status) - order.indexOf(y.status) || byName(x.name, y.name));
  const same = files.filter(f => f.status === "same").length;
  $("#df-what").textContent = `v${j.from} → v${j.to}` + " · " + (files.length === same ? t("ファイルの中身は同じです") : t("変わったファイル {0}", files.length - same));
  $("#df-list").replaceChildren(...files.filter(f => f.status !== "same").map(f => {
    const li = el("li", {}, el("span", { className: "st " + f.status, textContent: t(STATUS[f.status]) }), el("span", { className: "fn", textContent: f.was ? f.was + " → " + f.name : f.name }));
    if (f.status === "changed" && TEXTY.test(f.name) && Math.max(f.size || 0, f.was_size || 0) > 1 << 20) li.append(el("span", { className: "files", textContent: t("長すぎて、ここでは比べられません") }));
    else if (f.status === "changed" && TEXTY.test(f.name)) { // a big one fetched whole could hang a phone
      const b = el("button", { type: "button", textContent: t("行の差分") });
      b.onclick = async () => {
        b.disabled = true;
        const get = (v, n) => fetch(fileURL(a.id, v, n)).then(r => r.ok ? r.text() : Promise.reject(r.status));
        try {
          const [x, y] = await Promise.all([get(j.from, f.was || f.name), get(j.to, f.name)]);
          const norm = s => { try { return /\.canvas$/i.test(f.name) ? canon(JSON.parse(s)) : s; } catch { return s; } }; // apps write a board each their own way
          const ops = lineDiff(norm(x).split("\n"), norm(y).split("\n"));
          b.replaceWith(ops?.some(o => o[0] !== " ") ? diffView(ops) : el("p", { className: "files", textContent: t(ops ? "行の違いはありません" : "長すぎて、ここでは比べられません") })); // none: written another way
        } catch { b.replaceWith(el("p", { className: "files", textContent: t("読み込めませんでした") })); }
      };
      li.append(b);
    }
    return li;
  }), ...(same ? [el("li", { className: "files", textContent: t("同じファイル {0}", same) })] : []));
}
$("#df-no").addEventListener("click", () => $("#df").close());
$("#srcm").addEventListener("click", () => { $("#morem").hidePopover(); $("#src").click(); });
$("#src").addEventListener("click", () => { srcFor = srcFor === cur?.id ? "" : cur?.id || ""; show(); });
// Several photos, one under another. Tap one: the viewer opens on it.
function gallery(srcs, names) {
  // one this browser can't draw becomes a link; the photo viewer counts only the photos shown
  const photo = (src, name) => {
    const view = () => viewPhotos([...g.querySelectorAll("img")].indexOf(img));
    const img = pressable(el("img", { src, alt: name, loading: "lazy", onclick: view,
      onerror: () => img.replaceWith(el("a", { href: src, textContent: name, target: "_blank", rel: "noopener", style: "color:var(--link); padding:8px" })) }), view);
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
  g.addEventListener("loadedmetadata", mark, true); // a video's
  new ResizeObserver(mark).observe(g);
  return el("div", { className: "gwrap" }, g, up, down);
}
// Photo viewer for several photos (the gallery's, or a comment's): swipe (or ← →) between them, starting at photo i
function viewPhotos(i, pics = [...document.querySelectorAll("#body .gallery img")]) {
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
$("#lb").addEventListener("close", () => { if (!$("#lb").open) $("#lb-s").replaceChildren(); });
// With several photos, "open" opens the viewer on the photo in view (you can swipe from there), not a new tab
$("#full").addEventListener("click", e => {
  const g = $("#body .gallery");
  if (!g || g.querySelector("video") || e.metaKey || e.ctrlKey || e.shiftKey) return; // ⌘-click: a tab
  e.preventDefault();
  const top = g.getBoundingClientRect().top;
  const i = [...g.querySelectorAll("img")].findIndex(x => { const r = x.getBoundingClientRect(); return (r.top + r.bottom) / 2 > top; });
  viewPhotos(Math.max(i, 0));
});
