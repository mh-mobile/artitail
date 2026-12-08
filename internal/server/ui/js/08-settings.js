// ==== Settings: backup and restore ====
// Settings: for now, backup. The zip holds every artifact and version (not the tailnet keys).
let importing = false; // reopening the dialog meanwhile keeps the message and can't start a second one
const impSay = (text, ok) => { $("#set-msg").textContent = text; $("#set-msg").className = ok ? "files" : "err"; };
$("#gear").addEventListener("click", () => { if (!importing && !exportState) impSay(""); $("#set-addr-copy").textContent = t("コピー"); $("#set").showModal(); aiStatus().then(refreshShares); }); // links are the owner's
$("#set-no").addEventListener("click", () => $("#set").close());
// The address the iPhone app is given: a page added to the home screen shows none
$("#set-addr").textContent = location.host;
$("#set-addr-copy").addEventListener("click", e => navigator.clipboard.writeText(location.host)
  .then(() => e.target.textContent = t("コピーしました"), () => e.target.textContent = t("コピーできませんでした")));
// 書き出す: the server makes the whole zip, then answers where to save it from, or with a message when something
// can't be read (the link alone would save that as a file). The link then saves that zip: nothing of it is held
// in the page (an iPhone can't keep a backup of videos in memory), and it is made once.
let exportState = ""; // "asking", or "ok": the next click on the link is the one that saves
$("#set-export").addEventListener("click", async e => {
  if (exportState === "ok") { exportState = ""; return; }
  e.preventDefault();
  if (exportState) return;
  exportState = "asking";
  impSay(t("書き出しています…（全部をまとめるので、少しかかります）"), true);
  const r = await fetch("/api/export", { method: "POST" }).catch(() => null);
  const url = r?.ok && (await r.json().catch(() => ({}))).url;
  if (url) {
    impSay(t("まとめ終わりました。保存します"), true);
    exportState = "ok";
    const link = $("#set-export");
    link.href = url;
    link.click();
    link.href = "/api/export";
    return;
  }
  exportState = "";
  impSay(t("書き出せませんでした：") + (r ? (await r.text().catch(() => "")).trim() || r.status : t("接続できません")));
});
$("#imp").addEventListener("change", async () => {
  const f = $("#imp").files[0];
  $("#imp").value = "";
  if (!f || importing) return;
  importing = true;
  $("#imp").disabled = true; // the label opens nothing meanwhile
  impSay(t("読み込んでいます…"), true);
  try {
    const r = await fetch("/api/import", { method: "POST", headers: { "Content-Type": "application/zip" }, body: f }).catch(() => null);
    if (!r?.ok) return impSay(t("読み込めませんでした：") + (r ? (await r.text()).trim() : t("接続できません")));
    const j = await r.json(), failed = Object.entries(j.failed || {});
    impSay([
      t("{0} 件を読み込みました", j.added.length),
      j.skipped.length ? t("{0} 件はもうあるので飛ばしました", j.skipped.length) : "",
      failed.length ? t("{0} 件は読み込めませんでした：", failed.length) + failed.map(([id, why]) => t("{0}（{1}）", id, why)).join(t("、")) : "",
    ].filter(Boolean).join(t("。")), !failed.length);
  } finally {
    importing = false;
    $("#imp").disabled = false;
    load(); // what went in before a failure shows too
  }
});
// The list's kind icons in the owner's colors: kept on the Mac, so every device shows them
function colorRows(owner) {
  $("#set-colors-st").textContent = aiSt && !owner ? t("この ArtiTail の持ち主だけが変えられます。") : "";
  $("#set-colors").replaceChildren(...Object.entries(KINDS).map(([k, [i, def]]) => {
    const pick = el("input", { type: "color", value: kindColors[i] || def, disabled: !owner });
    pick.setAttribute("aria-label", t("{0} の色", t(k)));
    const back = el("button", { type: "button", className: "kreset", textContent: t("元に戻す"), hidden: !kindColors[i], disabled: !owner });
    const save = async color => {
      const r = await fetch("/api/colors", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ kind: i, color }) }).catch(() => null);
      if (r?.ok) kindColors = (await r.json()).colors || {};
      $("#set-colors-st").textContent = r?.ok ? "" : r ? t("保存できませんでした：") + ((await r.text()).trim() || r.status) : t("送れませんでした。Tailscale の接続を確認してください。");
      paintKinds(); colorRows(owner); // not saved: back to the saved one
    };
    pick.oninput = () => document.documentElement.style.setProperty("--k-" + i, pick.value); // seen while picking
    pick.onchange = () => save(pick.value);
    back.onclick = () => save("");
    return el("div", { className: "kcol" }, capsule(k), el("span", { textContent: t(k) }), pick, back);
  }));
}
