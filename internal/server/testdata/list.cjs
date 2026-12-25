// The list (02-list.js, and 05-keys.js's search box and stream) with a stand-in DOM: what it asks the server, when,
// and what it stops asking
const assert = require('assert/strict'), fs = require('fs'), vm = require('vm');
process.exitCode = 1; // till the end is reached: an await never answered ends node quietly
const els = {};
// Any element: what is set reads back, anything else is another such element (callable, so a method call works)
const node = (props = {}, kids = []) => {
  const o = function () { return node(); };
  Object.assign(o, { on: {}, kids, addEventListener: (k, f) => { o.on[k] = f; } }, props);
  return new Proxy(o, { get: (t, k) => k in t ? t[k] : k === Symbol.toPrimitive ? () => '' : (t[k] = node()) });
};
const $ = s => els[s] ||= node();
$('#q').value = '';
$('#items').replaceChildren = (...rows) => { $('#items').rows = rows; $('#items').lastElementChild = rows.at(-1); };
const fetches = [], timers = new Map(), observed = [];
let clock = '1', day = 'g', tid = 0, inSight = false, sources = [];
// The list's end in sight: observing it says so at once, as a browser does
class IntersectionObserver {
  constructor(f) { this.f = f; }
  observe(e) { observed.push(e); if (inSight) queueMicrotask(() => this.f([{ isIntersecting: true, target: e }])); }
  disconnect() {}
}
class EventSource { constructor(url) { this.url = url; sources.push(this); } }
EventSource.CLOSED = 2;
const ctx = vm.createContext({ console, $, el: (tag, props, ...kids) => node(props, kids), t: (s, ...a) => s.replace(/\{(\d+)\}/g, (_, n) => a[+n]),
  AbortController, IntersectionObserver, EventSource, ResizeObserver: class { observe() {} }, URLSearchParams, JSON, Math, Object, Map, Set,
  document: { documentElement: { dataset: { build: 'b1' } }, body: { classList: { contains: () => false } }, querySelectorAll: () => [], visibilityState: 'visible' },
  localStorage: { getItem: () => null, setItem() {} }, addEventListener() {},
  setTimeout: (f, ms) => (timers.set(++tid, { f, ms }), tid), clearTimeout: id => timers.delete(id),
  fetch: (url, o) => new Promise((res, rej) => {
    fetches.push({ url, o, res });
    o?.signal?.addEventListener('abort', () => rej(new DOMException('aborted', 'AbortError')));
  }),
  paintKinds() {}, fetchOne() {}, aiStatus() {}, show() {}, parseHash: () => ({}), group: at => day + at.slice(8, 10), ago: () => clock, capsule: () => node(), icon: () => node(),
  kind: f => /\.canvas$/.test(f) ? 'ボード' : /\.png$/i.test(f) ? '画像' : 'HTML', bd: null, gone: '', aiSt: { owner: true }, filesURL: '', kindColors: {}, rtfNarrow: null, cur: null });
const run = s => vm.runInContext(s, ctx), flush = async () => { for (let i = 0; i < 5; i++) await new Promise(r => setImmediate(r)); };
run('var items = [];');
run(fs.readFileSync('ui/js/01-shared.js', 'utf8').match(/^const errWords[^]*?^const reach.*$/m)[0]);
run(fs.readFileSync('ui/js/01-shared.js', 'utf8').match(/^function refill[^]*?^}$/m)[0]);
run(fs.readFileSync('ui/js/02-list.js', 'utf8'));
run(fs.readFileSync('ui/js/14-board.js', 'utf8').match(/^const bdPath = [^]*?^};$/m)[0]);
const keys = fs.readFileSync('ui/js/05-keys.js', 'utf8');
run(keys.match(/^.*\$\("#q"\)\.addEventListener.*typed.*$/m)[0]);
run(keys.match(/^let events = null[^]*?^async function listChanged[^]*?^}$/m)[0]);
const runTimers = ms => { for (const [id, x] of [...timers]) if (x.ms === ms) { timers.delete(id); x.f(); } };
const row = (id, version = 1) => ({ id, title: id, version, updated: '2026-12-0' + version + 'T00:00:00Z', entry: 'index.html' });
const facets = { all: 3, projects: [], no_project: 3, devices: [], tags: [], open: 3, done: 0, kept: 0 };
const page = (rows, next = '', more = {}) => ({ files_url: '/f', artifacts: rows, next, total: 3, facets, version: 'b1', ...more });
const reply = (f, j) => f.res(j ? { ok: true, status: 200, json: async () => j } : { ok: false, status: 503, json: async () => ({}) });
const q = f => new URL(f.url, 'http://x').searchParams;
const flat = e => [e.textContent || '', ...(e.kids || []).flatMap(flat)].join(' ');

