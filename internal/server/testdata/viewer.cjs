// The viewer's parts that need no page (03-view.js, 15-ink.js, 02-list.js): which version is on the screen, held or
// let go, what 完了 and delete go up to, where a pick goes; where a selection's buttons go; a new build said.
const assert = require('assert'), fs = require('fs'), vm = require('vm');
const src = f => fs.readFileSync('ui/js/' + f, 'utf8'), fn = (f, name) => src(f).match(new RegExp('^function ' + name + '\\([\\s\\S]*?\\n}', 'm'))[0];
const ctx = vm.createContext({});
vm.runInContext(src('03-view.js') + fn('15-ink.js', 'inkSelAt') + ';globalThis.f = { viewOf, viewInHand, viewDrawn, viewKnown, viewRead, viewUsed, viewTo, inkSelAt }', ctx);
const { viewOf, viewInHand, viewDrawn, viewKnown, viewRead, viewUsed, viewTo, inkSelAt } = ctx.f, a = v => ({ id: 'a', version: v, versions: [1, 2, 3].filter(x => x <= v).map(version => ({ version })) });

// [the page now → the version shown, held, kept there, on the screen]
for (const [what, art, now, want] of [
  ['v3 came while v2 plays: v2 plays on', a(3), { home: 3, drawn: 2, inHand: true }, [2, 2, true, 2]],
  ['the latest itself', a(2), { home: 2, drawn: 2, inHand: true }, [2, 0, false, 2]],
  ['played to its end: the new one; till it is built, v2 is on the screen still', a(3), { home: 3, drawn: 2 }, [3, 2, false, 2]],
  ['the address moved (from /v2 to the latest): not kept', a(3), { home: 3, drawn: 2, inHand: true, moved: true }, [3, 2, false, 2]],
  ['opened by its address', a(3), { want: 2, home: 3, drawn: 2, inHand: true }, [2, 0, false, 2]],
  ['v2 deleted', { id: 'a', version: 3, versions: [{ version: 3 }] }, { home: 3, drawn: 2, inHand: true }, [3, 0, false, 2]],
  ['none of it drawn yet', a(3), { home: 3 }, [3, 0, false, 3]],
  ['a draft under a page: shown as the latest', a(3), { home: 2, drawn: 2 }, [2, 0, false, 2]],
  ['a board as read, a newer one on its way', a(3), { home: 3, drawn: 2 }, [3, 2, false, 2]],
]) { const s = viewOf(art, now); assert.deepEqual([s.v, s.held, s.kept, s.on], want, what); }
// In hand: begun, and not at its end
for (const [what, m, want] of [['playing', { paused: false, ended: false, currentTime: 0 }, true], ['paused part way: its place kept', { paused: true, currentTime: 40 }, true],
  ['not begun', { paused: true, currentTime: 0.1 }, false], ['heard to its end', { paused: true, ended: true, currentTime: 60 }, false], ['no video or sound', null, false]]) assert.equal(viewInHand(m), want, what);
// A page in hand: written in, or said to have a newer one; or the focus in it, in a window in use
const fr = {}, used = (f, at, focus) => viewUsed(f, { activeElement: at, hasFocus: () => focus });
assert.deepEqual([used(fr, fr, true), used(fr, fr, false), used(fr, null, true), used({ held: true }, null, false), used(null, null, true)], [true, false, false, true, false]);
// What show() built: a version (its source, a whiteboard by its latest), a board as read, another's, nothing
assert.deepEqual(['a/2', 'a/2/src', 'a/2/3', 'b/2', ''].map(s => viewDrawn(a(3), s, null)), [2, 2, 2, 0, 0]);
assert.deepEqual([viewDrawn(a(3), 'a/board', { art: 'a', v: 2 }), viewDrawn(a(3), 'a/board', { art: 'b', v: 2 })], [2, 0]);
// Done (完了, e), or all deleted, up to the version on the screen, or, one opened by its address, the latest known then:
// one come since, unseen, isn't taken with it. The app's too (ios viewStates), from the same table: picked: [the version, the
// latest then]
for (const r of JSON.parse(fs.readFileSync('testdata/views.json', 'utf8'))) {
  const s = viewOf({ id: 'a', version: r.latest, versions: r.versions.map(version => ({ version })) }, { want: r.picked?.[0], known: r.picked?.[1], home: r.home, drawn: r.drawn, inHand: r.holding });
  assert.deepEqual([s.v, s.upTo], [r.shown, r.upTo], r.what);
}
assert.equal(viewOf(a(3), { home: 3, drawn: 2 }).upTo, 2, 'played to its end, the new one not built yet');
assert.equal(viewOf(a(3), { home: 3, drawn: viewDrawn(a(3), 'a/board', { art: 'a', v: 2 }) }).upTo, 2, 'a board: as read');
// Known: as the page went to the address, till it goes to another, or to none
assert.deepEqual([[a(2), '#a/v1'], [a(3), '#a/v1'], [a(3), '#a'], [a(3), '#a/v1'], [null, ''], [a(2), '#a/v1'], [null, '#a/v1'], [a(3), '#a/v1']].map(x => viewKnown(...x)), [2, 2, 3, 3, 0, 2, 0, 3]);
// Read: the latest, unread, on a page seen and in use
const seen = (over = {}, v = 3) => viewRead({ ...a(3), unread: true, ...over }, v, { visibilityState: over.state || 'visible', hasFocus: () => over.focus ?? true });
assert.deepEqual([seen(), seen({}, 2), seen({ unread: false }), seen({ state: 'hidden' }), seen({ focus: false }), viewRead(null, undefined, {})], [true, false, false, false, false, false]);
// Where a version picked goes (the menu, the notice's 開く, a comment's moment): its address, or "" when the page is at it
// already (picking the latest as an older one is held there did nothing): what is on the screen is drawn anew
assert.deepEqual([viewTo(a(3), 3, 3, '#a'), viewTo(a(3), 1, 3, '#a'), viewTo(a(3), 3, 3, '#a/v1'), viewTo(a(3), 2, 2, '#a/v3'), viewTo(a(3), 3, 2, '#a')],
  ['', '#a/v1', '#a', '#a', '#a/v3'], 'the latest held over, an older one, the latest, a draft\'s under a page, the page over it');

