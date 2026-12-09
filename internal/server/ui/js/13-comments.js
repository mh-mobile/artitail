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
  $("#cm-grok").hidden = !grokBy(a);
  renderRev();
}
// A Grok bot published a version: its app (on the Mac too) opens with the request typed in, not sent (its main bot)
const grokBy = a => a.versions.some(v => v.bot && v.created_by?.startsWith("grokbot"));
// 直してもらう: the claude Ask uses makes the open comments into a new version (revise.go). What it said, plain text
function renderRev() {
  const a = cur, rv = a?.revise;
  if (!a) return;
  const open = (a.comments || []).some(c => !c.done_in);
  $("#cm-fix").hidden = !(open && a.revisable) && !rv?.running;
  $("#cm-fix").disabled = revSending.has(a.id) || !!rv?.running;
  const s = !rv ? "" : rv.running ? t("claude が直しています…（終わると新しい版が出ます）")
    : (rv.error ? t("直せませんでした：{0}", rv.error) : t("v{0} で {1} 件に対応", rv.version, rv.resolved || 0))
      + (rv.skipped?.length ? t("（{0} 件は見送り：{1}）", rv.skipped.length, rv.skipped.map(s => s.why).join(" / ")) : "");
  if ($("#cm-rev").textContent !== s) $("#cm-rev").textContent = s; // read out once (aria-live), not at each poll
}
const revSending = new Set(); // the ids whose tap is on its way
$("#cm-fix").addEventListener("click", async () => {
  const id = cur?.id;
  if (!id || revSending.has(id)) return;
  revSending.add(id);
  renderRev();
  let why = "";
  try {
    const r = await fetch(`/api/artifacts/${encodeURIComponent(id)}/revise`, { method: "POST", headers: { "Content-Type": "application/json" } });
    if (r.ok) { const j = await r.json(); puts++; if (cur?.id === id) cur.revise = j.revise; } // a read sent before it is older
    else { why = (await r.text()).trim() || t("エラー {0}", r.status); if (cur?.id === id) fetchOne(id); } // maybe running from elsewhere
  } catch { why = t("送れませんでした"); }
  revSending.delete(id);
  if (cur?.id === id && $("#ai").dataset.mode === "cm") $("#ai-st").textContent = why;
  renderRev();
});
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

// Done: off the owner's list (until a new version), or back on it. latest: the server refuses it if a newer version came.
$("#vdone").addEventListener("click", async () => {
  const a = cur;
  if (!a) return;
  const r = await fetch(`/api/artifacts/${encodeURIComponent(a.id)}/done`, { method: "PATCH", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ done: !a.done, latest: a.version }) }).catch(() => null);
  if (r?.ok) put((await r.json()).artifact);
  else alert(r ? (await r.text()).trim() || t("エラー {0}", r.status) : t("送れませんでした"));
  load();
});
// The done ones, or the rest
$("#done").addEventListener("click", () => setDone(!done));
