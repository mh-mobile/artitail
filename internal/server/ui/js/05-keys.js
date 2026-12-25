// ==== Keys, sidebar, refresh ====
// Esc lets the tags picked go, when it has nothing else to close or let go: not a dialog, a menu, 全画面 or the AI
// panel (defaultPrevented), a word being converted, nor a board's node (line)
addEventListener("keydown", e => { if (e.key === "Escape" && !e.defaultPrevented && !e.isComposing && e.keyCode !== 229 && picked.size && !$("#q").value && !$("dialog[open]:modal, :popover-open") && !(bd?.box.isConnected && (bd.rewire || bd.sel || bd.many.size || bd.lasso || bd.joining || bd.line != null || bd.cutting) && !/^(INPUT|SELECT|TEXTAREA)$/.test(document.activeElement?.tagName))) clearTags(); });
for (const k of ["input", "compositionend"]) $("#q").addEventListener(k, typed);
// Enter takes the top suggestion (a tag, or with "@" a device).
$("#q").addEventListener("keydown", e => { if (enter(e) && sugs.length) { e.preventDefault(); pickSug(sugs[0]); } });
$("#back").addEventListener("click", () => { location.hash = ""; });

// Sidebar collapse (two-pane only). Remembered per device; storage may be unavailable, which is fine.
function setCollapsed(on) {
  document.body.classList.toggle("collapsed", on);
  $("#side").setAttribute("aria-label", t(on ? "サイドバーを表示" : "サイドバーを隠す"));
  $("#side").setAttribute("aria-expanded", String(!on));
  try { localStorage.setItem("artitail.collapsed", on ? "1" : ""); } catch {}
}
try { setCollapsed(localStorage.getItem("artitail.collapsed") === "1"); } catch { setCollapsed(false); }
$("#side").addEventListener("click", () => setCollapsed(!document.body.classList.contains("collapsed")));
addEventListener("keydown", e => { if ((e.metaKey || e.ctrlKey) && e.key === "\\") { e.preventDefault(); setCollapsed(!document.body.classList.contains("collapsed")); } });
for (const b of ["#reload", "#vreload"]) $(b).addEventListener("click", async () => {
  const id = parseHash().id;
  shown = ""; // the viewer is built again: a file that didn't come (503) comes now
  $(b).classList.add("spin");
  try { await Promise.all([load(), id && fetchOne(id)]); } finally { $(b).classList.remove("spin"); }
});
// Standalone PWAs have no reload button; refresh whenever the app comes back to the foreground.
document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") load(); });
// A version published (here, on a phone, by an agent) shows at once: while the page is seen, the server says so
// (/api/events, a signal with nothing in it) and the list and the one open are read again
let events = null, eventsWait = 0;
function listen() { // the owner's (aiStatus() calls it once it knows)
  if (document.visibilityState !== "visible" || !aiSt?.owner) { events?.close(); events = null; return; }
  if (events && events.readyState !== EventSource.CLOSED) return; // refused (503), EventSource gives up: open another
  events = new EventSource("/api/events");
  // Opened, it says so at once (what came while none listened), and it is opened anew every 5 min (events.go): then
  // the list is read again only if its first row or counts aren't those shown
  let opened = false;
  events.onopen = () => { opened = true; };
  events.onmessage = () => { clearTimeout(eventsWait); eventsWait = setTimeout(opened ? (opened = false, listChanged) : load, 300); };
}
async function listChanged() {
  const r = await fetch(listURL("", 1)).catch(() => null), j = r?.ok && await r.json().catch(() => null);
  const at = (rows, n, f) => JSON.stringify([rows[0]?.id, rows[0]?.version, rows[0]?.updated, n, f]);
  if (j) newVersion(j.version);
  if (!j || !loaded || at(j.artifacts, j.total, j.facets) !== at(all, total, facets)) load();
}
listen();
document.addEventListener("visibilitychange", listen);
// And now and then without it (one small GET), as before it was there
setInterval(() => { if (document.visibilityState === "visible") listTimes(); if (aiSt === false) aiStatus(); else listen(); const id = parseHash().id; if (id && id !== gone && document.visibilityState === "visible") fetchOne(id); }, 30000);
addEventListener("hashchange", () => { offline("one"); show(); }); // what couldn't be read is another now
addEventListener("focus", () => { seenAt.said = ""; if (cur?.unread) show(); }); // looked at again: read (markSeen)
// e 完了 (or back) / u 未読に戻す (あとで), on the one open, as the owner: then the next in the list (or none), so it
// isn't read again. False: not now
function doneKey(key) {
  if (cur?.id !== parseHash().id || !aiSt?.owner) return false;
  const a = cur, i = items.findIndex(x => x.id === a.id), on = key === "u" || !a.done, seen = viewNow(a).upTo; // before the address moves
  if (on) location.hash = (i < 0 ? null : items[i + 1] ?? items[i - 1])?.id ?? "";
  key === "e" ? setDoneOf(a, seen) : markUnread(a);
  return true;
}
$("#unr").addEventListener("click", () => { $("#morem").hidePopover(); doneKey("u"); });
// ⌥E / ⌥U typed in the page shown (keys.js). Its own scripts could send this too: not from a bot's page, which
// mustn't hide itself (the server keeps done the owner's), and only just after a key or a click (in it or here).
// ponytail: a page the owner pressed something in may send it then; a nonce per frame if that ever matters
addEventListener("message", e => {
  const k = e.data?.artitailKey, f = $("#body iframe");
  if (e.data?.artitailTyped && e.source && e.source === f?.contentWindow) f.held = true; // written in: not replaced under its writer (viewUsed)
  if ((k === "e" || k === "u") && e.source && e.source === $("#body iframe")?.contentWindow && !cur?.versions.some(v => v.bot)
    && navigator.userActivation?.isActive && !$("dialog[open]:modal")) doneKey(k);
});
// ↑/↓ or j/k move through the list (not while typing).
addEventListener("keydown", e => {
  if (document.body.classList.contains("embed")) return; // the app's: one artifact, its own list and buttons
  if (e.metaKey || e.ctrlKey || $("dialog[open]:modal") || /^(INPUT|SELECT|TEXTAREA)$/.test(document.activeElement?.tagName)
    || /^(VIDEO|AUDIO)$/.test(document.activeElement?.tagName) && !e.altKey) return; // a player's own keys, but ⌥E / ⌥U
  // e 完了 / u 未読に戻す (あとで), on the one open, as the owner: then the next in the list (or none), so it isn't read again.
  // ⌥ too, which Vimium leaves alone (it takes u): by the key's place, ⌥ on a Mac types ´ ¨
  const typed = e.key.length === 1 ? e.key.toLowerCase() : e.key; // with Caps Lock, too
  const key = e.altKey ? { KeyE: "e", KeyU: "u" }[e.code] : typed;
  if ((key === "e" || key === "u") && !e.repeat && doneKey(key)) return e.preventDefault();
  if (e.altKey) return;
  const d = { ArrowDown: 1, j: 1, ArrowUp: -1, k: -1 }[typed];
  if (!d || !items.length || e.key.startsWith("Arrow") && (bd?.box.isConnected && (bd.sel || bd.many.size) || document.activeElement?.matches(".script"))) return; // the arrows move a board's nodes, and scroll a sound's script
  e.preventDefault();
  const i = items.findIndex(x => x.id === parseHash().id);
  const next = items[Math.min(items.length - 1, Math.max(0, i < 0 ? 0 : i + d))];
  location.hash = next.id;
  document.querySelector(`#items a[href="#${next.id}"]`)?.closest("li").scrollIntoView({ block: "nearest" });
});
// The artifact open, whole. show() runs on every keystroke in the search: one request at a time.
let fetching = "", fetchSeq = 0, fetchAgain = false;
async function fetchOne(id) {
  if (fetching === id) { fetchAgain = true; return; } // after this read: what it brings may be older
  fetching = id; fetchAgain = false;
  const seen = puts, seq = ++fetchSeq;
  const r = await fetch("/api/artifacts/" + encodeURIComponent(id)).catch(() => null);
  const j = r?.ok ? await r.json().catch(() => null) : null, m = j?.artifact;
  if (fetching === id) fetching = "";
  if (fetchAgain && fetching === "") { fetchAgain = false; setTimeout(() => parseHash().id === id && fetchOne(id)); } // after this one is shown
  // A read started later answers for it (A → B → A: the first A's answer may come last, and be older)
  if (seq !== fetchSeq || parseHash().id !== id) return;
  if (r?.status === 404) { offline("one"); gone = id; cur = null; show(); return; } // deleted elsewhere
  // The viewer still says 読み込み中: say why. Retried every 5 s only with no answer: the list would read fine, and ask for
  // this again each time
  if (!m) {
    if (!r || r.ok) return offline("list", unreached()); // cut off, too
    const why = t("この成果物を読み込めませんでした：") + await whyNot(r);
    if (seq === fetchSeq && parseHash().id === id) offline("one", why);
    return;
  }
  offline("one");
  if (gone === id) gone = ""; // back (a backup read in): refreshed again
  if (seen !== puts && cur?.id === id) return; // a write's answer came meanwhile: newer than this
  m.unread = !!readHere({ id, version: m.version, unread: j.unread }).unread; // the owner's alone: the server says it to them only
  const i = all.findIndex(x => x.id === id), row = brief(m), was = all[i] ?? (cur?.id === id ? cur : null);
  cur = m; rel = { id, rows: j.related || [] };
  if (i >= 0 && JSON.stringify(all[i]) !== JSON.stringify(row)) { all[i] = row; apply(); } // its row too (a new version)
  else show();
  // Back after a failed read: the list says whether all is well again (and hides it). Read or moved on another device:
  // the places' counts and dot are the list's
  if (unread.list || was && (!!was.unread !== m.unread || placeOf(was) !== placeOf(m))) load();
}
