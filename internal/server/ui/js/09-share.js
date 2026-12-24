// ==== Share links, sending and saving ====
// Share links: one version, for people without Tailscale (served through Funnel). Made and revoked only here.
let shareFor = null, shareTimer = 0; // the artifact and version the share dialog is for
const shareRow = (o, withTitle) => {
  const when = o.gone ? t("削除した版") : o.expired ? t("期限切れ") : o.expires ? t("{0} まで", new Date(o.expires).toLocaleDateString(LANG)) : t("無期限");
  const live = o.url && !o.gone && !o.expired;
  const btn = (textContent, onclick) => el("button", { type: "button", textContent, onclick });
  const say = why => $(withTitle ? "#set-share-msg" : "#sh-err").textContent = why; // "": done, what was said before goes
  return el("li", {},
    el("div", { textContent: (withTitle ? `${o.title || o.id} ` : "") + `v${o.version} · ${when}` + (o.note ? ` · ${o.note}` : "") }),
    live ? el("div", { className: "u", textContent: o.url })
      : !o.url && !o.gone && !o.expired ? el("div", { className: "u", textContent: t("公開リンクがオンになると URL が出ます") }) : "",
    el("div", { className: "b" },
      live ? btn(t("コピー"), e => copyFrom(e.target, o.url)) : "",
      live && navigator.share ? btn(t("送る"), () => navigator.share({ url: o.url }).catch(() => {})) : "",
      btn(t("メモ"), async () => {
        const note = prompt(t("メモ（だれに渡すか など。相手には見えません）"), drafted(o.token, "#note") || o.note || ""); // one not saved before: that
        if (note === null) return void draft(o.token, "#note", "");
        const r = await fetch("/api/shares/" + encodeURIComponent(o.token), { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ note }) }).catch(() => null);
        draft(o.token, "#note", r?.ok || r?.status === 404 ? "" : note);
        say(r?.ok ? "" : t("メモを保存できませんでした：") + await whyNot(r));
        refreshShares();
      }),
      btn(t("取り消す"), async () => {
        if (!confirm(t("このリンクを取り消しますか？ もう開けなくなります。"))) return;
        const r = await fetch("/api/shares/" + encodeURIComponent(o.token), { method: "DELETE" }).catch(() => null);
        // 500: revoked, but not saved (the server's text says what that means), so not "couldn't"
        say(r?.ok || r?.status === 404 ? "" // 404: revoked before, its answer lost
          : (r?.status === 500 ? "" : t("取り消せませんでした：")) + await whyNot(r));
        refreshShares();
      })));
};
function shareState(st) {
  $("#set-share").checked = st.on;
  const login = st.state === "login" && /^https:\/\//.test(st.auth_url || "");
  $("#set-share-st").replaceChildren(...{
    off: [t("オンにすると、作ったリンクだけがインターネットから見られます。")],
    starting: [t("起動しています…")],
    login: login ? [t("初回だけ、公開リンク用のノードで Tailscale にログインします："), el("a", { href: st.auth_url, target: "_blank", rel: "noopener", textContent: t("ログインする") })] : [t("ログインを待っています…")],
    approve: [t("Tailscale の管理画面で、公開リンク用のノード（名前が -share で終わるもの）を承認してください。")],
    on: [t("公開先：") + st.url],
    error: [t("起動できませんでした：") + st.error + t("（Tailscale の管理画面で Funnel を許可してください。docs/sharing.md を参照）")],
    unreadable: [t("設定ファイルを読めませんでした（理由はサーバーのログにあります）")],
  }[st.state] || [st.state]);
}
let shareSeq = 0; // a slow answer must not overwrite a newer one
async function refreshShares() {
  const inDlg = $("#sh").open, id = inDlg ? shareFor.id : "", seq = ++shareSeq;
  clearTimeout(shareTimer);
  if (!aiSt?.owner) { // the server answers only the owner (aiStatus says who that is)
    $("#set-share-st").textContent = aiSt ? t("この ArtiTail の持ち主だけが使えます。") : aiSt === false ? t("公開リンクの状態を読めませんでした：") + aiWhy : "";
    $("#set-shares").replaceChildren();
    return;
  }
  const r = await fetch("/api/shares" + (id ? "?id=" + encodeURIComponent(id) : "")).catch(() => null), j = r?.ok ? await r.json().catch(() => null) : null;
  const why = j ? "" : t("公開リンクの状態を読めませんでした：") + await whyNot(r);
  if (seq !== shareSeq) return; // asked again while this one was still coming
  if (why) { // in the settings, in place of the state; in the dialog, not over what failed before it (a link not revoked)
    const at = $(inDlg ? "#sh-err" : "#set-share-st");
    if (!inDlg || !at.textContent) at.textContent = why;
    return;
  }
  const st = j.status;
  if (inDlg && $("#sh").open) {
    $("#sh-list").replaceChildren(...j.shares.map(o => shareRow(o)));
    if (shMade?.seen) shMade = null;
    $("#sh-off").hidden = st.state === "on";
    $("#sh-make").disabled = st.state !== "on"; // none made till it serves (share.go): off, starting, a login or approval waited for, failed
    $("#sh-off-t").textContent = t(st.on ? "公開リンクの準備ができていません（設定で状態を確認）。" : "公開リンクがオフです。");
  }
  if ($("#set").open) {
    shareState(st);
    $("#set-shares").replaceChildren(...j.shares.map(o => shareRow(o, true)));
  }
  // Until it serves, links have no URL yet: look again while a dialog shows them
  if (st.on && !["on", "error", "unreadable"].includes(st.state) && ($("#sh").open || $("#set").open)) shareTimer = setTimeout(refreshShares, 2000);
}
$("#set-share").addEventListener("change", async e => {
  const on = e.target.checked;
  e.target.disabled = true;
  const r = await fetch("/api/share", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ on }) }).catch(() => null);
  e.target.disabled = false;
  // A 500 turning it off: off, but not saved (the server's text says what that means), so not "couldn't"
  $("#set-share-msg").textContent = r?.ok ? "" : (r?.status === 500 && !on ? "" : t("切り替えられませんでした：")) + await whyNot(r);
  refreshShares();
});
// Share: send or save the version's files, or make a public link. What it's for is fixed when the menu opens.
// iPhone (touch, can share files): the share sheet. iOS opens it only right after a tap, so the files are
// fetched when the menu opens and the tap on "send" shares them. Elsewhere: a plain download.
const SEND_MAX = 100 << 20; // an iPhone holds them in memory; bigger opens in Safari instead
const safeName = s => s.replace(/[\x00-\x1f\x7f/\\:*?"<>|]+/g, "-").trim().slice(0, 80) || "artifact";
const MB = n => n < 1048576 ? Math.max(1, Math.round(n / 1024)) + " KB" : (n / 1048576).toFixed(n < 10485760 ? 1 : 0) + " MB";
let job = null;
const sendSay = t => $("#shm-send-t").textContent = t;
$("#share").addEventListener("click", () => {
  const a = cur;
  if (!a) return;
  const v = a.versions.length > 1 ? +$("#ver").value || a.version : a.version;
  const ver = a.versions.find(x => x.version === v);
  if (!ver) return;
  job?.ctl.abort();
  // A page with its pictures, or anything in folders, goes as one zip; otherwise the files as they are to the share
  // sheet (photos can be saved to Photos), in the viewer's order. Opened in Safari or saved, several files are
  // always one zip (many).
  const zip = ver.files.length > 1 && /\.(html?|md|markdown|canvas)$/i.test(ver.entry) || ver.files.some(f => f.includes("/"));
  job = { id: a.id, v, title: a.title, entry: ver.entry, files: ver.files.slice().sort(byName), zip, many: zip || ver.files.length > 1, ctl: new AbortController(),
    sheet: matchMedia("(pointer: coarse)").matches && !!navigator.canShare?.({ files: [new File([""], "a.txt", { type: "text/plain" })] }) };
  shareFor = { id: a.id, v, title: a.title, entry: ver.entry, files: ver.files };
  $("#shm-what").textContent = t("「{0}」", a.title) + " v" + v;
  $("#shm-err").textContent = "";
  $("#shm-send").disabled = false;
  $("#shm-link").hidden = !aiSt?.owner;
  sendSay(zip ? t("フォルダごと zip 1 つで") : ver.files.length > 1 ? t("{0} 個のファイルを zip 1 つで", ver.files.length) : ver.files[0]);
  $("#shm").showModal();
  $("#shm").focus();
  if (job.sheet) prepareSend(job);
});
const zipURL = s => `/api/artifacts/${s.id}/versions/${s.v}/zip`;
async function prepareSend(s) {
  const b = $("#shm-send"), signal = s.ctl.signal;
  b.disabled = true;
  sendSay(t("用意しています…"));
  try {
    // Sizes first, so a long video isn't pulled into memory
    const sizes = await Promise.all(s.files.map(async f => +(await reach(fileURL(s.id, s.v, f), { method: "HEAD", signal })).headers.get("Content-Length") || 0));
    const total = sizes.reduce((n, x) => n + x, 0);
    if (total > SEND_MAX) {
      s.open = true;
      sendSay(t(s.many ? "大きいので（{0}）zip 1 つにして Safari でダウンロードします" : "大きいので（{0}）Safari で開きます。そこの共有ボタンから送ってください", MB(total)));
    } else {
      const got = [];
      for (const f of s.zip ? [null] : s.files) {
        const r = await reach(f ? fileURL(s.id, s.v, f) : zipURL(s), { signal });
        if (!r.ok) throw new Error(await whyNot(r));
        const blob = await r.blob().catch(cut);
        got.push(new File([blob], f ? f.split("/").pop() : safeName(s.title) + ".zip", { type: blob.type || "application/octet-stream" }));
      }
      if (navigator.canShare({ files: got })) {
        s.ready = got;
        sendSay(t("タップで送る（{0} 個・{1}）", got.length, MB(got.reduce((n, f) => n + f.size, 0))));
      } else {
        s.open = true;
        sendSay(t(s.many ? "この種類は共有シートで送れないので、zip 1 つにして Safari でダウンロードします" : "この種類は共有シートで送れないので、Safari で開きます"));
      }
    }
  } catch (e) {
    if (e.name === "AbortError") return;
    $("#shm-err").textContent = t("用意できませんでした：") + e.message;
    sendSay("");
    return;
  }
  if (job === s) b.disabled = false;
}
// Downloads are plain links to the server (never a blob: URL, which would run as this page's origin)
const fetchLink = (href, download) => { const l = el("a", { href }); if (download) l.download = download; else { l.target = "_blank"; l.rel = "noopener"; } document.body.append(l); l.click(); l.remove(); };
$("#shm-send").addEventListener("click", () => {
  const s = job;
  if (!s || $("#shm-send").disabled) return;
  if (s.ready) return navigator.share({ files: s.ready }).then(() => $("#shm").close(), e => { if (e.name !== "AbortError") $("#shm-err").textContent = t("送れませんでした：") + e.message; });
  if (s.open) return fetchLink(s.many ? zipURL(s) : fileURL(s.id, s.v, s.entry));
  // Mac and others: download (Safari keeps only the last of several at once). The files origin answers ?download
  // with "attachment"; the name is the file's
  if (s.many) fetchLink(zipURL(s), safeName(s.title) + ".zip");
  else fetchLink(fileURL(s.id, s.v, s.entry) + "?download", s.entry.split("/").pop());
  $("#shm").close();
});
$("#shm").addEventListener("close", () => { if (!$("#shm").open) job?.ctl.abort(); });
$("#shm-no").addEventListener("click", () => $("#shm").close());
$("#shm-link").addEventListener("click", () => {
  $("#shm").close();
  $("#sh-what").textContent = t("「{0}」", shareFor.title) + " v" + shareFor.v;
  // What a link opens: what its page shows, as the server decides (shareShows in share_public.go)
  const { entry, files } = shareFor, page = ["HTML", "Markdown", "ボード"].includes(kind(entry));
  const reach = page ? files : kind(entry) === "画像" ? files.filter(f => kind(f) === "画像") : [entry];
  $("#sh-js").hidden = !reach.some(f => /\.(x?html?|xht|svg|xml)$/i.test(f)); // only pages that can run script
  $("#sh-reach").textContent = reach.length === 1 ? t("リンクから開けるのは {0} だけです。", entry)
    : t(page ? "リンクからは、この版のファイル {0} 個すべてが開けます（ページがほかのファイルを読み込むことがあるため）。"
      : "リンクから開けるのは、この版の画像 {0} 枚です。", reach.length);
  $("#sh-err").textContent = "";
  $("#sh-note").value = drafted(shareFor.id, "#sh-note"); // written, and no link made with it yet
  if (shMade) shMade.seen = true; // till its list is read, which shows what was made: another asked for then is another
  $("#sh-list").replaceChildren();
  $("#sh").showModal();
  $("#sh").focus(); // the dialog, not the note field (on iPhone that would open the keyboard)
  refreshShares();
});
$("#sh-note").addEventListener("input", () => {
  draft(shareFor.id, "#sh-note", $("#sh-note").value);
  if (drafts.get(shareFor.id + "#sh-note")) $("#sh-err").textContent = unkeptWords();
});
let shMade = null; // one asked for, no answer heard: { sig, key }, sent again as it was while it asks the same
$("#sh-make").addEventListener("click", async () => {
  const b = $("#sh-make");
  if (b.disabled || !shareFor) return;
  b.disabled = true;
  const id = shareFor.id, note = $("#sh-note").value, url = `/api/artifacts/${id}/shares`, body = JSON.stringify({ version: shareFor.v, days: +$("#sh-days").value, note });
  if (shMade?.sig !== url + body) shMade = { sig: url + body, key: bdNewID() };
  const r = await fetch(url, { method: "POST", headers: { "Content-Type": "application/json", "Idempotency-Key": shMade.key }, body }).catch(() => null);
  if (r?.ok) shMade = null; // refused (not ready, say) tells nothing of one sent before it: kept
  b.disabled = false;
  if (r?.ok) { // written on meanwhile, or another's dialog by now: kept
    if (drafted(id, "#sh-note") === note) draft(id, "#sh-note", "");
    if (shareFor.id === id && $("#sh-note").value === note) $("#sh-note").value = "";
  }
  $("#sh-err").textContent = r?.ok ? "" : t("作れませんでした：") + await whyNot(r);
  refreshShares();
});
$("#sh-set").addEventListener("click", () => { $("#sh").close(); $("#gear").click(); });
$("#sh-no").addEventListener("click", () => $("#sh").close());
