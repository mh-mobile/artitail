// The board editor (14-board.js, 14-board-conflict.js) under random sequences, against a fake server that answers as
// store.Publish does: a key sent again is replayed before base_version is looked at (the same body: what it made; another
// body: 400; what it made deleted since: 410), a stale base_version is 409, over opens the comments done in the versions
// saved over again. Each run: edits, undo, redo, saves (answered, answer lost after the commit, 408, 5xx before it, 502
// after it), an agent's versions, versions deleted, the page told late or never, reloads (a new page on the same
// storage) and a second tab writing the draft. After each step:
// I1 the board the user last made is the draft kept in this browser, or the latest of their versions (never neither)
// I2 no agent's version is saved over, its change lost, without the conflict review of it (answered 上書きして保存)
//    (and then the comments done in the versions lost to it, and only those, are open again: over)
// I3 a save is made once: no key makes two versions, none is refused as another body, a save whose answer was lost is
//    never made again with a new key, and the review is never asked over one's own save
// BOARD_SEED=<n> runs that seed alone (printed on a failure, with its steps); BOARD_RUNS=<n> runs n from 1.
const fs = require('fs'), vm = require('vm');
process.exitCode = 1; // till the end is reached: an await never answered ends node quietly

class Element {
  constructor(tag = 'div', props = {}, ...children) {
    Object.assign(this, {tag, tagName: tag.toUpperCase(), children: [], style: {setProperty() {}}, dataset: {}, attrs: {}, listeners: {}, isConnected: true, clientWidth: 900, clientHeight: 700}, props);
    const classes = new Set((this.className || '').split(' '));
    this.classList = {contains: c => classes.has(c), add: c => classes.add(c), remove: c => classes.delete(c), toggle: (c, on) => on ? classes.add(c) : classes.delete(c)};
    this.append(...children);
  }
  append(...children) { for (const c of children) { this.children.push(c); if (c && typeof c === 'object') c.parent = this; } }
  replaceChildren(...children) { for (const c of this.children) if (c instanceof Element) c.isConnected = false; this.children = []; for (const c of children) if (c instanceof Element) c.isConnected = true; this.append(...children); }
  remove() { if (this.parent) this.parent.children = this.parent.children.filter(c => c !== this); }
  matches(s) { return s.startsWith('.') ? this.classList.contains(s.slice(1)) : this.tag === s; }
  closest(s) { return s.split(',').some(x => this.matches(x.trim())) ? this : this.parent?.closest(s); }
  querySelectorAll(s) { return this.children.flatMap(c => c instanceof Element ? [...(c.matches(s) ? [c] : []), ...c.querySelectorAll(s)] : []); }
  querySelector(s) { return this.querySelectorAll(s)[0]; }
  setAttribute(k, v) { this.attrs[k] = v; if (k === 'class') for (const c of v.split(' ')) this.classList.add(c); }
  getAttribute(k) { return this.attrs[k]; }
  cloneNode() { const e = new Element(this.tag, {}, ...this.children.map(c => c instanceof Element ? c.cloneNode() : c)); for (const k in this.attrs) e.setAttribute(k, this.attrs[k]); return e; }
  addEventListener(k, f) { this.listeners[k] = f; }
  getBoundingClientRect() { return {left: 0, top: 0}; }
  setPointerCapture() {}
  focus() {}
  showModal() { this.open = true; }
  close() { this.open = false; this.listeners.close?.(); }
  contains(e) { return e === this || this.children.some(c => c instanceof Element && c.contains(e)); }
}
const shared = fs.readFileSync('ui/js/01-shared.js', 'utf8');
const scripts = [['01-shared.js', shared.match(/^const KINDS = .*$/m)[0] + '\n' + shared.match(/^const kind = .*$/m)[0] + '\n' + shared.match(/^const errWords[^]*?^const reach.*$/m)[0]],
  ...['14-board.js', '14-board-conflict.js', '15-ink.js'].map(f => [f, fs.readFileSync('ui/js/' + f, 'utf8')]),
  // the review's 上書きして保存 (harness.reviewing): the version it pins; each review, as it is asked for
  ['harness', 'const realSave = bdSave, realConflict = bdConflict; bdSave = (over, carry, auto) => { if (over && harness.reviewing) harness.reviewed(over); return realSave(over, carry, auto); }; bdConflict = () => { if (bd?.draft) harness.asked(bd.draft); return realConflict(); };'],
].map(([filename, s]) => new vm.Script(s, {filename}));
const canon = v => JSON.stringify(v, (_, x) => x && typeof x === 'object' && !Array.isArray(x) ? Object.fromEntries(Object.keys(x).sort().map(k => [k, x[k]])) : x, 2);
const mulberry = a => () => { a |= 0; a = a + 0x6D2B79F5 | 0; let t = Math.imul(a ^ a >>> 15, 1 | a); t = t + Math.imul(t ^ t >>> 7, 61 | t) ^ t; return ((t ^ t >>> 14) >>> 0) / 4294967296; };
const marker = b => +(b.nodes || []).find(n => n.id === 'm')?.text.slice(1); // the node only agents write: the version that wrote it last
const seen = {replayed: 0, overwritten: 0, gone: 0, cut: 0, failed: 0, stale: 0, redoBehind: 0, reloaded: 0, reopened: 0};

