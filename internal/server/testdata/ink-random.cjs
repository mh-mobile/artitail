// A whiteboard's save (15-ink.js: inkSave, inkSend, inkMerge) under random sequences, against a fake server that answers
// as store.Publish does (board-random.cjs). Each run: strokes drawn, changed and rubbed out, saves (answered, the answer
// lost or cut after the commit, 408, 5xx before it, offline), an agent's versions, versions deleted, reloads (the
// draft and the save not answered are all that is left). After each step:
// I1 a save said to be done has every stroke of the user's as drawn, and none they rubbed out
// I2 an agent's stroke the user never touched is in every version after it, unless they answered to save over it
// I3 a save is made once: no key makes two versions or is sent with another body, and one whose answer was lost isn't
//    made again with a new key
// INK_SEED=<n> runs that seed alone (printed on a failure, with its steps); INK_RUNS=<n> runs n from 1.
const fs = require('fs'), vm = require('vm');
process.exitCode = 1; // till the end is reached: an await never answered ends node quietly
const shared = fs.readFileSync('ui/js/01-shared.js', 'utf8');
const scripts = [shared.match(/^const KINDS = .*$/m)[0] + '\n' + shared.match(/^const kind = .*$/m)[0] + '\n' + shared.match(/^const errWords[^]*?^const reach.*$/m)[0],
  fs.readFileSync('ui/js/14-board.js', 'utf8'), fs.readFileSync('ui/js/15-ink.js', 'utf8')].map(s => new vm.Script(s));
const mulberry = a => () => { a |= 0; a = a + 0x6D2B79F5 | 0; let t = Math.imul(a ^ a >>> 15, 1 | a); t = t + Math.imul(t ^ t >>> 7, 61 | t) ^ t; return ((t ^ t >>> 14) >>> 0) / 4294967296; };
const seen = {merged: 0, over: 0, refused: 0, replayed: 0, gone: 0, lost: 0, failed: 0, resent: 0, reloaded: 0};