// On the page (03-viewer.js viewNow and viewGo, 06-versions.js's menu and delete, 13-comments.js's moment): v1 held as
// v2 came, its video played to its end, not built anew yet
const on = {}, els = {}, $ = k => els[k] ||= new Proxy({}, { get: (t, p) => p in t ? t[p] : p === 'addEventListener' ? (e, f) => { on[k + ' ' + e] = f; } : () => {}, set: (t, p, v) => (t[p] = v, true) });
let film, built, sent = [];
const px = vm.createContext({ encodeURIComponent, JSON, aiSt: { owner: true }, items: [], markUnread() {}, put() {}, load() {}, alert() {}, fetch: async (u, o) => (sent.push([u, JSON.parse(o.body).latest]), { ok: true, json: async () => ({ artifact: a(2) }) }), $, t: s => s, document: {}, location: { hash: '#a' }, bd: null, cur: a(2), parseHash: () => ({ id: 'a', v: +(px.location.hash.split('/v')[1] || 0) }), bdHome: x => x.version,
  player: () => film, entryPlayer: () => film, setTimeout: f => f(), openDiff() {}, show() { built.push(px.shown); px.shown = 'a/2'; film = { readyState: 1, currentTime: 0 }; } });
const viewer = src('03-viewer.js');
vm.runInContext(src('03-view.js') + viewer.match(/^const viewNow = .*$/m)[0] + viewer.match(/^function viewGo[^]*?^}$/m)[0] + src('06-versions.js') +
  src('13-comments.js').match(/^function seekTo[^]*?^}$/m)[0] + src('05-keys.js').match(/^function doneKey[^]*?^}$/m)[0] + src('13-comments.js').match(/^\$\("#vdone"\)[^]*?^async function setDoneOf[^]*?^}$/m)[0] + ';globalThis.rm = () => rmTarget', px);
