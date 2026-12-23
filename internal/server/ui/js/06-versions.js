// ==== Versions and deleting ====
$("#ver").addEventListener("change", e => {
  const a = cur;
  if (!a) return;
  if (e.target.value === "diff") { e.target.value = String(viewNow(a).on); openDiff(); return; } // still the one shown
  viewGo(a, +e.target.value);
});
// With several versions, deleting the one shown is the default; all of them is the other choice.
// What to delete is fixed when the dialog opens.
let rmTarget = null;
$("#del").addEventListener("click", () => {
  const a = cur;
  if (!a) return;
  const vs = viewNow(a), v = a.versions.length > 1 ? vs.on : 0;
  rmTarget = { id: a.id, v, latest: vs.upTo }; // the server refuses deleting it all if a newer version came (than the one shown)
  $("#rm-what").textContent = t("「{0}」", a.title);
  $("#rm-mode").hidden = !v;
  $("#rm-one-t").textContent = t("この版（v{0}）だけ", v);
  $("#rm-one").checked = true;
  $("#rm-err").textContent = "";
  $("#rm-go").disabled = false;
  rmHow();
  $("#rm").showModal();
});
// One version goes for good; the whole artifact to the trash (設定 › ゴミ箱)
const rmHow = () => $("#rm-how").textContent = rmTarget?.v && $("#rm-one").checked ? t("この版は元に戻せません。")
  : t("30 日間ゴミ箱に残り、その間は持ち主が設定から戻せます。公開リンクはすぐに使えなくなり、戻しても使えないままです。");
$("#rm-mode").addEventListener("change", rmHow);
$("#rm-go").addEventListener("click", async () => {
  const rt = rmTarget;
  if (!rt || $("#rm-go").disabled) return;
  const one = rt.v && $("#rm-one").checked;
  $("#rm-go").disabled = true;
  const r = await fetch(`/api/artifacts/${rt.id}${one ? "/versions/" + rt.v : "?latest=" + rt.latest}`, { method: "DELETE" }).catch(() => null);
  if (r?.status === 409) { // the button stays off: what it would delete has changed
    $("#rm-err").textContent = t("最新の版が変わっていたので、削除していません。最新の版を確かめてから、もう一度削除してください。");
    load();
    return;
  }
  const gone = r?.status === 404; // there no more: deleted before, its answer lost, or elsewhere
  if (!r?.ok && !gone) {
    $("#rm-err").textContent = t("削除できませんでした：") + await whyNot(r);
    $("#rm-go").disabled = false;
    return;
  }
  $("#rm").close();
  const m = one && !gone && (await r.json().catch(() => null))?.artifact;
  location.hash = one ? rt.id : ""; // after one version: the latest that is left
  if (m) put(m);
  else if (one) fetchOne(rt.id);
  else { all = all.filter(x => x.id !== rt.id); apply(); }
  load();
});
$("#rm-no").addEventListener("click", () => $("#rm").close());
// A dialog's "close" comes a frame after it: opened again by then, what it holds is the new one's (here and in the others)
$("#rm").addEventListener("close", () => { if (!$("#rm").open) rmTarget = null; });

