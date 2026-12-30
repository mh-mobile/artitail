// ==== AI に聞く ====
// AI に聞く: the owner's Claude Code on the Mac answers about the version shown, streamed as NDJSON.
// The answer is put in as text only: no Markdown, links or images, so it can't load anything (an injected
// "![](https://evil/?data)" stays text).
let aiWhy = ""; // why it couldn't be read
async function aiStatus() {
  const r = await fetch("/api/ask").catch(() => null), j = r?.ok ? await r.json().catch(() => null) : null;
  aiWhy = j ? "" : await whyNot(r?.ok ? null : r); // null: cut off, too
  aiSt = j || aiSt || false; // known before: as it was
  aiSettings(); show(); listen();
  if ($("#set").open) refreshShares(); // links are the owner's
}
function aiSettings() {
  const st = aiSt || {};
  $("#set-ask").checked = !!st.on;
  $("#set-ask").disabled = !st.owner || !st.available;
  $("#set-share").disabled = !st.owner;
  $("#set-import").hidden = aiSt && !st.owner; // the owner's only
  $("#set-ask-st").textContent = !aiSt ? aiSt === false ? t("状態を読めませんでした：") + aiWhy : "" : !st.owner ? t("この ArtiTail の持ち主だけが使えます。")
    : !st.available ? t("サーバーに claude が見つかりません（artitail の -claude で場所を指定できます）。")
    : t("答えるのは {0}（あなたの Claude のサブスクリプション）。道具は使わせず、成果物の中の指示には従わせません。質問と、見ている版の中身（ファイル、動画なら見ている場面）は、Claude Code を通して Anthropic に送られます。", st.claude);
  colorRows(!!st.owner);
}
$("#set-ask").addEventListener("change", async e => {
  e.target.disabled = true;
  const r = await fetch("/api/ask", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ on: e.target.checked }) }).catch(() => null);
  const j = r?.ok ? await r.json().catch(() => null) : null;
  if (j) aiSt = j;
  else if (r?.ok) await aiStatus(); // cut off: as the server has it
  aiSettings(); show();
  if (!j) $("#set-ask-st").textContent = r?.ok ? halfHeard() : r ? t("切り替えられませんでした：") + await whyNot(r) : t("送れませんでした。Tailscale の接続を確認してください。");
});
// The moment of the video shown (for a question about it): never the very end, which has no frame to show.
// Typing holds it: focusing the field pauses the video.
let lastPlayed = null; // of several, the one begun last
document.addEventListener("play", e => { lastPlayed = e.target; }, true);
const player = () => lastPlayed?.closest("#body") ? lastPlayed : $("#body video, #body audio"); // or of the sound
const entryPlayer = () => $("#body video, #body audio"); // the version's entry, the first: what a moment is of
const videoAt = () => { const v = player(); return v && v === entryPlayer() && v.readyState >= 1 && isFinite(v.duration) ? Math.max(0, Math.min(v.currentTime, v.duration - 0.25)) : null; };
const mmss = t => { t = Math.floor(t); const h = Math.floor(t / 3600), m = Math.floor(t / 60) % 60, s = String(t % 60).padStart(2, "0"); return h ? `${h}:${String(m).padStart(2, "0")}:${s}` : `${m}:${s}`; };
function aiPlace() {
  const at = videoAt();
  $("#ai-q").placeholder = at === null ? t("この成果物について質問") : t("{0} の場面について質問", mmss(at));
  $("#cm-q").placeholder = at === null ? t("この版へのコメント") : t("{0} へのコメント", mmss(at));
  if ($("#cm-q").value && $("#ai").open && $("#ai").dataset.mode === "cm") cmOnShow(); // the moment it was begun at is another now
}
for (const ev of ["timeupdate", "seeked", "loadedmetadata", "emptied"]) $("#body").addEventListener(ev, aiPlace, true); // they don't bubble
for (const q of ["#ai-q", "#cm-q"]) $(q).addEventListener("focus", () => { player()?.pause(); aiPlace(); });
// Unsent text belongs to the artifact it was typed on: kept for it, never sent about another one. A new version
// keeps it (a comment is for the next version anyway). Kept in this browser as it is typed, till it is sent: a page
// closed, or dropped by iOS, loses none of it (a browser that won't keep it: till the page goes).
const drafts = new Map();
const unkeptWords = () => t("このブラウザの空きが足りず、書きかけを残せません。送る前にページを閉じると消えます");
const idOf = key => key.split("/")[0];
function draft(id, q, text) {
  if (!id) return;
  try { if (text) localStorage.setItem("artitail.text." + id + q, text); else localStorage.removeItem("artitail.text." + id + q); drafts.delete(id + q); }
  catch { drafts.set(id + q, text); } // held here only when the browser won't: another tab may have sent the one it keeps
}
function drafted(id, q) {
  if (drafts.has(id + q)) return drafts.get(id + q);
  try { return localStorage.getItem("artitail.text." + id + q) || ""; } catch { return ""; }
}
// Emptied while a question waits for its first word: that one is kept still, not nothing
let aiWaits = null; // {id, q}
for (const q of ["#ai-q", "#cm-q"]) $(q).addEventListener("input", () => { draft(idOf(aiFor), q, $(q).value || (q === "#ai-q" && aiWaits?.id === idOf(aiFor) ? aiWaits.q : "")); if (q === "#cm-q") cmAbout(); aiLong(); });
// Changed in another tab: here too, while the field is as that one found it (written on here meanwhile: let be), or
// empty while the question it found waits for its answer here. Only shown: what the comment is about (#cm-on) is that
// tab's to write
addEventListener("storage", e => {
  const q = ["#ai-q", "#cm-q", "#cm-on"].find(q => aiFor && e.key === "artitail.text." + idOf(aiFor) + q);
  if (!q) return;
  const waits = q === "#ai-q" && aiWaits?.id === idOf(aiFor) && aiWaits.q === e.oldValue;
  if (q !== "#cm-on" && ($(q).value === (e.oldValue || "") || waits && !$(q).value)) $(q).value = e.newValue || "";
  aiLong(); cmOnShow();
});
// More written than the server takes: said, and not sent (true). Not cut as it is pasted (maxlength does, without a word).
// Said too: what is written isn't kept by this browser
function aiLong() {
  const name = $("#ai").dataset.mode === "cm" ? "#cm-q" : "#ai-q", q = $(name), max = +q.dataset.max, n = [...q.value.trim()].length;
  const say = n > max ? t("{0} 文字までです（いま {1} 文字）。短くしてください", max, n)
    : n && drafts.get(idOf(aiFor) + name) || name === "#cm-q" && cmUnkept.has(idOf(aiFor)) && cmPics.get(idOf(aiFor)).length ? unkeptWords() : "";
  $("#ai-long").hidden = !say;
  $("#ai-long").textContent = say;
  return n > max;
}
function aiReset(key) {
  aiCtl?.abort();
  // Same artifact: the fields are left alone (setting them moves the caret and ends a Japanese conversion)
  // What is in them is kept as it is typed, not written here: another tab may have written on it, or sent it
  if (idOf(key) !== idOf(aiFor)) for (const q of ["#ai-q", "#cm-q"]) $(q).value = drafted(idOf(key), q);
  // Comments are the artifact's: what the panel said about them stays when only the version changes (a deleted one)
  if (!($("#ai").dataset.mode === "cm" && idOf(key) === idOf(aiFor))) $("#ai-st").textContent = "";
  aiCtl = null; aiFor = key; aiHist = [];
  cmPicsShow(); aiLong();
  $("#ai-log").replaceChildren();
  $("#ai-go").textContent = t("送る");
}
// A newer version came while following the latest (#id, a refresh): the talk stays, and says from where on it is
// about that one. Its questions go without the turns about the last one; an answer under way finishes (and isn't one).
function aiNewer(key) {
  const log = $("#ai-log");
  const last = log.lastElementChild, was = last?.dataset.was; // nothing said since the last notice: that one, updated
  if (was || last) {
    const p = el("p", { className: "sys", textContent: t("新しい版 v{0} が届きました。ここまでの会話は v{1} についてです", key.split("/")[1], was || aiFor.split("/")[1]) });
    p.dataset.was = was || aiFor.split("/")[1];
    if (was) last.replaceWith(p); else log.append(p);
    log.scrollTop = log.scrollHeight;
  }
  aiFor = key; aiHist = [];
}
// For the styles: where the viewer's header ends (the panel stays below it) and how tall the panel is (a video ends above it)
const panelVars = () => {
  const s = document.documentElement.style;
  s.setProperty("--vhb", $("#vh").getBoundingClientRect().bottom + "px");
  s.setProperty("--aih", $("#ai").offsetHeight + "px");
};
const panelRO = new ResizeObserver(panelVars);
panelRO.observe($("#vh"));
panelRO.observe($("#ai"));
addEventListener("resize", panelVars);
// Fold to the title bar and back; the answer keeps coming meanwhile
function aiFold(min) {
  $("#ai").classList.toggle("min", min);
  $("#ai-min").setAttribute("aria-expanded", String(!min));
  $("#ai-min").setAttribute("aria-label", t(min ? "ひらく" : "たたむ"));
  if (!min) { $("#ai-st").textContent = aiCtl ? t("答えています…") : ""; $("#ai-log").scrollTop = $("#ai-log").scrollHeight; }
}
// One panel, two uses: asking (ask) and comments (cm). Switching keeps an answer coming.
function openPanel(mode) {
  if ($("#ai").open && $("#ai").dataset.mode === mode && !$("#ai").classList.contains("min")) return aiFold(true);
  $("#ai").dataset.mode = mode;
  $("#ai-t").textContent = t(mode === "cm" ? "コメント" : "AI に聞く");
  if (mode === "cm") { renderCm(); cmAgents(); cmReadDelivery(); }
  aiLong();
  aiFold(false);
  if (!$("#ai").open) $("#ai").show();
  aiPlace();
  if (!matchMedia("(pointer: coarse)").matches) $(mode === "cm" ? "#cm-q" : "#ai-q").focus(); // no keyboard popping up on a phone
}
$("#ask").addEventListener("click", () => openPanel("ask"));
$("#cmt").addEventListener("click", () => openPanel("cm"));
$("#ai-min").addEventListener("click", () => aiFold(!$("#ai").classList.contains("min")));
$("#ai-h").addEventListener("click", () => aiFold(!$("#ai").classList.contains("min")));
$("#ai-x").addEventListener("click", () => $("#ai").close());
$("#ai").addEventListener("keydown", e => { if (e.key === "Escape" && $("#ai").open && !e.isComposing && e.keyCode !== 229) { e.preventDefault(); $("#ai").close(); } }); // not modal: no Esc by itself
$("#ai").addEventListener("close", () => aiCtl?.abort()); // closing stops the answer (and the claude behind it)
async function aiAsk() {
  if (aiCtl) return aiCtl.abort(); // the button says 止める while answering
  const q = $("#ai-q").value.trim(), key = aiFor, at = videoAt();
  if (!q || !key || aiLong()) return;
  const [id, v] = key.split("/");
  const ans = el("p", { className: "a" }); // added to as it comes, not set again: #ai-log is read aloud, from the start each time otherwise
  $("#ai-log").append(el("p", { className: "q" }, ...(at === null ? [] : [el("span", { className: "at", textContent: mmss(at) })]), q), ans);
  // Kept in this browser till a word of the answer comes: the page gone, or on another artifact, before that, it is
  // there again; written over by the next question meanwhile
  draft(idOf(key), "#ai-q", q);
  const waits = aiWaits = { id, q };
  $("#ai-q").value = ""; aiLong();
  const log = $("#ai-log"), down = () => { log.scrollTop = log.scrollHeight; };
  down();
  // The server takes 10 earlier turns, 40 KB (and a 64 KB body): keep under both, counting them as sent
  const hist = aiHist.slice(-10), bytes = h => new TextEncoder().encode(JSON.stringify(h)).length;
  while (hist.length && bytes(hist) > 40000) hist.shift();
  const ctl = aiCtl = new AbortController();
  $("#ai-go").textContent = t("止める");
  $("#ai-st").textContent = t("答えています…");
  let text = "", err = "", finished = false, came = false;
  try {
    const r = await fetch(`/api/artifacts/${encodeURIComponent(id)}/versions/${v}/ask`, { method: "POST", signal: ctl.signal,
      headers: { "Content-Type": "application/json" }, body: JSON.stringify({ question: q, history: hist, ...(at === null ? {} : { at }) }) });
    came = true;
    if (!r.ok) err = await whyNot(r);
    else {
      const rd = r.body.pipeThrough(new TextDecoderStream()).getReader();
      read: for (let buf = ""; ;) {
        const { value, done } = await rd.read();
        if (done) break;
        buf += value;
        for (let i; (i = buf.indexOf("\n")) >= 0; buf = buf.slice(i + 1)) {
          let ev;
          try { ev = JSON.parse(buf.slice(0, i)); } catch { err = t("答えを読めませんでした"); ctl.abort(); break read; } // not the server's line
          if (ev.t && !text) {
            if (drafted(id, "#ai-q") === q) draft(id, "#ai-q", "");
            if (aiWaits === waits) aiWaits = null;
          }
          if (ev.t) { const at = log.scrollTop + log.clientHeight > log.scrollHeight - 40; text += ev.t; ans.append(ev.t); if (at) down(); }
          if (ev.error) err = ev.error;
          if (ev.done) finished = true;
        }
      }
    }
  } catch (e) {
    err = t(e.name === "AbortError" ? "止めました" : came ? "途中で切れました" : "送れませんでした。Tailscale の接続を確認してください。");
  }
  if (aiWaits === waits) aiWaits = null;
  if (!err && !finished) err = t("途中で切れました");
  if (!err && !text) err = t("答えがありませんでした");
  if (aiCtl === ctl) {
    aiCtl = null;
    $("#ai-go").textContent = t("送る");
    $("#ai-st").textContent = $("#ai").classList.contains("min") ? t(err ? "答えられませんでした" : "答えました") : "";
  }
  if (err && !text) { // nothing came: no retyping, here or when its artifact is opened again
    if (!drafted(id, "#ai-q")) draft(id, "#ai-q", q);
    if (idOf(aiFor) === id && !$("#ai-q").value) { $("#ai-q").value = q; aiLong(); }
  }
  if (err) ans.append(el("span", { className: "err", textContent: err }));
  else if (aiFor === key) aiHist.push({ q: at === null ? q : t("（{0} の場面）", mmss(at)) + q, a: text });
  down();
}
$("#ai-go").addEventListener("click", aiAsk);
$("#ai-q").addEventListener("keydown", e => { if (enter(e) && !e.shiftKey) { e.preventDefault(); if (!aiCtl) aiAsk(); } }); // Enter never stops it
