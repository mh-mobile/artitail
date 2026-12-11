// In an artifact's page shown by the ArtiTail viewer (?keys): ⌥E / ⌥U told to the viewer, which acts on them as on
// its own (05-keys.js): a click in the page gives it the keys. Not while typing: ⌥E types an accent on a Mac.
addEventListener("keydown", e => {
  const t = e.target;
  if (parent === window || !e.altKey || e.metaKey || e.ctrlKey || e.repeat || e.isComposing || e.code !== "KeyE" && e.code !== "KeyU"
    || t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName)) return;
  e.preventDefault();
  parent.postMessage({ artitailKey: e.code === "KeyE" ? "e" : "u" }, "*");
}, true);
