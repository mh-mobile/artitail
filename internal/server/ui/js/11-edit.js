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
  if (body.tags) body.tags_was = edWas.tags; // what was added and taken off, not the list: an agent may have added one meanwhile
  $("#ed-go").disabled = true;
  const r = await fetch("/api/artifacts/" + edId, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }).catch(() => null);
  const m = r?.ok && (await r.json().catch(() => null))?.artifact;
  if (!m) { // cut off as it was read: as not heard, and pressed again it changes nothing more
    $("#ed-err").textContent = r && !r.ok ? t("保存できませんでした：") + await whyNot(r) : t("送れませんでした。Tailscale の接続を確認してください。");
    $("#ed-go").disabled = false;
    return;
  }
  $("#ed").close();
  put(m); // the new title and tags, without reloading the viewer
  follow(m);
  load();
}
$("#ed-go").addEventListener("click", save);
// Left with something changed: asked first
const edLeave = () => { if (JSON.stringify(edNow()) === JSON.stringify(edWas) || confirm(t("入力したものを捨てますか？"))) $("#ed").close(); };
$("#ed-no").addEventListener("click", edLeave);
onEsc($("#ed"), edLeave);
for (const i of ["#ed-title", "#ed-proj"]) $(i).addEventListener("keydown", e => { if (enter(e)) { e.preventDefault(); save(); } });
$("#ed").addEventListener("close", () => { if (!$("#ed").open) edId = null; });
