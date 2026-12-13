// The add dialog (07-upload.js ask) with a stand-in DOM: it opens with nothing open, and says when a version replaces a board.
const assert = require('assert'), fs = require('fs'), vm = require('vm');
const els = {};
// Any element: what is set reads back, anything else is another such element (callable, so a method call works)
const node = () => { const o = function () { return node(); }; o.showModal = () => { o.shown = true; };
  return new Proxy(o, { get: (t, k) => k in t ? t[k] : k === Symbol.toPrimitive ? () => '' : (t[k] = node()) }); };
const $ = s => els[s] ||= node();
const ctx = vm.createContext({ console, $, el: node, t: (s, ...a) => s.replace(/\{(\d+)\}/g, (_, n) => a[+n]), addEventListener() {},
  location: { hash: '' }, proj: '', facets: null, NONE: '\u0000', alert: m => { throw Error('alert: ' + m); } });
const kind = fs.readFileSync('ui/js/01-shared.js', 'utf8').match(/^const kind = .*$/m)[0];
vm.runInContext(kind + ';var cur = null; function parseHash() { return { id: location.hash.slice(1).split("/")[0] }; }', ctx);
vm.runInContext(fs.readFileSync('ui/js/07-upload.js', 'utf8') + ';globalThis.ask = ask;', ctx);
const ask = (cur, hash) => { ctx.cur = cur; ctx.location.hash = hash; els['#up'] = node(); ctx.ask([{ file: {}, name: 'a.pdf' }], ''); return els['#up'].shown; };

assert.equal(ask(null, ''), true, 'nothing open: the dialog opens');
assert.equal(els['#up-mode'].hidden, true, 'as a new artifact only');
assert.equal(ask({ id: 'b', title: 'B', version: 2, versions: [{ version: 2, entry: 'b.canvas' }] }, '#b'), true);
assert.match(els['#up-old-t'].textContent, /ボードもほかのファイルも入れ替わる/, 'a board: said it is replaced');
assert.equal(ask({ id: 'p', title: 'P', version: 1, versions: [{ version: 1, entry: 'index.html' }] }, '#p'), true);
assert.match(els['#up-old-t'].textContent, /ファイルは全部入れ替わる/, 'another kind: as before');
console.log('Add dialog: opens with nothing open, a board said to be replaced passed.');
