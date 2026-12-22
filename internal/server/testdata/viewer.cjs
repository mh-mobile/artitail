// The viewer's parts that need no page (03-viewer.js, 15-ink.js, 02-list.js): which version stays on the screen, where a selection's buttons go.
const assert = require('assert'), fs = require('fs'), vm = require('vm');
const src = f => fs.readFileSync('ui/js/' + f, 'utf8'), fn = (f, name) => src(f).match(new RegExp('^function ' + name + '\\([\\s\\S]*?\\n}', 'm'))[0];
let media = null;
const ctx = vm.createContext({ shown: 'a/2', player: () => media });
vm.runInContext(fn('03-viewer.js', 'playing') + fn('15-ink.js', 'inkSelAt') + ';globalThis.f = { playing, inkSelAt }', ctx);
const { playing, inkSelAt } = ctx.f, a = v => ({ id: 'a', version: v, versions: [1, 2, 3].filter(x => x <= v).map(version => ({ version })) });
const m = o => { media = { paused: false, ended: false, currentTime: 0, ...o }; };

m(); assert.equal(playing(a(3)), 2, 'v3 came while v2 plays: v2 plays on');
assert.equal(playing(a(2)), 0, 'the latest itself');
m({ paused: true, currentTime: 40 }); assert.equal(playing(a(3)), 2, 'paused part way: its place kept');
m({ paused: true, currentTime: 0.1 }); assert.equal(playing(a(3)), 0, 'not begun: the new one');
m({ paused: true, ended: true, currentTime: 60 }); assert.equal(playing(a(3)), 0, 'heard to its end: the new one');
m(); assert.equal(playing({ id: 'b', version: 3, versions: [{ version: 2 }] }), 0, 'another artifact');
assert.equal(playing({ id: 'a', version: 3, versions: [{ version: 3 }] }), 0, 'v2 deleted');
media = null; assert.equal(playing(a(3)), 0, 'no video or sound');

// Done (完了, e), or all deleted, up to the version on the screen: one held as a newer came (playing, or played to its
// end) doesn't take the newer, unseen one with it; opened by its address, or shown as the latest (bdHome), the latest
const sx = vm.createContext({ shown: 'a/2', bd: null, hash: {}, parseHash: () => sx.hash, bdHome: a => a.home || a.version });
vm.runInContext(src('03-viewer.js').match(/^const onScreen = .*$/m)[0] + src('13-comments.js').match(/^const upTo = .*$/m)[0] + ';globalThis.upTo = upTo', sx);
assert.equal(sx.upTo(a(3)), 2, 'v2 on the screen as v3 came');
sx.shown = 'a/3'; assert.equal(sx.upTo(a(3)), 3, 'the latest itself');
sx.shown = 'a/2'; sx.hash = { v: 2 }; assert.equal(sx.upTo(a(3)), 3, 'opened by its address');
sx.hash = {}; sx.shown = 'a/2/3'; assert.equal(sx.upTo({ ...a(3), home: 2 }), 3, 'a whiteboard\'s draft under a page: as the latest');
sx.shown = 'a/board'; sx.bd = { art: 'a', v: 2 }; assert.equal(sx.upTo(a(3)), 2, 'a board: as read'); sx.bd.v = 3; assert.equal(sx.upTo(a(3)), 3);
sx.shown = 'b/2'; assert.equal(sx.upTo(a(3)), 3, 'another\'s on the screen');
// 削除 (all of it): refused by the server if one newer than that on the screen came
const on = {}, any = () => new Proxy({}, { get: (t, k) => k in t ? t[k] : k === 'addEventListener' ? (e, f) => { on[e] = f; } : k === 'showModal' ? () => {} : undefined, set: (t, k, v) => (t[k] = v, true) });
Object.assign(sx, { $: s => s === '#ver' ? { value: '2' } : any(), t: s => s, cur: a(3), shown: 'a/2', hash: {}, bd: null, rmHow() {} });
vm.runInContext(src('06-versions.js').match(/^let rmTarget[^]*?^\}\);$/m)[0] + ';globalThis.rm = () => rmTarget', sx);
on.click(); assert.equal(sx.rm().latest, 2, 'v2 on the screen as v3 came');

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
console.log('Viewer: a version playing kept, a selection\'s buttons in sight, a new version said passed.');
