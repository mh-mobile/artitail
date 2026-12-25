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

// The viewer's versions of a (viewOf, 03-view.js) as the page is now: its address, what is on the screen, its player
const viewNow = (a, moved) => viewOf(a, { want: parseHash().v, home: bdHome(a), drawn: viewDrawn(a, shown, bd), inHand: viewInHand(player()) || viewUsed($("#body iframe"), document), moved, known: viewKnown(a, location.hash) });
let wentTo = null; // the address show() last ran at
// Version p of the artifact open: by its address, or (the address it is at already) drawn anew, a held one let go of
function viewGo(a, p) {
  const h = viewTo(a, p, bdHome(a), location.hash);
  if (h) return void (location.hash = h);
  $("#body").replaceChildren(); // its player too: nothing in hand
  shown = "";
  show();
}

function show() {
  const { id, v: want } = parseHash();
  const was = document.body.classList.contains("open");
  document.body.classList.toggle("open", !!id);
  mark();
  // One pane at a time: the one gone took the keyboard (and a screen reader's place) with it. Not as the page opens
  if (narrow.matches && wentTo !== null && was !== !!id) (id ? $("#vt") : document.querySelector(`#items a[href="#${CSS.escape(cur?.id || "")}"]`))?.focus({ preventScroll: true });
  if (cur && cur.id !== id) cur = null; // another artifact's: never acted on from this one
  const a = cur;
  viewKnown(a, location.hash);
  if (id && !a && gone !== id) fetchOne(id);
  // A newer version came while one plays: that one plays on, the newer said beside it. Not when the address moved
  // (from /v1 to the latest, another artifact): not a refresh
  const moved = wentTo !== location.hash;
  const vs = a && viewNow(a, moved), ver = a && a.versions.find(x => x.version === vs.v);
  if (vs?.kept && $("#body iframe")) $("#body iframe").held = true;
  // The version asked for is gone (deleted elsewhere): the latest, in place of it in the history
  if (a && want && !ver) {
    // Newer than the one read: just published, so read it again once before giving up on it
    if (want > a.version && pinTried !== location.hash) { pinTried = location.hash; fetchOne(a.id); return; }
    history.replaceState(null, "", "#" + a.id); return show();
  }
  wentTo = location.hash;
  // The latest, shown to someone for 3 s: a tab left open on a screen, not looked at, doesn't make it read, nor one
  // passed on the way (j/k, the next after ⌥E / ⌥U). Once a look: unread again meanwhile (未読に戻す, on another
  // device), it stays so till it is come back to
  if (moved) seenAt.said = "";
  if (viewRead(a, ver?.version, document)) {
    const k = a.id + "/" + a.version;
    if (seenAt.said === k) seenAt.k = "";
    else if (seenAt.k !== k) { Object.assign(seenAt, { k, t: Date.now() }); setTimeout(show, 3000); }
    else if (Date.now() - seenAt.t >= 2900) { seenAt.said = k; markSeen(a); }
  } else seenAt.k = "";
  $("#more").hidden = $("#share").hidden = !ver;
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
  $("#vdone").hidden = $("#vkept").hidden = $("#unr").hidden = !ver || !aiSt?.owner; // the owner's list
  if ($(cm ? "#cmt" : "#ask").hidden && $("#ai").open) $("#ai").close();
  const open = (a?.comments || []).filter(c => !c.done_in).length;
  $("#cmt .n").hidden = !open; $("#cmt .n").textContent = open;
  $("#cmt").setAttribute("aria-label", open ? t("コメント（未対応 {0}）", open) : t("コメント"));
  if (cm && $("#ai").open) renderCm();
  // HTML, Markdown, boards, whiteboards and SVG can also be read as text. On until another artifact is opened.
  const canSrc = ver && (["HTML", "Markdown", "ボード", "ホワイトボード"].includes(kind(ver.entry)) || /\.svg$/i.test(ver.entry));
  const src = canSrc && srcFor === a.id;
  for (const b of ["#src", "#srcm"]) { $(b).hidden = !canSrc; $(b).setAttribute("aria-pressed", String(!!src)); }
  // Rebuilt on every show so a version published while viewing an old one appears.
  $("#ver").hidden = !a || a.versions.length < 2;
  // A narrow viewer (one pane, or beside the list on an unfolded phone): the menu shares its row with every button,
  // so its labels are shorter (v3（最新）, v2 · 12/5)
  const short = narrow.matches || $("#viewer").clientWidth < 640;
  const day = x => dayOf(x.created, short ? "numeric" : "short");
  if (a) $("#ver").replaceChildren(...a.versions.slice().reverse().map(x =>
    el("option", { value: x.version, selected: x === ver, textContent: x.version !== a.version ? `v${x.version} · ${day(x)}` : t("v{0}（最新）", x.version) + (short ? "" : " · " + day(x)) })),
    // The diff of the one shown, as the menu's last item: a button of its own didn't fit the row beside two panes
    ...(ver && a.versions.indexOf(ver) > 0 ? [el("option", { value: "diff", textContent: t("前の版との差分…") })] : []));
  if (a) fitSelect($("#ver"));
  // The newer one said beside the one kept, and beside a whiteboard's draft shown under it (a board's says so itself)
  const beside = vs?.kept || ver && !want && ver.version < a.version && kind(ver.entry) === "ホワイトボード";
  $("#vnote").hidden = !ver?.change_note && !beside;
  refill($("#vnote"), [beside && a.version, ver?.change_note], () => beside ? [t("新しい版 v{0} が出ています", a.version), el("button", { type: "button", textContent: t("開く"), onclick: () => cur && viewGo(cur, cur.version) })]
    : ver?.change_note ? [t("この版の変更：{0}", ver.change_note)] : []);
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
  // Related both ways: those it names, and those naming it (the server says which: the list holds a page of them)
  const rs = rel.id === a.id ? rel.rows : [];
  refill($("#vrel"), rs.map(x => [x.id, x.title]), () => rs.map(x => el("a", { href: "#" + x.id, textContent: x.title })));
  $("#vrel").hidden = !rs.length;
  $("#vdone").setAttribute("aria-pressed", String(!!a.done));
  // In words, as ソース: an icon among the others wasn't found (on a phone "完了": filled when done)
  $("#vdone").replaceChildren(icon("check"), el("span", { className: "long", textContent: t(a.done ? "完了を外す" : "完了にする") }),
    el("span", { className: "short", textContent: t("完了") }));
  $("#vdone").ariaLabel = t("完了"); // pressed or not says the rest
  $("#vdone").title = t(a.done ? "完了を外す（一覧に戻す）" : "完了にする（一覧から外す）") + " (E, ⌥E)";
  $("#vkept").setAttribute("aria-pressed", String(!!a.kept));
  $("#vkept").replaceChildren(icon("keep"), el("span", { className: "long", textContent: t(a.kept ? "ストックを外す" : "ストックする") }),
    el("span", { className: "short", textContent: t("ストック") }));
  $("#vkept").ariaLabel = t("ストック");
  $("#vkept").title = t(a.kept ? "ストックを外す（一覧に戻す）" : "ストックする（あとでまた見るもの。新しい版が出てもストックに残ります）");
  const pics = ver.files.filter(f => kind(f) === "画像").length;
  $("#vsub").replaceChildren(...(a.project ? [projBadge(a.project)] : []), [kind(ver.entry) === "画像" && pics > 1 ? t("画像 {0} 枚", pics) : t(kind(ver.entry)), `v${ver.version}`, ago(ver.created), ver.created_by && (ver.bot ? t("{0}（{1}）", ver.created_by, t("ボット")) : ver.created_by), a.project, ...(a.tags || [])].filter(Boolean).join(" · "));
  // The files origin comes with the list: nothing is built before it (a frame of "" is refused, and shown would keep it)
  if (!filesURL) return emptyViewer(t("読み込み中…"));
  const ink = kind(ver.entry) === "ホワイトボード";
  // Another kind over a whiteboard a line is being drawn on: once it ends (its draft is kept then: bdHome)
  if (!ink && inkOn?.id === a.id && inkOn.box.isConnected && inkOn.p?.drawing) return void setTimeout(show, 100);
  // The same over a board something on it is held on: made its draft as it ends, it stays under the page
  if (kind(ver.entry) !== "ボード" && !want && bd?.art === a.id && bd.box.isConnected && (bd.drag || bd.rewire || bd.link)) return void setTimeout(show, 100);
  if (!ink && !want) inkTell("artitail.ink." + a.id, inkDraft(a.id)); // no whiteboard's page to tell the app
  // A board is drawn here (14-board.js), on every show: it keeps where it was looked at, and takes a new version
  if (kind(ver.entry) === "ボード" && !src) {
    $("#full").href = fileURL(a.id, ver.version, ver.entry) + "?render";
    unpark(a);
    const fresh = shown !== a.id + "/board"; // another artifact, the source, or 更新
    shown = a.id + "/board";
    return void board(a, ver, fresh);
  }
  // Don't rebuild the viewer on refresh (would restart a playing video) unless the version changed.
  // A whiteboard's: by the latest's too (bdHome), as it is drawn on only there: a page put over its draft leaves it as it is
  const key = a.id + "/" + ver.version + (src ? "/src" : ink ? "/" + bdHome(a) : "");
  if (shown === key) return;
  if (src) park(a);
  else if (ink && unpark(a) && shown === key) return void ($("#full").href = fileURL(a.id, ver.version, ver.entry) + "?render");
  shown = key;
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
  if (ink) return void whiteboard(a, ver); // drawn here (15-ink.js)
  let v;
  switch (kind(ver.entry)) {
    // A link it opens in a new tab is an ordinary page there, not one in this sandbox (blank or broken). Safe: a page
    // of the files origin opened so is still sandboxed by that origin's own CSP, which also decides it for HTML.
    // ?keys: ⌥E / ⌥U typed in it come here (keys.js, the "message" in 05-keys.js)
    case "HTML": case "Markdown": v = el("iframe", { src: url + (url.includes("?") ? "&keys" : "?keys"), title: a.title }); v.setAttribute("sandbox", "allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox allow-modals allow-downloads"); v.setAttribute("allow", "clipboard-write; fullscreen"); break; // its copy buttons and full screen (another origin's frame has neither by itself)
    // #t=0.1 makes iOS paint the first frame instead of a black box before play.
    // Photos and other videos that came with it are under it: the version's entry is one of them, not all there is (its poster isn't one)
    case "動画": {
      const film = f => el("video", { src: fileURL(a.id, ver.version, f) + "#t=0.1", controls: true, playsInline: true, preload: "metadata" });
      const more = k => ver.files.filter(f => kind(f) === k && f !== ver.entry).sort(byName), films = more("動画");
      const pics = more("画像").filter(f => !/^(poster|thumb|thumbnail|cover)\.[^/]+$/i.test(f));
      v = film(ver.entry);
      if (films.length + pics.length) {
        const main = v;
        v = gallery(pics.map(f => fileURL(a.id, ver.version, f)), pics);
        v.querySelector(".gallery").prepend(main, ...films.map(film));
      }
      break;
    }
    case "音声": v = el("div", { className: "empty audio" }, capsule("音声"), el("div", { textContent: ver.entry }), el("audio", { src: url, controls: true, preload: "metadata" }));
      soundScript(v, a, ver);
      break;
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

// The board or whiteboard drawn on as its source is asked for (ソース): kept as it is (its selection, undo and view, a
// note being written) and put back as the source is left, not built anew. Only so: anything else shown, and it goes
let parked = null; // {box, shown: what show() called it}
function park(a) {
  const box = $("#body").firstElementChild;
  if (box && (box === bd?.box && bd.art === a.id || box === inkOn?.box && inkOn.id === a.id)) parked = { box, shown };
  else if (!shown.startsWith(a.id + "/") || !shown.endsWith("/src")) parked = null; // not its source (a newer one's): something else since
}
// Put back, as a's source was shown last and the board or whiteboard parked is still the one there is (true)
function unpark(a) {
  const p = parked;
  parked = null;
  if (!p || !shown.startsWith(a.id + "/") || !shown.endsWith("/src") || p.box !== bd?.box && p.box !== inkOn?.box) return false;
  $("#body").replaceChildren(p.box);
  shown = p.shown;
  return true;
}

// What is said in a sound, under its player
async function soundScript(v, a, ver) {
  const f = scriptFile(ver.files, ver.entry), text = f && await fetch(fileURL(a.id, ver.version, f)).then(r => r.ok ? r.text() : "").catch(() => "");
  const lines = text ? scriptLines(text) : [];
  if (!lines.length) return;
  v.classList.add("said");
  v.append(el("div", { className: "script", tabIndex: 0 }, ...lines.map(([who, words]) => el("p", {}, ...(who ? [el("b", { className: words ? "" : "h", textContent: who })] : []), ...(words ? [words] : [])))));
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
// The ⋯ menu (full screen, editing, a new version, delete: used less, so the version menu and the rest keep one row): under
// its button, its right edge on the button's; a choice closes it
$("#morem").addEventListener("beforetoggle", e => {
  if (e.newState !== "open") return;
  const b = $("#more").getBoundingClientRect();
  Object.assign($("#morem").style, { right: innerWidth - b.right + "px", top: b.bottom + 4 + "px" });
});
$("#morem").addEventListener("click", e => { if (e.target.closest("a, button")) $("#morem").hidePopover(); });
// 全画面: the viewer alone in this page, not a new tab (which a home-screen app closes only from its back bar); ✕,
// Esc or another artifact ends it. Several photos keep their own (04-diff.js); ⌘-click still opens a tab.
const full = on => { document.body.classList.toggle("full", on); $("#unfull").hidden = !on; };
$("#full").addEventListener("click", e => {
  if (e.metaKey || e.ctrlKey || e.shiftKey || $("#body .gallery") && !$("#body video")) return;
  e.preventDefault();
  full(true);
});
$("#unfull").addEventListener("click", () => full(false));
addEventListener("keydown", e => { if (e.key === "Escape" && !e.defaultPrevented && document.body.classList.contains("full") && !$("dialog[open]:modal")) { e.preventDefault(); full(false); } });
addEventListener("hashchange", () => full(false));
// A select as wide as its choice, not its longest item (前の版との差分… took the row's room)
let measure;
function fitSelect(s) {
  measure ??= document.createElement("canvas").getContext("2d");
  measure.font = getComputedStyle(s).font;
  const cs = getComputedStyle(s);
  s.style.width = Math.ceil(measure.measureText(s.selectedOptions[0]?.textContent || "").width + parseFloat(cs.paddingLeft) + parseFloat(cs.paddingRight)) + 2 + "px";
}
