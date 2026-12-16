// ==== Start ====
// ?embed: the viewer alone, no list, no header (the app's web view, under its own: a whiteboard drawn on as here)
if (new URLSearchParams(location.search).has("embed")) document.body.classList.add("embed");
load();
aiStatus();
