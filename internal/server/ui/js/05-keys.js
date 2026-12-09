// ==== Keys, sidebar, refresh ====
addEventListener("keydown", e => { if (e.key === "Escape" && picked.size && !$("#q").value && !$("dialog[open]:modal")) clearTags(); });
$("#q").addEventListener("input", typed);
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
// A version published while the viewer stays open shows up: the open artifact is read again now and then (one small GET)
setInterval(() => { const id = parseHash().id; if (id && id !== gone && document.visibilityState === "visible") fetchOne(id); }, 30000);
// While claude revises it (13-comments.js), sooner: its new version comes in seconds
setInterval(() => { const id = parseHash().id; if (id && cur?.id === id && cur.revise?.running && document.visibilityState === "visible") fetchOne(id); }, 3000);
addEventListener("hashchange", show);
addEventListener("focus", () => { if (cur?.unread) show(); }); // looked at again: read (markSeen)
// ↑/↓ or j/k move through the list (not while typing).
addEventListener("keydown", e => {
  if (e.metaKey || e.ctrlKey || e.altKey || $("dialog[open]:modal") || /^(INPUT|SELECT|TEXTAREA|VIDEO)$/.test(document.activeElement?.tagName)) return;
  const d = { ArrowDown: 1, j: 1, ArrowUp: -1, k: -1 }[e.key];
  if (!d || !items.length) return;
  e.preventDefault();
  const i = items.findIndex(x => x.id === parseHash().id);
  const next = items[Math.min(items.length - 1, Math.max(0, i < 0 ? 0 : i + d))];
  location.hash = next.id;
  document.querySelector(`#items a[href="#${next.id}"]`)?.scrollIntoView({ block: "nearest" });
});
// The artifact open, whole. show() runs on every keystroke in the search: one request at a time.
let fetching = "", fetchSeq = 0;
async function fetchOne(id) {
  if (fetching === id) return;
  fetching = id;
  const seen = puts, seq = ++fetchSeq;
  const r = await fetch("/api/artifacts/" + encodeURIComponent(id)).catch(() => null);
  const j = r?.ok ? await r.json().catch(() => null) : null, m = j?.artifact;
  if (fetching === id) fetching = "";
  // A read started later answers for it (A → B → A: the first A's answer may come last, and be older)
  if (seq !== fetchSeq || parseHash().id !== id) return;
  if (r?.status === 404) { gone = id; cur = null; show(); return; } // deleted elsewhere
  // The viewer still says 読み込み中: say why. Retried only with no answer at all: the list would read fine, hide the
  // banner and ask for this again, every 5 s
  if (!m) { if (r) $("#offline").hidden = false; else offline(true); return; }
  if (gone === id) gone = ""; // back (a backup read in): refreshed again
  if (seen !== puts && cur?.id === id) return; // a write's answer came meanwhile: newer than this
  if (!$("#offline").hidden) load(); // back after a failed read: the list says whether all is well again (and hides it)
  m.unread = !!j.unread && !(seenV.get(id) >= m.version); // the owner's alone: the server says it to them only
  m.revise = j.revise; m.revisable = j.revisable; // the owner's too: how 直してもらう went, and whether it may (13-comments.js)
  cur = m; rel = { id, rows: j.related || [] };
  const i = all.findIndex(x => x.id === id), row = brief(m);
  if (i >= 0 && JSON.stringify(all[i]) !== JSON.stringify(row)) { all[i] = row; apply(); } // its row too (a new version)
  else show();
}
