// ==== Edit ====
// Edit title, tags and description: no new version. The artifact is fixed when the dialog opens,
// and so is what it showed: only the fields changed here are sent (an agent may change the others meanwhile).
let edId = null, edWas = null, edSeen = ""; // edSeen: both as they were last kept
const edRead = tags => ({ title: $("#ed-title").value, description: $("#ed-desc").value, tags, project: $("#ed-proj").value }), edNow = () => edRead([...edTags.get()]);
const edChanged = now => Object.keys(now).filter(k => JSON.stringify(now[k]) !== JSON.stringify(edWas[k]));
// What is changed there, kept in this browser till it is saved or thrown away: each field as it was found and as it is now
function edKeep() {
  if (!edId) return;
  const now = edRead(edTags.peek()), ks = edChanged(now), s = JSON.stringify([edWas, now]);
  if (s === edSeen) return; // nothing done here: another tab's is let be
  edSeen = s;
  draft(edId, "#ed", ks.length ? JSON.stringify(Object.fromEntries(ks.map(k => [k, [edWas[k], now[k]]]))) : "");
  if (drafts.get(edId + "#ed")) $("#ed-err").textContent = unkeptWords();
}
for (const ev of ["input", "click", "keydown", "compositionend"]) $("#ed").addEventListener(ev, edKeep); // a tag taken off, or one there picked, is a click
// Put back over what the artifact has now, and said: only those fields. The tags from what they were found as (one an
// agent added meanwhile isn't one taken off here); the others from what is there now, or one typed as it was before an
// agent changed it wouldn't be sent
function edAgain() {
  const kept = JSON.parse(drafted(edId, "#ed") || "{}"), ks = edChanged(Object.fromEntries(Object.entries(kept).map(([k, [, now]]) => [k, now])));
  const set = { title: v => $("#ed-title").value = v, description: v => $("#ed-desc").value = v, tags: v => edTags.set(v, cur.tags || []), project: edProj };
  const newer = ks.some(k => JSON.stringify(kept[k][0]) !== JSON.stringify(edWas[k]));
  for (const k of ks) set[k](kept[k][1]);
  if (ks.includes("tags")) edWas.tags = kept.tags[0];
  if (!ks.length) draft(edId, "#ed", ""); // there already
  $("#ed-again").hidden = !ks.length;
  $("#ed-again").textContent = t(newer ? "書きかけの内容を戻しました。その間に、ほかで変更されています" : "書きかけの内容を戻しました");
}
$("#edit").addEventListener("click", () => {
  if (!cur) return;
  edId = cur.id;
  $("#ed-title").value = cur.title;
  edTags.set(cur.tags || []);
  $("#ed-desc").value = cur.description || "";
  edProj(cur.project || "");
  edWas = edNow();
  $("#ed-err").textContent = "";
  edAgain();
  edSeen = JSON.stringify([edWas, edRead(edTags.peek())]);
  $("#ed-go").disabled = false;
  $("#ed").showModal();
});
async function save() {
  if ($("#ed-go").disabled || !edId) return;
  const was = edWas, now = edNow(), body = Object.fromEntries(edChanged(now).map(k => [k, now[k]]));
  if (!Object.keys(body).length) return $("#ed").close();
  if (body.tags) body.tags_was = was.tags; // what was added and taken off, not the list: an agent may have added one meanwhile
  $("#ed-go").disabled = true;
  const r = await fetch("/api/artifacts/" + edId, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }).catch(() => null);
  const m = r?.ok && (await r.json().catch(() => null))?.artifact;
  const here = edWas === was; // else closed meanwhile, and maybe another's dialog by now
  if (!m && !here) return;
  if (!m) { // cut off as it was read: as not heard, and pressed again it changes nothing more
    $("#ed-err").textContent = r && !r.ok ? t("保存できませんでした：") + await whyNot(r) : t("送れませんでした。Tailscale の接続を確認してください。");
    $("#ed-go").disabled = false;
    return;
  }
  if (here && JSON.stringify(edRead(edTags.peek())) === JSON.stringify(now)) $("#ed").close();
  else if (here) { Object.assign(edWas, now); edKeep(); $("#ed-go").disabled = false; } // written on meanwhile: told by what is saved now, and not saved yet
  put(m); // the new title and tags, without reloading the viewer
  follow(m);
  load();
}
$("#ed-go").addEventListener("click", save);
// Left with something changed: asked first
const edLeave = () => { if (!edChanged(edNow()).length || confirm(t("入力したものを捨てますか？"))) $("#ed").close(); };
$("#ed-no").addEventListener("click", edLeave);
onEsc($("#ed"), edLeave);
for (const i of ["#ed-title", "#ed-proj"]) $(i).addEventListener("keydown", e => { if (enter(e)) { e.preventDefault(); save(); } });
$("#ed").addEventListener("close", () => {
  if ($("#ed").open || !edId) return; // opened again already, or closed twice before this came
  if (edChanged(edNow()).length) draft(edId, "#ed", ""); // nothing changed here: another tab's is let be
  edId = edWas = null;
});
