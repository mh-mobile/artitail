// Text pasted to add (10-add.js) and a backup read in, the trash read (08-settings.js), with a stand-in DOM
const assert = require('assert/strict'), fs = require('fs'), vm = require('vm');
process.exitCode = 1; // till the end is reached: an await never answered ends node quietly
const els = {};
// Any element: what is set reads back, anything else is another such element (callable, so a method call works)
const node = (props = {}) => {
  const o = function () { return node(); };
  Object.assign(o, { on: {}, addEventListener: (k, f) => { o.on[k] = f; } }, props);
  return new Proxy(o, { get: (t, k) => k in t ? t[k] : k === Symbol.toPrimitive ? () => '' : (t[k] = node()) });
};
const $ = s => els[s] ||= node();
const fetches = [];
const ctx = vm.createContext({ drafts: new Map(), draft() {}, drafted: () => '', unkeptWords: () => '', picDB: async () => undefined, console, $, el: (tag, props) => node(props), t: (s, ...a) => s.replace(/\{(\d+)\}/g, (_, n) => a[+n]), onEsc() {}, addEventListener() {},
  location: { host: 'h', origin: 'http://h' }, navigator: {}, document: { querySelectorAll: () => [] }, load() {},
  fetch: (url, o) => new Promise(res => fetches.push({ url, o, res })), setTimeout: () => 0, clearTimeout() {}, aiSt: { owner: true } });
const run = s => vm.runInContext(s, ctx), flush = async () => { for (let i = 0; i < 5; i++) await new Promise(r => setImmediate(r)); };
run(fs.readFileSync('ui/js/01-shared.js', 'utf8').match(/^const errWords[^]*?^const reach.*$/m)[0]);
run(fs.readFileSync('ui/js/10-add.js', 'utf8'));
run(fs.readFileSync('ui/js/08-settings.js', 'utf8'));
run(fs.readFileSync('ui/js/09-share.js', 'utf8').match(/^let shareSeq[^]*?^async function refreshShares[^]*?^}$/m)[0] + ';var shareTimer = 0, shMade = null, shareFor = { id: "a" }, shareRow = () => node();');

(async () => {
  // A code block copied keeps its fence: the page is what is inside. Markdown that begins and ends with blocks of
  // its own is Markdown, and so is one whose block shows a page's tags
  const unfence = run('unfence'), kindOf = run('kindOf');
  for (const c of JSON.parse(fs.readFileSync('testdata/pasted.json', 'utf8'))) { // the app's test reads them too
    assert.equal(unfence(c.in), c.text, c.why);
    assert.equal(kindOf(unfence(c.in)), c.kind, c.why);
  }
  // The kind told by the text, till one is picked by hand; the next paste is told by its own again
  const type = s => { $('#pa-text').value = s; $('#pa-text').on.input(); return $('#pa-kind').value; };
  $('#addm-paste').on.click();
  assert.equal(type('# T'), 'md');
  $('#pa-kind').value = 'html'; $('#pa-kind').on.change();
  assert.equal(type('# T\nmore'), 'html', 'picked by hand: kept as more is written');
  $('#addm-paste').on.click();
  assert.equal(type('# U'), 'md');

  // A backup past 8 GB isn't sent (it would go whole before the answer said so); what the server says in English
  // alone is said in the page's words
  $('#imp').files = [{ size: 8 * 2 ** 30 + 1 }];
  await $('#imp').on.change();
  assert.equal(fetches.length, 0, 'over 8 GB: not sent');
  assert.match($('#set-msg').textContent, /^読み込めませんでした：8 GB を超えています/);
  for (const [status, text, said] of [[413, 'larger than 8 GB: on the server, stop the service and run artitail -import', /8 GB を超えています/],
    [415, 'send the zip with Content-Type: application/zip', /zip として送れませんでした/], [400, 'upload cut short', /途中で切れました/],
    [400, 'バックアップの zip ではありません', /バックアップの zip ではありません/]]) {
    $('#imp').files = [{ size: 10 }];
    const p = $('#imp').on.change(); await flush();
    fetches.shift().res({ ok: false, status, text: async () => text });
    await p;
    assert.match($('#set-msg').textContent, said, `${status} ${text}`);
  }

  // The trash unread: said so, not as a backup that couldn't be read in
  $('#trash').open = true;
  const p = run('trashRead()'); await flush();
  fetches.shift().res({ ok: false, status: 500, text: async () => '読めません' });
  await p;
  assert.equal($('#trash-err').textContent, 'ゴミ箱を読み込めませんでした：読めません');
  // A link is made only while the share node serves: till then the button is off
  $('#sh').open = true; $('#set').open = false;
  for (const [state, off] of [['starting', true], ['login', true], ['approve', true], ['error', true], ['on', false]]) {
    const p = run('refreshShares()'); await flush();
    fetches.shift().res({ ok: true, json: async () => ({ status: { on: true, state }, shares: [] }) });
    await p;
    assert.equal($('#sh-make').disabled, off, state);
  }
  // Asked again while an answer was still coming in: the later one's stays
  const first = run('refreshShares()'); await flush();
  let late; fetches.shift().res({ ok: true, json: () => new Promise(r => { late = r; }) }); await flush();
  const second = run('refreshShares()'); await flush();
  fetches.shift().res({ ok: true, json: async () => ({ status: { on: true, state: 'on' }, shares: [] }) }); await second;
  late({ status: { on: true, state: 'starting' }, shares: [] }); await first;
  assert.equal($('#sh-make').disabled, false, 'an older answer, late');
  process.exitCode = 0;
  console.log('Add: a pasted code block, a kind picked by hand, a backup too big or refused, the trash unread passed.');
})().catch(e => { console.error(e); process.exit(1); });
