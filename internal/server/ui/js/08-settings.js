// ==== Settings: backup and restore ====
// Settings: for now, backup. The zip holds every artifact and version (not the tailnet keys).
let importing = false; // reopening the dialog meanwhile keeps the message and can't start a second one
const impSay = (text, ok) => { $("#set-msg").textContent = text; $("#set-msg").className = ok ? "files" : "err"; };
$("#gear").addEventListener("click", () => { if (!importing && !exportState) impSay(""); document.querySelectorAll("#set .pb, #agents .pb").forEach(b => b.textContent = t("コピー")); $("#set").showModal(); aiStatus().then(refreshShares); isoStatus(); }); // links are the owner's
$("#set-no").addEventListener("click", () => $("#set").close());
// Two pages of their own, in place of the settings: back brings the settings again
const subPage = (open, page, back) => {
  $(open).addEventListener("click", () => { $("#set").close(); $(page).showModal(); });
  $(back).addEventListener("click", () => { $(page).close(); $("#set").showModal(); });
};
subPage("#set-iso", "#iso", "#iso-no");
$("#set-iso").addEventListener("click", () => isoStatus()); // as it is now: tagged, or sharing turned on, meanwhile
subPage("#set-colors-open", "#colors", "#colors-no");
subPage("#set-agents-open", "#agents", "#agents-no"); // set up once: not on the settings themselves
// The address the iPhone app is given: a page added to the home screen shows none
$("#set-addr").textContent = location.host;
$("#set-addr-copy").addEventListener("click", e => navigator.clipboard.writeText(location.host)
  .then(() => e.target.textContent = t("コピーしました"), () => e.target.textContent = t("コピーできませんでした")));
// The commands that connect an agent to this ArtiTail: its address from the page (no tailnet name in the code)
const copyButton = (text, label) => {
  const b = el("button", { className: "pb", type: "button", textContent: t("コピー") });
  b.setAttribute("aria-label", label);
  b.onclick = () => navigator.clipboard.writeText(text).then(() => b.textContent = t("コピーしました"), () => b.textContent = t("コピーできませんでした"));
  return b;
};
$("#set-agents").replaceChildren(...[
  ["Claude Code", `claude mcp add --scope user --transport http artitail ${location.origin}/mcp`],
  ["Codex", `codex mcp add artitail --url ${location.origin}/mcp`],
  [t("スキル"), "npx skills add mh-mobile/artitail"],
].map(([name, cmd]) => el("div", { className: "r" }, el("span", { className: "grow" }, name, el("small", { className: "cmd", textContent: cmd })),
  copyButton(cmd, t("{0} のコマンドをコピー", name)))));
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
      const why = r?.ok ? "" : r ? t("保存できませんでした：") + ((await r.text()).trim() || r.status) : t("送れませんでした。Tailscale の接続を確認してください。");
      paintKinds(); colorRows(owner); // not saved: back to the saved one
      if (why) $("#set-colors-st").textContent = why; // after the rows, which clear it
    };
    pick.oninput = () => document.documentElement.style.setProperty("--k-" + i, pick.value); // seen while picking
    pick.onchange = () => save(pick.value);
    back.onclick = () => save("");
    return el("div", { className: "kcol" }, capsule(k), el("span", { textContent: t(k) }), pick, back);
  }));
}
// Keeping ArtiTail's nodes from the owner's other devices (optional): the owner's page only, as the policy names
// their login. Each node's tags as the tailnet says now; the steps until all are tagged.
let isoPolicy = "";
async function isoStatus() {
  const r = await fetch("/api/isolation").catch(() => null);
  $("#set-iso").hidden = !r?.ok; // not the owner, or the dev server
  if (!r?.ok) return;
  const j = await r.json(), [app, files, share] = j.nodes;
  isoPolicy = j.policy;
  $("#set-iso-policy").textContent = j.policy;
  $("#set-iso-copy").textContent = t("ポリシーをコピー");
  const say = n => n.unknown ? t("わかりません") : n.lost ? t("タグが外れました。ほかの端末に届きます")
    : n.new ? t("まだ参加していません")
    : n.off ? (n.tagged ? t("タグあり（止まっています）") : t("止まっています（公開リンクをオンにすると確かめます）")) // tags seen while it ran
    : n.tagged ? t("タグあり") : t("タグなし");
  $("#set-iso-nodes").replaceChildren(...j.nodes.map(n => el("div", { className: "r" },
    el("span", { className: "grow", textContent: n.name }), el("span", { className: n.lost ? "val err" : "val", textContent: say(n) }))));
  const left = j.nodes.filter(n => !n.tagged && !n.new).length, done = !left, lost = j.nodes.some(n => n.lost);
  // Tags alone: what the policy lets them reach isn't told here (tests in it are checked as it is saved)
  $("#set-iso-sum").textContent = lost ? t("タグが外れたノードがあります") : done ? t("タグあり")
    : left === j.nodes.filter(n => !n.new).length ? t("未設定") : t("途中（あと {0} 台）", left);
  $("#set-iso-sum").className = lost ? "val err" : "val";
  $("#set-iso-st").textContent = done ? t("すべてのノードにタグが付きました。ほかの端末に届かなくなるのは、下のポリシーを Access controls に足して、src が \"*\" のルールを残していないときです。ここではそこまで確かめられません。") : "";
  $("#set-iso-steps").replaceChildren(...[
    t("下のポリシーをコピーして、Tailscale の管理画面の Access controls に足します。保存できなければ、何も変わりません。"),
    t("Machines で、{0} と {1} に tag:artitail を、{2} に tag:artitail-share を付けます。", app.name, files.name, share.name),
    t("公開リンクがオンなら、オフにしてからオンに戻します（{0} は、公開リンクを初めてオンにしたときに参加します）。", share.name),
  ].map(s => el("li", { textContent: s })));
}
$("#set-iso-copy").addEventListener("click", e => navigator.clipboard.writeText(isoPolicy)
  .then(() => e.target.textContent = t("コピーしました"), () => e.target.textContent = t("コピーできませんでした")));
