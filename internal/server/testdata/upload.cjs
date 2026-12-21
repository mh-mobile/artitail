// The add dialog (07-upload.js ask) with a stand-in DOM: it opens with nothing open, and says when a version replaces a board.
const assert = require('assert'), fs = require('fs'), vm = require('vm');
const els = {};
// Any element: what is set reads back, anything else is another such element (callable, so a method call works)
const node = () => { const o = function () { return node(); }; o.showModal = () => { o.shown = true; };
  return new Proxy(o, { get: (t, k) => k in t ? t[k] : k === Symbol.toPrimitive ? () => '' : (t[k] = node()) }); };
const $ = s => els[s] ||= node();
const ctx = vm.createContext({ console, $, el: node, t: (s, ...a) => s.replace(/\{(\d+)\}/g, (_, n) => a[+n]), addEventListener() {},
  FormData: class { append() {} }, location: { hash: '' }, proj: '', facets: null, canPut: false, bdCanPut: () => ctx.canPut, NONE: '\u0000', alert: m => { throw Error('alert: ' + m); } });
const kind = fs.readFileSync('ui/js/01-shared.js', 'utf8').match(/^const kind = .*$/m)[0];
vm.runInContext(kind + ';var cur = null; function parseHash() { return { id: location.hash.slice(1).split("/")[0] }; }', ctx);
const upListeners = {}, upEl = node();
upEl.addEventListener = (k, f) => { upListeners[k] = f; };
els['#up'] = upEl;
const upClose = () => upListeners.close();
vm.runInContext(fs.readFileSync('ui/js/07-upload.js', 'utf8') + ';globalThis.ask = ask; globalThis.send = send;', ctx);
const ask = (cur, hash, forV, title = '') => { ctx.cur = cur; ctx.location.hash = hash; els['#up'] = node(); ctx.ask([{ file: {}, name: 'a.pdf' }], title, forV); return els['#up'].shown; };

assert.equal(ask(null, ''), true, 'nothing open: the dialog opens');
assert.equal(els['#up-mode'].hidden, true, 'as a new artifact only');
assert.equal(ask({ id: 'b', title: 'B', version: 2, versions: [{ version: 2, entry: 'b.canvas' }] }, '#b'), true);
assert.match(els['#up-old-t'].textContent, /ボードもほかのファイルも入れ替わる/, 'a board: said it is replaced');
assert.equal(ask({ id: 'p', title: 'P', version: 1, versions: [{ version: 1, entry: 'index.html' }] }, '#p'), true);
assert.match(els['#up-old-t'].textContent, /ファイルは全部入れ替わる/, 'another kind: as before');

// このボードに置く: only when the board allows it (bdCanPut), never for the viewer's 新しい版
const board = { id: 'b', title: 'B', version: 2, versions: [{ version: 2, entry: 'b.canvas' }] };
ctx.canPut = true;
ask(board, '#b');
assert.equal(els['#up-put-l'].hidden, false, 'dropped on the board: offered');
ask(board, '#b', { id: 'b', title: 'B' });
assert.equal(els['#up-put-l'].hidden, true, 'the viewer\'s 新しい版: not offered');
ask(board, '#b', undefined, 'Docs');
assert.equal(els['#up-put-l'].hidden, true, 'one folder dropped (its title): not offered');
ctx.canPut = false;
ask(board, '#b');
assert.equal(els['#up-put-l'].hidden, true, 'the board says no: not offered');

