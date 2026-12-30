// ==== Upload: new artifacts and versions (ask() here is the upload dialog, not AI に聞く) ====
// Manual upload: "+" (on iPhone: files, photos) or a drop anywhere (Mac; folders too). The server checks names and paths.
// The target of a new version is fixed when the dialog opens (keys can't change it meanwhile).
// upSent: one sent with no answer heard (or the server's error), sent again as it was (its Idempotency-Key, its body)
// when nothing chosen is changed: the server makes it once
let upFiles = [], upTarget = null, upPut = false, xhr = null, upSent = null;
let upBack = null; // where closing the dialog without adding goes back to: the text pasted, still there
// Enter that isn't the IME confirming a conversion (Safari sends that one after compositionend, as keyCode 229)
const enter = e => e.key === "Enter" && !e.isComposing && e.keyCode !== 229;
// Tags as chips: Enter (or typing , 、) adds what was typed, × or Backspace in the empty field takes one off.
// Known tags are offered as buttons under the field (iOS Safari shows no datalist), narrowed by what is typed.
// Names of every place (a server not run again yet: of the place shown). An artifact's own that no other has isn't one to
// be taken as: its case can be changed
const everyName = (k, own = []) => (facets?.["all_" + k] || facets?.[k] || []).filter(x => x.n !== 1 || !own.includes(x.name)).map(x => x.name);
const hereFirst = (k, names) => { // the place shown's before the others': only a few are offered
  const here = new Set((facets?.[k] || []).map(x => x.name.toLowerCase())), at = x => here.has(x.toLowerCase());
  return names.sort((a, b) => at(b) - at(a));
};
function tagBox(input) {
  let tags = [], own = [];
  const known = () => everyName("tags", own); // most used first; as they are now, not as the dialog opened (the list may not have been read)
  const sug = el("div", { className: "tagsug" });
  input.parentElement.after(sug);
  const hint = () => {
    const q = input.value.trim().toLowerCase();
    sug.replaceChildren(...hereFirst("tags", known().sort()).filter(t => !tags.includes(t) && t.toLowerCase().includes(q)).slice(0, 12).map(t =>
      el("button", { type: "button", textContent: "+ #" + t, onclick: () => { input.value = ""; tags.push(t); draw(); input.focus(); } })));
  };
  const draw = () => {
    for (const b of input.parentElement.querySelectorAll("button")) b.remove();
    input.before(...tags.map(tag => {
      const b = el("button", { type: "button", onclick: () => { tags = tags.filter(x => x !== tag); draw(); input.focus(); } }, el("span", { textContent: "#" + tag }), el("b", { textContent: "×" }));
      b.setAttribute("aria-label", t("#{0} を外す", tag));
      return b;
    }));
    hint();
  };
  const withTyped = () => {
    const out = [...tags];
    for (const s of input.value.split(/[,、]/).map(s => s.trim()).filter(Boolean)) {
      const is = x => x.toLowerCase() === s.toLowerCase(), names = known(), tag = names.includes(s) ? s : names.find(is) ?? s; // one there already in another case: that one
      if (!out.some(is)) out.push(tag);
    }
    return out;
  };
  const commit = () => {
    tags = withTyped();
    input.value = "";
    draw();
  };
  input.addEventListener("keydown", e => {
    if (enter(e)) { e.preventDefault(); commit(); }
    else if (e.key === "Backspace" && !input.value && tags.length) { tags.pop(); draw(); }
  });
  const typed = e => { if (/[,、]/.test(input.value) && !e.isComposing) commit(); else hint(); }; // not in a word still being converted
  for (const k of ["input", "compositionend"]) input.addEventListener(k, typed);
  input.parentElement.addEventListener("click", e => { if (e.target === input.parentElement) input.focus(); });
  return {
    set(list, its = list) { tags = [...list]; own = [...its]; input.value = ""; draw(); }, // its: those the artifact has
    get() { commit(); return tags; }, // what is still typed counts too
    peek: withTyped, // the same, the field let be (a word still being written)
  };
}
const upTags = tagBox($("#up-tags")), edTags = tagBox($("#ed-tags"));
// Project: one name, typed or picked from the existing ones (buttons, as for tags). Empty: none.
function projBox(input) {
  const sug = el("div", { className: "tagsug" });
  input.parentElement.after(sug);
  const hint = () => {
    const q = input.value.trim().toLowerCase();
    const names = hereFirst("projects", everyName("projects"));
    // Narrowed while typing; a name already chosen offers the others
    const exact = names.some(p => p.toLowerCase() === q);
    sug.replaceChildren(...names.filter(p => p.toLowerCase() !== q && (exact || p.toLowerCase().includes(q))).slice(0, 12)
      .map(p => el("button", { type: "button", textContent: p, onclick: () => { input.value = p; hint(); } })));
  };
  input.addEventListener("input", hint);
  return v => { input.value = v; hint(); };
}
const upProj = projBox($("#up-proj")), edProj = projBox($("#ed-proj"));
// The server refuses any path part starting with "." (.git/, .DS_Store): leave those out rather than fail
const visible = x => !x.name.split("/").some(s => s.startsWith("."));
// Same names (photos are often all image.jpg) would fail the upload: number them, case-insensitively like the server
function unique(list) {
  const seen = new Set();
  return list.map(({ file, name }) => {
    let n = name;
    for (let i = 2; seen.has(n.toLowerCase()); i++) n = name.replace(/(\.[^./]*)?$/, m => `-${i}${m}`);
    seen.add(n.toLowerCase());
    return { file, name: n };
  });
}
const fileOf = e => new Promise((ok, ng) => e.file(ok, ng));
async function walk(entry, dir, out) {
  if (entry.isFile) return out.push({ file: await fileOf(entry), name: dir + entry.name });
  const r = entry.createReader();
  // readEntries gives at most 100 at a time (Chrome): read until it gives none
  for (let batch; (batch = await new Promise((ok, ng) => r.readEntries(ok, ng))).length;)
    for (const e of batch) await walk(e, dir + entry.name + "/", out);
}
async function dropped(dt) {
  // Entries must be taken now: the DataTransfer is emptied after the first await
  const entries = [...dt.items].filter(i => i.kind === "file").map(i => i.webkitGetAsEntry?.());
  const plain = [...dt.files].map(f => ({ file: f, name: f.name }));
  if (!entries.length || entries.some(e => !e)) return { list: plain, title: "" };
  const out = [];
  for (const e of entries) await walk(e, "", out);
  // One folder: its contents are the artifact (its index.html at the top, so it is the entry)
  const one = entries.length === 1 && entries[0].isDirectory ? entries[0].name : "";
  return { list: one ? out.map(x => ({ file: x.file, name: x.name.slice(one.length + 1) })) : out, title: one };
}
// A photo without where it was taken (GPS: a share link would hand it on), as the app sends it; anything else as it
// is. Its bytes are blanked where they are, in its Exif (JPEG, HEIC, WebP) and its XMP, the rest untouched.
// ponytail: not a PNG's Exif (its checksum), nor a video's
const isPhoto = f => /^image\/(jpeg|hei[cf]|webp)$/.test(f.type) || /\.(jpe?g|hei[cf]|webp)$/i.test(f.name || "");
async function withoutPlace(f) {
  const b = new Uint8Array(await f.arrayBuffer()), d = new DataView(b.buffer), s = new TextDecoder("latin1").decode(b); // a character a byte
  let lo = b.length, hi = 0; // what is blanked is between: only that is kept in memory
  const blank = (from, to, by) => { b.fill(by, from, to); lo = Math.min(lo, from); hi = Math.max(hi, to); };
  for (const m of s.matchAll(/(?:Exif\0\0|EXIF[^]{4}|\0{4})(?=II\*\0|MM\0\*)/g)) try {
    const t = m.index + m[0].length, le = s[t] === "I", at = t + d.getUint32(t + 4, le); // TIFF: its first directory
    for (let i = 0; i < d.getUint16(at, le); i++) {
      if (d.getUint16(at + 2 + i * 12, le) !== 0x8825) continue; // the GPS one's place
      const g = t + d.getUint32(at + 10 + i * 12, le), n = d.getUint16(g, le);
      if (!n || n > 64 || d.getUint16(g + 2, le) > 31) continue; // not that directory (a broken file's): its tags are 0 to 31
      for (let x = g + 2; x < g + 2 + n * 12; x += 12) { // values longer than 4 bytes are elsewhere
        const len = ([, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8][d.getUint16(x + 2, le)] || 1) * d.getUint32(x + 4, le), v = t + d.getUint32(x + 8, le);
        if (len > 4 && len < 4096) blank(v, v + len, 0);
      }
      blank(g, g + 2 + n * 12, 0); // no entries
    }
  } catch (e) { if (!(e instanceof RangeError)) throw e; } // not a directory after all: past its end
  for (const m of s.matchAll(/(?:exif:GPS|drone-dji:Gps)\w+(?:=(["'])([^"'<]{0,256})\1|>([^<]{0,256})<)/g)) {
    const v = m[2] ?? m[3], at = m.index + m[0].length - 1 - v.length;
    if (v.trim()) blank(at, at + v.length, 32);
  }
  return hi ? new File([f.slice(0, lo), b.slice(lo, hi), f.slice(hi)], f.name, { type: f.type, lastModified: f.lastModified }) : f;
}
let upWas = ""; const upNow = () => JSON.stringify([$("#up-title").value, upTags.get(), $("#up-proj").value]); // as the dialog opened, and now
// What is typed there, kept in this browser till it is added or thrown away: for the same files picked again (by name and
// size), as the files themselves can't be kept
let upOfFiles = "", upSeen = "";
const upPeek = () => JSON.stringify([$("#up-title").value, upTags.peek(), $("#up-proj").value]);
function upKeep() {
  if (upPeek() === upSeen) return;
  upSeen = upPeek();
  draft("up", "", upSeen === upWas ? "" : JSON.stringify([upOfFiles, ...JSON.parse(upSeen)]));
  if (drafts.has("up")) $("#up-err").textContent = unkeptWords();
}
for (const ev of ["input", "click", "keydown", "compositionend"]) $("#up-meta").addEventListener(ev, upKeep); // a tag taken off, or one there picked, is a click
function upAgain() {
  const [of, title, tags, project] = JSON.parse(drafted("up", "") || "[]");
  if (of !== upOfFiles) return;
  $("#up-title").value = title;
  upTags.set(tags);
  upProj(project);
  upSeen = upPeek();
}
let upReading = false; // photos being read: sent once they are
// A new version of a, sent only if none newer came than what the screen was up to (base: 完了's, viewOf's upTo)
const upOf = a => ({ id: a.id, title: a.title, base: viewNow(a).upTo });
// forV: the artifact the viewer's 新しい版 was for (the new version is then the choice made); null: from the list's "+",
// the artifact then open as it was at the tap (addAt); left out (a drop): as it is now
function ask(list, title, forV) {
  const n = list.length;
  list = unique(list.filter(visible));
  if (!list.length) bdDropAt = null; // no dialog: a later + isn't a drop on the board
  if (!list.length) return void (n && alert(t("追加できるファイルがありません（. で始まる名前は送りません）"))); // else nothing at all would happen
  upFiles = list; upBack = null; upSent = null;
  upTarget = forV || (cur && parseHash().id === cur.id ? forV === null && addAt?.id === cur.id ? addAt : upOf(cur) : null);
  $("#up-title").value = title || (list.length === 1 ? list[0].name.replace(/\.[^.]*$/, "") : "");
  upTags.set([]);
  upProj(proj === NONE ? "" : proj);
  upSeen = upWas = upNow();
  upOfFiles = JSON.stringify(list.map(x => [x.name, x.file.size]));
  upAgain();
  $("#up-files").textContent = list.length === 1 ? list[0].name : t("{0} 個のファイル：", list.length) + list.slice(0, 3).map(x => x.name).join(t("、")) + (list.length > 3 ? t(" ほか") : "");
  $("#up-mode").hidden = !upTarget;
  $("#up-meta").inert = $("#up-mode").inert = false;
  // A board replaced too: said so (a drop on a board that isn't all pictures comes here)
  const board = !!upTarget && cur?.id === upTarget.id && kind(cur.versions?.find(v => v.version === cur.version)?.entry || "") === "ボード";
  if (upTarget) $("#up-old-t").textContent = t(board ? "「{0}」の新しい版（ボードもほかのファイルも入れ替わる。今の版は版の一覧に残る）" : "「{0}」の新しい版（ファイルは全部入れ替わる）", upTarget.title);
  upPut = !forV && !title && !!upTarget && bdCanPut(list, upTarget.id); // files dropped on the board being edited (a folder: its title)
  $("#up-put-l").hidden = !upPut;
  $(forV ? "#up-old" : "#up-new").checked = true;
  $("#up-meta").hidden = !!forV;
  $("#up-err").textContent = "";
  $("#up-bar").hidden = true;
  const photos = list.filter(x => isPhoto(x.file));
  $("#up-go").disabled = upReading = !!photos.length;
  if (photos.length) (async () => {
    for (const x of photos) try { x.file = await withoutPlace(x.file); } catch { /* can't be read: the upload says so */ }
    if (upFiles === list) $("#up-go").disabled = upReading = false;
  })();
  $("#up").showModal();
}
// A new version keeps its title and tags (the server keeps them when these are empty)
for (const r of ["#up-new", "#up-old", "#up-put"]) $(r).addEventListener("change", () => { $("#up-meta").hidden = !$("#up-new").checked; });
function send() {
  if (xhr || upReading || !upFiles.length) return;
  const putting = upPut && $("#up-put").checked, art = upTarget?.id, old = upTarget && $("#up-old").checked;
  const sig = JSON.stringify([putting, old, $("#up-title").value.trim(), upTags.get(), $("#up-proj").value.trim()]), again = upSent?.sig === sig && upSent;
  if (putting && !again && !bdCanPut(upFiles, art)) return void ($("#up-err").textContent = t("このボードにはもう置けません（新しい版が出たか、編集できない状態です）"));
  const key = again ? again.key : bdNewID(), p = again ? again.p : putting && bdPutForm(upFiles), fd = again ? again.fd : p ? p.fd : new FormData(); // put: the board, its draft and the files
  upSent = null;
  if (!again && !p) {
    if (old) { fd.append("id", upTarget.id); fd.append("base_version", String(upTarget.base)); }
    else { fd.append("title", $("#up-title").value.trim()); fd.append("tags", upTags.get().join(",")); fd.append("project", $("#up-proj").value.trim()); }
    for (const { file, name } of upFiles) fd.append("file", file, name);
  }
  // XHR, not fetch: only it reports upload progress (iPhone videos are large)
  const x = xhr = new XMLHttpRequest();
  x.open("POST", "/api/artifacts");
  x.setRequestHeader("Idempotency-Key", key);
  x.upload.onload = () => { x.sent = true; }; // all sent: the server may have saved it, closed or not
  x.upload.onprogress = e => { if (e.lengthComputable) { $("#up-bar").hidden = false; $("#up-bar").value = e.loaded / e.total; } };
  const failed = (why, unknown) => { xhr = null; if (unknown) upSent = { sig, key, fd, p }; $("#up-err").textContent = why; $("#up-go").disabled = $("#up-meta").inert = $("#up-mode").inert = false; $("#up-bar").hidden = true; };
  x.onload = () => {
    const ok = x.status >= 200 && x.status < 300, why = !ok && (p && x.status === 409 ? t("ほかの版が先に保存されたので、置いていません。最新の版でもう一度置いてください。")
      : old && x.status === 409 ? t("最新の版が変わったので、追加していません。もう一度「追加」を押すと、最新の版の次に追加します。") : t("追加できませんでした：") + errWords(x.responseText, x.status));
    if (x.closed) return void (ok && bdPutUnchanged(art, p) ? bdPutDone(art, JSON.parse(x.responseText), p) : (fetchOne(art), why && alert(why))); // refused once closed: said
    if (p && x.status === 409) fetchOne(art);
    if (!p && old && x.status === 409) { // told of it: the next goes after the one there now
      const to = upTarget;
      fetch("/api/artifacts/" + encodeURIComponent(art)).then(async r => { if (r.ok) to.base = (await r.json()).artifact.version; }).catch(() => {});
      fetchOne(art);
    }
    if (!ok) return failed(why, x.status >= 500 || x.status === 408); // 408: its body cut short on the way, not answered
    xhr = null;
    if (upBack === paste) paDone();
    if (!upBack?.keep) upBack = null; // keep: a text not added with it
    $("#up").close();
    const j = JSON.parse(x.responseText), m = j.artifact;
    if (p) return bdPutDone(art, j, p);
    if (old) upTarget.base = j.version; // the menu it came from may add another (a text not added with it): after this one
    location.hash = m.id;
    put(m);
    follow(m);
    load();
  };
  const files = upFiles.map(x => x.file);
  x.onerror = () => {
    if (x.closed) return fetchOne(art);
    failed(t("送れませんでした。Tailscale の接続を確認してください。"), true);
    lostFile(files).then(name => { if (name && !xhr && upSent?.key === key) { upSent = null; $("#up-err").textContent = lostWords(name); } }); // never sent whole
  };
  $("#up-go").disabled = $("#up-meta").inert = $("#up-mode").inert = true; // as it was sent
  $("#up-err").textContent = "";
  x.send(fd);
}
$("#up-go").addEventListener("click", send);
// One under way stops only if the owner says so (the server may have most of it, or all): やめる, Esc, or the page
// closed. Not sent yet: asked with something typed, or several files picked
const upLeave = () => {
  const lost = xhr ? xhr.sent ? t("もう送り終えています。閉じても、追加されることがあります。閉じますか？") : t("送っている途中です。やめますか？")
    : (upFiles.length > 1 || upNow() !== upWas) && t("入力したものを捨てますか？");
  if (!lost || confirm(lost)) $("#up").close();
};
$("#up-no").addEventListener("click", upLeave);
onEsc($("#up"), upLeave);
addEventListener("beforeunload", e => { if (xhr) { e.preventDefault(); e.returnValue = ""; } });
for (const i of ["#up-title", "#up-proj"]) $(i).addEventListener("keydown", e => { if (enter(e)) { e.preventDefault(); send(); } });
// Esc, やめる and closing all end here: an upload under way stops (the server drops what it got)
$("#up").addEventListener("close", () => {
  if ($("#up").open) return; // opened again already
  if (upSeen !== upWas) draft("up", "", ""); // nothing typed for these files: another's is let be
  if (xhr?.sent && upPut && $("#up-put").checked) xhr.closed = true; // a put closed after it was sent: its answer still taken (maybe saved)
  else xhr?.abort(); xhr = null; upFiles = []; bdDropAt = null;
  upBack?.(); upBack = null;
});
// "+": a file, or text copied from Claude or ChatGPT (an HTML page, an SVG, notes), pasted. No file app in between.
// The viewer's 新しい版: the same menu, for the artifact open when it was tapped (on a phone "+" is in the list).
let addFor = null, addAt = null; // addAt: the one open as "+" was tapped
const addMenu = a => {
  addFor = a && upOf(a);
  addAt = !a && cur && upOf(cur);
  $("#addm-h").textContent = addFor ? t("「{0}」の新しい版", addFor.title) : t("追加");
  $("#addm-board").hidden = $("#addm-ink").hidden = !!addFor; // an empty board in place of one's files: not a version of it
  $("#addm").showModal();
};
$("#add").addEventListener("click", () => addMenu(null));
$("#addv").addEventListener("click", () => addMenu(cur));
$("#addm-no").addEventListener("click", () => $("#addm").close());
