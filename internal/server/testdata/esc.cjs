// Esc lets the tags picked go only when nothing else takes it (05-keys.js): closing 全画面, a menu or the AI panel keeps them.
const assert = require('assert'), fs = require('fs'), vm = require('vm');
const line = (f, re) => fs.readFileSync('ui/js/' + f, 'utf8').match(re)[0];
const on = [], win = (k, f) => on.push(f);
let cleared = 0, top = '';
const cls = new Set(), ai = { on: [], addEventListener: (k, f) => ai.on.push(f), close: () => { ai.open = false; } };
const els = { '#q': { value: '' }, '#ai': ai, '#unfull': {} };
const ctx = vm.createContext({ addEventListener: win, picked: new Set(['a']), bd: null, clearTags: () => { cleared++; },
  $: s => s.startsWith('dialog') ? s.includes(top || 'none') ? {} : null : els[s],
  document: { activeElement: null, body: { classList: { contains: c => cls.has(c), toggle: (c, v) => v ? cls.add(c) : cls.delete(c) } } } });
vm.runInContext([line('03-viewer.js', /^const full = .*$/m), line('03-viewer.js', /^addEventListener\("keydown", e => \{ if \(e.key === "Escape".*$/m),
  line('05-keys.js', /^addEventListener\("keydown", e => \{ if \(e.key === "Escape".*$/m), line('12-ask.js', /^\$\("#ai"\)\.addEventListener\("keydown".*$/m)].join('\n'), ctx);
// How many times the tags were cleared by one Esc, pressed in `at` (then the window)
const esc = (more = {}, at = []) => {
  const was = cleared, e = { key: 'Escape', defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, ...more };
  for (const f of [...at, ...on]) f(e);
  return cleared - was;
};
assert.equal(esc(), 1, 'nothing else open: cleared');
cls.add('full');
assert.equal(esc(), 0, 'in 全画面: kept');
assert.equal(cls.has('full'), false, 'and 全画面 ends');
assert.equal(esc(), 1, 'the next one clears them');
ai.open = true;
assert.equal(esc({}, ai.on), 0, 'in the AI panel: kept');
assert.equal(ai.open, false);
for (top of [':popover-open', 'dialog[open]:modal']) assert.equal(esc(), 0, top + ': kept');
top = '';
assert.equal(esc({ isComposing: true }), 0, 'a word being converted: kept');
assert.equal(esc({ keyCode: 229 }), 0);
ctx.bd = { box: { isConnected: true }, many: new Set(), rewire: {} };
assert.equal(esc(), 0, 'a line being joined again on a board: kept');
