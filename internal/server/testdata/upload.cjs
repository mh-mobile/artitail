// The add dialog (07-upload.js ask) with a stand-in DOM: it opens with nothing open, and says when a version replaces a board.
const assert = require('assert'), fs = require('fs'), vm = require('vm');
const els = {};
// Any element: what is set reads back, anything else is another such element (callable, so a method call works)
const node = () => { const o = function () { return node(); }; o.showModal = () => { o.shown = true; };
  return new Proxy(o, { get: (t, k) => k in t ? t[k] : k === Symbol.toPrimitive ? () => '' : (t[k] = node()) }); };
const $ = s => els[s] ||= node();
const win = {}; let ids = 0;
const here = { slice: () => ({ arrayBuffer: async () => 0 }) }; // a picked file, there still
const ctx = vm.createContext({ drafts: new Map(), draft() {}, drafted: () => '', unkeptWords: () => '', paste() {}, paDone() {}, console, $, el: node, t: (s, ...a) => s.replace(/\{(\d+)\}/g, (_, n) => a[+n]), addEventListener: (k, f) => { win[k] = f; },
  onEsc: (d, f) => { win.esc = f; }, bdNewID: () => 'key' + ++ids, confirm: () => true,
  FormData: class { parts = []; append(...p) { this.parts.push(p); } }, location: { hash: '' }, proj: '', facets: null, viewNow: a => ({ upTo: a.version }), canPut: false, bdCanPut: () => ctx.canPut, NONE: '\u0000', alert: m => { throw Error('alert: ' + m); } });