// Put refused (409): nothing changes but what is said; the newer version is fetched
ctx.canPut = true;
ask(board, '#b');
let fetched = '', sent = null, closed = false;
els['#up-put'].checked = true;
els['#up'].close = () => { closed = true; };
ctx.bdPutForm = () => ({ fd: 'form' });
ctx.bdPutDone = () => { throw Error('not put'); };
ctx.fetchOne = id => { fetched = id; };
ctx.XMLHttpRequest = class { open() {} send(fd) { sent = fd; xhrs.push(this); } };
ctx.XMLHttpRequest.prototype.upload = {};
const xhrs = [];
ctx.send();
assert.equal(sent, 'form', 'the board\'s form is sent');
Object.assign(xhrs[0], { status: 409, responseText: 'conflict' });
xhrs[0].onload();
assert.equal(fetched, 'b');
assert.match(els['#up-err'].textContent, /置いていません/);
assert.equal(closed, false, 'the dialog stays open');
ctx.canPut = false;
ctx.send();
assert.match(els['#up-err'].textContent, /もう置けません/, 'the board changed meanwhile: not sent');
assert.equal(xhrs.length, 1);
// Closed after it was all sent: the server may have saved it, so its answer is still taken: put if the board wasn't
// edited since, else (or refused) the artifact is read again
const closedPut = (status, same) => {
  ctx.canPut = true; ask(board, '#b'); els['#up-put'].checked = true; fetched = ''; let done = 0;
  ctx.bdPutDone = () => { done++; }; ctx.bdPutUnchanged = () => same;
  ctx.send();
  const x = xhrs.at(-1); let aborted = false; x.abort = () => { aborted = true; }; x.upload.onload();
  upClose();
  assert.equal(aborted, false, 'closed once sent: not stopped');
  Object.assign(x, { status, responseText: '{"artifact":{"id":"b","version":3}}' }); x.onload();
  return [done, fetched];
};
assert.deepEqual(closedPut(201, true), [1, ''], 'saved, the board as sent: put');
assert.deepEqual(closedPut(201, false), [0, 'b'], 'saved, the board edited since: read again');
assert.deepEqual(closedPut(409, true), [0, 'b'], 'refused: read again');
ctx.canPut = true; ask(board, '#b'); els['#up-put'].checked = true; ctx.send();
let stopped = false; xhrs.at(-1).abort = () => { stopped = true; }; upClose();
assert.equal(stopped, true, 'closed while sending: stopped');
// A text pasted, then the dialog left without adding it: back where it was pasted. Added: not
let back = 0;
for (const [status, want, keep] of [[0, 1], [200, 0], [200, 1, true]]) { // keep: a file was added, not the text
  back = 0; ctx.canPut = false; ask(null, ''); els['#up'].close = upClose; ctx.put = ctx.follow = ctx.load = () => {}; ctx.back = Object.assign(() => { back++; }, { keep });
  vm.runInContext('upBack = back', ctx);
  if (status) { ctx.send(); Object.assign(xhrs.at(-1), { status, responseText: '{"artifact":{"id":"n","version":1}}' }); xhrs.at(-1).onload(); } else upClose();
  assert.equal(back, want, 'status ' + status + (keep ? ' keep' : ''));
}
// A sound's script: found among its files, its lines split by who says them (as the app's, ArtiTailTests scripts())
const { scriptFile, scriptLines } = vm.runInNewContext(fs.readFileSync('ui/js/01-shared.js', 'utf8').match(/^const scriptFile = [\s\S]*?^const scriptLines = [\s\S]*?^\}\);$/m)[0] + '({ scriptFile, scriptLines })');
for (const [files, want] of [[['README.md', 'script.txt'], 'script.txt'], [['script.txt', 'text/News.md'], 'text/News.md'], [['cover.webp', 'notes.md'], 'notes.md'], [['description.md', 'script.md'], 'script.md'], [['description.md', 'ニュース台本.md'], 'ニュース台本.md'], [['a.md', 'news_script-ja.md'], 'news_script-ja.md'], [['a.md', 'b.md'], null], [[], null]])
  assert.equal(scriptFile(['news.mp3', ...files], 'news.mp3'), want);
assert.equal(JSON.stringify(scriptLines('# 今日\n\n**Muse**: こんにちは\r\nアレックス：はい\n---\n時刻は 12:30 です\n午後３：３０から\nhttps://a.example/x\nただの行')),
  JSON.stringify([['今日', ''], ['Muse', 'こんにちは'], ['アレックス', 'はい'], ['', '時刻は 12:30 です'], ['', '午後３：３０から'], ['', 'https://a.example/x'], ['', 'ただの行']]));
console.log('Add dialog: opens with nothing open, a board said to be replaced, このボードに置く offered and refused passed.');

// Tags: "、" typed in a word still being converted isn't the end of a tag; once it is settled, it is
const tagOn = {}, tagIn = { value: '', addEventListener: (k, f) => { tagOn[k] = f; }, focus() {}, before() {},
  parentElement: { after() {}, addEventListener() {}, querySelectorAll: () => [] } };
ctx.tagIn = tagIn;
vm.runInContext('globalThis.box = tagBox(tagIn)', ctx);
tagIn.value = 'せっけい、';
tagOn.input({ isComposing: true });
assert.equal(tagIn.value, 'せっけい、', 'being converted: left alone');
tagIn.value = '設計、';
tagOn.compositionend({ isComposing: false });
assert.equal(tagIn.value, '', 'settled: a tag');
tagIn.value = 'b,';
tagOn.input({});
assert.equal([...ctx.box.get()].join(), '設計,b');