async function runOnce(seed) {
  const rnd = mulberry(seed), idRnd = mulberry(seed ^ 0x5bd1e995), pick = l => l[Math.floor(rnd() * l.length)];
  const steps = [], bad = [];
  // The server: versions (numbers never reused), the keys it was sent and what each made, the comments
  const vs = [{version: 1, by: 'agent', board: {nodes: [...'abc'].map((id, i) => ({id, type: 'text', text: id, x: i * 300, y: 0, width: 100, height: 100})).concat({id: 'm', type: 'text', text: 'v1', x: 0, y: 300, width: 100, height: 60}),
    edges: [{id: 'l', fromNode: 'a', toNode: 'b'}]}}];
  let top = 1, agents = 0, edits = 0, fault = null, inflight = 0, events = 0, intent = null, reviewing = false;
  const reqs = new Map(), heard = new Set(), reviewed = new Set(), comments = [{id: 'c0', done_in: 0}];
  const latest = () => vs.at(-1), find = v => vs.find(x => x.version === v), deleted = [];
  const meta = () => ({id: 'test', title: 'B', version: latest().version, versions: vs.map(x => ({version: x.version, entry: 'b.canvas', files: ['b.canvas']})), comments: structuredClone(comments)});
  const reply = (status, body) => ({ok: status < 300, status, json: async () => body, text: async () => typeof body === 'string' ? body : JSON.stringify(body)});
  const unheard = () => vs.filter(x => x.by === 'user' && !heard.has(x.key));
  async function post(o, f) {
    const fd = o.body, key = o.headers['Idempotency-Key'], base = +fd.get('base_version'), over = fd.get('over'), files = fd.getAll('file');
    const text = await files[0].text(), board = JSON.parse(text);
    const sum = JSON.stringify([fd.get('id'), fd.get('entry'), fd.get('keep_files'), files.map(x => x.name), text]); // not base_version nor over: the store leaves them out (aside, mcp.go)
    if (f === 'offline') throw Error('offline'); // never reached it
    if (f === '408') return seen.cut++, reply(408, 'body cut short');
    if (f === '5xx') return seen.failed++, reply(503, 'unavailable');
    const was = reqs.get(key);
    if (was) {
      if (!find(was.v)) return seen.gone++, reply(410, 'deleted since');
      if (was.sum !== sum) return bad.push('I3: key ' + key + ' sent again with another body (400)'), reply(400, 'reused');
      if (f === 'lost') throw Error('offline');
      seen.replayed++; heard.add(key);
      return reply(200, {artifact: meta(), version: was.v});
    }
    if (base !== latest().version) return reply(409, 'behind');
    if (over != null && !(+over >= 1 && +over < base)) return bad.push('over ' + over + ' with base ' + base), reply(400, 'over');
    const B = latest(), v = ++top;
    // an agent's change it has lost (its own, or one a version of the user's had): the board has none of it, nor of a later
    // agent's (deleted since, once seen)
    if (marker(board) < marker(B.board) && !reviewed.has(B.version)) bad.push(`I2: v${v} saved over v${B.version} (v${marker(B.board)}'s change) from v${marker(board)}'s, unreviewed`);
    for (const x of unheard()) if (canon(x.board) === canon(board)) bad.push(`I3: v${x.version}'s save (its answer lost) made again as v${v}, with a new key`);
    if (reviewed.has(B.version)) seen.overwritten++;
    vs.push({version: v, by: 'user', key, board, base});
    reqs.set(key, {sum, v});
    const did = comments.filter(c => find(c.done_in)).map(c => [c, c.done_in]); // (one whose version is deleted: nothing to tell it by)
    for (const c of comments) if (over != null && c.done_in > +over) c.done_in = 0;
    // (needlessly: only a draft redone over a newer version, then undone to it: that one's board, still on the draft's base)
    for (const [c, by] of did) if (c.done_in ? by > marker(board) : by <= marker(board) && +over !== draft()?.base) bad.push(`over ${over}: ${c.id}, done in v${by}, is ${c.done_in ? 'done still' : 'open again'}, the board saved having v${marker(board)}'s change`);
    seen.reopened += did.filter(([c]) => !c.done_in).length;
    steps.push(`  → v${v} made (key ${key.slice(0, 4)}, base ${base}${over != null ? ', over ' + over : ''})${f === 'lost' || f === 'bad' ? ', answer ' + f : ''}`);
    if (f === 'lost') throw Error('offline');
    if (f === 'bad') return reply(502, 'bad gateway');
    heard.add(key);
    return reply(200, {artifact: meta(), version: v});
  }
  async function serve(p, u, o = {}) {
    if (p.dead) return new Promise(() => {}); // a page closed hears nothing
    // drawn now, before any await: a seed's steps come again as they were
    // a board read failing once one is drawn (a newer version, offline): often, as that is where pages go wrong
    const f = o.method === 'POST' ? (fault ?? (rnd() < 0.8 ? 'ok' : pick(['lost', '408', '5xx', 'bad', 'offline']))) : rnd() < (u.startsWith('/f/') && p.bd?.()?.data ? 0.15 : 0.03) ? 'offline' : 'ok';
    if (o.method === 'POST') fault = null;
    inflight++;
    try {
      if (o.method === 'POST') return await post(o, f);
      if (f === 'offline') throw Error('offline');
      if (o.method) throw Error('unexpected ' + o.method + ' ' + u);
      if (u === '/api/artifacts/test') return reply(200, {artifact: meta()});
      const m = /^\/f\/(\d+)\/b\.canvas$/.exec(u), x = m && find(+m[1]);
      if (m) return x ? reply(200, JSON.stringify(x.board, null, 1)) : reply(404, 'not found');
      throw Error('unexpected GET ' + u);
    } finally { inflight--; }
  }

  // This browser's storage, shared by its pages; another page's write is told to the others (the storage event)
  const kept = new Map(), pages = [];
  const store = p => ({
    getItem: k => kept.has(k) ? kept.get(k) : null,
    setItem: (k, v) => { if (p.dead || kept.get(k) === String(v)) return; kept.set(k, String(v)); tell(p, k); },
    removeItem: k => { if (p.dead || !kept.has(k)) return; kept.delete(k); tell(p, k); },
  });
  const tell = (p, key) => { for (const q of pages) if (q !== p && !q.dead) { events++; setImmediate(() => { events--; if (!q.dead) for (const f of q.on.storage || []) f({key}); }); } };
  const draft = () => { try { return JSON.parse(kept.get('artitail.board.test')); } catch { return null; } };
  const harness = {get reviewing() { return reviewing; }, reviewed: v => reviewed.add(v),
    asked: d => { const newer = vs.filter(x => x.version > d.base); if (newer.length && newer.every(x => x.by === 'user')) bad.push(`I3: the review asked for over one's own v${newer.map(x => x.version)}`); }};
  function open() {
    const view = new Element(), body = new Element(), on = {}, p = {dead: false, on, body};
    const ctx = vm.createContext({console, structuredClone, atob, btoa, TextEncoder, TextDecoder, Set, Map, WeakMap, URL, Uint8Array, FormData, Blob, AbortController, setTimeout, clearTimeout, harness,
      crypto: {getRandomValues: a => { for (let i = 0; i < a.length; i++) a[i] = idRnd() * 256; return a; }},
      document: {createElementNS: (_, tag) => new Element(tag), body, activeElement: body, addEventListener() {}, removeEventListener() {}},
      $: s => s === '#body' ? view : s === '#ai' ? {open: false, dataset: {}} : null, el: (...a) => new Element(...a), icon: () => new Element(), tell() {},
      t: (s, ...a) => s.replace(/\{(\d+)\}/g, (_, n) => a[+n]), addEventListener: (k, f) => { (on[k] ||= []).push(f); }, removeEventListener: (k, f) => { on[k] = (on[k] || []).filter(g => g !== f); },
      localStorage: store(p), fileURL: (id, v, f) => `/f/${v}/${f}`, cmOnShow() {}, cur: null, shown: 'test/board', parked: null, aiSt: {owner: true},
      location: {hash: '#test'}, parseHash: () => ({id: 'test'}), alert: m => steps.push('  said: ' + m), confirm: () => true,
      put: m => draw(m), fetchOne: () => { p.show(); }, show: () => draw(ctx.cur), fetch: (u, o) => serve(p, u, o)}); // put: apply() → show()
    for (const s of scripts) s.runInContext(ctx);
    // show(): the latest of the artifact known drawn (board() reads it); fresh the first time, as shown was another's
    let fresh = true;
    const draw = m => { ctx.cur = m; const f = fresh; fresh = false; return ctx.board(m, m.versions.find(x => x.version === m.version), f); };
    Object.assign(p, {ctx, run: s => vm.runInContext(s, ctx), show: async () => { // fetchOne
      const r = await ctx.fetch('/api/artifacts/test').catch(() => null); // not read: at the next
      if (r?.ok && !p.dead) await draw((await r.json()).artifact);
    }});
    p.bd = () => p.run('bd');
    pages.push(p);
    p.show();
    return p;
  }
  // Till nothing is under way: no request unanswered, no storage event untold, no save of a page's
  const drain = async () => {
    for (let i = 0; i < 1000; i++) {
      await new Promise(setImmediate);
      if (!inflight && !events && pages.every(p => p.dead || !p.bd()?.busy)) return;
    }
    throw Error('never settled');
  };
  // The conflict review, when one is open: 上書きして保存 (sometimes an agent's version first: asked again), or キャンセル
  const answer = async p => {
    for (let round = 0; ; round++) {
      const d = p.body.querySelector('.board-conflict');
      if (!d?.open || p.dead) return;
      const b = text => d.querySelectorAll('button').find(x => x.textContent === text), over = b('上書きして保存');
      if (!over.disabled && round < 4 && rnd() < 0.75) {
        if (rnd() < 0.15) agent();
        steps.push('  review: 上書きして保存');
        reviewing = true; over.onclick(); reviewing = false;
      } else { steps.push('  review: キャンセル'); b('キャンセル').onclick(); }
      await drain();
    }
  };
  const tellSome = () => { for (const p of pages) if (!p.dead && rnd() < 0.6) p.show(); };
  function agent() {
    const b = structuredClone(latest().board), others = b.nodes.filter(n => n.id !== 'm');
    b.nodes.find(n => n.id === 'm').text = 'v' + (top + 1); agents++;
    if (others.length && rnd() < 0.5) pick(others).text = 'agent' + agents;
    vs.push({version: ++top, by: 'agent', board: b});
    if (rnd() < 0.3) comments.push({id: 'c' + top, done_in: top});
    steps.push(`  agent: v${top}`);
  }
  // A user's edit, undo or redo in page p: what it shows after it is what they meant (nothing, when it is the version shown
  // with nothing to keep: undone back to it)
  const act = (p, name, f) => {
    const bd = p.bd();
    if (!bd?.data) return steps.push(name + ': no board');
    const before = canon(bd.data);
    f(bd);
    const now = canon(p.bd().data), d = p.bd().draft;
    steps.push(`${name} in page ${pages.indexOf(p)}: ${now === before ? 'nothing' : 'shown'}${d ? ` (draft on v${d.base})` : ''}`);
    if (now === before) return;
    const shown = find(p.bd().dataV) || deleted.find(x => x.version === p.bd().dataV); // deleted since, unknown here: as it was
    intent = !d && !unheard().length && shown && now === canon(shown.board) ? null : now;
  };
  const edit = p => act(p, 'edit', () => p.ctx.bdEdit(b => {
    const n = ++edits, others = (b.nodes ||= []).filter(x => x.id !== 'm'), how = rnd();
    if (how < 0.5 && others.length) pick(others).text = 'u' + n;
    else if (how < 0.7 && others.length) pick(others).x += 10;
    else if (how < 0.9 || !others.length) b.nodes.push({id: 'n' + n, type: 'text', text: 'u' + n, x: n * 10, y: 500, width: 100, height: 60});
    else { const x = pick(others); b.nodes = b.nodes.filter(y => y !== x); b.edges = (b.edges || []).filter(e => e.fromNode !== x.id && e.toNode !== x.id); }
  }));

  let tab = open();
  await drain();
  const ops = {
    edit: [30, () => edit(tab)],
    undo: [8, () => { const all = rnd() < 0.4; act(tab, all ? 'undo all' : 'undo', bd => { for (let n = bd.past.length; n-- > 0 && (tab.ctx.bdUndo(), all && bd.draft);); }); }], // all: back to the version (each step at most once: one refused takes none)
    redo: [5, () => act(tab, 'redo', bd => { const undone = !bd.draft && bd.undone; tab.ctx.bdRedo(); if (undone && bd.draft?.base < bd.latest) seen.redoBehind++; })], // the draft back on its own base
    save: [18, () => { fault = pick(['ok', 'ok', 'ok', 'lost', 'lost', '408', '5xx', 'bad', 'offline']); steps.push(`save in page ${pages.indexOf(tab)} (${fault})`); tab.ctx.bdSave(); }],
    agent: [9, () => { agent(); tellSome(); }],
    delete: [5, () => {
      if (vs.length < 2) return;
      const x = unheard().length && rnd() < 0.5 ? pick(unheard()) : pick(vs), d = draft(); // often one made by a save not heard of
      vs.splice(vs.indexOf(x), 1); deleted.push(x);
      steps.push(`delete v${x.version} (${x.by})`);
      // a version of theirs the page knew was made, deleted: nothing is owed (one never heard of: the draft keeps it)
      if (canon(x.board) === intent && (x.by === 'agent' || heard.has(x.key)) && !(d && canon(d.board) === intent)) intent = null;
      tellSome();
    }],
    refresh: [6, () => { steps.push('told'); tellSome(); }],
    // a version comes, and is shown, as one undone back to the version (or not) is done again
    newer: [4, () => { agent(); for (const p of pages) if (!p.dead) p.show(); return 'redo'; }],
    reload: [5, () => { const i = pages.indexOf(tab); tab.dead = true; seen.reloaded++; steps.push(`reload page ${i}`); tab = open(); pages.splice(i, 1, pages.pop()); }],
    tab: [5, () => {
      const other = pages.find(p => p !== tab && !p.dead);
      steps.push(other ? 'the other tab' : 'a second tab');
      tab = other || open();
      return 'edit';
    }],
  };
  const table = Object.entries(ops).flatMap(([name, [w]]) => Array(w).fill(name));
  for (let i = 0; i < 30; i++) {
    const name = tab.run('bdStale.has("test")') && rnd() < 0.7 ? 'reload' : pick(table); // another tab's now: 再読み込み, mostly
    const then = ops[name][1]();
    if (typeof then === 'string') { await drain(); ops[then][1](); }
    await drain();
    fault = null;
    for (const p of pages) if (!p.dead) await answer(p);
    if (pages.some(p => !p.dead && p.run('bdStale.has("test")'))) seen.stale++;
    // I1: what was last meant is the draft kept, or the latest of the user's versions (or the latest: nothing to save)
    const d = draft(), mine = vs.filter(x => x.by === 'user').at(-1);
    if (intent != null && !(d && canon(d.board) === intent) && !(mine && canon(mine.board) === intent) && canon(latest().board) !== intent)
      bad.push('I1: the board last made is neither the draft nor a version: ' + intent.replace(/\s+/g, ''));
    if (bad.length) {
      console.error(`seed ${seed}: ${bad.join('\n')}\n` + steps.join('\n'));
      return false;
    }
  }
  return true;
}

let current;
process.on('unhandledRejection', e => { console.error('seed ' + current + ':', e); process.exit(1); });
(async () => {
  const one = process.env.BOARD_SEED, runs = one ? [+one] : Array.from({length: +(process.env.BOARD_RUNS || 200)}, (_, i) => i + 1);
  for (const seed of runs) if (current = seed, !await runOnce(seed)) return;
  // each kind of trouble met at least once, or the runs prove less than they say
  if (!one) for (const [k, n] of Object.entries(seen)) if (!n) return console.error('never met: ' + k, seen);
  console.log(`Board random: ${runs.length} runs of 30 steps, I1–I3 held`, JSON.stringify(seen));
  process.exitCode = 0;
})().catch(e => console.error(e));
