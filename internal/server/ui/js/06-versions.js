// ==== Versions and deleting ====
$("#ver").addEventListener("change", e => {
  const a = cur;
  if (!a) return;
  if (e.target.value === "diff") { e.target.value = String(shownV(a)); openDiff(); return; } // still the one shown
  if (+e.target.value === a.version && upTo(a) !== a.version) return toNewest(); // the address is that of the latest already
  location.hash = a.id + (+e.target.value === bdHome(a) ? "" : "/v" + e.target.value); // bdHome: the latest, unless a board's draft waits
});
// With several versions, deleting the one shown is the default; all of them is the other choice.
// What to delete is fixed when the dialog opens.
let rmTarget = null;
$("#del").addEventListener("click", () => {
  const a = cur;
  if (!a) return;
  const v = a.versions.length > 1 ? +$("#ver").value || a.version : 0;
  rmTarget = { id: a.id, v, latest: upTo(a) }; // the server refuses deleting it all if a newer version came (than the one shown)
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
    $("#rm-err").textContent = t("新しい版が出ていたので、削除していません。表示を更新しました。確かめてから、もう一度削除してください。");
    load();
    return;
  }
  if (!r?.ok) {
    $("#rm-err").textContent = t("削除できませんでした：") + (r ? (await r.text()).trim() || r.status : t("接続できません"));
    $("#rm-go").disabled = false;
    return;
  }
  $("#rm").close();
  const m = one && (await r.json()).artifact;
  location.hash = one ? rt.id : ""; // after one version: the latest that is left
  if (m) put(m);
  else { all = all.filter(x => x.id !== rt.id); apply(); }
  load();
});
$("#rm-no").addEventListener("click", () => $("#rm").close());
$("#rm").addEventListener("close", () => { rmTarget = null; });