(async () => {
  // 再試行 hands load its click: the list is read as far as it was, not cut to its first page
  run('all = Array.from({ length: 120 }, (_, i) => ({ id: "x" + i }))');
  run('load')({ type: 'click' });
  assert.equal(q(fetches[0]).get('limit'), '120', 'a click is not a fresh read');
  // A newer read stops the one before it
  run('load(true)');
  assert.equal(fetches[0].o.signal.aborted, true, 'the read before is stopped');
  assert.equal(q(fetches[1]).get('limit'), '50');
  reply(fetches[1], page([row('a'), row('b')], 'c1')); await flush();
  fetches.length = 0;

  // The end in sight: the next page. Failed, it is asked again while the end is still there
  inSight = true;
  run('reobserve()'); await flush();
  assert.equal(fetches.length, 1); assert.equal(q(fetches[0]).get('after'), 'c1');
  reply(fetches.shift(), null); await flush();
  assert.equal(fetches.length, 0);
  runTimers(5000); await flush();
  assert.equal(fetches.length, 1, 'a failed page is asked again, not left at 読み込み中');
  // The list read anew while its page comes: the page is stopped, none asked under the old read, and the new list's
  // end, in sight, asks its own next page
  const p = fetches.shift();
  run('load()'); await flush();
  assert.equal(p.o.signal.aborted, true, 'the page of the list before is stopped');
  run('more()'); await flush(); // the end comes in sight meanwhile
  assert.equal(fetches.length, 1, 'no page asked while the list is read again');
  reply(fetches.shift(), page([row('a'), row('b')], 'c2')); await flush();
  assert.equal(fetches.length, 1, 'the new list\'s end asks its next page');
  assert.equal(q(fetches[0]).get('after'), 'c2');
  reply(fetches.shift(), page([row('c')])); await flush();
  assert.equal(run('all.length'), 3); assert.equal(run('next'), '');
  inSight = false;

  // Not all the files searched: said at the list's end, with nothing found too, till a search that read them all
  const said = () => $('#items').rows.filter(e => flat(e).includes('一部だけ')).length;
  $('#q').value = 'word';
  for (const [rows, more, n] of [[[row('a')], {partial: true}, 1], [[], {partial: true}, 1], [[row('a')], {}, 0]]) {
    run('load()'); reply(fetches.pop(), page(rows, '', more)); await flush();
    assert.equal(said(), n, 'a search that read only part');
  }
  run('load()'); reply(fetches.pop(), page([row('a')], '', {partial: true})); await flush();
  $('#q').value = 'wor'; run('render()');
  assert.equal(said(), 0, 'not of another search, typed since');
  $('#q').value = '';
  run('load()'); reply(fetches.pop(), page([row('a'), row('b'), row('c')])); await flush(); fetches.length = 0;

  // A word still being converted isn't searched; once it is, it is
  $('#q').value = 'に';
  run('typed')({ isComposing: true });
  assert.equal([...timers.values()].some(x => x.ms === 300), false, 'not searched while converting');
  $('#q').on.compositionend({});
  runTimers(300); await flush();
  assert.equal(q(fetches[0]).get('q'), 'に', 'searched once converted');
  $('#q').value = '';
  reply(fetches.shift(), page([row('a'), row('b'), row('c')])); await flush();

  // The stream opened (anew every 5 min) says "published" at once: the list is read again only if it changed
  run('listen()');
  const es = sources[0];
  es.onopen(); es.onmessage(); runTimers(300); await flush();
  assert.equal(q(fetches[0]).get('limit'), '1', 'its first row and counts asked');
  reply(fetches.shift(), page([row('a')])); await flush();
  assert.equal(fetches.length, 0, 'the same: not read again');
  es.onmessage(); runTimers(300); await flush();
  assert.notEqual(q(fetches[0]).get('limit'), '1', 'published while it is open: read again');
  reply(fetches.shift(), page([row('a'), row('b'), row('c')])); await flush();
  es.onopen(); es.onmessage(); runTimers(300); await flush();
  reply(fetches.shift(), page([row('a')], '', { version: 'b2' })); await flush();
  assert.equal(fetches.length, 0);
  assert.equal($('#newver').hidden, false, 'a newer server is said even so');
  es.onopen(); es.onmessage(); runTimers(300); await flush();
  reply(fetches.shift(), page([row('b', 2)])); await flush();
  assert.equal(fetches.length, 1, 'a version published meanwhile: read again');
  reply(fetches.shift(), page([row('b', 2), row('a'), row('c')])); await flush();

  // With only a device picked and nothing from it, that is what is said
  run('dev = "mac"; all = []; items = []; next = ""; render()');
  assert.match(flat($('#items').rows[0]), /この端末の成果物はありません/);
  run('dev = ""');

  // The page left on the screen: the times go on in place, and the days once one has gone by
  run('items = [{ id: "a", title: "a", version: 1, entry: "i.html", updated: "2026-12-01T00:00:00Z" }]; render()');
  const rows = $('#items').rows; clock = '2'; run('listTimes')();
  assert.match(flat(rows[1]), /2/, 'its time'); assert.equal($('#items').rows, rows, 'in place: what is unfolded or focused stays');
  let marked = 0, tick; Object.assign(ctx, { mark: () => { marked++; }, setInterval: f => { tick = f; }, aiSt: false, aiStatus() {}, parseHash: () => ({ id: '' }) });
  run(keys.match(/^setInterval\(.*listTimes.*$/m)[0]); day = 'h'; ctx.document.visibilityState = 'hidden'; tick(); assert.equal($('#items').rows, rows, 'not looked at: left');
  ctx.document.visibilityState = 'visible'; tick(); assert.notEqual($('#items').rows, rows); assert.match(flat($('#items').rows[0]), /h01/, 'its day'); assert.equal(marked, 1, 'the one open marked again');

  // Thumbnails kept as rows are drawn, the oldest let go past what the list holds (500 at least)
  run('items = []; leads.clear(); leadTries.set("r0/1", 1)');
  const first = run('lead')(row('r0'));
  assert.match(run('lead')({ ...row('k'), image: 'p.png' }).kids[0].src, /&k=4$/, 'not a still a browser kept before boards led with the picture they show');
  for (let i = 1; i < 600; i++) run('lead')(row('r' + i));
  assert.equal(run('leads.size'), 500);
  assert.equal(run('leadTries.has("r0/1")'), false, 'its tries go with it');
  const last = run('lead')(row('r599'));
  assert.equal(run('lead')(row('r599')), last, 'one drawn lately is kept');
  assert.notEqual(run('lead')(row('r0')), first, 'one let go is made anew');
  // A board's row written before the list brought the picture it leads with (fetchOne knew the version first): drawn with it then
  const bare = run('lead')({ ...row('bo2', 2), entry: 'b.canvas' }), pic = run('lead')({ ...row('bo2', 2), entry: 'b.canvas', image: 'a.png' });
  assert.notEqual(pic, bare); assert.match(pic.kids[0].src, /thumb\?v=2/);
  // A board's row, written here, leads with the first picture it shows (store.LeadImage), not its first by name
  const leadOf = m => run('brief')({ versions: [{}], ...m }).image, m = { id: 'bo', version: 2, entry: 'b.canvas', files: ['b.canvas', 'a.png', 'Z.png'] };
  ctx.bd = { art: 'bo', v: 2, read: { nodes: [{ id: 't', type: 'text' }, { id: 'g', type: 'group', background: './z.png' }, { id: 'f', type: 'file', file: 'a.png' }] } };
  assert.equal(leadOf(m), 'Z.png', 'the board just saved: its first picture shown');
  ctx.bd.read.nodes = [{ id: 't', type: 'text' }];
  assert.equal(leadOf(m), undefined, 'none shown: none');
  ctx.bd = null; run('all = [{ id: "bo", version: 2, image: "a.png" }]');
  assert.equal(leadOf(m), 'a.png', 'as the row read of this version says');
  assert.equal(leadOf({ id: 'p', version: 1, entry: 'index.html', files: ['index.html', 'b.png'] }), 'b.png', 'a page: its first image');
  // A row written here is the server's, key for key and in its order: another, and the whole list is drawn again at each read
  const go = f => fs.readFileSync(f, 'utf8'), order = [...go('api.go').match(/^type listRow struct[^]*?^}/m)[0].matchAll(/json:"(\w+)/g)].map(x => x[1]);
  const whole = { id: 'w', title: 'w', description: 'd', tags: ['t'], project: 'p', entry: 'index.html', version: 1, updated: 'u', files: ['a.png'], comments: [{}], related: ['x'], done: true, kept: true, unread: true, versions: [{ created_by: 'mac', bot: true }] };
  assert.deepEqual(Object.keys(run('brief')(whole)), order);
  // Found by its kind's word (動画, video), as the server finds it: the search stays as the artifact is edited
  run(go('ui/js/01-shared.js').match(/^const KINDS = .*\n^const kind = .*$/m)[0].replace('const kind =', 'kind =')); run(go('ui/en.js').replace('const EN', 'EN'));
  const words = [...go('list.go').match(/^func kindWords[^]*?^}/m)[0].matchAll(/return "(.*)"/g)].map(x => x[1]), kinds = ['a.html', 'a.mp4', 'a.mp3', 'a.pdf', 'a.md', 'a.canvas', 'a.ink', 'a.png', 'a.bin'];
  assert.equal(words.length, kinds.length);
  kinds.forEach((entry, i) => words[i].split(' ').forEach(w => {
    $('#q').value = w; run('follow')({ ...whole, entry, title: 't', versions: [{}] }); assert.equal($('#q').value, w, entry + ' is found by ' + w);
    $('#q').value = w + 'x'; run('follow')({ ...whole, entry, title: 't', versions: [{}] }); assert.equal($('#q').value, '', 'not by another word');
  }));
  // Read here, and the server said so: unread again (on another device), it is unread here too. Not by a list read before
  run('seenV.set("s", 3)'); const unreadAt = (version, unread) => run('readHere')({ id: 's', version, unread }).unread;
  assert.deepEqual([unreadAt(3, true), unreadAt(2, undefined), unreadAt(3, true), unreadAt(3, undefined), unreadAt(3, true)], [undefined, undefined, undefined, undefined, true]);
  // A page's thumbnail that didn't come (no answer, or none): the icon, and asked for again after the next list, twice at most
  const page1 = { ...row('h1'), entry: 'index.html' }; run('failedLeads.clear()');
  for (const again of [true, true, false]) { run('leads.delete("h1/1")'); let img; ctx.el = (tag, props, ...kids) => { const e = node(props, kids); if (tag === 'img') img = e; return e; }; run('lead')(page1); img.onerror(); assert.equal(run('failedLeads.delete("h1/1")'), again); }
  // Moved, a row is off the place shown at once, before the list is read again; a search keeps it
  for (const [where, was, now, q, left] of [['inbox', {}, { kept: true }, '', 0], ['kept', { kept: true }, { done: true }, '', 0], ['kept', { kept: true }, {}, '', 0], ['done', { done: true }, { kept: true }, '', 0], ['inbox', {}, { kept: true }, 'm', 1]]) {
    $('#q').value = q; ctx.moved = { ...row('m'), versions: [{}], files: [], ...now }; run(`where = "${where}"; all = [${JSON.stringify({ ...row('m'), ...was })}]; put(moved)`);
    assert.equal(run('all.length'), left, `${where} ${JSON.stringify(now)} ${q}`);
  }
  process.exitCode = 0;
  console.log('List: reads stopped and asked again, pages after a failure or a read anew, search once converted, the stream on opening, a device\'s empty list and the thumbnails kept passed.');
})().catch(e => { console.error(e); process.exit(1); });
