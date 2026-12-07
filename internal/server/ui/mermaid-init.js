// Turns ```mermaid blocks of a rendered Markdown page into diagrams.
// Loaded only on pages that have one; strict mode sanitizes labels and disables click handlers.
const nodes = [...document.querySelectorAll("pre > code.language-mermaid")].map(c => {
  const d = document.createElement("div");
  d.className = "mermaid";
  d.textContent = c.textContent;
  c.parentElement.replaceWith(d);
  return d;
});
mermaid.initialize({
  startOnLoad: false,
  securityLevel: "strict",
  theme: matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "default",
});
// Pass the nodes explicitly: run() without a target draws nothing in mermaid 12.
// A broken diagram shows mermaid's error image; the rest of the page is unaffected.
mermaid.run({ nodes, suppressErrors: true });