const held = () => { px.shown = 'a/1'; px.location.hash = '#a'; film = { ended: true, paused: true, currentTime: 60, readyState: 1 }; built = []; return film; };
held(); on['#del click'](); assert.deepEqual([px.rm().v, px.rm().latest], [1, 1], 'delete: v1, the one on the screen, and all only up to it');
// 完了 (the button, e) too; and at /v1, opened as v2 was the latest: v3 come since isn't done with it, nor deleted
held(); on['#vdone click'](); held(); px.doneKey('e');
held(); px.location.hash = '#a/v1'; px.viewKnown(a(2), '#a/v1'); px.cur = a(3); on['#vdone click'](); px.doneKey('e'); px.location.hash = '#a/v1'; on['#del click']();
assert.deepEqual([sent.map(x => x[1]), px.rm().latest], [[1, 1, 2, 2], 2]); px.cur = a(2);
held(); $('#ver').value = '2'; on['#ver change']({ target: $('#ver') });
assert.deepEqual([px.location.hash, built], ['#a', ['']], 'the latest picked, its address the page\'s already: drawn anew, v1 let go of');
held(); $('#ver').value = 'diff'; on['#ver change']({ target: $('#ver') }); assert.equal($('#ver').value, '1', 'the diff asked: the menu back on the one on the screen');
const v1 = held(); vm.runInContext('seekTo("a", 2, 30)', px);
assert.deepEqual([v1.currentTime, film.currentTime, built], [60, 30, ['']], 'a v2 comment\'s moment: in v2\'s video, not in v1\'s held');
held(); vm.runInContext('seekTo("a", 1, 30)', px); assert.deepEqual([film.currentTime, built], [30, []], 'v1\'s: in place');
// The diff not read, no answer at all: the Mac not reached (not something that couldn't be sent)
const dx = vm.createContext({ $, t: s => s, cur: a(2), viewNow: () => ({ on: 2 }), fetch: () => Promise.reject(new Error('off')) });
vm.runInContext(src('02-list.js').match(/^const unread = .*$/m)[0], dx);
Object.assign(dx, { el: (tag, p, ...kids) => ({ tag, ...p, kids, append(...k) { kids.push(...k); } }), byName: () => 0 });
vm.runInContext(src('04-diff.js').match(/^const TEXTY = .*$/m)[0] + src('04-diff.js').match(/^const STATUS[^]*?^}$/m)[0], dx);
dx.openDiff().then(async () => {
  assert.equal($('#df-what').textContent, 'サーバーに接続できません。Tailscale の接続を確認してください。');
  // An answer that comes after another diff was asked for isn't put in that one's dialog. A file empty before (no was_size),
  // large now: not offered to compare
  const wait = []; let list; dx.fetch = () => new Promise(r => wait.push(r)); $('#df-list').replaceChildren = (...x) => { list = x; };
  const say = (i, from) => wait[i]({ ok: true, json: async () => ({ from, to: from + 1, files: [{ name: 'd.json', status: 'changed', size: 40e6 }, { name: 'e.json', status: 'changed', size: 9 }] }) });
  const old = dx.openDiff(), now = dx.openDiff(); say(1, 7); await now; say(0, 3); await old;
  assert.match($('#df-what').textContent, /^v7 → v8/);
  assert.deepEqual(list.slice(0, 2).map(li => li.kids.at(-1).tag), ['span', 'button']);
}).catch(e => { console.error(e); process.exit(1); });
// A day says its year when it isn't this one's
const days = vm.runInNewContext(src('01-shared.js').match(/^const dayOf = .*$/m)[0] + 'dayOf', { LANG: 'ja' }), y = new Date().getFullYear();
assert.deepEqual([days(`${y}-03-05T12:00:00`), days(`${y - 1}-03-05T12:00:00`), days(`${y - 1}-03-05T12:00:00`, 'numeric')], ['3月5日', `${y - 1}年3月5日`, `${y - 1}/3/5`]);

// A folded phone's stage: 466 × 600, 58 of it under 保存 and the zoom, the tools from 530. The buttons are 220 × 46
const R = { W: 466, over: 58, under: 530 }, w = 220, h = 46;
const at = (x, top, bottom) => { const p = inkSelAt({ x, top, bottom }, w, h, R);
  assert.ok(p.x - w / 2 >= 8 && p.x + w / 2 <= R.W - 8 && p.y >= R.over && p.y + h <= R.under, `in sight: ${JSON.stringify(p)} for ${x} ${top} ${bottom}`); return p; };
assert.equal(at(233, 300, 340).y, 246, 'above it');
assert.equal(at(233, 70, 110).y, 118, 'near the top: below it, not under 変更を捨てる');
at(20, 300, 340); at(450, 300, 340); // at the edges
at(233, -300, 2000); at(233, -300, -100); at(233, 900, 990); // larger than the stage, or out of it

// A page left open across an upgrade: a build of the server other than the page's own (ui.go puts it in the page)
// offers a reload, not in the app's web view (02-list.js). The first answer too: upgraded as the page was read
const nv = { hidden: true }, cls = new Set(), lx = vm.createContext({ $: () => nv, document: { documentElement: { dataset: { build: 'v1.0' } }, body: { classList: { contains: c => cls.has(c) } } } });
vm.runInContext(src('02-list.js').match(/^const pageVer[^]*?^}$/m)[0], lx);
const said = v => { lx.newVersion(v); return !nv.hidden; };
assert.deepEqual(['v1.1', 'v1.0', '', 'v1.1', 'v1.0'].map(said), [true, false, false, true, false], 'another first, its own, none, another, its own again');
cls.add('embed'); assert.equal(said('v1.1'), false, 'the app reloads its own');
// An English plural's s, by its number
const tx = vm.createContext({ JA: false, EN: { 'n': '{0} item[s]', 'm': '{0} file[s] · {1}' } });
vm.runInContext(src('01-shared.js').match(/^const t = .*$/m)[0] + '\n;globalThis.t = t', tx);
assert.deepEqual([tx.t('n', 1), tx.t('n', 2), tx.t('n', 0), tx.t('m', 1, '3 MB')], ['1 item', '2 items', '0 items', '1 file · 3 MB']);
console.log('Viewer: a version playing kept, a selection\'s buttons in sight, a new version said passed.');
