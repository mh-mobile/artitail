// Esc lets the tags picked go only when nothing else takes it (05-keys.js): closing 全画面, a menu or the AI panel keeps them.
const assert = require('assert'), fs = require('fs'), vm = require('vm');
const line = (f, re) => fs.readFileSync('ui/js/' + f, 'utf8').match(re)[0];
const on = [], win = (k, f) => on.push(f);
let cleared = 0, top = '';
const cls = new Set(), ai = { on: [], addEventListener: (k, f) => ai.on.push(f), close: () => { ai.open = false; } };
const els = { '#q': { value: '' }, '#ai': ai, '#unfull': {} };
const ctx = vm.createContext({ addEventListener: win, picked: new Set(['a']), bd: null, clearTags: () => { cleared++; },
  $: s => s.startsWith('dialog') ? s.includes(top || 'none') ? {} : null : els[s],
  document: { querySelectorAll: () => [], activeElement: null, body: { classList: { contains: c => cls.has(c), toggle: (c, v) => v ? cls.add(c) : cls.delete(c) } } } });
vm.runInContext([line('03-viewer.js', /^const full = .*$/m), line('03-viewer.js', /^addEventListener\("keydown", e => \{ if \(e.key === "Escape".*$/m),
  line('05-keys.js', /^addEventListener\("keydown", e => \{ if \(e.key === "Escape".*$/m), line('12-ask.js', /^\$\("#ai"\)\.addEventListener\("keydown".*$/m)].join('\n'), ctx);
// How many times the tags were cleared by one Esc, pressed in `at` (then the window)
const esc = (more = {}, at = []) => {
  const was = cleared, e = { key: 'Escape', target: {}, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, ...more };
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
cls.add('full'); esc({}, ai.on); assert.equal(cls.has('full'), false, 'an Esc reaching the AI panel closed (its field had focus still) ends 全画面');
for (top of [':popover-open', 'dialog[open]:modal']) assert.equal(esc(), 0, top + ': kept');
top = '';
assert.equal(esc({ isComposing: true }), 0, 'a word being converted: kept');
assert.equal(esc({ keyCode: 229 }), 0);
// A dialog with something written asks at every Esc, and stays when the answer is no (Chrome closes one at an Esc after a
// refused cancel, so it is the key that is held)
const js = f => fs.readFileSync('ui/js/' + f, 'utf8'), dlg = {}, D = s => dlg[s] ||= { value: '', on: {}, addEventListener(k, f) { (this.on[k] ||= []).push(f); }, showModal() { this.open = true; }, close() { this.open = false; }, focus() {} };
let asked = 0, yes = false;
const keys = []; // the window's
const dx = vm.createContext({ drafts: new Map(), draft() {}, drafted: () => '', unkeptWords: () => '', picDB: async () => undefined, $: D, t: s => s, confirm: () => { asked++; return yes; }, enter: () => false, addEventListener(k, f) { if (k === 'keydown') keys.push(f); }, cur: { id: 'a', title: 'T', description: 'd' }, edTags: { v: [], set(x) { this.v = x; }, get() { return this.v; }, peek() { return this.v; } }, edProj: v => { D('#ed-proj').value = v; } });
vm.runInContext(js('01-shared.js').match(/^const escs[^]*?^function onEsc[^]*?^}$/m)[0] + js('11-edit.js') + js('10-add.js'), dx);
const press = s => { const e = { key: 'Escape', target: { closest: () => D(s).open ? D(s) : null }, preventDefault() { this.held = true; } }; for (const f of keys) f(e); assert.equal(e.held, true, s + ': the key held'); };
D('#edit').on.click[0](); press('#ed'); assert.deepEqual([asked, D('#ed').open], [0, false], 'nothing changed: closed');
D('#edit').on.click[0](); D('#ed-desc').value = 'long text'; for (let i = 0; i < 4; i++) press('#ed');
assert.deepEqual([asked, D('#ed').open], [4, true], 'asked each time, and stays'); D('#ed-no').on.click[0](); assert.equal(asked, 5);
yes = true; press('#ed'); assert.equal(D('#ed').open, false); yes = false; asked = 0;
D('#addm-paste').on.click[0](); press('#pa'); assert.deepEqual([asked, D('#pa').open], [0, false]);
D('#addm-paste').on.click[0](); D('#pa-text').value = '<p>x</p>'; for (let i = 0; i < 4; i++) press('#pa'); assert.deepEqual([asked, D('#pa').open], [4, true]);
// A file pasted over a text: the text is still there, when nothing in it can be added too
yes = true; press('#pa'); yes = false; vm.runInContext('var upBack = null, opens = false, addFor = null; function ask() { if (opens) $("#up").open = true; }', dx);
for (const opens of [false, true]) {
  D('#addm-paste').on.click[0](); D('#pa-text').value = 'typed'; dx.opens = opens; D('#up').open = false;
  D('#pa-text').on.paste[0]({ clipboardData: { files: [{ name: '.x', type: 'image/png' }], getData: () => '' }, preventDefault() {} });
  assert.deepEqual([D('#pa').open, D('#pa-text').value, !!dx.upBack?.keep], [!opens, 'typed', opens]);
  D('#pa').open = false;
}

ctx.bd = { box: { isConnected: true }, many: new Set(), rewire: {} };
assert.equal(esc(), 0, 'a line being joined again on a board: kept');

// An Esc that closes a dialog (onEsc) is the dialog's: 全画面 and a board's selection stay (the page's window hears it first)
ctx.addEventListener = (k, f, first) => first ? on.unshift(f) : on.push(f);
const brd = line('14-board.js', /^const bdIdle = .*$/m) + '\n' + line('14-board.js', /^addEventListener\("keydown", e => \{\n  if \(!bd\?\.box\.isConnected[^]*?^\}\);$/m);
vm.runInContext(js('01-shared.js').match(/^const escs[^]*?^function onEsc[^]*?^}$/m)[0] + brd, ctx);
const dl = { open: true, addEventListener() {} }, inDl = { target: { closest: () => dl.open ? dl : null } };
let unsel = 0;
ctx.onEsc(dl, () => { top = ''; dl.open = false; });
Object.assign(ctx, { bdEditable: () => true, bdSelect: () => { unsel++; }, bdFit() {} });
ctx.bd = { box: { isConnected: true, contains: () => false }, search: { panel: { contains: () => false } }, many: new Set(), sel: 'n', past: [], next: [], at: new Map() };
cls.add('full'); top = 'dialog[open]:modal';
esc(inDl);
assert.deepEqual([top, cls.has('full'), unsel], ['', true, 0], 'the dialog closed, nothing else');
esc(inDl); assert.deepEqual([cls.has('full'), unsel], [false, 0], 'the next one ends 全画面, though it reached the closed dialog (its field had focus still)');
esc(); assert.equal(unsel, 1, 'and the next lets the node go');
