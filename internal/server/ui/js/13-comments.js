// ==== Comments: what the owner wants in the next version (their agent reads the open ones over MCP) ====
// What #cm-log was built of, and its times (said anew in place): show() calls renderCm at every refresh, and a row built
// anew loses the text selected in it and the button focused
let cmDrawn = "", cmTimes = [];
function renderCm() {
  const a = cur;
  if (!a) return;
  if (cmDeliveryID !== a.id) { cmDeliveryID = a.id; cmDeliveryData = null; cmDeliveryError = false; cmReadDelivery(); }
  const live = new Set(a.versions.map(v => v.version));
  const cs = (a.comments || []).slice().sort((x, y) => (!!x.done_in - !!y.done_in) || y.created.localeCompare(x.created));
  const drawn = JSON.stringify([a.id, cs, a.versions.map(v => [v.version, v.change_note]), [...cmBusy], cs.map(c => c.node || c.edge ? bdSpot(c) : "")]);
  if (drawn === cmDrawn) for (const [w, at] of cmTimes) { const s = ago(at); if (w.textContent !== s) w.textContent = s; }
  else {
    cmDrawn = drawn; cmTimes = [];
    rowsAnew($("#cm-log"), cs.length ? cs.map(c => el("div", { rowKey: c.id, className: "cmt" + (c.done_in ? " done" : "") },
    el("div", { className: "cm-h" },
      el("span", { className: "pill", textContent: `v${c.version}` + (live.has(c.version) ? "" : t("（削除した版）")) }),
      // its moment: a link to it, or plain text once its version is gone (nothing to open)
      ...(c.at == null ? [] : [live.has(c.version) ? el("button", { type: "button", className: "pill at", textContent: mmss(c.at), title: t("この場面を見る"), onclick: () => seekTo(a.id, c.version, c.at) })
        : el("span", { className: "pill", textContent: mmss(c.at) })]),
      // its node or line: shown on the board, if the one drawn has it
      ...(c.node || c.edge ? [el("button", { type: "button", className: "pill at", textContent: bdSpot(c), title: t("ボードで見る"),
        onclick: () => { if (!bdFocus(c)) $("#ai-st").textContent = t("いまのボードにはありません"); } })] : []),
      el("span", { id: "cm-delivery-" + c.id, className: "pill", hidden: true }),
      ...(c.done_in ? [el("span", { className: "pill ok", textContent: c.by_hand ? t("対応済み") : t("v{0} で対応", c.done_in) })] : []),
      cmWhen(c.created)),
    ...(c.text ? [el("p", { className: "cm-t", textContent: c.text })] : []),
    ...(c.images ? [cmThumbs(a.id, c)] : []),
    ...(!c.by_hand && a.versions.find(v => v.version === c.done_in)?.change_note ? [el("p", { className: "cm-note", textContent: t("v{0} の変更説明：{1}", c.done_in, a.versions.find(v => v.version === c.done_in).change_note) })] : []),
    el("div", { className: "cm-a" },
      el("button", { type: "button", disabled: cmBusy.has(c.id), textContent: t(c.done_in ? "未対応に戻す" : "対応済みにする"), onclick: () => cmAct(c, "PATCH", { done: !c.done_in }) }),
      el("button", { type: "button", className: "danger", disabled: cmBusy.has(c.id), textContent: t("削除"), onclick: () => cmAct(c, "DELETE") }))))
    : [el("p", { className: "cm-empty", textContent: t("まだありません。見ていて気づいたことを書いておき、エージェントに頼むと、次の版で直してもらえます。") })], $("#ai-x"));
  }
  renderCmDelivery();
  cmOnShow();
  $("#cm-grok").hidden = !grokBy(a);
  $("#cm-send").hidden = !(a.comments || []).some(c => !c.done_in);
}
const cmWhen = at => { const w = el("span", { className: "when", textContent: ago(at) }); cmTimes.push([w, at]); return w; };
// Polling updates only the delivery labels, preserving comment text selection and button focus.
function renderCmDelivery() {
  const a = cur;
  if (!a) return;
  const delivery = cmDeliveryData;
  const sent = new Set(delivery?.comments || []);
  const open = (a.comments || []).filter(c => !c.done_in), active = open.some(c => sent.has(c.id)), lost = cmDeliveryError && open.length > 0; // none open: nothing to deliver
  const ds = $("#cm-delivery");
  ds.hidden = !active && !lost;
  const summary = lost ? t("配信状況を取得できません") : active ?
    (delivery.state === "queued" ? t("待機中（送信 {0}）", ago(delivery.sent_at)) : t("配信済み（{0}）。受領・着手は未確認です。", ago(delivery.dispatched_at))) : "";
  if (ds.textContent !== summary) ds.textContent = summary;
  for (const c of a.comments || []) {
    const pill = $("#cm-delivery-" + c.id);
    if (!pill) continue;
    pill.hidden = !!c.done_in || !sent.has(c.id);
    const label = pill.hidden ? "" : t(delivery.state === "queued" ? "待機中" : "配信済み");
    if (pill.textContent !== label) pill.textContent = label;
  }
}
// Refreshed only while the comments are visible. A late response never replaces another send's or artifact's.
let cmDeliveryID = "", cmDeliveryData = null, cmDeliveryError = false, cmDeliverySeq = 0, cmDeliveryCtl = null, cmDeliveryRequestID = "";
async function cmReadDelivery(poll = false) {
  const id = cur?.id;
  if (!id || !aiSt?.owner) return;
  // A slow response must get to finish. Explicit reads (a send, opening another artifact) still supersede it.
  if (poll && cmDeliveryRequestID === id && cmDeliveryCtl && !cmDeliveryCtl.signal.aborted) return;
  const seq = ++cmDeliverySeq;
  cmDeliveryCtl?.abort();
  const ctl = cmDeliveryCtl = new AbortController();
  cmDeliveryRequestID = id;
  let data = null, failed = false;
  try {
    const r = await fetch(`/api/artifacts/${encodeURIComponent(id)}/delivery`, { signal: ctl.signal, cache: "no-store" });
    if (r.ok) data = (await r.json()).delivery;
    else if (r.status !== 404) failed = true;
  } catch { failed = true; }
  finally { if (cmDeliveryCtl === ctl) cmDeliveryCtl = null; }
  if (seq !== cmDeliverySeq || cur?.id !== id || ctl.signal.aborted) return;
  cmDeliveryID = id; cmDeliveryData = data; cmDeliveryError = failed;
  renderCmDelivery();
}
setInterval(() => {
  if (document.visibilityState === "visible" && $("#ai").open && $("#ai").dataset.mode === "cm" && !$("#ai").classList.contains("min")) cmReadDelivery(true);
}, 5000);
$("#ai").addEventListener("close", () => cmDeliveryCtl?.abort());