async function runOnce(seed) {
  const rnd = mulberry(seed), pick = l => l[Math.floor(rnd() * l.length)], steps = [], bad = [];
  const stroke = (id, n) => ({id, tool: 'pen', color: 'ink', width: 4, pts: [[n, 0], [n, 10]]}), J = s => JSON.stringify(s);
  let top = 1, n = 0, fault = 'ok', page, asked = false;
  const vs = [{version: 1, by: 'agent', text: ''}], gone = [], reqs = new Map(), heard = new Set(), kept = new Map();
  const latest = () => vs.at(-1), find = v => vs.find(x => x.version === v);
  const meta = () => ({id: 'w', version: latest().version, versions: vs.map(x => ({version: x.version, entry: 'w.ink'}))});
  const reply = (status, body) => ({ok: status < 300, status, json: async () => structuredClone(body), text: async () => typeof body === 'string' ? body : JSON.stringify(body)});
  async function serve(u, o = {}) {
    if (o.method !== 'POST') {
      if (rnd() < 0.08) throw Error('offline');
      if (u === '/api/artifacts/w') return reply(200, {artifact: meta()});
      const x = find(+/^\/f\/(\d+)\//.exec(u)[1]);
      return x ? reply(200, x.text) : reply(404, 'not found');
    }
    const f = fault, fd = o.body, key = o.headers['Idempotency-Key'], base = +fd.get('base_version'), text = await fd.get('file').text();
    if (f === 'offline') throw Error('offline');
    if (f === '408' || f === '5xx') return seen.failed++, reply(f === '408' ? 408 : 503, 'no');
    const was = reqs.get(key);
    if (was) {
      if (was.text !== text) bad.push('I3: a key sent with another body');
      if (!find(was.v)) return seen.gone++, page.forgot = true, reply(410, 'deleted since');
      seen.replayed++; heard.add(key);
      return reply(200, {artifact: meta(), version: was.v});
    }
    if (base !== latest().version) return reply(409, 'behind');
    for (const [k, r] of reqs) if (!heard.has(k) && find(r.v) && r.text === text) bad.push(`I3: v${r.v}'s save (its answer lost) made again`);
    // what the user never touched: as the latest has it, whoever wrote it, or said to be saved over
    const now = new Map(ink(text).map(s => [s.id, J(s)])), was1 = new Map(ink(latest().text).map(s => [s.id, J(s)]));
    if (!asked) for (const id of new Set([...now.keys(), ...was1.keys()])) if (!page.touched.has(id) && now.get(id) !== was1.get(id)) bad.push(`I2: ${id} isn't in v${top + 1} as in v${latest().version}`);
    vs.push({version: ++top, by: 'user', text}); reqs.set(key, {v: top, text});
    steps.push(`  → v${top} made (${f})`);
    if (f === 'lost') { seen.lost++; throw Error('offline'); }
    if (f === 'bad') return seen.lost++, reply(502, 'bad gateway');
    heard.add(key);
    return reply(200, {artifact: meta(), version: top});
  }
  const ctx = vm.createContext({console, structuredClone, atob, btoa, TextEncoder, TextDecoder, Set, Map, WeakMap, URL, Uint8Array, FormData, Blob, AbortController, setTimeout, clearTimeout,
    crypto: {getRandomValues: a => { for (let i = 0; i < a.length; i++) a[i] = rnd() * 256; return a; }}, document: {}, el() {}, icon() {}, tell() {}, $: () => null, cur: null, aiSt: {owner: true},
    t: (s, ...a) => s.replace(/\{(\d+)\}/g, (_, i) => a[+i]), addEventListener() {}, removeEventListener() {}, alert: m => steps.push('  said: ' + m), fileURL: (id, v, f) => `/f/${v}/${f}`, fetch: serve,
    confirm: () => { const yes = rnd() < 0.6; steps.push('  overwrite: ' + yes); yes ? (seen.over++, asked = true) : seen.refused++; return yes; },
    localStorage: {getItem: k => kept.get(k) ?? null, setItem: (k, v) => kept.set(k, String(v)), removeItem: k => kept.delete(k)}});
  for (const s of scripts) s.runInContext(ctx);
  const run = s => vm.runInContext(s, ctx), KEY = 'artitail.ink.w', REC = run('inkRecKey')('w'), text = ss => run('inkText')(ss), ink = s => run('inkRead')(s);
  vs[0].text = text([stroke('g0', 0)]);
  // The page as whiteboard() has it: the strokes shown, what they were made from, and the user's own changes since
  const fresh = () => ({from: {base: latest().version, strokes: ink(latest().text)}, mine: ink(latest().text), touched: new Set(), out: new Set()});
  page = fresh();
  const keep = () => kept.set(KEY, J({base: page.from.base, entry: 'w.ink', text: text(page.mine)}));
  // Whether a version of the user's since the draft's (its answer lost) had the stroke so, and an agent's after it hasn't
  const all = () => [...vs, ...gone].sort((a, b) => a.version - b.version), has = (x, id, as) => ink(x.text).some(s => s.id === id && J(s) === as);
  const saw = (id, as) => all().some(x => x.by === 'user' && x.version > page.from.base && has(x, id, as) && all().some(y => y.by === 'agent' && y.version > x.version && !has(y, id, as)));
  const save = async send => {
    asked = false;
    const sent = page.mine, r = await send().catch(e => { steps.push('  failed: ' + e.message); return null; });
    if (!r) return;
    const at = new Map(r.strokes.map(s => [s.id, J(s)])), v = new Map(ink(find(r.version).text).map(s => [s.id, J(s)]));
    // (unless it was in a version already, its answer lost, and an agent changed it there since)
    for (const s of sent) if (page.touched.has(s.id) && !saw(s.id, J(s)) && (at.get(s.id) !== J(s) || v.get(s.id) !== J(s))) bad.push(`I1: ${s.id} isn't in v${r.version} as drawn`);
    // (unless its save's version was deleted: the record of what was sent goes with it, and what an agent's version kept of
    // it is taken for the agent's own: it comes back, seen, rather than being lost)
    for (const id of page.out) if (v.has(id) && !page.forgot) bad.push(`I1: ${id}, rubbed out, is in v${r.version}`);
    if (r.strokes.length > sent.length) seen.merged++;
    kept.delete(KEY);
    page = {from: {base: r.version, strokes: r.strokes}, mine: r.strokes, touched: new Set(), out: new Set()};
  };
  const ops = {
    draw: [30, () => { const s = stroke('u' + ++n, n); page.mine = [...page.mine, s]; page.touched.add(s.id); keep(); }],
    change: [8, () => { if (!page.mine.length) return; const s = pick(page.mine); page.mine = page.mine.map(x => x === s ? {...s, pts: [[++n, 5], [n, 9]]} : x); page.touched.add(s.id); keep(); }],
    rub: [8, () => { if (!page.mine.length) return; const s = pick(page.mine); page.mine = page.mine.filter(x => x !== s); page.touched.add(s.id); page.out.add(s.id); keep(); }],
    save: [25, async () => {
      if (!kept.has(KEY)) return;
      fault = pick(['ok', 'ok', 'ok', 'lost', 'lost', 'bad', '408', '5xx', 'offline']); steps.push('save: ' + fault);
      await save(() => ctx.inkSave('w', 'w.ink', page.from, page.mine)); fault = 'ok';
    }],
    agent: [14, () => {
      let ss = ink(latest().text); const how = rnd();
      if (how < 0.25 && ss.length) { const s = pick(ss); ss = ss.map(x => x === s ? {...s, pts: [[++n, 7], [n, 8]]} : x); }
      else if (how < 0.4 && ss.length) { const s = pick(ss); ss = ss.filter(x => x !== s); }
      else ss = [...ss, stroke('g' + ++n, n)];
      vs.push({version: ++top, by: 'agent', text: text(ss)}); steps.push('agent: v' + top);
    }],
    remove: [4, () => { if (vs.length > 1) { const [x] = vs.splice(Math.floor(rnd() * vs.length), 1); gone.push(x); steps.push('delete v' + x.version); } }],
    reload: [9, async () => { // the draft kept, and a save not answered sent again when a newer version than its base is there
      seen.reloaded++; steps.push('reload');
      const d = run('inkDraft')('w'), rec = run('inkKept')(REC);
      if (!d) { page = fresh(); return; }
      page = {...page, from: {base: d.base, strokes: d.base === latest().version ? ink(latest().text) : null}, mine: d.strokes};
      if (rec && latest().version > rec.base && d.text === (rec.mine || rec.text)) { seen.resent++; await save(() => ctx.inkSend('w', 'w.ink', rec)); }
    }],
  };
  const table = Object.entries(ops).flatMap(([name, [w]]) => Array(w).fill(name));
  for (let i = 0; i < 40; i++) {
    const name = pick(table);
    if (name !== 'save') steps.push(name);
    await ops[name][1]();
    if (kept.has(KEY) && run('inkDraft')('w')?.text !== text(page.mine)) bad.push('I1: the draft kept isn\'t what is shown');
    if (bad.length) { console.error(`seed ${seed}: ${bad.join('\n')}\n` + steps.join('\n')); return false; }
  }
  return true;
}

(async () => {
  const one = process.env.INK_SEED, runs = one ? [+one] : Array.from({length: +(process.env.INK_RUNS || 200)}, (_, i) => i + 1);
  for (const seed of runs) if (!await runOnce(seed)) return;
  // each kind of trouble met at least once, or the runs prove less than they say
  if (!one) for (const [k, n] of Object.entries(seen)) if (!n) return console.error('never met: ' + k, seen);
  console.log(`Whiteboard random: ${runs.length} runs of 40 steps, I1–I3 held`, JSON.stringify(seen));
  process.exitCode = 0;
})().catch(e => console.error(e));