const kind = fs.readFileSync('ui/js/01-shared.js', 'utf8').match(/^const kind = .*$/m)[0];
vm.runInContext(fs.readFileSync('ui/js/01-shared.js', 'utf8').match(/^const errWords[^]*?^const lostWords.*$/m)[0] + '\n' + kind + ';var cur = null; function parseHash() { return { id: location.hash.slice(1).split("/")[0] }; }', ctx);
const upListeners = {}, upEl = node();
upEl.addEventListener = (k, f) => { upListeners[k] = f; };
els['#up'] = upEl;
const upClose = () => { els['#up'].open = false; upListeners.close(); };
vm.runInContext(fs.readFileSync('ui/js/07-upload.js', 'utf8') + ';globalThis.ask = ask; globalThis.send = send;', ctx);
const ask = (cur, hash, forV, title = '') => { ctx.cur = cur; ctx.location.hash = hash; els['#up'] = node(); ctx.ask([{ file: here, name: 'a.pdf' }], title, forV); return els['#up'].shown; };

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
let fetched = '', sent = null, closed = false, said = '';
els['#up-put'].checked = true;
els['#up'].close = () => { closed = true; };
ctx.bdPutForm = () => ({ fd: 'form' });
ctx.bdPutDone = () => { throw Error('not put'); };
ctx.fetchOne = id => { fetched = id; };
ctx.XMLHttpRequest = class { open() {} setRequestHeader(k, v) { this[k] = v; } send(fd) { sent = fd; xhrs.push(this); } };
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
  ctx.canPut = true; ask(board, '#b'); els['#up-put'].checked = true; fetched = ''; let done = 0; said = '';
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
ctx.alert = m => { said = m; };
assert.deepEqual(closedPut(409, true), [0, 'b'], 'refused: read again'); assert.match(said, /置いていません/, 'and said, though closed');
closedPut(413, true); assert.match(said, /追加できませんでした/); closedPut(201, true); assert.equal(said, '', 'saved: nothing said');
ctx.alert = m => { throw Error('alert: ' + m); };
ctx.canPut = true; ask(board, '#b'); els['#up-put'].checked = true; ctx.send();
let stopped = false; xhrs.at(-1).abort = () => { stopped = true; }; upClose();
assert.equal(stopped, true, 'closed while sending: stopped');
// Its answer not heard (or the server's error): sent again as the same request, its Idempotency-Key and body; a new one
// once something chosen is changed, or it was answered
ctx.canPut = false; ask(null, ''); xhrs.length = 0;
const go = () => { ctx.send(); return [xhrs.at(-1)['Idempotency-Key'], sent]; };
const [k1, b1] = go(); xhrs.at(-1).onerror();
assert.deepEqual(go(), [k1, b1], 'no answer: the same');
Object.assign(xhrs.at(-1), { status: 502, responseText: 'bad gateway' }); xhrs.at(-1).onload();
assert.deepEqual(go(), [k1, b1], 'the server\'s error: the same');
Object.assign(xhrs.at(-1), { status: 408, responseText: 'stopped' }); xhrs.at(-1).onload(); assert.deepEqual(go(), [k1, b1], 'its body cut short on the way (408): the same'); xhrs.at(-1).onerror();
els['#up-title'].value = 'Another'; const [k2] = go(); assert.notEqual(k2, k1, 'retitled: another');
Object.assign(xhrs.at(-1), { status: 413, responseText: 'too large' }); xhrs.at(-1).onload(); assert.notEqual(go()[0], k2, 'refused: another'); xhrs.at(-1).onerror();
ctx.canPut = true; ask(board, '#b'); els['#up-put'].checked = true; xhrs.length = 0; ctx.send(); const putKey = xhrs[0]['Idempotency-Key']; xhrs[0].onerror();
ctx.canPut = false; ctx.send(); assert.equal(xhrs.at(-1)['Idempotency-Key'], putKey, 'a put sent again as it was, though the board moved on (it may be what moved it)');
// A new version goes with the latest its screen was up to as the dialog (or the menu) opened; a newer one come since
// (409): told of it, and the next 追加 goes after that one, as another request
let latest = null; ctx.fetch = async () => ({ ok: true, json: async () => ({ artifact: { version: latest } }) }); ctx.encodeURIComponent = encodeURIComponent;
const baseOf = () => sent.parts.find(p => p[0] === 'base_version')?.[1];
const newerCame = (async () => {
  ctx.viewNow = () => ({ upTo: 2 }); ask({ ...board, version: 3 }, '#b'); ctx.viewNow = a => ({ upTo: a.version });
  const [k] = go(); assert.equal(baseOf(), '2', 'what the screen was up to');
  latest = 5; const x = xhrs.at(-1); Object.assign(x, { status: 409, responseText: 'stale' }); x.onload();
  assert.match(els['#up-err'].textContent, /追加していません/); assert.equal(fetched, 'b'); await new Promise(r => setImmediate(r));
  const [k2] = go(); assert.equal(baseOf(), '5', 'then the one there now'); assert.notEqual(k2, k); xhrs.at(-1).onerror();
  assert.deepEqual([go()[0], baseOf()], [k2, '5'], 'no answer: the same'); xhrs.at(-1).onerror();
  // A picked file deleted since: said by its name, not as a line cut; and what is sent next isn't taken for it again
  const cutOff = async file => { ctx.ask([{ file, name: 'a.pdf' }], ''); const [k] = go(); xhrs.at(-1).onerror(); await new Promise(r => setImmediate(r)); const why = els['#up-err'].textContent; return [k === go()[0], why, xhrs.at(-1).onerror()]; };
  const cut = await cutOff(here), lost = await cutOff({ name: 'gone.pdf', slice: () => ({ arrayBuffer: () => Promise.reject(Error('NotFoundError')) }) });
  assert.deepEqual([cut[0], lost[0]], [true, false]); assert.match(cut[1], /Tailscale/); assert.match(lost[1], /gone\.pdf.*選び直して/);
  // From a menu: as it was at the tap, though the page went on under the file chooser; one added from it (a text kept
  // for after it), after that one. A drop: as it is
  const menu = a => vm.runInContext('addMenu', ctx)(a), from = v => { ctx.ask([{ file: here, name: 'a.pdf' }], '', v); els['#up-new'].checked = false; ctx.send(); return baseOf(); };
  const of3 = { ...board, version: 3 }, on4 = { ...board, version: 4 }; ctx.location.hash = '#b'; ctx.put = ctx.follow = ctx.load = () => {}; els['#up'].close = () => {};
  ctx.cur = of3; menu(null); ctx.cur = on4; assert.equal(from(null), '3', 'the list\'s +'); xhrs.at(-1).onerror(); assert.equal(from(undefined), '4', 'a drop'); xhrs.at(-1).onerror();
  ctx.cur = of3; menu(of3); ctx.cur = on4; const it = vm.runInContext('addFor', ctx); assert.equal(from(it), '3', 'the viewer\'s');
  Object.assign(xhrs.at(-1), { status: 200, responseText: '{"artifact":{"id":"b","version":9},"version":7}' }); xhrs.at(-1).onload(); assert.equal(from(it), '7', 'after its own'); xhrs.at(-1).onerror();
});
// Under way, it is stopped only if the owner says so: やめる, Esc, the page closed
let leaving = false; ctx.confirm = () => leaving; els['#up'].close = () => { closed = true; };
closed = false; win.esc(); assert.equal(closed, false, 'asked, and kept on');
let held = false; win.beforeunload({ preventDefault() { held = true; } }); assert.equal(held, true, 'the page closed: asked');
leaving = true; win.esc(); assert.equal(closed, true, 'said to stop');
xhrs.at(-1).onerror(); leaving = false; closed = false; win.esc(); assert.equal(closed, true, 'nothing under way: closed at once');
held = false; win.beforeunload({ preventDefault() { held = true; } }); assert.equal(held, false); ctx.confirm = () => true;
// Not sent yet: asked with several files picked, or something typed; not one file as it was picked
let asked = []; ctx.confirm = m => (asked.push(m), false); ctx.canPut = false;
const files = n => Array.from({ length: n }, (_, i) => ({ file: here, name: i + '.pdf' })), openWith = n => { ctx.cur = null; els['#up'] = node(); closed = false; els['#up'].close = () => { closed = true; }; ctx.ask(files(n), ''); };
openWith(1); win.esc(); assert.deepEqual([closed, asked], [true, []], 'one file: closed at once');
openWith(12); win.esc(); assert.deepEqual([closed, asked.length], [false, 1], 'twelve: asked');
openWith(1); els['#up-title'].value = 'typed'; win.esc(); assert.deepEqual([closed, asked.length], [false, 2], 'a title typed: asked');
// All sent, the server still at work on it: said that it may be added all the same
openWith(1); ctx.send(); win.esc(); xhrs.at(-1).upload.onload(); win.esc(); assert.match(asked[2], /途中/); assert.match(asked[3], /送り終えて/); xhrs.at(-1).onerror(); ctx.confirm = () => true;
// A text pasted, then the dialog left without adding it: back where it was pasted. Added: not
let back = 0;
for (const [status, want, keep] of [[0, 1], [200, 0], [200, 1, true]]) { // keep: a file was added, not the text
  back = 0; ctx.canPut = false; ask(null, ''); els['#up'].close = upClose; ctx.put = ctx.follow = ctx.load = () => {}; ctx.back = Object.assign(() => { back++; }, { keep });
  vm.runInContext('upBack = back', ctx);
  if (status) { ctx.send(); Object.assign(xhrs.at(-1), { status, responseText: '{"artifact":{"id":"n","version":1}}' }); xhrs.at(-1).onload(); } else upClose();
  assert.equal(back, want, 'status ' + status + (keep ? ' keep' : ''));
}
// A photo's place, in an Exif block as libheif writes it (four zeros before it): blanked. What only looks like one (a tag past
// a GPS directory's 31) isn't touched
(async () => {
  const photo = tag => Buffer.concat([Buffer.from('\0\0\0\0MM\0*\0\0\0\x08\0\x01\x88\x25\0\x04\0\0\0\x01\0\0\0\x1a\0\0\0\0', 'latin1'), Buffer.from([0, 1, 0, tag, 0, 2, 0, 0, 0, 2, 0x4e, 0, 0, 0, 0, 0, 0, 0]), Buffer.from('after')]);
  Object.assign(ctx, { File, Uint8Array, DataView, TextDecoder, RangeError });
  const bare = vm.runInContext('withoutPlace', ctx), of = async b => Buffer.from(await (await bare(new File([b], 'a.heic', { type: 'image/heic' }))).arrayBuffer());
  const gps = photo(1), other = photo(32), want = Buffer.from(gps); want.fill(0, 30, 44);
  await newerCame();
  assert.deepEqual(await of(gps), want, 'its place blanked'); assert.deepEqual(await of(other), other, 'not a place: as it is');
})().catch(e => { console.error(e); process.exit(1); });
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
// One there already in another case is that one, not a second; spelt as it is there, itself
ctx.facets = { tags: [{ name: 'AI' }, { name: 'web' }, { name: 'Web' }] };
const typedTags = (was, words) => { ctx.box.set(was); tagIn.value = words; return [...ctx.box.get()].join(); };
assert.deepEqual([typedTags([], 'ai'), typedTags(['AI'], 'Ai'), typedTags(['ai'], 'new, AI'), typedTags([], 'web'), typedTags([], 'ぶ')], ['AI', 'AI', 'ai,new', 'web', 'ぶ']);
// Of every place, when the server says; in a third case: the one most used
ctx.facets = { tags: [], all_tags: [{ name: 'web' }, { name: 'ai' }, { name: 'AI' }] };
assert.deepEqual([typedTags([], 'Ai'), typedTags([], 'AI')], ['ai', 'AI']);
// An artifact's own, which no other has: spelt anew; one others have too stays theirs
ctx.facets = { tags: [], all_tags: [{ name: 'web', n: 2 }, { name: 'solo', n: 1 }] };
const anew = (its, words) => { ctx.box.set([], its); tagIn.value = words; return [...ctx.box.get()].join(); };
assert.deepEqual([anew(['solo'], 'Solo'), anew([], 'Solo'), anew(['web'], 'Web')], ['Solo', 'solo', 'web']);
// Offered: the place shown's first, then the others'; a server that sends no others': its own
ctx.names = k => vm.runInContext(`hereFirst("${k}", everyName("${k}")).join()`, ctx);
ctx.facets = { tags: [{ name: 'now', n: 1 }], all_tags: [{ name: 'a', n: 5 }, { name: 'now', n: 1 }], projects: [{ name: 'work', n: 1 }], all_projects: [{ name: 'Old', n: 3 }, { name: 'Work', n: 2 }] };
assert.deepEqual([ctx.names('tags'), ctx.names('projects')], ['now,a', 'Work,Old']);
delete ctx.facets.all_tags; delete ctx.facets.all_projects;
assert.deepEqual([ctx.names('tags'), ctx.names('projects')], ['now', 'work']);
