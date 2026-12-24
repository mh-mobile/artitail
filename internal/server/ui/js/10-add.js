// ==== Add: paste text, pick or drop files ====
$("#addm-paste").addEventListener("click", async () => {
  $("#addm").close();
  $("#pa-text").value = "";
  $("#pa-kind").value = "html";
  paPicked = false;
  paste();
  const at = ++paOpen;
  const [text, by] = await picDB("readonly", s => s.get("paste")) || [];
  if (!text || !$("#pa").open || at !== paOpen) return; // closed, or opened again, meanwhile
  const now = $("#pa-text").value; // pasted meanwhile: after it
  $("#pa-text").value = text + (now && "\n" + now);
  paPicked = !!by;
  $("#pa-kind").value = by || kindOf(unfence($("#pa-text").value));
  paKeep(); // the two as one, or a kind picked meanwhile
});
// What is written there, kept in this browser till it is added or thrown away (the page closed, or dropped by iOS):
// beside the comments' pictures, as a page may be past what localStorage holds, or take the room of the boards' drafts
let paSeq = 0, paOpen = 0;
function paKeep() {
  const text = $("#pa-text").value, by = paPicked ? $("#pa-kind").value : "", seq = ++paSeq;
  picDB("readwrite", s => text.trim() ? s.put([text, by], "paste") : s.delete("paste"))
    .then(kept => { if (seq === paSeq) $("#pa-err").textContent = text.trim() && kept === undefined ? unkeptWords() : ""; });
}
const paDone = () => { $("#pa-text").value = ""; paKeep(); };
function paste() {
  $("#pa-err").textContent = "";
  $("#pa").showModal();
  $("#pa-text").focus();
}
// Left with a text in it: asked first. With none, what is kept is let be (not read yet, or another tab's)
const paLeave = () => {
  const some = $("#pa-text").value.trim();
  if (some && !confirm(t("入力したものを捨てますか？"))) return;
  if (some) paDone();
  $("#pa").close();
};
$("#pa-no").addEventListener("click", paLeave);
onEsc($("#pa"), paLeave);
// An empty board, a new artifact (not a version of the one open), to write on at once
$("#addm-board").addEventListener("click", () => {
  $("#addm").close();
  ask([{ file: new File(['{"edges":[],"nodes":[]}\n'], "board.canvas", { type: "application/json" }), name: "board.canvas" }], t("新しいボード"));
  upTarget = null;
  $("#up-mode").hidden = true;
});
// An empty whiteboard, the same way (編集 then draws on it)
$("#addm-ink").addEventListener("click", () => {
  $("#addm").close();
  ask([{ file: new File(['{"ink":1,"strokes":[]}\n'], "whiteboard.ink", { type: "application/json" }), name: "whiteboard.ink" }], t("新しいホワイトボード"));
  upTarget = null;
  $("#up-mode").hidden = true;
});
// A copied code block may keep its ``` fence; the page is what is inside (fences: each block, from its fence to the
// next). Not Markdown that begins and ends with blocks of its own: inside, the first fence is bare (the first block's
// end), where one in a block copied has its language
const fences = /^```[^]*?^```/gm;
const unfence = t => { const m = (t = t.trim()).match(/^```[\w-]*\n([\s\S]*?)\n```$/), f = m?.[1].match(fences)?.[0]; return m && !/^\W+\n/.test(f ?? "") ? m[1] : t; };
// Tags in Markdown's code blocks are text shown, not the page's. A page's piece may have none of the usual tags: it is
// one if it begins and ends with a tag, with no Markdown heading between. (?=(…))\n: a comment is tried one way only,
// or many take forever. The app has the same (ios Pasted): testdata/pasted.json tests both
const isSVG = /^(<\?xml[^>]*>\s*)?(?:(?=(<!--[^]*?-->\s*|<!doctype svg[^>[]*(?:\[[^\]]*\]\s*)?>\s*))\2)*<svg[\s>]/i;
const isPage = /<!doctype html|<html[\s>]|<body[\s>]|<\/(div|p|script|style)>|^(?![^]*\n#{1,6} )(?:(?=(<!--[^]*?-->\s*))\2)*<[a-z][\w-]*[\s>][^]*>$/i;
const kindOf = t => isSVG.test(t) ? "svg" : isPage.test(t.replace(fences, "").trim()) ? "html" : "md";
// An image (or another file) pasted is added as it is, not as text; text with an image of itself (Excel, Word
// copy both) stays text: lines of it (a file's name, copied in Finder, is one)
$("#pa-text").addEventListener("paste", e => {
  const fs = [...(e.clipboardData?.files || [])];
  if (!fs.length || e.clipboardData.getData("text/plain").includes("\n")) return;
  e.preventDefault();
  $("#pa").close();
  const back = $("#pa-text").value.trim() && Object.assign(() => paste(), { keep: true }); // a text there already: not lost with it, the file added or not
  ask(fs.map(f => ({ file: f, name: f.name || "image." + (f.type.split("/")[1] || "png") })), "", addFor);
  if (back && !$("#up").open) back(); // nothing in it can be added
  else upBack = back || null;
});
// The kind is told by the text, till one is picked by hand
let paPicked = false;
$("#pa-kind").addEventListener("change", () => { paPicked = true; if ($("#pa-text").value.trim()) paKeep(); }); // (none: what is kept isn't read yet)
$("#pa-text").addEventListener("input", () => { if (!paPicked) $("#pa-kind").value = kindOf(unfence($("#pa-text").value)); paKeep(); });
$("#pa-go").addEventListener("click", () => {
  const text = unfence($("#pa-text").value), k = $("#pa-kind").value;
  if (!text) return void ($("#pa-err").textContent = t("何も貼り付けられていません"));
  // Title: the page's <title>, or the first heading of the notes; else the dialog's default from the name
  const title = (k === "html" ? new DOMParser().parseFromString(text, "text/html").title : k === "md" ? text.match(/^#\s+(.+)$/m)?.[1] : new DOMParser().parseFromString(text, "image/svg+xml").querySelector("title")?.textContent)?.trim() || "";
  const [name, type] = { html: ["index.html", "text/html"], svg: ["image.svg", "image/svg+xml"], md: ["note.md", "text/markdown"] }[k];
  $("#pa").close();
  ask([{ file: new File([text], name, { type }), name }], title, addFor);
  upBack = paste;
});
// ファイルを選ぶ is its file input (a label), tapped directly: on the iPhone a script's click() on a hidden input
// opened nothing. The menu closes once files come back.
$("#pick").addEventListener("change", () => {
  const i = $("#pick");
  $("#addm").close();
  const list = [...i.files].map(f => ({ file: f, name: f.name }));
  i.value = ""; // the same file can be picked again
  ask(list, "", addFor);
});
// The overlay shows only for files, and counts enters/leaves so moving over children doesn't make it flicker.
// ponytail: a drag that first enters over the viewer's iframe isn't seen (the iframe gets it); entering over the list works
let drags = 0;
const hasFiles = e => e.dataTransfer?.types.includes("Files");
addEventListener("dragenter", e => { if (!hasFiles(e)) return; e.preventDefault(); if (drags++ === 0) $("#drop").hidden = false; });
addEventListener("dragleave", e => { if (hasFiles(e) && --drags <= 0) { drags = 0; $("#drop").hidden = true; } });
addEventListener("dragover", e => { if (hasFiles(e)) e.preventDefault(); });
addEventListener("drop", async e => {
  if (!hasFiles(e)) return;
  e.preventDefault(); // else the browser opens the file in place of the app
  drags = 0;
  $("#drop").hidden = true;
  if ($("dialog[open]:modal") || bdDrop(e)) return;
  const d = await dropped(e.dataTransfer).catch(() => alert(t("ドロップしたものを読み込めませんでした")));
  if (!d) return void (bdDropAt = null); // unread: a later + isn't a drop on the board
  ask(d.list, d.title);
});

