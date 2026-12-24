// ==== Settings: backup and restore ====
// Settings: for now, backup. The zip holds every artifact and version (not the tailnet keys).
let importing = false; // reopening the dialog meanwhile keeps the message and can't start a second one
let impSeen = true; // what came of a backup, said while the settings were closed: there till they are opened
const impSay = (text, ok) => { impSeen = $("#set").open; $("#set-msg").textContent = text; $("#set-msg").className = ok ? "files" : "err"; };
$("#gear").addEventListener("click", () => { if (!importing && !exportState && impSeen) impSay(""); impSeen = true; $("#set-share-msg").textContent = $("#set-colors-st").textContent = ""; document.querySelectorAll("#set .pb, #agents .pb").forEach(b => b.textContent = t("コピー")); $("#set").showModal(); aiStatus(); isoStatus(); trashRead(); }); // links are the owner's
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
subPage("#set-trash-open", "#trash", "#trash-no");
$("#set-trash-open").addEventListener("click", () => { $("#trash-err").textContent = ""; trashRead(); });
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
  // Added to an iPhone's home screen, iOS saves no file from it, and says nothing
  if (navigator.standalone && navigator.maxTouchPoints) return impSay(t("ホーム画面の ArtiTail からは保存できません。Safari で開いて、書き出してください"));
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
  impSay(t("書き出せませんでした：") + await whyNot(r));
});
$("#imp").addEventListener("change", async () => {
  const f = $("#imp").files[0];
  $("#imp").value = "";
  if (!f || importing) return;
  if (f.size > 8 * 2 ** 30) return impSay(t("読み込めませんでした：") + impWhy(413)); // importMaxBytes: it would go whole before that was said
  importing = true;
  $("#imp").disabled = true; // the label opens nothing meanwhile
  impSay(t("読み込んでいます…"), true);
  try {
    const r = await fetch("/api/import", { method: "POST", headers: { "Content-Type": "application/zip" }, body: f }).catch(() => null);
    if (!r?.ok) {
      const lost = !r && await lostFile([f]);
      return impSay(lost ? lostWords(lost) : t("読み込めませんでした：") + (r ? impWhy(r.status, await whyNot(r)) : t("接続できません")));
    }
    const j = await r.json().catch(() => null);
    if (!j) return impSay(halfHeard());
    const failed = Object.entries(j.failed || {});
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
addEventListener("beforeunload", e => { if (importing) { e.preventDefault(); e.returnValue = ""; } });
// What backup.go says in English alone, in the page's words (the rest it says in them itself)
const impWhy = (status, s) => status === 413 ? t("8 GB を超えています。Mac でサービスを止めて、artitail -import で読み込んでください")
  : status === 415 ? t("zip として送れませんでした") : s === "upload cut short" ? t("途中で切れました。もう一度選んでください") : s;
// What was deleted: put back as it was, or removed for good. The owner's: the row isn't there for others
let trashSeq = 0, trashKeys = [];
async function trashRead() {
  const seq = ++trashSeq, r = await fetch("/api/trash").catch(() => null), j = r?.ok && await r.json().catch(() => null);
  if (seq !== trashSeq) return;
  if (!j) { // what it showed stays
    if ($("#trash").open) $("#trash-err").textContent = t("ゴミ箱を読み込めませんでした：") + await whyNot(r);
    return;
  }
  trashKeys = j.trash.map(o => o.key);
  $("#set-trash-open").hidden = false;
  $("#set-trash-n").textContent = trashKeys.length || t("空");
  $("#trash-all").hidden = !trashKeys.length;
  const say = async r => { if (!r?.ok) $("#trash-err").textContent = await whyNot(r); return r?.ok; };
  $("#trash-list").replaceChildren(...j.trash.map(o => {
    const left = Math.max(0, Math.ceil((new Date(o.until) - Date.now()) / 86400000));
    const b = (text, what, className, f) => {
      const b = el("button", { type: "button", textContent: text, className });
      b.setAttribute("aria-label", what);
      b.onclick = async () => { b.disabled = true; $("#trash-err").textContent = ""; await f(); trashRead(); };
      return b;
    };
    return el("li", {},
      el("div", { textContent: o.title }),
      el("div", { className: "u", textContent: [o.version ? `v${o.version}` : "", t("{0} に削除", new Date(o.deleted).toLocaleDateString(LANG)), t("残り {0} 日", left), MB(o.size)].filter(Boolean).join(" · ") }),
      el("div", { className: "b" },
        b(t("戻す"), t("「{0}」を戻す", o.title), "", async () => {
          if (!await say(await fetch(`/api/trash/${o.key}/restore`, { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" }).catch(() => null))) return;
          if (gone === o.id) gone = "";
          load();
        }),
        b(t("完全に削除"), t("「{0}」を完全に削除", o.title), "danger", async () => {
          if (confirm(t("「{0}」を完全に削除しますか？ 元に戻せません。", o.title))) { const r = await trashDrop(o.key); if (r?.status !== 404) await say(r); } // 404: gone already, as asked
        })));
  }));
}
const trashDrop = key => fetch(`/api/trash/${key}`, { method: "DELETE", headers: { "Content-Type": "application/json" } }).catch(() => null);
$("#trash-all").addEventListener("click", async e => {
  const keys = trashKeys; // those shown: not one deleted meanwhile on another device
  if (!confirm(t("ゴミ箱の {0} 件を完全に削除しますか？ 元に戻せません。", keys.length))) return;
  e.target.disabled = true;
  $("#trash-err").textContent = "";
  let left = 0;
  for (const k of keys) { const r = await trashDrop(k); if (!r?.ok && r?.status !== 404) left++; }
  if (left) $("#trash-err").textContent = t("{0} 件を削除できませんでした。", left);
  e.target.disabled = false;
  trashRead();
});
// The list's kind icons in the owner's colors: kept on the Mac, so every device shows them
function colorRows(owner) {
  if (aiSt && !owner) $("#set-colors-st").textContent = t("この ArtiTail の持ち主だけが変えられます。"); // else what a save says stays, drawn again (the settings' own read, come late)
  $("#set-colors").replaceChildren(...Object.entries(KINDS).map(([k, [i, def]]) => {
    const pick = el("input", { type: "color", value: kindColors[i] || def, disabled: !owner });
    pick.setAttribute("aria-label", t("{0} の色", t(k)));
    const back = el("button", { type: "button", className: "kreset", textContent: t("元に戻す"), hidden: !kindColors[i], disabled: !owner });
    const save = async color => {
      const r = await fetch("/api/colors", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ kind: i, color }) }).catch(() => null);
      const j = r?.ok ? await r.json().catch(() => null) : null;
      if (j) kindColors = j.colors || {}; else if (r?.ok) await load(); // cut off: as the list has them
      const why = j ? "" : r?.ok ? halfHeard() : r ? t("保存できませんでした：") + await whyNot(r) : t("送れませんでした。Tailscale の接続を確認してください。");
      paintKinds(); colorRows(owner); // not saved: back to the saved one
      $("#set-colors-st").textContent = why;
    };
    pick.oninput = () => document.documentElement.style.setProperty("--k-" + i, pick.value); // seen while picking
    pick.onchange = () => save(pick.value);
    back.onclick = () => save("");
    return el("div", { className: "kcol" }, capsule(k), el("span", { textContent: t(k) }), pick, back);
  }));
}
// Keeping ArtiTail's nodes from the owner's other devices (optional): the owner's page only, as the policy names
// their login. Each node's tags as the tailnet says now; the steps until all are tagged.
let isoPolicy = "", isoWarned = false;
async function isoStatus() {
  const r = await fetch("/api/isolation").catch(() => null), j = r?.ok ? await r.json().catch(() => null) : null;
  if (!j) { // not the owner, or the dev server: not theirs. Else it can't be told now: said, what was shown stays
    const no = r && [403, 404].includes(r.status);
    if (no) $("#set-iso").hidden = true;
    const why = no ? "" : t("「ほかの端末を守る」の状態と Tailscale の鍵の期限を確かめられませんでした：") + await whyNot(r);
    $("#iso-err").textContent = why;
    if (no || !isoWarned) $("#set-warn").textContent = why; // a key about to end, said before, matters more
    return;
  }
  $("#set-iso").hidden = false;
  $("#iso-err").textContent = "";
  const [app, files, share] = j.nodes;
  const soon = j.nodes.filter(n => n.expires);
  isoWarned = soon.length > 0;
  $("#set-warn").textContent = soon.length ? t("{0} の Tailscale の鍵が {1} に切れます。切れると、ArtiTail につながらなくなります（名前が -share で終わるものは、公開リンクだけ）。Tailscale の管理画面の Machines で、それぞれの「…」から Disable key expiry を選んでください。",
    soon.map(n => n.name).join(t("、")), new Date(Math.min(...soon.map(n => new Date(n.expires)))).toLocaleDateString(LANG)) : "";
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