// A Grok bot published a version: its app (on the Mac too) opens with the request typed in, not sent (its main bot)
const grokBy = a => a.versions.some(v => v.bot && v.created_by?.startsWith("grokbot"));
// A comment's buttons are off while its request runs: a double tap would send two (the second finding it gone).
// A set, not the buttons: every show() draws them anew, and the old ones still take a tap.
const cmBusy = new Set();
function cmAct(c, method, body) {
  if (cmBusy.has(c.id) || method === "DELETE" && !confirm(t("このコメントを削除しますか？ 元に戻せません。"))) return;
  rowHeld($("#cm-log"), true);
  cmBusy.add(c.id);
  renderCm();
  cmSend(method, "/" + c.id, body).finally(() => { cmBusy.delete(c.id); renderCm(); });
}
// The version and moment a comment is about: open that version, then jump once its video is ready.
function seekTo(id, v, at) {
  const go = () => { const vid = entryPlayer(); if (!vid) return; const s = () => { vid.currentTime = at; }; vid.readyState >= 1 ? s() : vid.addEventListener("loadedmetadata", s, { once: true }); };
  if (cur?.id !== id) return;
  if (viewNow(cur).on === v) return go();
  viewGo(cur, v);
  setTimeout(go, 0); // show() runs on hashchange, before this
}
async function cmSend(method, path, body, id = cur?.id) { // id: the artifact's
  if (!id) return false;
  let r = null, a = null, why = "";
  try {
    r = await fetch(`/api/artifacts/${encodeURIComponent(id)}/comments${path}`, { method, headers: { "Content-Type": "application/json" }, ...(body ? { body: JSON.stringify(body) } : {}) });
    if (r.ok) a = (await r.json()).artifact;
    // Deleted meanwhile (elsewhere, or by an agent): the reload below shows what is left
    else if (r.status === 404) why = method === "DELETE" ? "" : t(path ? "このコメントはもうありません" : "この版はもうありません");
    else why = await whyNot(r);
  } catch {
    // Cut off after the server answered OK: it may have done it, so the reload below shows what is there
    why = r?.ok ? halfHeard() : t("送れませんでした");
  }
  // The answer is about this artifact: the panel shows it only if that is still the one open (put → show)
  if (cur?.id === id) $("#ai-st").textContent = why;
  if (a) put(a);
  if (a || r?.ok || r?.status === 404) load();
  return a ? true : r && !r.ok ? r.status : null; // refused: its status; null: no answer heard
}
// The node or line selected on the board shown, when it is in the version the comment goes on (one only in the draft
// isn't there yet), unless its 指定をやめる was clicked (for that selection: another one, or none, ends it). ponytail: one only, and none on an older version (nothing is
// selected there); several if a comment about many is wanted.
let cmOff = "";
const cmThere = on => on && (on.edge != null ? bdLine(bd.read, on.edge) : bdNode(bd.read, on.node)) ? on : null;
const cmBoard = () => !!bd?.box.isConnected && !!bd.read && bd.art === idOf(aiFor) && bd.v === +aiFor.split("/")[1] && bdOnLatest(); // as the phone: on the latest only
function cmSelected() {
  if (!cmBoard() || bd.many.size) return null;
  return cmThere(bd.line != null ? { edge: bd.line } : bd.sel ? { node: bd.sel } : null);
}
const cmKey = on => on ? bd.art + "/" + JSON.stringify(on) : "";
// What a comment is about, kept from when it is begun till it is sent: its version (v), its moment (at), its node or line
// (on). A new version may come, the video go on or the page be opened again meanwhile
const cmKept = () => { try { return JSON.parse(drafted(idOf(aiFor), "#cm-on") || "{}"); } catch { return {}; } };
// That, for the one being written: a node selected now is meant by it; what is shown now, when nothing is kept or its
// version is gone. Sent and not heard (again: #cm-id), as it was sent, the same comment: on its version, gone or not
// (never made, the server's 404 lets its id go), about its node, still selected. A moment without one (the video
// wasn't read yet as it was begun): now's
function cmTo() {
  const v = +aiFor.split("/")[1], now = videoAt(), k = cmKept(), sel = cmSelected(), again = k.v && k.v !== v && !!drafted(idOf(aiFor), "#cm-id");
  if (sel && cmKey(sel) !== cmOff && !(again && cmKey(sel) === cmKey(k.on))) return { v, on: sel };
  if (again || k.v && k.v !== v && cur?.versions?.some(x => x.version === k.v)) return k;
  const on = cmOn() || !cmBoard() && k.v === v && k.on, at = k.v && k.v !== v || k.at === undefined ? now : k.at; // null: sent without one
  return { v, ...(at != null && { at }), ...(on && { on }) };
}
function cmAbout() {
  const id = idOf(aiFor), any = $("#cm-q").value || cmPics.get(id)?.length;
  draft(id, "#cm-on", any ? JSON.stringify(cmTo()) : "");
  if (!any) for (const q of ["#cm-id", "#cm-tried"]) draft(id, q, ""); // begun again: another comment
  cmOnShow();
}
function cmOn() {
  const on = cmSelected();
  if (cmKey(on) !== cmOff) cmOff = "";
  return on ? cmKey(on) !== cmOff ? on : null : cmBoard() && !bd.many.size ? cmThere(cmKept().on) : null;
}
function cmOnShow() {
  const to = cmTo(), on = cmBoard() && to.v === bd.v && to.on, p = $("#cm-on"), begun = !!cmKept().v;
  // Begun on another version, or at another moment, than what is shown now: said, and it can be made now's
  const old = begun && !on && (to.v !== +aiFor.split("/")[1] ? "v" + to.v : ""), at = begun && to.at != null && (old || Math.floor(to.at) !== Math.floor(videoAt() ?? to.at)) ? mmss(to.at) : "";
  p.hidden = !(on || old || at);
  if (p.hidden) return;
  p.dataset.now = on ? "" : "1";
  $("#cm-on span").textContent = on ? t("{0} へのコメントになります", bdSpot(on, bd.read)) // named as in the version it is about, not as the draft has it
    : t("書きはじめた {0} へのコメントになります", [old, at].filter(Boolean).join(" "));
  $("#cm-on button").textContent = t(on ? "指定をやめる" : "いま見ているところにする");
}
$("#cm-on button").addEventListener("click", () => {
  if ($("#cm-on").dataset.now) draft(idOf(aiFor), "#cm-on", "");
  else {
    cmOff = cmKey(cmSelected());
    const { on, ...k } = cmKept();
    draft(idOf(aiFor), "#cm-on", k.v ? JSON.stringify(k) : "");
  }
  cmAbout();
});
// A comment's pictures, small; one clicked is seen whole, with the others beside it
function cmThumbs(id, c) {
  const imgs = Array.from({ length: c.images }, (_, i) => el("img", { src: `/api/artifacts/${encodeURIComponent(id)}/comments/${c.id}/images/${i + 1}`, alt: t("画像 {0}", i + 1), loading: "lazy" }));
  return el("div", { className: "cm-i" }, ...imgs.map((img, i) => el("button", { type: "button", title: t("大きく見る"), onclick: () => viewPhotos(i, imgs) }, img)));
}
// Pictures for the comment being written, till it is sent: by artifact, as its text is (drafts), and kept in this
// browser as it is. In IndexedDB: four are past what localStorage holds
const cmPics = new Map(), cmPicsMax = 4, cmUnkept = new Map(); // cmUnkept: what was changed and the browser didn't keep, by artifact (aiLong says so)
const picDB = (mode, f) => new Promise(done => { // f(store)'s answer; none when the browser won't
  try {
    const o = indexedDB.open("artitail", 1);
    o.onupgradeneeded = () => o.result.createObjectStore("pics");
    o.onerror = () => done();
    o.onsuccess = () => {
      try {
        const db = o.result, tx = db.transaction("pics", mode), r = f(tx.objectStore("pics"));
        tx.oncomplete = () => { db.close(); done(r.result); };
        tx.onabort = () => { db.close(); done(); };
      } catch { done(); }
    };
  } catch { done(); }
});
// The list (their data: URLs) is changed as the browser has it, in one step, not written over by this tab's: another
// tab may have added one. One at a time, and what is kept is what is shown once none is left to do
// (cmPicsDue: whose, once for each)
let cmPicsWork = Promise.resolve();
const cmPicsDue = [], cmPicsFull = () => alert(t("1 つのコメントに付けられる画像は {0} 枚までです", cmPicsMax));
const cmTabs = new BroadcastChannel("artitail.pics"); // their artifact's id: IndexedDB tells no other tab
cmTabs.onmessage = e => { if (cmPics.has(e.data)) cmPicsLoad(e.data); };
const cmLess = (list, gone) => { gone = [...gone]; return list.filter(u => { const i = gone.indexOf(u); return i < 0 || !gone.splice(i, 1); }); }; // one for one: a picture may be there twice
const cmPicsDo = f => cmPicsWork = cmPicsWork.then(f, f);
const cmPicsNow = (todo, was) => todo.reduce((l, f) => f(l), was);
function cmPicsGot(id, list, todo) {
  if (todo.some(f => f.url && cmPics.get(id).includes(f.url) && !list.includes(f.url))) cmPicsFull(); // another tab's came first
  cmPics.set(id, list);
}
function cmPicsEdit(id, change) {
  cmPics.set(id, change(cmPics.get(id) || []));
  cmPicsDue.push(id);
  return cmPicsDo(async () => {
    const todo = [...cmUnkept.get(id) || [], change]; // what wasn't kept, again
    const kept = await picDB("readwrite", s => {
      const out = {}, r = s.get(id);
      r.onsuccess = () => {
        const list = out.result = cmPicsNow(todo, r.result || []);
        if (list.length) s.put(list, id); else s.delete(id);
      };
      return out;
    });
    cmPicsDue.splice(cmPicsDue.indexOf(id), 1);
    if (kept) {
      cmUnkept.delete(id);
      cmTabs.postMessage(id);
      if (!cmPicsDue.includes(id)) cmPicsGot(id, kept, todo);
    } else cmUnkept.set(id, todo);
    if (idOf(aiFor) === id) { cmPicsShow(); aiLong(); }
  });
}
function cmPicsLoad(id) {
  if (!cmPics.has(id)) cmPics.set(id, []); // read once, and when another tab says so
  cmPicsDo(async () => {
    const kept = await picDB("readonly", s => { const out = {}, r = s.get(id); r.onsuccess = () => { out.result = r.result || []; }; return out; });
    if (!kept || cmPicsDue.includes(id)) return; // one added or taken off meanwhile reads them itself
    const todo = cmUnkept.get(id) || [];
    cmPicsGot(id, cmPicsNow(todo, kept), todo);
    if (idOf(aiFor) === id) { cmPicsShow(); cmOnShow(); }
  });
}
function cmPicsShow() {
  const id = idOf(aiFor), list = cmPics.get(id) || [];
  if (id && !cmPics.has(id)) cmPicsLoad(id);
  $("#cm-pics").replaceChildren(...list.map((p, i) => el("span", {}, el("img", { src: p, alt: t("画像 {0}", i + 1) }),
    el("button", { type: "button", textContent: "✕", ariaLabel: t("画像 {0} を外す", i + 1), onclick: () => { cmPicsEdit(id, l => cmLess(l, [p])); cmPicsShow(); cmAbout(); } }))));
}
// JPEG, which every agent's model reads, and a new picture: nothing of where a photo was taken goes with it.
// A server's limit is 1.5 MB: 1.3M characters of base64 are under 1
async function cmPicAdd(files) {
  const id = idOf(aiFor);
  for (const f of files) {
    const { url } = (cmPics.get(id) || []).length < cmPicsMax ? await shrunkPic(f, [[1600, 0.85], [1100, 0.75], [1100, 0.5]], 1.3e6, false) : {};
    if ((cmPics.get(id) || []).length >= cmPicsMax) { cmPicsFull(); break; }
    if (!url) { alert(t("この画像は付けられません")); continue; }
    cmPicsEdit(id, Object.assign(l => l.length < cmPicsMax ? [...l, url] : l, { url }));
    if (idOf(aiFor) === id) { cmPicsShow(); cmAbout(); }
  }
}
$("#cm-pick").addEventListener("change", () => { const i = $("#cm-pick"), files = [...i.files]; i.value = ""; cmPicAdd(files); }); // the same one can be picked again
// Text with a picture of itself (Excel, Word copy both) is pasted as text: lines of it
$("#cm-q").addEventListener("paste", e => {
  const pics = [...e.clipboardData?.files || []].filter(f => f.type.startsWith("image/"));
  if (!pics.length || e.clipboardData.getData("text/plain").includes("\n")) return;
  e.preventDefault();
  cmPicAdd(pics);
});
// Dropped on the panel: the comment's, not a new artifact (10-add.js, which takes a drop anywhere else)
for (const ev of ["dragenter", "dragleave", "dragover", "drop"]) $("#ai").addEventListener(ev, e => {
  if ($("#ai").dataset.mode !== "cm" || !e.dataTransfer?.types.includes("Files")) return;
  e.stopPropagation();
  if (ev !== "dragleave") e.preventDefault();
  if (ev === "drop") cmPicAdd([...e.dataTransfer.files]);
});
// Sent, a comment has an id (#cm-id) till it is answered: sent again, it is the same comment, which the server makes
// once; about what it was sent about (kept as begun at: #cm-on), unless that is changed
async function cmAdd() {
  const text = $("#cm-q").value.trim(), key = aiFor, id = idOf(key), { v, at, on } = cmTo(), pics = cmPics.get(id) || [];
  if (!text && !pics.length || !v || $("#cm-go").disabled || aiLong()) return;
  $("#cm-go").disabled = true;
  if (pics.length) $("#ai-st").textContent = t("送っています…"); // a while, on a slow line
  try {
    draft(id, "#cm-on", JSON.stringify({ v, at: at ?? null, on }));
    const send = cid => {
      draft(id, "#cm-id", cid);
      return cmSend("POST", "", { id: cid, version: v, text, ...(at == null ? {} : { at }), ...on, ...(pics.length ? { images: pics.map(p => p.slice(p.indexOf(",") + 1)) } : {}) }, id);
    };
    let there = false;
    if (!drafted(id, "#cm-id") && drafted(id, "#cm-tried")) { // ponytail: v0.106's, sent with no id and not heard. Delete it, cmThereAlready and #cm-tried in cmAbout in the next release
      if ((there = await cmThereAlready(id, text, pics.length)) === null) return void ($("#ai-st").textContent = t("送れませんでした"));
      draft(id, "#cm-tried", "");
    }
    let sent = there || await send(drafted(id, "#cm-id") || bdNewID().slice(0, 8));
    if (sent === 409) sent = await send(bdNewID().slice(0, 8)); // that one was made, and this was changed since: sent as another
    if (sent !== null && !(sent >= 500) && sent !== 408) draft(id, "#cm-id", ""); // made, or refused: nothing to send again (408: its body cut short, not refused)
    if (sent === true) {
      if (there && cur?.id === id) $("#ai-st").textContent = "";
      if (pics.length) cmPicsEdit(id, l => cmLess(l, pics)); // one added meanwhile stays; none sent: another tab's are let be
      cmPicsShow();
      if (idOf(aiFor) === id && $("#cm-q").value.trim() === text) $("#cm-q").value = "";
      if (drafted(id, "#cm-q").trim() === text) for (const q of ["#cm-q", "#cm-on"]) draft(id, q, ""); // sent: not kept; written on meanwhile: kept
      aiLong();
      cmOnShow();
    }
  } finally { $("#cm-go").disabled = false; }
}
// Sent before and no answer heard (#cm-tried: the comments there were then): whether it is there already, not to be sent
// twice. null: can't tell now
async function cmThereAlready(id, text, pics) {
  const before = JSON.parse(drafted(id, "#cm-tried"));
  const r = await fetch("/api/artifacts/" + encodeURIComponent(id), { cache: "no-store" }).catch(() => null);
  if (r?.status === 404) return false; // deleted: sending says so
  const a = r?.ok && (await r.json().catch(() => null))?.artifact;
  if (!a) return null;
  if (!(a.comments || []).some(c => !before.includes(c.id) && c.text === text && (c.images || 0) === pics)) return false;
  put(a);
  return true;
}
$("#cm-go").addEventListener("click", cmAdd);
// On a phone Enter is a new line, as in the app (there is no Shift+Enter there): 付ける sends
$("#cm-q").addEventListener("keydown", e => { if (enter(e) && !e.shiftKey && !matchMedia("(pointer: coarse)").matches) { e.preventDefault(); cmAdd(); } });
// What to tell the agent: only the id (nothing the publisher wrote); it reads the comments itself.
// On a phone it goes to the share sheet (to the agent's app), elsewhere to the clipboard: the button says which
const cmSheet = matchMedia("(pointer: coarse)").matches && !!navigator.share;
const cmAsk = () => t("ArtiTail の成果物 {0} の未対応のコメントを get_artifact で読み、反映した次の版を publish_artifact で出してください（id を付け、resolves に対応したコメントの id を入れる）。", cur?.id);
$("#cm-grok").addEventListener("click", () => { location.href = "grokbot://app/v1/prompt?text=" + encodeURIComponent(cmAsk()); });
$("#cm-copy").textContent = t(cmSheet ? "エージェントに頼む文を送る" : "エージェントに頼む文をコピー");
$("#cm-copy").addEventListener("click", async () => {
  const text = cmAsk();
  try {
    if (cmSheet) await navigator.share({ text });
    else { await navigator.clipboard.writeText(text); $("#ai-st").textContent = t("コピーしました"); }
  } catch (e) { if (e.name !== "AbortError") $("#ai-st").textContent = t("コピーできませんでした"); }
});
// The open comments to the owner's agent waiting in wait_for_comments (nothing to paste), and the waiting stopped:
// shown while an agent waits, or did a while ago (it may be addressing comments, to wait again)
async function cmAgents() {
  const r = await fetch("/api/agents/waiting").catch(() => null);
  $("#cm-stop").hidden = !(r?.ok && (await r.json().catch(() => ({}))).recent);
}
const cmSay = async (r, ok) => !r ? t("送れませんでした") : r.ok ? Promise.resolve(ok(r)).catch(halfHeard) : whyNot(r);
$("#cm-send").addEventListener("click", async () => {
  const id = cur?.id;
  if (!id) return;
  const r = await fetch(`/api/artifacts/${encodeURIComponent(id)}/send`, { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" }).catch(() => null);
  const why = await cmSay(r, async r => t((await r.json()).waiting ? "待っているエージェントに送りました。" : "この成果物を受け取るエージェントは、まだ待っていません。待ちはじめたら渡ります。"));
  if (cur?.id === id) $("#ai-st").textContent = why;
  cmAgents();
  cmReadDelivery();
});
$("#cm-stop").addEventListener("click", async () => {
  const r = await fetch("/api/agents/stop", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" }).catch(() => null);
  $("#ai-st").textContent = await cmSay(r, () => t("待つのをやめさせました"));
  cmAgents();
});

// Done: off the owner's list (until a new version), or back on it. latest: the server refuses it if a newer version
// came than the one on the screen (viewOf's upTo)
$("#vdone").addEventListener("click", () => cur && setDoneOf(cur));
const setDoneOf = (a, latest = viewNow(a).upTo) => moveTo(a, "done", { done: !a.done, latest });
// Kept to come back to (a new version stays there), or back on the list
$("#vkept").addEventListener("click", () => cur && moveTo(cur, "kept", { kept: !cur.kept }));
async function moveTo(a, to, body) {
  const r = await fetch(`/api/artifacts/${encodeURIComponent(a.id)}/${to}`, { method: "PATCH", headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body) }).catch(() => null);
  const m = r?.ok && (await r.json().catch(() => null))?.artifact;
  if (m) put(m);
  else alert(!r ? t("送れませんでした") : r.ok ? halfHeard() : await whyNot(r));
  load();
}
