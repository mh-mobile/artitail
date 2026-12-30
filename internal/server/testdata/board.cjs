const fs = require('fs'), vm = require('vm'), assert = require('assert/strict');
class Element {
  constructor(tag = 'div', props = {}, ...children) {
    Object.assign(this, {tag, tagName: tag.toUpperCase(), children: [], style: {setProperty() {}}, dataset: {}, attrs: {}, listeners: {}, isConnected: true, clientWidth: 900, clientHeight: 700}, props);
    const classes = new Set((this.className || '').split(' '));
    this.classList = {contains: c => classes.has(c), add: c => classes.add(c), remove: c => classes.delete(c), toggle: (c,on) => on ? classes.add(c) : classes.delete(c)};
    this.append(...children);
  }
  append(...children) { for (const c of children) { this.children.push(c); if (c && typeof c === 'object') c.parent = this; } }
  replaceChildren(...children) { for (const c of this.children) if (c instanceof Element) c.isConnected = false; this.children = []; for (const c of children) if (c instanceof Element) c.isConnected = true; this.append(...children); }
  remove() { if (this.parent) this.parent.children = this.parent.children.filter(c => c !== this); }
  matches(s) { return s.startsWith('.') ? this.classList.contains(s.slice(1)) : this.tag === s; }
  closest(s) { return s.split(',').some(x => this.matches(x.trim())) ? this : this.parent?.closest(s); }
  querySelectorAll(s) { return this.children.flatMap(c => c instanceof Element ? [...(c.matches(s) ? [c] : []), ...c.querySelectorAll(s)] : []); }
  querySelector(s) { return this.querySelectorAll(s)[0]; }
  setAttribute(k,v) { this.attrs[k] = v; if (k === 'class') { for (const c of v.split(' ')) this.classList.add(c); } }
  getAttribute(k) { return this.attrs[k]; }
  cloneNode() { const e = new Element(this.tag, {}, ...this.children.map(c => c instanceof Element ? c.cloneNode() : c)); for (const k in this.attrs) e.setAttribute(k, this.attrs[k]); return e; }
  addEventListener(k,f) { this.listeners[k] = f; }
  getBoundingClientRect() { return {left: 0, top: 0}; }
  setPointerCapture() {}
  focus() { ctx.document.activeElement = this; }
  select() { this.selectionStart = 0; this.selectionEnd = this.value.length; }
  showModal() { this.open = true; }
  close() { this.open = false; this.listeners.close?.(); }
  contains(e) { return e === this || this.children.some(c => c instanceof Element && c.contains(e)); }
}
const body = new Element(), keys = {}, saved = new Map();
const told = [];
let failSet = false, failRemove = false;
const ctx = vm.createContext({console, clearTimeout, structuredClone, atob, btoa, TextEncoder, TextDecoder, Set, Map, WeakMap, URL, Uint8Array,
  FormData, Blob, AbortController, crypto: require('crypto').webcrypto, document: {createElementNS: (_,tag) => new Element(tag), body, activeElement: body, addEventListener() {}, removeEventListener() {}},
  $: s => s === '#body' ? body : null, el: (...args) => new Element(...args), icon: () => new Element(), tell: s => told.push(s), t: (s,...args) => s.replace(/\{(\d+)\}/g,(_,n)=>args[+n]),
  addEventListener: (k,f) => { const g = keys[k]; keys[k] = k === 'beforeunload' && g ? e => { g(e); f(e); } : f; }, // the board's and the whiteboard's both asked
  removeEventListener: (k,f) => { if (keys[k] === f) delete keys[k]; },
  localStorage: {getItem: k => saved.get(k), setItem: (k,v) => { if (failSet) throw Error('quota'); saved.set(k,v); }, removeItem: k => { if (failRemove) throw Error('storage disabled'); saved.delete(k); }}, kind: () => '', fileURL: () => '', cmOnShow: () => {}, cur: {id: 'test'}});
const shared=fs.readFileSync('ui/js/01-shared.js','utf8');
vm.runInContext(shared.match(/^const KINDS = .*$/m)[0]+';'+shared.match(/^const kind = .*$/m)[0].replace('const kind','var realKind')+';globalThis.KINDS=KINDS;', ctx);
vm.runInContext(shared.match(/^const escs[^]*?^function onEsc[^]*?^}$/m)[0], ctx);
vm.runInContext(shared.match(/^const errWords[^]*?^const reach.*$/m)[0], ctx);
vm.runInContext(fs.readFileSync('ui/js/14-board.js','utf8'), ctx);
vm.runInContext(fs.readFileSync('ui/js/14-board-conflict.js','utf8'), ctx);
vm.runInContext(fs.readFileSync('ui/js/15-ink.js','utf8'), ctx);
const run = s => vm.runInContext(s,ctx);
ctx.realBars = run('bdBars');
run('bdBars = () => {}');
const original = {nodes: ['a','b','c'].map((id,i) => ({id,type:'text',text:id,x:i*300,y:0,width:100,height:100})),
  edges: [{id:'line',fromNode:'a',toNode:'b',fromSide:'right',toSide:'left',label:'keep',color:'4',fromEnd:'arrow',toEnd:'none',custom:{keep:true}}]};
function setup(data = original) {
  ctx.fixture = structuredClone(data);
  run('bd = {art:"test",v:1,want:1,latest:1,dataV:1,name:"b.canvas",read:fixture,data:fixture,view:{x:0,y:0,k:1},past:[],next:[]}; bdMount(); bdShow(); bdPickLine("line")');
}
function event(type, x, y, end = 'to', pointerId = 1) {
  const box = run('bd.box');
  const target = type === 'pointerdown' ? run('bd.plane').querySelectorAll('.endpoint').find(d => d.dataset.end === end) || box : box;
  box.listeners[type]({type,target,button:0,pointerId,clientX:x,clientY:y,preventDefault(){}});
}
function edge() { return JSON.parse(run('JSON.stringify(bd.data.edges[0])')); }
setup();
assert.equal(run('bd.plane').querySelectorAll('.endpoint').length,2);
event('pointerdown',300,50); event('pointermove',600,50);
assert.deepEqual(edge(),original.edges[0], 'preview must not change draft');
event('pointerup',600,50);
assert.deepEqual(edge(),{...original.edges[0],toNode:'c'});
assert.equal(run('bd.past.length'),1);
run('bdUndo()'); assert.deepEqual(edge(),original.edges[0]);
run('bdRedo()'); assert.equal(edge().toNode,'c');
assert.equal(JSON.parse(saved.get('artitail.board.test')).board.edges[0].toNode,'c');
// The start can move too, and the same node can be reattached on another side.
event('pointerdown',100,50,'from'); event('pointerup',350,0,'from');
assert.equal(edge().fromNode,'b'); assert.equal(edge().fromSide,'top');
event('pointerdown',600,50); event('pointerup',650,100);
assert.equal(edge().toNode,'c'); assert.equal(edge().toSide,'bottom');
for (const cancel of ['pointercancel','lostpointercapture']) {
  setup(); event('pointerdown',300,50); event('pointermove',600,50); event(cancel,600,50);
  assert.deepEqual(edge(),original.edges[0]); assert.equal(run('bd.past.length'),0);
}
for (const [x,y] of [[900,500],[50,50]]) { // empty space, or the fixed endpoint's node
  setup(); event('pointerdown',300,50); event('pointerup',x,y);
  assert.deepEqual(edge(),original.edges[0]); assert.equal(run('bd.past.length'),0);
}
setup(); event('pointerdown',300,50); event('pointermove',600,50);
keys.keydown({key:'Escape',preventDefault(){}}); event('pointerup',600,50);
assert.deepEqual(edge(),original.edges[0]);
setup(); event('pointerdown',300,50); event('pointermove',600,50); event('pointerdown',900,500,'none',2); event('pointerup',600,50);
assert.deepEqual(edge(),original.edges[0], 'pinch cancels reconnect');
for (const type of ['wheel','gesturestart','gesturechange']) {
  setup(); event('pointerdown',300,50); event('pointermove',600,50);
  run('bd.box').listeners[type]({target:run('bd.box'),clientX:600,clientY:50,ctrlKey:true,deltaY:-10,deltaX:0,deltaMode:0,scale:1.1,preventDefault(){}});
  event('pointerup',600,50); assert.deepEqual(edge(),original.edges[0],type+' cancels reconnect');
}
// The pencil and the hand: a palm on the glass while the pencil drags a note is let be; one that landed first gives way
const on = (type, pointerId, x, y, target = run('bd.box'), pointerType = 'touch') => run('bd.box').listeners[type]({type,target,button:0,pointerId,pointerType,clientX:x,clientY:y,preventDefault(){}}), note = id => run('bd.els.get("' + id + '")'), xOf = id => run('bd.data.nodes.find(n => n.id === "' + id + '").x');
setup(); on('pointerdown',1,50,50,note('a'),'pen'); on('pointermove',1,90,50,note('a'),'pen'); on('pointerdown',2,700,600); on('pointermove',2,500,400); on('pointerup',2,500,400);
on('pointermove',1,150,50,note('a'),'pen'); on('pointerup',1,150,50,note('a'),'pen');
assert.equal(xOf('a'),100,'a palm down: the pencil drags on'); assert.equal(run('bd.view.k'),1); assert.equal(run('bd.view.x'),0);
setup(); on('pointerdown',1,700,600); on('pointermove',1,720,600); on('pointerdown',2,50,50,note('a'),'pen'); on('pointermove',1,800,600); on('pointermove',2,150,50,note('a'),'pen'); on('pointerup',2,150,50,note('a'),'pen'); on('pointerup',1,800,600);
assert.equal(xOf('a'),100,'the pencil over a palm that landed first'); assert.equal(run('bd.view.k'),1);
on('pointerdown',3,700,600); on('pointermove',3,740,600); on('pointerup',3,740,600); assert.equal(run('bd.view.x'),60,'the pencil up: a finger moves the board again');
// A third finger starts nothing, and one of three gone, the two left go on from where they are
setup(); on('pointerdown',1,100,300); on('pointerdown',2,200,300); on('pointerdown',3,50,50,note('a')); on('pointermove',3,450,50,note('a'));
assert.equal(xOf('a'),0); on('pointerup',1,100,300); on('pointermove',2,201,300);
assert.ok(Math.abs(run('bd.view.k')-1)<0.05 && Math.abs(run('bd.view.x'))<20,'no jump: '+run('JSON.stringify(bd.view)'));
on('pointerup',2,201,300); on('pointerup',3,450,50); assert.equal(xOf('a'),0);
// A line being drawn from a note goes with a second finger: no line and no note where the first is lifted
setup(); run('bdSelect("a")'); const dotOf = () => run('bd.plane').querySelector('.dot'); on('pointerdown',1,100,50,dotOf()); assert.ok(run('bd.link')); on('pointerdown',2,600,500); on('pointerup',1,350,50); on('pointerup',2,600,500);
assert.deepEqual([run('bd.link'),run('bd.data.nodes.length'),run('bd.data.edges.length'),run('bd.plane').querySelectorAll('.draft').length],[null,3,1,0]);
// Another tab's draft while it is drawn: the board drawn anew once it ends
ctx.document.elementFromPoint = () => null;
setup(); run('bdSelect("a")'); on('pointerdown',1,100,50,dotOf()); let drew = 0; ctx.drewOne = () => { drew++; }; run('globalThis.realShow = bdShow; bdShow = () => { drewOne(); realShow(); }'); keys.storage({key:'artitail.board.test'});
assert.deepEqual([drew,run('bd.later')],[0,true]); on('pointerup',1,101,50); assert.deepEqual([drew,run('bd.later'),run('bd.data.edges.length')],[1,false,1]);
run('bdShow = realShow; bdStale.clear()');
setup({...original,edges:[...original.edges,{id:'duplicate',fromNode:'a',toNode:'c'}]});
event('pointerdown',300,50); event('pointerup',600,50); assert.deepEqual(edge(),original.edges[0]);
setup(); run('bd.view = {x:50,y:60,k:0.5}; bdEdges()');
event('pointerdown',200,85); event('pointerup',350,85); assert.equal(edge().toNode,'c');
setup(); event('pointerdown',300,50); event('pointermove',600,50);
run('bd.read = structuredClone(bd.read); bd.read.nodes[0].text = "agent update"; bd.v = bd.want = bd.latest = 2; bd.later = true');
event('pointerup',600,50);
assert.equal(run('bd.draft.base'),1,'a new version during drag must keep the original base for conflict detection');
assert.equal(run('bd.draft.board.nodes[0].text'),'a');
setup(); event('pointerdown',300,50); run('bd.want=0'); event('pointerup',600,50);
assert.deepEqual(edge(),original.edges[0],'switching to an old version cannot commit');
setup(); run('bd.want=0; bdShow()'); assert.equal(run('bd.plane').querySelectorAll('.endpoint').length,0);
console.log('Board reconnect: endpoints, metadata, undo/redo, draft, cancel, pinch, duplicate, zoom and old version passed.');

// Search is a view operation: it works on drafts and historical versions without touching selection or storage.
setup({nodes:[
  {...original.nodes[0],text:'Ａｌｐｈａ 設計 <img src=x>'},
  {...original.nodes[1],type:'group',label:'alpha 全体'},
  {...original.nodes[2],type:'link',url:'https://EXAMPLE.com/alpha'},
  {id:'file',type:'file',file:'images/alpha.png',x:1200,y:0,width:100,height:100}
],edges:[]});
const dataBeforeSearch = run('canon(bd.data)'), storageBeforeSearch = [...saved];
ctx.document.activeElement=body;
keys.keydown({key:'f',metaKey:true,preventDefault(){}});
const search=run('bd.search');
assert.equal(search.panel.hidden,false);assert.equal(ctx.document.activeElement,search.input);
const query = text => { search.input.value=text;search.input.listeners.input(); };
query('alpha');assert.equal(search.count.textContent,'1 / 4 件');
assert.equal(run('bd.plane').querySelectorAll('.found').length,4);
assert.equal(run('bd.els.get("a").classList.contains("found-current")'),true);
search.prev.onclick();assert.equal(search.current,'file');assert.equal(search.count.textContent,'4 / 4 件');
assert.equal(run('bd.view.x + (bd.at.get("file").x + 50) * bd.view.k'),450,'found node is centered');
search.next.onclick();assert.equal(search.current,'a');
const enter = extra => search.panel.listeners.keydown({key:'Enter',target:search.input,preventDefault(){},stopPropagation(){},...extra});
enter({isComposing:true});enter({keyCode:229});assert.equal(search.current,'a','IME confirmation does not advance');
enter({});assert.equal(search.current,'b');enter({shiftKey:true});assert.equal(search.current,'a');
query('EXAMPLE.com');assert.equal(search.current,'c');
query('images/');assert.equal(search.current,'file');
query('全体');assert.equal(search.current,'b');
query('<img src=x>');assert.equal(search.current,'a','search treats markup literally');
query('missing');assert.equal(search.count.textContent,'見つかりません');assert.equal(search.next.disabled,true);
assert.equal(run('bd.plane').querySelectorAll('.found').length,0);
assert.equal(run('canon(bd.data)'),dataBeforeSearch);assert.equal(run('bd.past.length'),0);
assert.deepEqual([...saved],storageBeforeSearch,'search never writes a draft');
query('alpha');search.next.onclick();
run('bdSelect("a")');search.next.focus();
keys.keydown({key:'ArrowRight',preventDefault(){throw Error('search controls must not nudge a node')}});
for (const key of ['ArrowDown','j','e','u']) {
  let stopped=false;
  search.panel.listeners.keydown({key,target:search.next,stopPropagation(){stopped=true;}});
  assert.equal(stopped,true,'search controls must not invoke library shortcuts');
}
keys.paste({clipboardData:{getData(){throw Error('pasting on search controls must not add a node')}}});
assert.equal(run('canon(bd.data)'),dataBeforeSearch);
// Re-rendering an edit keeps the search input, recomputes results and preserves the current matching ID.
run('bdEdit(b=>b.nodes[0].text="changed")');
assert.equal(run('bd.search.input'),search.input);assert.equal(search.current,'b');assert.equal(search.count.textContent,'1 / 3 件');
run('bdUndo()');assert.equal(search.current,'b');assert.equal(search.count.textContent,'2 / 4 件');
// A version switch searches what is actually displayed, with no draft mutation or unsolicited camera jump.
const viewBeforeVersion=run('JSON.stringify(bd.view)');
run('bd.want=0; bd.read={nodes:[{id:"old",type:"text",text:"alpha old",x:0,y:0,width:100,height:100}],edges:[]}; bdShow()');
assert.equal(search.current,'old');assert.equal(search.count.textContent,'1 / 1 件');
assert.equal(run('JSON.stringify(bd.view)'),viewBeforeVersion);
search.panel.listeners.keydown({key:'Escape',preventDefault(){},stopPropagation(){}});
assert.equal(search.panel.hidden,true);assert.equal(ctx.document.activeElement,run('bd.box'));
assert.equal(run('bd.plane').querySelectorAll('.found').length,0);
setup();assert.equal(run('bd.search.input.value'),'');assert.equal(run('bd.search.panel.hidden'),true,'another board starts with search closed');
// A comment's node or line: named from the board drawn, brought into sight and selected on the latest version
setup();
assert.equal(run('bdSpot({node:"a"})'), 'メモ「a」');
assert.equal(run('bdSpot({edge:"line"})'), '線「keep」');
assert.equal(run('bdSpot({node:"gone"})'), 'ボードの要素');
assert.equal(run('bdFocus({node:"gone"})'), false);
assert.equal(run('bdFocus({node:"c"})'), true); assert.equal(run('bd.sel'), 'c');
assert.equal(run('bdFocus({edge:"line"})'), true); assert.equal(run('bd.line'), 'line');
run('bd.want = 0; bd.sel = null'); assert.equal(run('bdFocus({node:"b"})'), true); assert.equal(run('bd.sel'), null, 'an older version: in sight, not selected');
console.log('Board search: literal and Unicode matching, navigation, IME, keyboard isolation, drafts and old versions passed.');

(async () => {
  saved.clear(); run('bdUnstored.clear(); bdBars = realBars'); setup();
  run('bdEdit(b => b.nodes[0].text = "stored")');
  const stored = saved.get('artitail.board.test');
  failSet = true;
  run('bdEdit(b => b.nodes[0].text = "unsaved")');
  assert.equal(saved.get('artitail.board.test'),stored,'failed write keeps the previous stored draft');
  assert.ok(run('bd.top').querySelector('.draft-warning'),'failure is shown');
  let prevented = false;
  keys.beforeunload({preventDefault(){prevented=true;}}); assert.equal(prevented,true);
  // Replace the entire board view: an in-memory fallback survives navigating away and back.
  ctx.reopen = run('bdLoad("test")'); setup(); run('bd.draft=reopen; bdShow()');
  assert.equal(run('bd.data.nodes[0].text'),'unsaved');
  run('bdEdit(b => b.nodes[0].text = "newest")');
  const undoCount = run('bd.past.length');
  failSet = false;
  run('bd.top').querySelector('.draft-warning').querySelector('button').onclick();
  assert.equal(JSON.parse(saved.get('artitail.board.test')).board.nodes[0].text,'newest');
  assert.equal(run('bdUnstored.size'),0);
  assert.equal(run('bd.past.length'),undoCount,'retry is not an edit or undo step');
  assert.equal(run('bd.top').querySelector('.draft-warning'),undefined);
  prevented=false; keys.beforeunload({preventDefault(){prevented=true;}}); assert.equal(prevented,false);
  failRemove=true; run('bdDiscard()');
  assert.ok(run('bd.top').querySelector('.draft-warning'),'failed cleanup is visible with no draft');
  assert.equal(run('bdLoad("test")'),null,'a failed removal does not resurrect stale storage on navigation');
  failRemove=false; run('bdRetryStorage()');
  assert.equal(saved.has('artitail.board.test'),false); assert.equal(run('bdUnstored.size'),0);
  // Successful publication clears the in-memory draft even if deleting the old stored copy fails.
  run('bdEdit(b => b.nodes[0].text="publish")');
  failRemove=true;
  ctx.put=()=>{}; ctx.parseHash=()=>({id:'test'}); ctx.alert=()=>{};
  ctx.fetch=async()=>({ok:true,status:200,json:async()=>({artifact:{id:'test',version:2}})});
  await run('bdSave()');
  assert.equal(run('bd.draft'),null); assert.equal(run('bdLoad("test")'),null);
  assert.ok(run('bd.top').querySelector('.draft-warning'));
  failRemove=false; run('bdRetryStorage()'); assert.equal(run('bdUnstored.size'),0);
  // A save whose answer is lost (the server has it): sent again with its Idempotency-Key, the server answers with the
  // version it made (a key is replayed before base_version is checked), so it is one's own, not another's
  {
    const kinds=ctx.kind,urls=ctx.fileURL,said=[];ctx.kind=()=>'ボード';ctx.alert=m=>said.push(m);ctx.confirm=()=>true;ctx.fileURL=(id,v)=>'/f/'+v;ctx.fetchOne=()=>{};ctx.show=()=>{};ctx.aiSt={owner:true};
    let there=[],posts=[],made=new Map(),patched=[],lost=false,late=null,bad=false,gone=false,cut=false;
    const m=()=>({id:'test',version:there.length,versions:there.map((x,i)=>({version:i+1,entry:'b.canvas',files:['b.canvas']})),comments:[{id:'c',done_in:2}]});
    ctx.fetch=async(u,o={})=>{
      if(o.method==='PATCH'){patched.push(u);return {ok:true,json:async()=>({artifact:m()})};}
      if(o.method==='POST'){
        const key=o.headers['Idempotency-Key'],base=+o.body.get('base_version'),b=await o.body.get('file').text(),over=o.body.get('over'),sum=JSON.stringify([b,o.body.getAll('file').map(f=>f.name)]); // not base_version nor over: the store leaves them out
        posts.push({key,base,over,busy:run('bd.busy')});
        if(cut){cut=false;return {ok:false,status:408,text:async()=>'stopped'};}
        if(late===true){late={key,b,sum};throw Error('offline');} // not there yet: it comes as it is sent again
        if(late){there.push(late.b);made.set(late.key,{sum:late.sum,v:there.length});late=null;}
        const was=made.get(key);
        if(was&&was.sum!==sum)return {ok:false,status:400,text:async()=>'reused'};
        if(was&&gone)return {ok:false,status:410,text:async()=>'deleted since'};
        if(was)return {ok:true,status:200,json:async()=>({artifact:m(),version:was.v})};
        if(base!==there.length)return {ok:false,status:409,text:async()=>'behind'};
        there.push(b);made.set(key,{sum,v:there.length});
        if(bad){bad=false;return {ok:false,status:502,text:async()=>'bad gateway'};}
        if(lost){lost=false;throw Error('offline');}
        return {ok:true,status:200,json:async()=>({artifact:m(),version:there.length})};
      }
      return u.startsWith('/f/')?{ok:true,text:async()=>there[+u.slice(3)-1]}:{ok:true,json:async()=>({artifact:m()})};
    };
    const begin=()=>{setup();saved.clear();there=[JSON.stringify(original)];posts=[];made.clear();said.length=0;ctx.conflicts=0;run('bdConflict=()=>{conflicts++}');run('bdEdit(b => b.nodes[0].text="mine")');lost=true;},
      kept=()=>JSON.parse(saved.get('artitail.board.test')||'null'), rec=()=>JSON.parse(saved.get('artitail.board.test.save')||'null'), one=()=>new Set(posts.map(p=>p.key)).size===1;
    const real=run('bdConflict');
    begin();await run('bdSave()');assert.equal(said.length,1,'said that it failed');assert.equal(kept().board.nodes[0].text,'mine');assert.ok(rec().key);
    await run('bdSave()');assert.deepEqual(posts.map(p=>p.base),[1,1]);assert.ok(one(),'the same key');assert.equal(there.length,2,'one version');assert.equal(run('bd.draft'),null);assert.equal(run('bd.saved'),2);assert.equal(kept(),null);assert.equal(rec(),null);assert.equal(ctx.conflicts,0);
    begin();await run('bdSave()');run('bd.draft=bdLoad("test");bdEdit(b => b.nodes[1].text="more")');await run('bdSave()'); // the page opened again meanwhile
    assert.deepEqual(posts.map(p=>p.base),[1,1,2],'the edits, on the one saved');assert.equal(there.length,3);assert.equal(JSON.parse(there[2]).nodes[1].text,'more');assert.equal(ctx.conflicts,0);assert.equal(run('bd.draft'),null);
    begin();await run('bdSave()');run('bd.newest=bd.latest=bd.want=2');await run('bdAgain()');assert.equal(run('bd.draft'),null,'seen as it comes');assert.equal(run('bd.saved'),2);assert.equal(posts.length,2);assert.ok(one());
    run('bd.newest=bd.latest=bd.want=3');await run('bdAgain()');assert.equal(posts.length,2,'settled: nothing sent as one comes');
    begin();lost=false;late=true;await run('bdSave()');there.push(there[0].replace('"a"','"theirs"'));late=null;await run('bdSave()');assert.equal(ctx.conflicts,1,'never made, and another\'s came: asked, as before');assert.equal(there.length,2);assert.equal(kept().board.nodes[0].text,'mine');assert.equal(rec(),null,'it never was: nothing to send again');
    begin();await run('bdSave()');run('bdEdit(b => b.nodes[1].text="more")');there.push(there[1].replace('"c"','"agent"'));await run('bdSave()');
    assert.equal(ctx.conflicts,1,'and one of theirs after mine: asked');assert.equal(there.length,3);assert.equal(kept().base,2,'on mine');assert.equal(kept().board.nodes[1].text,'more');
    // Saved over others' versions: one request with over (the comments done in those open in the same write), sent again as it was
    there=[JSON.stringify(original),JSON.stringify(original)];posts=[];setup();run('bdEdit(b => b.nodes[0].text="over")');lost=true;await run('bdSave(2)');await run('bdSave(2)');
    assert.equal(there.length,3);assert.deepEqual(posts.map(p=>[p.base,p.over]),[[2,'1'],[2,'1']]);assert.ok(one());assert.deepEqual(patched,[],'no PATCH');assert.equal(run('bd.saved'),3);
    ctx.aiSt={owner:false};there=[JSON.stringify(original),JSON.stringify(original)];posts=[];setup();run('bdEdit(b => b.nodes[0].text="over")');await run('bdSave(2)');assert.deepEqual(posts.map(p=>p.over),[null],'not the owner: none (the server refuses it)');
    ctx.aiSt=null;there=[JSON.stringify(original),JSON.stringify(original)];posts=[];setup();run('bdEdit(b => b.nodes[0].text="over")');await run('bdSave(2)');assert.deepEqual(posts.map(p=>p.over),['1'],'who it is not known yet: sent (a refusal is said)');ctx.aiSt={owner:true};
    begin();lost=false;there.push(there[0]);await run('bdSave()');assert.equal(ctx.conflicts,1);assert.equal(rec(),null,'refused at once: nothing to send again');assert.equal(posts[0].over,null,'on its own base: no over');
    begin();lost=false;bad=true;await run('bdSave()');await run('bdSave()');assert.ok(one(),'an error on the way: it may be there, and is');assert.equal(there.length,2);assert.equal(run('bd.saved'),2);
    begin();await run('bdSave()');cut=true;await run('bdSave()');assert.ok(rec(),'sent again, its body cut short on the way (408): not answered, kept');await run('bdSave()');assert.ok(one());assert.equal(there.length,2);assert.equal(run('bd.saved'),2);
    begin();lost=false;late=true;await run('bdSave()');assert.equal(there.length,1);await run('bdSave()');assert.equal(there.length,2);assert.equal(ctx.conflicts,0,'the one before came only as it was sent again: mine');assert.equal(posts.length,2);assert.ok(one());assert.equal(run('bd.draft'),null);assert.equal(kept(),null);
    // Another send of it (another tab's) answered first: that one settled it, this answer only brings the artifact
    begin();lost=false;{const net=ctx.fetch;let put=0;ctx.put=()=>put++;ctx.fetch=async(u,o)=>{const r=await net(u,o);if(o?.method==='POST'){saved.delete('artitail.board.test.save');ctx.fetch=net;}return r;};await run('bdSave()');ctx.put=()=>{};assert.equal(put,1);assert.ok(!run('bd.saved')&&run('bd.draft'),'not settled a second time');}
    // The version it made deleted since (410), or the key taken for another body (400): said, the draft kept as a draft
    begin();await run('bdSave()');gone=true;await run('bdSave()');gone=false;assert.equal(said.at(-1),'保存できませんでした：deleted since');assert.equal(kept().board.nodes[0].text,'mine');assert.equal(rec(),null);
    begin();await run('bdSave()');{const r=rec();r.text=r.text.replace('mine','other');saved.set('artitail.board.test.save',JSON.stringify(r));}await run('bdSave()');assert.equal(said.at(-1),'保存できませんでした：reused');assert.equal(rec(),null);assert.ok(kept());
    // Edited on while it is sent, another board opened and this one again, then refused: what is kept is what was edited last
    begin();lost=false;there.push(there[0]);{const p=run('bdSave()');run('bd.draft=bdLoad("test");bd.busy=false;bdEdit(b => b.nodes[0].text="mine, and more")');await p;}
    assert.equal(kept().board.nodes[0].text,'mine, and more');assert.equal(rec(),null);
    // Told of the version before the save is known to have failed: seen then
    begin();{const net=ctx.fetch;ctx.fetch=async(u,o={})=>{const r=net(u,o);if(o.method==='POST'){run('bd.newest=bd.latest=bd.want=2;bdAgain()');}return r;};await run('bdSave()');await new Promise(r=>setTimeout(r));ctx.fetch=net;}
    assert.equal(run('bd.saved'),2);assert.equal(kept(),null);assert.ok(one());
    // Refused after it was sent again and settled: not written back
    begin();lost=false;there.push(there[0]);{const p=run('bdSave()');run('bdStore("test",null);bd.draft=null');await p;}assert.equal(kept(),null);
    // Nothing can be begun on the board while the one sent before is sent again
    begin();await run('bdSave()');await run('bdSave()');assert.deepEqual(posts.map(p=>p.busy),[true,true],'busy till it is known');
    assert.deepEqual([run('bdFrom')([{version:1,files:['a']},{version:2,files:['a','x']},{version:3,files:['x']},{version:4}],1,'a'),run('bdFrom')([{version:1,files:['a']},{version:2,files:['x']},{version:3,files:['x']},{version:4}],1,'x'),run('bdFrom')([],1,'x')],[1,3,0]);
    // Said to have failed, so undone: a draft that takes the version back once it is known
    begin();await run('bdSave()');run('bdUndo()');assert.ok(kept(),'not gone');run('bd.newest=bd.latest=bd.want=2');await run('bdAgain()');assert.deepEqual([kept().base,kept().board.nodes[0].text],[2,'a']);
    // …known as a newer one came, not read yet (offline): done again, what is drawn is the version saved, not the one before it
    begin();await run('bdSave()');run('bdUndo()');there.push(there[1].replace('"mine"','"theirs"'));run('bd.newest=bd.latest=bd.want=3');await run('bdAgain()');
    run('bdRedo()');assert.equal(kept(),null);assert.deepEqual([run('bd.data.nodes[0].text'),run('bd.dataV')],['mine',2],'its own v2, not v1');
    // Sent twice (the board shown again meanwhile), the same request: the one answered first settles it, the other is let be
    begin();lost=false;{const net=ctx.fetch,held=[];ctx.fetch=(u,o={})=>o.method==='POST'?new Promise(r=>held.push(()=>net(u,o).then(r))):net(u,o);
      const first=run('bdSave()');await new Promise(r=>setTimeout(r));run('bd={...bd,busy:false,draft:bdLoad("test")}');const second=run('bdSave()');await new Promise(r=>setTimeout(r));
      await held[0]();await first;assert.equal(rec(),null);await held[1]();await second;ctx.fetch=net;}
    assert.ok(one());assert.equal(there.length,2);assert.equal(ctx.conflicts,0);assert.equal(run('bd.saved'),2);assert.equal(kept(),null);
    // Sent again as a version came, and not heard: sent again at the next; what it made deleted since (410): said
    begin();await run('bdSave()');lost=true;run('bd.newest=bd.latest=bd.want=2');{const net=ctx.fetch;ctx.fetch=async(u,o={})=>{if(o.method==='POST')throw Error('offline');return net(u,o);};await run('bdAgain()');ctx.fetch=net;}
    assert.equal(run('bd.asked'),0,'asked again');assert.equal(said.length,1,'nothing said');lost=false;gone=true;await run('bdAgain()');gone=false;assert.equal(said.at(-1),'保存できませんでした：deleted since');assert.equal(rec(),null);
    // An older version looked at: left there
    begin();await run('bdSave()');run('bd.newest=bd.latest=2;bd.want=1');await run('bdAgain()');assert.ok(!run('bd.saved'));assert.ok(kept());assert.ok(rec());
    // Handwriting taken off and saved, the answer lost, then back by undo: the draft goes on from that version, and its file from the one before
    begin();await run('bdSave()');run('bdEdit(b => b.nodes[1].text="back")');run('bd.newest=bd.latest=bd.want=2');await run('bdAgain()');assert.equal(kept().base,2);assert.equal(kept().restored,1);
    // A picture pasted, saved with the answer lost, then taken off: sent again as it was, with the picture (kept for it)
    begin();run('bdEdit(b => b.nodes.push({id:"p",type:"file",file:"images/p.jpg",x:0,y:0,width:9,height:9}), false, {"images/p.jpg":"data:image/jpeg;base64,AAAA"})');lost=true;await run('bdSave()');
    run('bdEdit(b => { b.nodes = b.nodes.filter(n => n.id !== "p"); })');assert.ok(kept().files['images/p.jpg'],'kept while the save may be sent again');
    await run('bdSave()');assert.equal(said.length,1,'no other body for its key');assert.equal(there.length,3);assert.equal(posts[1].key,posts[0].key);assert.equal(JSON.parse(there[2]).nodes.some(n=>n.id==='p'),false);assert.equal(kept(),null);
    // ponytail: a draft v0.106 sent (sent, no key): found as it was, by its board
    begin();lost=false;there.push(JSON.stringify(run('JSON.parse(canon(bd.draft.board))')));saved.set('artitail.board.test',JSON.stringify({...kept(),sent:run('canon(bd.draft.board)')}));run('bd.draft=bdLoad("test")');posts=[];
    await run('bdSave()');assert.equal(posts.length,0,'found: not sent');assert.equal(run('bd.saved'),2);assert.equal(kept(),null);
    begin();lost=false;there.push(there[0].replace('"a"','"theirs"'),JSON.stringify(run('JSON.parse(canon(bd.draft.board))')));saved.set('artitail.board.test',JSON.stringify({...kept(),sent:run('canon(bd.draft.board)'),over:2}));run('bd.draft=bdLoad("test")');posts=[];patched=[];
    await run('bdSave()');assert.equal(posts.length,0);assert.equal(run('bd.saved'),3);assert.deepEqual(patched,['/api/artifacts/test/comments/c'],'saved over v2: its comments done open again, as v0.106 did');
    begin();lost=false;saved.set('artitail.board.test',JSON.stringify({...kept(),sent:'{}'}));run('bd.draft=bdLoad("test")');posts=[];
    await run('bdSave()');assert.equal(posts.length,1,'not there: saved as any');assert.equal(there.length,2);assert.equal(kept(),null);
    ctx.realConflict=real;run('bdConflict=realConflict');Object.assign(ctx,{kind:kinds,fileURL:urls});saved.clear();
  }
  // A restored board's save, its handwriting from v1, the answer lost; then v1 deleted (delete_version, or on the phone):
  // sent again with that file from the version the save made (the same request). None has it: let go, said, the draft kept
  {
    const kinds=ctx.kind,urls=ctx.fileURL,said=[];Object.assign(ctx,{kind:()=>'ボード',alert:m=>said.push(m),confirm:()=>true,fetchOne:()=>{},show:()=>{},aiSt:{owner:true},location:{hash:''},fileURL:(id,v,f)=>'/f/'+v+'/'+f});
    const v1={nodes:[{id:'h',type:'file',file:'handwriting/h.ink',x:0,y:0,width:100,height:100}],edges:[]};
    let versions,posts,lost,down=false;
    const art=()=>({id:'test',version:Math.max(...versions.map(v=>v.version)),versions});
    ctx.fetch=async(u,o={})=>{
      if(o.method==='POST'){
        posts.push([o.headers['Idempotency-Key'],o.body.getAll('file').map(f=>f.name)]);
        if(lost){const was=lost;lost=false;if(was==='made')versions.push({version:3,entry:'b.canvas',files:['b.canvas','handwriting/h.ink']});throw Error('offline');}
        return {ok:true,status:200,json:async()=>({artifact:art(),version:3})};
      }
      const f=u.match(/^\/f\/(\d+)\/(.*)$/);
      if(f)return versions.some(v=>v.version===+f[1]&&v.files.includes(f[2]))?{ok:true,status:200,blob:async()=>new Blob(['{"ink":1,"strokes":[]}'])}:{ok:false,status:404};
      return down?{ok:false,status:503}:{ok:true,status:200,json:async()=>({artifact:art()})};
    };
    const rec=()=>run('bdRec("test")'), begin=async how=>{
      saved.clear();said.length=0;posts=[];lost=how;
      versions=[{version:1,entry:'b.canvas',files:['b.canvas','handwriting/h.ink']},{version:2,entry:'b.canvas',files:['b.canvas']}];ctx.cur=art();ctx.fixture=v1;
      run('bd={art:"test",v:1,want:1,latest:2,newest:2,dataV:1,name:"b.canvas",read:fixture,data:fixture,view:{x:0,y:0,k:1},past:[],next:[]};bdMount();bdShow();bdRestore();bd.want=2;bdShow()');
      await run('bdSave()');versions=versions.filter(v=>v.version!==1);ctx.cur=art();
    };
    await begin('made');assert.deepEqual(posts[0][1],['b.canvas','handwriting/h.ink'],'its handwriting, from v1');assert.equal(said.length,1);
    await run('bdSave()');assert.equal(posts.length,2);assert.deepEqual(posts[1],posts[0],'the same request');assert.equal(said.length,1,'nothing more said');assert.equal(run('bd.saved'),3);assert.equal(rec(),null);
    await begin('never');down=true;await run('bdSave()');down=false;assert.equal(posts.length,1);assert.ok(rec(),'what the artifact has not known now: kept');
    await run('bdSave()');assert.equal(posts.length,1,'none has it: not sent');assert.equal(rec(),null,'let go');assert.match(said.at(-1),/handwriting\/h\.ink の入った版が削除された/);assert.ok(run('bd.draft'),'the draft kept');
    Object.assign(ctx,{kind:kinds,fileURL:urls});saved.clear();
  }
  // Another tab wrote this board's draft (or its save): this one edits it no more, says so with 再読み込み, and writes none of it
  {
    setup(); saved.clear(); run('bdEdit(b => b.nodes[0].text = "here")'); saved.set('artitail.board.test', '{"theirs":1}');
    keys.storage({key:'artitail.board.other'}); assert.equal(run('bdStale.size'), 0, 'another board\'s: none of this one\'s');
    keys.storage({key:'artitail.board.test.save'});
    const note = run('bd.top').querySelectorAll('.draft-warning').find(d => d.children[0].textContent.includes('別のタブ'));
    assert.equal(note?.children[1].textContent, '再読み込み', 'said, with a reload');
    run('bdEdit(b => b.nodes[0].text = "more")'); assert.equal(run('bd.data.nodes[0].text'), 'here', 'not edited');
    let sent = 0; ctx.fetch = async () => { sent++; throw Error('offline'); }; await run('bdSave()'); run('bdDiscard()');
    assert.equal(sent, 0, 'not saved'); assert.equal(saved.get('artitail.board.test'), '{"theirs":1}', 'theirs not written over'); assert.equal(saved.has('artitail.board.test.save'), false);
    run('bdStale.clear()'); saved.clear();
  }
  // While another board is shown, settlement rebases later edits instead of deleting them.
  setup(); failSet=true; run('bdEdit(b => b.nodes[0].text="sending")');
  let complete;
  ctx.fetch=()=>new Promise(resolve=>complete=resolve);
  const saving=run('bdSave()');
  run('bdStore("test", {...bd.draft,board:{...bd.data,nodes:bd.data.nodes.map(n=>({...n,text:"later"}))}}); bd.art="another"');
  await new Promise(r=>setTimeout(r)); // its body built
  complete({ok:true,status:200,json:async()=>({artifact:{id:'test',version:3},version:3})});
  await saving;
  assert.equal(run('bdLoad("test").base'),3); assert.equal(run('bdLoad("test").board.nodes[0].text'),'later');
  assert.equal(run('bd.art'),'another');
  run('bdStore("another",null)'); // success for another artifact never clears test's pending edit
  assert.equal(run('bdUnstored.has("test")'),true);
  failSet=false; run('bd.art="test"; bdRetryStorage()');
  assert.equal(JSON.parse(saved.get('artitail.board.test')).board.nodes[0].text,'later');
  // A pasted picture rides in the draft (undo, redo, storage) and goes up with the board; a broken one is dropped
  setup(); saved.clear();
  const png='data:image/png;base64,iVBORw0KGgo=';
  run(`bdEdit(b => b.nodes.push({id:"p",type:"file",file:"images/p.png",x:0,y:300,width:40,height:40}), false, {"images/p.png":"${png}"})`);
  assert.equal(run('bd.draft.files["images/p.png"]'),png);
  assert.equal(JSON.parse(saved.get('artitail.board.test')).files['images/p.png'],png);
  run('bdUndo()'); assert.equal(run('bd.draft'),null);
  run('bdRedo()'); assert.equal(run('bd.draft.files["images/p.png"]'),png,'redo brings the picture back');
  run('bdEdit(b => b.nodes[0].text="more")'); assert.equal(run('bd.draft.files["images/p.png"]'),png,'kept across edits');
  run('bdEdit(b => { b.nodes = b.nodes.filter(n => n.id !== "p"); })'); assert.equal(run('bd.draft.files'),undefined,'a picture taken off is not stored');
  run('bdUndo()');
  saved.set('artitail.board.bad',JSON.stringify({base:1,name:'b.canvas',board:{nodes:[]},files:{'images/x.png':'javascript:alert(1)'}}));
  assert.equal(run('bdLoad("bad").files'),undefined); assert.equal(run('bdLoad("bad").base'),1);
  ctx.kind=f=>/\.(png|webp)$/.test(f)?'画像':'';
  saved.set('artitail.board.good',JSON.stringify({base:1,name:'b.canvas',board:{nodes:[]},files:{'images/p.png':png}}));
  assert.equal(run('bdLoad("good").files["images/p.png"]'),png,'a stored picture comes back');
  // A page put over a board: its draft is still shown, on the board it was made from (to save over the page or discard)
  ctx.kind=f=>/\.canvas$/.test(f)?'ボード':'HTML';
  const over={id:'good',version:3,versions:[{version:1,entry:'b.canvas'},{version:2,entry:'b.canvas'},{version:3,entry:'index.html'}]};
  ctx.over=over;assert.equal(run('bdHome(over)'),1,'the draft\'s board');
  over.versions[2].entry='b.canvas';assert.equal(run('bdHome(over)'),3,'the latest board');
  over.versions[2].entry='index.html';over.id='none';assert.equal(run('bdHome(over)'),3,'no draft: the latest page');
  // A draft whose base is gone (or one kept by 0.82 on the page): shown on the newest board, not lost behind the page
  saved.set('artitail.board.none',JSON.stringify({base:3,name:'b.canvas',board:{nodes:[]}}));
  assert.equal(run('bdHome(over)'),2,'the newest board');saved.delete('artitail.board.none');
  ctx.kind=()=>'';
  let sent;
  ctx.fetch=async(url,options)=>{sent=options.body;return {ok:true,status:200,json:async()=>({artifact:{id:'test',version:2}})};};
  await run('bdSave()');
  const parts=sent.getAll('file');
  assert.deepEqual(parts.map(f=>f.name),['b.canvas','images/p.png']);
  assert.equal(parts[1].type,'image/png'); assert.equal((await parts[1].arrayBuffer()).byteLength,8);
  assert.equal(run('bd.draft'),null);
  run('bdEdit(b => b.nodes[0].text="after")'); assert.equal(run('bd.draft.files'),undefined,'a picture saved is not sent again');
  // Undone back to the version, then a newer one came: a redo brings the draft back on its own base (its save asks)
  setup();
  run('bdEdit(b => b.nodes[0].text = "mine")'); run('bdUndo()'); assert.equal(run('bd.draft'),null);
  run('bd.read = structuredClone(bd.read); bd.read.nodes[1].text = "agent v2"; bd.v = bd.want = bd.latest = 2; bdShow()');
  run('bdRedo()'); assert.equal(run('bd.draft.base'),1); assert.equal(run('bd.draft.board.nodes[0].text'),'mine');
  run('bdEdit(b => b.nodes[0].text = "new")'); run('bdUndo()'); run('bdUndo()'); assert.equal(run('bd.draft'),null);
  run('bdEdit(b => b.nodes[2].text = "fresh")'); assert.equal(run('bd.draft.base'),2,'a new change after an undo goes on from the version shown');
  // Pictures dropped on the board are pasted where they fell; anything else (or beside it) is left to be added
  setup();
  const pasteFn=run('bdPaste'), pastes=[];
  run('bd.box').getBoundingClientRect=()=>({left:10,top:20,width:900,height:700});
  ctx.bdPaste=(f,at)=>pastes.push([f.name,at]);
  const drop=(files,x=110,y=120)=>run('bdDrop')({dataTransfer:{files},clientX:x,clientY:y});
  const pic=n=>({name:n,type:'image/png'});
  assert.equal(drop([pic('a'),pic('b')]),true);
  assert.equal(JSON.stringify(pastes),'[["a",[100,100]],["b",[124,124]]]');
  assert.equal(drop([pic('a'),{name:'x.pdf',type:'application/pdf'}]),false,'a file that is no picture: added as files');
  assert.equal(drop([pic('a')],5,120),false,'beside the board');
  assert.equal(drop([]),false);
  run('bd.writing=()=>{}'); assert.equal(drop([pic('a')]),true,'a note being written: kept, then the picture (bdPaste)'); run('delete bd.writing');
  run('bd.want=0'); assert.equal(drop([pic('a')]),false,'an older version: added as files'); run('bd.want=bd.latest');
  assert.equal(pastes.length,3);
  ctx.bdPaste=pasteFn;
  // A picture converted while a note is written: the note is kept; while a node is dragged: put once it is let go
  setup();
  ctx.createImageBitmap=async()=>({width:200,height:100}); ctx.setTimeout=setTimeout;
  ctx.document.createElement=()=>({getContext:()=>({drawImage(){},fillRect(){}}),toBlob:(cb,type)=>cb(new Blob(['x'],{type}))});
  ctx.FileReader=class{readAsDataURL(){this.onload({target:{result:'data:image/webp;base64,AAAA'}});}};
  run('bdWrite("a")'); run('bd.plane').querySelector('textarea').value='typed';
  await run('bdPaste')({name:'p',type:'image/png'});
  assert.equal(run('bd.writing'),null); assert.equal(run('bd.data.nodes[0].text'),'typed','the note written is kept');
  assert.equal(run('bd.data.nodes.length'),4); assert.equal(run('bd.data.nodes[3].file').startsWith('images/'),true);
  run('bd.drag={}'); const later=run('bdPaste')({name:'q',type:'image/png'});
  await new Promise(r=>setTimeout(r,150)); assert.equal(run('bd.data.nodes.length'),4,'not while dragging');
  run('bd.drag=null'); await later; assert.equal(run('bd.data.nodes.length'),5);
  // The pointer lost mid-drag (no pointerup): the drag ends, and a picture waiting for it goes in
  run('bd.drag={pointer:7,ids:[],moved:false}'); const lost=run('bdPaste')({name:'r',type:'image/png'});
  run('bd.box').listeners.lostpointercapture({type:'lostpointercapture',target:run('bd.box'),pointerId:7});
  assert.equal(run('bd.drag'),null); await lost; assert.equal(run('bd.data.nodes.length'),6);
  // A conflict's review open (a save refused meanwhile): put once it is closed, not under it
  const $=ctx.$; let review=true; ctx.$=q=>q==='dialog[open]:modal'?(review?{}:null):$(q);
  const afterReview=run('bdPaste')({name:'s',type:'image/png'});
  await new Promise(r=>setTimeout(r,150)); assert.equal(run('bd.data.nodes.length'),6,'not under the review');
  review=false; await afterReview; assert.equal(run('bd.data.nodes.length'),7); ctx.$=$;
  // An older version shown meanwhile: said so, nothing added
  const alerts=[]; ctx.alert=m=>alerts.push(m); run('bd.want=0');
  await run('bdPaste')({name:'t',type:'image/png'});
  assert.deepEqual(alerts,['下書きは v1 にあります']); assert.equal(run('bd.data.nodes.length'),7); run('bd.want=bd.latest');
  // Too large at 1600 px (a detailed photo's JPEG): made again smaller once, then refused if still too large
  const widths=[]; let big=1; ctx.createImageBitmap=async()=>({width:3200,height:1600});
  ctx.document.createElement=()=>{const c={getContext:()=>({drawImage(){},fillRect(){}}),toBlob:(cb,type)=>{widths.push(c.width);cb(new Blob(['x'],{type}));}};return c;};
  ctx.FileReader=class{readAsDataURL(){this.onload({target:{result:'data:image/webp;base64,'+(big-->0?'A'.repeat(1.6e6):'AAAA')}});}};
  await run('bdPaste')({name:'u',type:'image/png'});
  assert.deepEqual(widths,[1600,1100]); assert.equal(run('bd.data.nodes.length'),8,'the smaller one');
  widths.length=0; big=2; await run('bdPaste')({name:'v',type:'image/png'});
  assert.deepEqual(alerts.slice(1),['画像が大きすぎます']); assert.equal(run('bd.data.nodes.length'),8);
  // A GIF goes as it is, moving; one too large for that, a still, and said
  ctx.FileReader=class{readAsDataURL(f){this.onload({target:{result:'data:'+f.type+';base64,AAAA'}});}}; alerts.length=0;
  await run('bdPaste')({name:'g.gif',type:'image/gif',size:1000}); const gif=run('bd.data.nodes.at(-1).file');
  assert.match(gif,/\.gif$/); ctx.gif=gif; assert.equal(run('bd.draft.files[gif]'),'data:image/gif;base64,AAAA'); assert.ok(run('bdPicURL(bd.draft.files[gif])')); assert.deepEqual(alerts,[]);
  await run('bdPaste')({name:'h.gif',type:'image/gif',size:2e6}); assert.match(run('bd.data.nodes.at(-1).file'),/\.webp$/); assert.match(alerts[0],/動かない/); ctx.alert=()=>{};
  console.log('Board storage: failure notice, memory fallback, latest-edit retry, cleanup and async publication passed.');

  // ID-based comparisons cover contents, geometry, connections, unknown fields and relative order.
  ctx.changeBase=structuredClone(original);ctx.changeNext=structuredClone(original);
  Object.assign(ctx.changeNext.nodes[0],{text:'<script>literal</script>',x:20,width:120,color:'2',custom:{new:true}});
  ctx.changeNext.nodes.splice(1,1);ctx.changeNext.nodes.push({...original.nodes[1],id:'new'});
  ctx.changeNext.edges[0].toNode='c';ctx.changeNext.edges[0].label='updated';ctx.changeNext.extra={kept:false};
  const changes=JSON.parse(run('JSON.stringify(bdChanges(changeBase,changeNext))'));
  assert.deepEqual(changes.find(c=>c.key==='node/a').tags.sort(),['内容変更','移動','サイズ変更','見た目の変更','その他の変更'].sort());
  assert.deepEqual(changes.find(c=>c.key==='node/b').tags,['削除された']);
  assert.deepEqual(changes.find(c=>c.key==='node/new').tags,['新規']);
  assert.ok(changes.find(c=>c.key==='edge/line').tags.includes('接続変更'));
  assert.ok(changes.find(c=>c.key==='board'));assert.equal(changes.some(c=>c.key==='order/nodes'),false);
  assert.deepEqual(ctx.changeBase,original,'comparison must not modify its input');
  ctx.reordered={...original,nodes:[...original.nodes].reverse()};
  assert.equal(run('bdChanges(changeBase,reordered)[0].key'),'order/nodes');
  assert.equal(run('bdChanges(changeBase,changeBase,"old.canvas","new.canvas")[0].fields[0].label'),'ボードのファイル');
  ctx.protoBefore=JSON.parse('{"nodes":[{"id":"__proto__","text":"old","__proto__":"value"}]}');
  ctx.protoAfter=JSON.parse('{"nodes":[{"id":"__proto__","text":"new"}]}');
  assert.equal(run('bdChanges(protoBefore,protoAfter)[0].fields.find(f=>f.field==="__proto__").after'),undefined);

  const flush=()=>new Promise(setImmediate);
  const jsonReply=value=>({ok:true,status:200,json:async()=>value});
  const fileReply=value=>({ok:true,status:200,text:async()=>JSON.stringify(value)});
  const latestBoard=structuredClone(original);latestBoard.nodes[0].text='remote';
  const meta=version=>({artifact:{id:'test',version,versions:[1,2,3].filter(v=>v<=version).map(version=>({version,entry:'b.canvas'}))}});
  let remoteVersion=2, posts=[],reads=[];
  ctx.fileURL=(id,v,name)=>`/files/${id}/${v}/${name}`;
  const fetchComparison=async(url,options={})=>{
    reads.push(url);
    if(options.method==='POST'){posts.push(options.body.get('base_version'));return {ok:false,status:409};}
    if(url==='/api/artifacts/test')return jsonReply(meta(remoteVersion));
    if(url.startsWith('/files/test/'))return fileReply(latestBoard);
    throw Error('unexpected URL '+url);
  };
  ctx.fetch=fetchComparison;ctx.fetchOne=()=>{};ctx.parseHash=()=>({id:'test'});
  const modal=()=>body.querySelector('.board-conflict');
  const button=(d,text)=>d.querySelectorAll('button').find(b=>b.textContent===text);
  const flatten=e=>[e.textContent||'',...(e.children||[]).map(c=>typeof c==='string'?c:flatten(c))].join(' ');
  setup();run('bdEdit(b=>b.nodes[0].text="local")');
  const draftBefore=run('canon(bd.draft)');
  const comparison=run('bdConflict()');
  assert.equal(button(modal(),'上書きして保存').disabled,true,'overwrite disabled while loading');
  await comparison;
  assert.match(flatten(modal()),/同じ対象を両方で変更：1 件/);
  assert.match(flatten(modal()),/remote/);assert.match(flatten(modal()),/local/);
  assert.equal(run('canon(bd.draft)'),draftBefore,'review does not settle the draft');
  assert.equal(reads.includes('/files/test/1/b.canvas'),false,'cached true baseline avoids a needless read');
  // A new version arrives after review: post the reviewed version, so the server can reject again.
  remoteVersion=3;run('bd.latest=bd.want=3');
  button(modal(),'上書きして保存').onclick();await flush();
  assert.deepEqual(posts,['2']);assert.ok(modal());assert.match(flatten(modal()),/最新版 v3/);
  button(modal(),'キャンセル').onclick();assert.equal(run('canon(bd.draft)'),draftBefore);
  // A restored board has no cached baseline: read its actual base version, not its old restored contents.
  reads=[];run('delete bd.draft.was; bd.draft.base=2');
  await run('bdConflict()');
  assert.ok(reads.includes('/files/test/2/b.canvas'));
  assert.match(flatten(modal()),/基準 v2/);button(modal(),'キャンセル').onclick();
  // If the baseline is gone and wasn't cached, say so; the draft can still be saved over the latest (pinned), not
  // only thrown away, and throwing it away asks first
  ctx.fetch=async(url,options)=>url==='/api/artifacts/test'?jsonReply({artifact:{id:'test',version:3,versions:[{version:3,entry:'b.canvas'}]}}):fetchComparison(url,options);
  await run('bdConflict()');assert.equal(button(modal(),'上書きして保存').disabled,false);
  assert.match(flatten(modal()),/基準版が見つからない.*比較せずに上書きできます/);
  const kept=run('canon(bd.draft)');ctx.confirm=()=>false;button(modal(),'下書きを捨てる').onclick();
  assert.equal(run('canon(bd.draft)'),kept,'not thrown away unasked');assert.ok(modal());
  posts.length=0;button(modal(),'上書きして保存').onclick();await flush();
  assert.deepEqual(posts,['3'],'saved over the latest seen');button(modal(),'キャンセル').onclick();
  ctx.confirm=()=>true;
  // A page put over the board: saved over it with the base's pictures the draft shows (the page's files are kept)
  run('bdEdit(b=>b.nodes.push({id:"h",type:"file",file:"handwriting/h.png",x:0,y:0,width:10,height:10}))');
  let sentFiles=[],readPic=[];
  ctx.fetch=async(url,options={})=>{
    if(options.method==='POST'){posts.push(options.body.get('base_version'));sentFiles=options.body.getAll('file').map(f=>f.name);return {ok:false,status:409};}
    if(url==='/api/artifacts/test')return jsonReply({artifact:{id:'test',version:3,versions:[{version:2,entry:'b.canvas',files:['b.canvas','handwriting/h.png','handwriting/off.png']},{version:3,entry:'index.html',files:['index.html']}]}});
    if(url==='/files/test/2/handwriting/h.png'){readPic.push(url);return {ok:true,status:200,blob:async()=>new Blob(['png'],{type:'image/png'})};}
    throw Error('unexpected URL '+url);
  };
  await run('bdConflict()');assert.match(flatten(modal()),/最新版はボードではない.*比較せずに上書きできます/);
  posts.length=0;button(modal(),'上書きして保存').onclick();await flush();await flush();
  assert.deepEqual(posts,['3']);assert.deepEqual(readPic,['/files/test/2/handwriting/h.png']);
  assert.deepEqual(sentFiles,['b.canvas','handwriting/h.png'],'the picture shown, not one it doesn\'t show');
  button(modal(),'キャンセル').onclick();run('bdUndo()');
  ctx.fetch=fetchComparison;
  // An altered draft cannot be overwritten or discarded through a previously rendered confirmation.
  await run('bdConflict()');run('bdEdit(b=>b.nodes[0].text="newer local")');
  const newer=run('canon(bd.draft)');button(modal(),'下書きを捨てる').onclick();
  assert.equal(run('canon(bd.draft)'),newer);assert.equal(button(modal(),'上書きして保存').disabled,true);
  assert.match(flatten(modal()),/比較をやり直して/);button(modal(),'キャンセル').onclick();
  // Read failures can be retried; neither a failed nor an abandoned comparison modifies the draft.
  ctx.fetch=async()=>{throw Error('offline')};await run('bdConflict()');
  assert.equal(button(modal(),'上書きして保存').disabled,true);assert.match(flatten(modal()),/接続できません/);
  ctx.fetch=fetchComparison;button(modal(),'もう一度').onclick();await flush();
  assert.equal(button(modal(),'上書きして保存').disabled,false);button(modal(),'キャンセル').onclick();
  let pendingRead,signal;
  ctx.fetch=(_,options)=>{signal=options.signal;return new Promise(resolve=>pendingRead=resolve)};
  const abandoned=run('bdConflict()');ctx.parseHash=()=>({id:'another'});keys.hashchange();
  assert.equal(signal.aborted,true);assert.equal(modal(),undefined);
  pendingRead(jsonReply(meta(3))); // pretend fetch ignores abort; context and dialog guards must still win
  ctx.fetch=fetchComparison;await abandoned;
  assert.equal(modal(),undefined);assert.equal(run('canon(bd.draft)'),newer);
  ctx.parseHash=()=>({id:'test'});await run('bdConflict()');button(modal(),'下書きを捨てる').onclick();
  assert.equal(run('bd.draft'),null);assert.equal(run('bd.data.nodes[0].text'),'remote');
  console.log('Board conflict: ID diffs, shared targets, restored base, pinned version, stale actions, failures and navigation passed.');

  // An older board restored over a page: the draft of that version, drawn with its pictures; compared with the board
  // under the page and saved over the page with them (over the page's of the same name), the comments done up to the
  // page left done. Undone back to it, it stays; thrown away, the page is shown.
  const restoredPic={nodes:[{id:'p',type:'file',file:'images/p.png',x:0,y:0,width:10,height:10}]};
  ctx.kind=f=>/\.canvas$/.test(f)?'ボード':/\.png$/.test(f)?'画像':'HTML';ctx.location={};ctx.restoredPic=restoredPic;
  const vs=[{version:1,entry:'b.canvas',files:['b.canvas','images/p.png']},{version:2,entry:'b.canvas',files:['b.canvas']},{version:3,entry:'index.html',files:['index.html','b.canvas','images/p.png']}];
  ctx.cur={id:'test',version:3,versions:vs};
  const restoreOverPage=()=>{
    run('Object.assign(bd,{v:1,want:1,latest:3,newest:3,read:structuredClone(restoredPic),draft:null,past:[],next:[],busy:false});bd.box.isConnected=true;bdRestore()');
    run('bd.latest=1;bdShow()'); // show() after the hash: on bdHome
  };
  restoreOverPage();
  assert.equal(run('bd.draft.base'),1,'the draft of the version restored, not of the page');
  assert.equal(run('bd.draft.top'),3,'over the page');
  assert.equal(run('bdHome(cur)'),1,'shown on it');
  assert.ok(run('bd.plane').querySelectorAll('img').some(i=>i.src==='/files/test/1/images/p.png'),'with its pictures');
  run('bdEdit(b=>b.nodes[0].x=50)');run('bdUndo()');
  assert.equal(run('bd.draft?.base'),1,'undone back to the version, the draft stays under the page');
  assert.equal(run('bd.draft.top'),3,'still over the page');
  assert.equal(JSON.parse(run('bdLoad("test")?.top')),3,'kept');
  // Thrown away under the page: the page at once; a picture dropped meanwhile isn't put on the board left
  let shows=0;ctx.show=()=>{shows++;run('bd.box.isConnected=false');};
  run('bdDiscard()');assert.equal(shows,1,'the page shown');assert.equal(run('bd.draft'),null);
  const n=run('bd.data.nodes.length');run('bd.latest=bd.want=3;bd.newest=3');
  await run('bdPaste')({name:'w',type:'image/png'});
  assert.equal(run('bd.data.nodes.length'),n,'nothing pasted on a board no longer shown');assert.equal(run('bd.draft'),null);
  restoreOverPage();
  let picPosts=[],picSent=[],patched=[],overs=[];
  ctx.fetch=async(url,options={})=>{
    if(options.method==='POST'){picPosts.push(options.body.get('base_version'));overs.push(options.body.get('over'));picSent=options.body.getAll('file').map(f=>f.name);
      return jsonReply({artifact:{id:'test',version:4,versions:[...vs,{version:4,entry:'b.canvas',files:['b.canvas','images/p.png']}],comments:[{id:'c0',done_in:1},{id:'c2',done_in:2},{id:'c3',done_in:3}]},version:4});}
    if(options.method==='PATCH'){patched.push(url);return jsonReply({artifact:{id:'test',version:4,versions:vs}});}
    if(url==='/api/artifacts/test')return jsonReply({artifact:{id:'test',version:3,versions:vs}});
    if(url==='/files/test/1/b.canvas')return fileReply(restoredPic);
    if(url==='/files/test/2/b.canvas')return fileReply(latestBoard);
    if(url==='/files/test/1/images/p.png')return {ok:true,status:200,blob:async()=>new Blob(['png'],{type:'image/png'})};
    throw Error('unexpected URL '+url);
  };
  await run('bdConflict()');
  assert.match(flatten(modal()),/最新版はボードではありません/,'not "came while saving"');
  assert.match(flatten(modal()),/最新版 v3 はボードではないため、ボードの v2 と比べます。基準 v1 と比較：ボード v2/,'the board under the page compared');
  button(modal(),'上書きして保存').onclick();await flush();await flush();await flush();
  assert.deepEqual(picPosts,['3'],'saved over the page');
  assert.deepEqual(picSent,['b.canvas','images/p.png'],'with the pictures of the version restored, over the page\'s of the same name');
  assert.deepEqual(patched,[],'the comments done up to the page stay done');assert.deepEqual(overs,[null],'none saved over but the page');
  assert.equal(run('bd.draft'),null);
  // The newest board restored over the page: nothing newer to compare, said so (not a base gone), saved over it
  run('Object.assign(bd,{v:2,want:2,latest:3,newest:3,read:structuredClone(restoredPic),draft:null,past:[],next:[]});bdRestore()');
  assert.equal(run('bd.draft.base'),2);
  await run('bdConflict()');
  assert.match(flatten(modal()),/最新版はボードではありません.*最新版はボードではないため比較できません。比較せずに上書きできます/);
  assert.equal(button(modal(),'上書きして保存').disabled,false);button(modal(),'キャンセル').onclick();
  // Unread, it is still a page over it, not "came while saving"
  restoreOverPage();ctx.fetch=async()=>{throw Error('offline')};
  await run('bdConflict()');assert.match(flatten(modal()),/最新版はボードではありません.*接続できません/);button(modal(),'キャンセル').onclick();
  // Over the page too, the board's own file node isn't sent twice (the server refuses the save)
  run('bdEdit(b=>b.nodes.push({id:"self",type:"file",file:bd.draft.name,x:20,y:0,width:10,height:10}))');
  picPosts=[];ctx.fetch=async(url,options={})=>{
    if(options.method==='POST'){picPosts.push(options.body.get('base_version'));picSent=options.body.getAll('file').map(f=>f.name);return {ok:false,status:409};}
    if(url==='/api/artifacts/test')return jsonReply({artifact:{id:'test',version:3,versions:vs}});
    if(url==='/files/test/1/b.canvas')return fileReply(restoredPic);
    if(url==='/files/test/2/b.canvas')return fileReply(latestBoard);
    if(url==='/files/test/1/images/p.png')return {ok:true,status:200,blob:async()=>new Blob(['png'],{type:'image/png'})};
    throw Error('unexpected URL '+url);
  };
  await run('bdConflict()');button(modal(),'上書きして保存').onclick();await flush();await flush();
  assert.deepEqual(picPosts,['3']);assert.deepEqual(picSent,['b.canvas','images/p.png'],'the board once');
  button(modal(),'キャンセル').onclick();
  // A board put over the page since: its pictures of the same name win (as over any board), and a comment done in it
  // is opened again (those done up to the page stay done)
  const v4=[...vs,{version:4,entry:'b.canvas',files:['b.canvas','images/p.png']}];picPosts=[];picSent=[];patched=[];overs=[];
  ctx.fetch=async(url,options={})=>{
    if(options.method==='POST'){picPosts.push(options.body.get('base_version'));overs.push(options.body.get('over'));picSent=options.body.getAll('file').map(f=>f.name);
      return jsonReply({artifact:{id:'test',version:5,versions:[...v4,{version:5,entry:'b.canvas',files:['b.canvas','images/p.png']}],comments:[{id:'c2',done_in:2},{id:'c3',done_in:3},{id:'c4',done_in:4}]},version:5});}
    if(options.method==='PATCH'){patched.push(url);return jsonReply({artifact:{id:'test',version:5,versions:v4}});}
    if(url==='/api/artifacts/test')return jsonReply({artifact:{id:'test',version:4,versions:v4}});
    if(url==='/files/test/1/b.canvas')return fileReply(restoredPic);
    if(url==='/files/test/4/b.canvas')return fileReply(latestBoard);
    throw Error('unexpected URL '+url);
  };
  await run('bdConflict()');
  assert.match(flatten(modal()),/保存する間に新しい版が出ました/,'a board came over the page');
  button(modal(),'上書きして保存').onclick();await flush();await flush();await flush();
  assert.deepEqual(picPosts,['4']);assert.deepEqual(picSent,['b.canvas'],'the newer board\'s picture kept, the board once');
  assert.deepEqual(overs,['3'],'over the page: those done after it open again (c4), in the same write');assert.deepEqual(patched,[],'no PATCH');
  console.log('Board restored over a page: its pictures, compared with the board under it, kept when undone, thrown away to the page passed.');

  // A file node's other file opens in a tab (Markdown and boards as pages); one not in the version, or outside it, doesn't
  const shelf={nodes:[{id:'f1',type:'file',file:'files/a.pdf',x:0,y:0,width:10,height:10},{id:'f2',type:'file',file:'notes.md',x:20,y:0,width:10,height:10},
    {id:'f3',type:'file',file:'gone.pdf',x:40,y:0,width:10,height:10},{id:'f4',type:'file',file:'../x.pdf',x:60,y:0,width:10,height:10}]};
  ctx.kind=ctx.realKind;
  ctx.cur={id:'test',version:5,versions:[{version:5,entry:'b.canvas',files:['b.canvas','files/a.pdf','notes.md','../x.pdf']}]};ctx.shelf=shelf;
  run('Object.assign(bd,{v:5,want:5,latest:5,newest:5,read:structuredClone(shelf),draft:null,past:[],next:[],busy:false});bd.box.isConnected=true;bdShow()');
  const hrefs=id=>run('bd.els.get('+JSON.stringify(id)+')').querySelectorAll('a').map(x=>x.href);
  assert.deepEqual(hrefs('f1'),['/files/test/5/files/a.pdf']);
  assert.deepEqual(hrefs('f2'),['/files/test/5/notes.md?render'],'Markdown as a page');
  assert.equal(run('bd.els.get("f2")').querySelectorAll('img').length,0,'no cover for Markdown');
  assert.equal(run('bd.els.get("f2")').querySelectorAll('small')[0].textContent,'Markdown');
  assert.deepEqual(hrefs('f3'),[],'not in the version');assert.deepEqual(hrefs('f4'),[],'outside the version');
  run('bdSelect("f1")');
  run('bdBars()');assert.ok(run('bd.tools').querySelectorAll('a').some(x=>x.href==='/files/test/5/files/a.pdf'&&x.textContent==='開く'),'Open among the tools');
  const opens=()=>run('bd.tools').querySelectorAll('a').filter(x=>x.textContent==='開く').map(x=>x.href);
  run('bdSelect("f3");bdBars()');assert.deepEqual(opens(),[],'no Open for a file not in the version');
  run('bdSelect("f4");bdBars()');assert.deepEqual(opens(),[],'nor for one outside it');
  // A newer version drawn under the same selection: Open follows it (not the version first drawn)
  run('bdSelect("f1");bdBars()');
  ctx.cur.versions.push({version:6,entry:'b.canvas',files:['b.canvas','files/a.pdf']});ctx.cur.version=6;
  run('Object.assign(bd,{v:6,want:6,latest:6,newest:6});bdShow();bdSelect("f1");bdBars()');
  assert.deepEqual(opens(),['/files/test/6/files/a.pdf'],'Open opens the version drawn');
  // Paths as the server cleans them, a board as a page, and a draft's base (not the latest) for the files
  ctx.cur.versions.push({version:7,entry:'b.canvas',files:['b.canvas','notes.md','files/a.pdf','sub.canvas']});ctx.cur.version=7;
  ctx.shelf7={nodes:[{id:'g1',type:'file',file:'./notes.md',x:0,y:0,width:10,height:10},{id:'g2',type:'file',file:'files//x/../a.pdf',x:20,y:0,width:10,height:10},
    {id:'g3',type:'file',file:'sub.canvas',x:40,y:0,width:10,height:10},{id:'g4',type:'file',file:'files\\a.pdf',x:60,y:0,width:10,height:10}]};
  run('Object.assign(bd,{v:7,want:7,latest:7,newest:7,read:structuredClone(shelf7),draft:null});bdShow()');
  assert.deepEqual(['g1','g2','g3','g4'].map(id=>hrefs(id)[0]),['/files/test/7/notes.md?render','/files/test/7/files/a.pdf','/files/test/7/sub.canvas?render','/files/test/7/files/a.pdf']);
  run('Object.assign(bd,{v:8,want:8,latest:8,newest:8,draft:{base:7,name:"b.canvas",board:structuredClone(shelf7)}});bdShow()');
  ctx.cur.versions.push({version:8,entry:'b.canvas',files:['b.canvas']});ctx.cur.version=8;run('bdShow()');
  assert.deepEqual(hrefs('g3'),['/files/test/7/sub.canvas?render'],'a draft opens its base\'s files');
  assert.equal(run('bd.els.get("g2")').querySelectorAll('img')[0].src,'/api/artifacts/test/cover?v=7&f=files%2Fa.pdf&k=1','and their covers');
  console.log('Board file nodes: other files open in a tab, Markdown as a page, missing or outside ones not passed.');

  // Files put on the board (このボードに置く): where dropped, each in its own files/<id>/, sent with the draft and its
  // pictures over the version the draft was made from; the draft and storage untouched till it is saved
  ctx.cur={id:'test',version:9,versions:[{version:9,entry:'b.canvas',files:['b.canvas']}]};
  ctx.base9={nodes:[{id:'n1',type:'text',text:'x',x:0,y:0,width:10,height:10}]};
  run('Object.assign(bd,{art:"test",v:9,want:9,latest:9,newest:9,name:"b.canvas",read:structuredClone(base9),draft:null,past:[],next:[],busy:false,view:{x:100,y:50,k:2}});bdShow()');
  const dropOn=(type,x=300,y=250)=>run('bdDrop')({clientX:x,clientY:y,dataTransfer:{files:[{type}]}});
  const canPut=(name='a.pdf',id='test')=>run('bdCanPut')([{name}],id);
  assert.equal(dropOn('application/pdf',-5),false); assert.equal(canPut(),false,'dropped beside the board: not offered');
  assert.equal(dropOn('application/pdf'),false,'not an image: to the dialog');
  assert.deepEqual([...run('bdDropAt')],[100,100],'where it was dropped, on the board');
  assert.equal(canPut(),true);
  assert.equal(canPut('dir/a.pdf'),false,'a folder: not offered');
  assert.equal(canPut('a.pdf','other'),false,'another artifact: not offered');
  run('bd.busy=true'); assert.equal(canPut(),false,'being saved: not offered'); run('bd.busy=false');
  run('bd.newest=10'); assert.equal(canPut(),false,'under a page: not offered'); run('bd.newest=9');
  run('bd.want=8'); assert.equal(canPut(),false,'an older version shown: not offered'); run('bd.want=9');
  ctx.draft9={base:8,name:'b.canvas',board:structuredClone(ctx.base9)};
  run('bd.draft=draft9;bdShow()'); assert.equal(canPut(),false,'a draft from an older version: not offered');
  ctx.draft9={base:9,name:'b.canvas',board:{nodes:[...ctx.base9.nodes,{id:'p',type:'file',file:'images/p.webp',x:0,y:20,width:10,height:10}]},files:{'images/p.webp':'data:image/webp;base64,AAAA'}};
  run('bd.draft=draft9;bdStore("test",bd.draft);bdShow()'); assert.equal(canPut(),true,'a draft from the latest: offered');
  const before=saved.get('artitail.board.test');
  const p1=run('bdPutForm')([{file:new Blob(['%PDF']),name:'a.pdf'},{file:new Blob(['v']),name:'が.mp4'}]), p2=run('bdPutForm')([{file:new Blob(['%PDF']),name:'a.pdf'}]);
  assert.deepEqual([run('bdPutUnchanged')('test',p1),run('bdPutUnchanged')('other',p1),run('bdPutUnchanged')('test',{...p1,was:'{}'})],[true,false,false],'the board as sent: only this one, not edited');
  assert.equal(saved.get('artitail.board.test'),before,'nothing stored till it is saved'); assert.equal(run('bd.draft'),ctx.draft9);
  assert.equal(p1.fd.get('base_version'),'9'); assert.equal(p1.fd.get('id'),'test'); assert.equal(p1.fd.get('keep_files'),'true'); assert.equal(p1.fd.get('entry'),'b.canvas');
  const names=p1.fd.getAll('file').map(f=>f.name), put1=p1.board.nodes.slice(2), put2=p2.board.nodes.slice(2);
  assert.equal(names[0],'b.canvas'); assert.equal(names[1],'images/p.webp','the draft\'s picture goes with it');
  assert.deepEqual(names.slice(2),put1.map(n=>n.file),'each file sent where its node points');
  assert.match(put1[0].file,/^files\/[0-9a-f]{16}\/a\.pdf$/); assert.ok(put1[1].file.endsWith('/が.mp4'),'the name as NFC');
  assert.notEqual(put1[0].file,put2[0].file,'the same name put twice: two files');
  assert.deepEqual([put1[0].x,put1[0].y,put1[1].x,put1[1].y],[-10,-50,-36,9],'centered where dropped, a little apart');
  assert.deepEqual(JSON.parse(await p1.fd.get('file').text()).nodes.map(n=>n.id),['n1','p',...put1.map(n=>n.id)],'the draft with the nodes');
  ctx.put=()=>{}; ctx.location={hash:'#test/v9'}; ctx.parseHash=()=>({id:'test',v:9});
  run('bd.name="old.canvas"');
  run('bdPutDone')('test',{artifact:{id:'test',version:10,versions:[]},version:10},p1);
  assert.equal(run('bd.name'),'b.canvas','the name it was saved under (its draft\'s)');
  assert.equal(ctx.location.hash,'test','put from #id/v9: the address is the one saved');
  assert.equal(run('bd.draft'),null); assert.equal(saved.has('artitail.board.test'),false,'the draft went with it');
  assert.deepEqual(run('bd.data.nodes.map(n=>n.id)'),['n1','p',...put1.map(n=>n.id)],'drawn as saved');
  assert.deepEqual([run('bd.v'),run('bd.latest'),run('bd.saved')],[10,10,10]);
  assert.deepEqual([...run('bd.many')],put1.map(n=>n.id),'the files put, selected');
  ctx.cur.versions=[{version:10,entry:'b.canvas',files:['b.canvas','images/p.webp',...put1.map(n=>n.file)]}];run('bdShow()');
  const card=run('bd.els.get('+JSON.stringify(put1[0].id)+')').querySelectorAll('a')[0];
  assert.deepEqual([card.querySelectorAll('b')[0].textContent,card.querySelectorAll('small')[0].textContent],['a','PDF'],'its card: its name and kind');
  assert.equal(card.querySelectorAll('img')[0].src,'/api/artifacts/test/cover?v=10&f='+encodeURIComponent(put1[0].file)+'&k=1','a PDF\'s cover, of the version drawn');
  assert.deepEqual([put1[0].width,put1[0].height,put1[1].width,put1[1].height],[220,300,320,230],'a PDF\'s card tall, a video\'s wide');
  run('bd.read.nodes.push({id:"zip",type:"file",file:"files/0123456789abcdef/data.zip",x:0,y:0,width:10,height:10})');
  ctx.cur.versions=[{version:10,entry:'b.canvas',files:['b.canvas','files/0123456789abcdef/data.zip']}];run('bdShow()');
  assert.deepEqual(run('bd.els.get("zip")').querySelectorAll('small').map(x=>x.textContent),['ZIP'],'a file of no kind: its extension');
  assert.equal(run('bd.els.get("zip")').querySelectorAll('img').length,0,'no cover');
  // A restored draft's file the version drawn hasn't: its cover from the version it is brought back from, as its link
  ctx.keepBd=run('({want:bd.want,latest:bd.latest,dataV:bd.dataV,draft:bd.draft})');const keepCur=ctx.cur;
  ctx.cur={id:'test',version:10,versions:[{version:4,entry:'b.canvas',files:['b.canvas','files/x/a.pdf']},{version:10,entry:'b.canvas',files:['b.canvas']}]};
  run('Object.assign(bd,{want:10,latest:10,dataV:10,draft:{restored:4}})');
  assert.equal(run('bdCard')({type:'file',file:'files/x/a.pdf'},'u').querySelectorAll('img')[0].src,'/api/artifacts/test/cover?v=4&f=files%2Fx%2Fa.pdf&k=1');
  ctx.cur=keepCur;run('Object.assign(bd,keepBd)');
  run('bd.read.nodes.pop()');
  // A file's name (名前): on its card, found by search; written empty, its file's again
  ctx.cur.versions=[{version:10,entry:'b.canvas',files:['b.canvas','images/p.webp',...put1.map(n=>n.file)]}];
  const pid=JSON.stringify(put1[0].id), name=v=>{run('bdWrite('+pid+')');const ta=run('bd.plane').querySelector('textarea');ta.value=v;ta.listeners.blur();};
  run('bdSelect('+pid+');bdBars()');
  assert.ok(run('bd.tools').querySelectorAll('button').some(x=>x.textContent==='名前'),'名前 among a file\'s tools');
  name('スマートグラスの動向と考察');
  assert.equal(run('bdNode(bd.data,'+pid+').label'),'スマートグラスの動向と考察');
  assert.equal(run('bd.els.get('+pid+')').querySelectorAll('b')[0].textContent,'スマートグラスの動向と考察','the name on its card');
  run('bd.search.panel.hidden=false;bd.search.input.value="グラスの動";bdFindUpdate()');
  assert.deepEqual([...run('bd.search.hits')],[put1[0].id],'found by its name in the board\'s search');
  run('bd.search.input.value="a.pdf";bdFindUpdate()'); assert.ok(run('bd.search.hits').includes(put1[0].id),'and by its file');
  run('bd.search.panel.hidden=true;bdFindUpdate()');
  assert.equal(run('bdSpot')({node:put1[0].id}),'ファイル「スマートグラスの動向と考察」','a comment on it says its name');
  // ↩ alone ends a name, and a name is one line
  run('bdWrite('+pid+')'); const ta2=run('bd.plane').querySelector('textarea'); ta2.value='上\n下';
  ta2.listeners.keydown({key:'Enter',preventDefault(){},stopPropagation(){}});
  assert.equal(run('bd.writing'),null,'↩ ends it'); assert.equal(run('bdNode(bd.data,'+pid+').label'),'上 下');
  name('  ');
  assert.equal(run('bdSpot')({node:put1[0].id}),'ファイル「a」','unnamed: its file\'s name, not its folder');
  assert.equal(run('bdNode(bd.data,'+pid+')').label,undefined,'written empty: none');
  assert.equal(run('bd.els.get('+pid+')').querySelectorAll('b')[0].textContent,'a','its file\'s name again');
  run('bdSelect("p");bdBars()');
  assert.ok(!run('bd.tools').querySelectorAll('button').some(x=>x.textContent==='名前'),'not for a picture');
  const odd=run('bdPutForm')([{file:new Blob(['x']),name:'a"b\\c\u0001.pdf'}]).board.nodes.at(-1).file;
  assert.match(odd,/^files\/[0-9a-f]{16}\/a_b_c_\.pdf$/,'", \\ and control characters made _');
  const cov=()=>run('bd.els.get('+pid+')').querySelectorAll('img');
  cov()[0].onerror({target:cov()[0]}); run('bdShow()');
  assert.equal(cov().length,0,'a cover the server couldn\'t make: not asked for again');
  run('globalThis.realNow=Date.now;Date.now=()=>realNow()+61e3;bdShow();Date.now=realNow');
  assert.equal(cov().length,1,'a minute later: asked for again (the server may have been restarting)');
  for(const f of ['/abs/r.pdf','../x.pdf']) assert.equal(run('bdTitle')({file:f}),f,'no path of a version: its name as written');
  console.log('Board files put: offered only on the latest board, sent with the draft in their own places, drawn as saved passed.');
  await inkTests();
})().catch(e=>{console.error(e);process.exitCode=1;});

// Ink (15-ink.js): read as the server reads it, drawn and bounded the same, merged by stroke, cut in pieces of their
// own; a board's handwriting edited into a new file, its strokes kept still
async function inkTests() {
  const same = (a, b, msg) => assert.equal(JSON.stringify(a), JSON.stringify(b), msg); // values of the vm's realm
  ctx.inkOK = '{"ink":1,"strokes":[{"id":"a1","tool":"pen","color":"ink","width":4,"points":[0,0,100,0]},{"id":"b-2_","tool":"marker","color":"5","width":18,"points":[10,10]},{"id":"c","tool":"pen","color":"#A0B1C2","width":0.5,"points":[-5,-5,5,5,9,1]}]}';
  const ss = run('inkRead(inkOK)');
  assert.equal(ss.length, 3); same(ss[2].pts, [[-5,-5],[5,5],[9,1]]);
  same(run('inkBounds(inkRead(inkOK))'), {x:-21.25, y:-21.25, w:139.25, h:56.25}, 'bounds as store.InkBounds');
  assert.equal(run('inkD([[-5,-5],[5,5],[9,1]])'), 'M-5.0 -5.0Q5.0 5.0 7.0 3.0L9.0 1.0', 'the path as store.inkPath');
  assert.equal(run('inkD([[10,10]])'), 'M10.0 10.0l0 0');
  same(run('inkRead(inkText(inkRead(inkOK)))'), ss, 'written and read again');
  assert.ok(run('inkRead(\'{"ink":1,"strokes":[]}\')').length === 0, 'an empty whiteboard');
  const g = '"tool":"pen","color":"ink","width":4,"points":[0,0]';
  for (const bad of ['{"strokes":[]}', '{"ink":2,"strokes":[]}', '{"ink":1,"strokes":[],"svg":1}', `{"ink":1,"strokes":[{"id":"a",${g},"d":"M"}]}`,
    `{"ink":1,"strokes":[{${g}}]}`, `{"ink":1,"strokes":[{"id":"a",${g}},{"id":"a",${g}}]}`, `{"ink":1,"strokes":[{"id":"a b",${g}}]}`,
    '{"ink":1,"strokes":[{"id":"a","tool":"brush","color":"ink","width":4,"points":[0,0]}]}', '{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"red","width":4,"points":[0,0]}]}',
    '{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":0,"points":[0,0]}]}', '{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,0,1]}]}',
    '{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,1e7]}]}', '[1]', 'x',
    '{"ink":1,"strokes":null}', '{"ink":1,"strokes":[]}' + ' '.repeat(4 << 20)]) {
    ctx.x = bad; assert.equal(run('inkRead(x)'), null, bad);
  }
  // Merged when no stroke is touched by both: theirs, less what I removed, with mine added or changed
  const S = (id, x = 0) => ({id, tool:'pen', color:'ink', width:4, pts:[[x,0],[x+10,0]]});
  ctx.m = {base:[S('a'),S('b'),S('c')], mine:[S('a',5),S('c'),S('n')], theirs:[S('a'),S('b'),S('c'),S('t')]};
  same(run('inkMerge(m.base,m.mine,m.theirs)').map(s => s.id + s.pts[0][0]), ['a5','c0','t0','n0'], 'my move, my delete, my add and theirs');
  ctx.m = {base:[S('a'),S('b')], mine:[S('a',5),S('b')], theirs:[S('b')]};
  assert.equal(run('inkMerge(m.base,m.mine,m.theirs)'), null, 'moved here, deleted there: asked');
  ctx.m = {base:[S('a')], mine:[S('x'),S('y')], theirs:[S('z')]}; // both erased part of a: each made its own pieces
  assert.equal(run('inkMerge(m.base,m.mine,m.theirs)'), null, 'erased on both sides: asked');
  // An eraser through the middle: two pieces, new ids, cut where the circle (5, and the half width 2) crosses
  ctx.s = {id:'x', tool:'pen', color:'ink', width:4, pts:[[0,0],[100,0]]};
  const ps = run('inkCut(s,[50,0],5)');
  assert.equal(ps.length, 2); assert.ok(ps.every(p => p.id !== 'x' && /^[0-9a-f]{16}$/.test(p.id)) && ps[0].id !== ps[1].id, 'pieces get ids of their own');
  const r6 = l => l.map(p => p.pts.map(q => q.map(v => +v.toFixed(6))));
  same(r6(ps), [[[0,0],[43,0]],[[57,0],[100,0]]], 'the part under the eraser is gone, the rest kept');
  ctx.s = {id:'x', tool:'pen', color:'ink', width:4, pts:[[0,0],[1e6,0]]};
  assert.ok(run('inkCut(s,[5e5,0],1)').every(p => p.pts.length === 2), 'a long line cut without a million points');
  ctx.s = {id:'x', tool:'pen', color:'ink', width:4, pts:[[0,0],[10,0],[20,0],[30,0]]};
  same(r6(run('inkCut(s,[15,0],1)')), [[[0,0],[10,0],[12,0]],[[18,0],[20,0],[30,0]]], 'its points kept, the cut between two');
  same(r6(run('inkCut(s,[0,0],1)')), [[[3,0],[10,0],[20,0],[30,0]]], 'from its start');
  same(run('inkCut(s,[30,10],1)'), [run('s')], 'missed: the stroke itself, its id the same');
  ctx.s = {id:'x', tool:'pen', color:'ink', width:4, pts:[[-10,0],[-3,0],[0,0],[3,0],[10,0]]}; // points on the circle's edge
  same(r6(run('inkCut(s,[0,0],1)')), [[[-10,0],[-3,0]],[[3,0],[10,0]]], 'ends on the edge: cut there, not joined across');
  ctx.s = {id:'x', tool:'pen', color:'ink', width:4, pts:[[0,0],[3,0],[10,0]]};
  same(r6(run('inkCut(s,[0,0],1)')), [[[3,0],[10,0]]], 'from inside out through a point on the edge: the rest kept');
  ctx.s = {id:'x', tool:'pen', color:'ink', width:4, pts:[[-10,3],[0,3],[10,3]]}; // a vertex touching it from outside
  same(run('inkCut(s,[0,0],1)'), [run('s')], 'only touched: the stroke itself');
  // Numbers as they came: a stroke not drawn here is written back as read
  ctx.x = '{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":0.55,"points":[0.04,0.03,1.25,2]}]}';
  assert.equal(run('inkText(inkRead(x))'), ctx.x + '\n', 'not rounded');
  // Drawn with a finger: the side of the hand touching on later leaves the line be; two fingers together zoom
  run('requestAnimationFrame = () => {}; globalThis.ipHost = el("div"); globalThis.ip = inkPlane(ipHost, [])');
  const svg = run('ipHost.children[0]'), pe = (type, id, x, ms, y = 0) => svg.listeners[type]({type, pointerId:id, pointerType:'touch', clientX:x, clientY:y, timeStamp:ms, button:0});
  pe('pointerdown', 1, 0, 0); pe('pointermove', 1, 50, 50, 40); pe('pointerdown', 2, 300, 400); pe('pointermove', 2, 900, 450);
  pe('pointerup', 2, 900, 480); pe('pointermove', 1, 100, 500); pe('pointerup', 1, 100, 700); // the touch lifted before the line ends
  same(run('ip.P.strokes').map(s => s.pts.map(p => p[0])), [[0, 50, 100]], 'a touch landed later: the line drawn on');
  assert.equal(run('ip.P.view.k'), 1, 'and nothing zoomed');
  pe('pointerdown', 3, 0, 1000); pe('pointerdown', 4, 100, 1040); pe('pointermove', 4, 200, 1050); pe('pointerup', 3, 0, 1100); pe('pointerup', 4, 200, 1100);
  assert.equal(run('ip.P.strokes.length'), 1, 'two fingers together: no line');
  assert.equal(run('ip.P.view.k'), 2, 'zoomed');
  // One of three fingers gone: the two left go on from where they are
  const viewWas = {...run('ip.P.view')}; run('Object.assign(ip.P.view, {x: 0, y: 0, k: 1})');
  pe('pointerdown', 31, 0, 1200); pe('pointerdown', 32, 100, 1210); pe('pointerdown', 33, 900, 1220); pe('pointerup', 31, 0, 1300); pe('pointermove', 32, 101, 1310);
  assert.ok(Math.abs(run('ip.P.view.k') - 1) < 0.05 && Math.abs(run('ip.P.view.x')) < 20, 'no jump: ' + JSON.stringify(run('ip.P.view')));
  pe('pointerup', 32, 101, 1400); pe('pointerup', 33, 900, 1400); Object.assign(run('ip.P.view'), viewWas);
  // Space held, the window left: let go of (its keyup never comes here)
  const strokesNow = run('ip.P.strokes.length'); run('ip.hold(true)'); keys.blur(); pe('pointerdown', 34, 0, 1500); assert.equal(run('ip.drawing') && svg.parent.querySelectorAll('path').length > strokesNow, true, 'the pen draws'); svg.listeners.pointercancel({pointerId: 34});
  const pen = (type, id, x, ms, y = 0) => svg.listeners[type]({type, pointerId:id, pointerType:'pen', clientX:x, clientY:y, timeStamp:ms, button:0});
  pe('pointerdown', 5, 0, 2000); pe('pointerdown', 6, 100, 2010); pe('pointerup', 5, 0, 2100); // 6's end never comes (iOS)
  svg.listeners.touchend({touches: [{}]}); 
  pe('pointerdown', 99, 0, 2200); pe('pointerup', 99, 0, 2300);
  assert.equal(run('ip.P.strokes.length'), 1, 'a finger still on the glass: 6 still held, so the next touch pinches');
  svg.listeners.touchend({touches: []});
  pe('pointerdown', 7, 0, 3000); pe('pointermove', 7, 30, 3050, 20); pe('pointerup', 7, 60, 3100);
  assert.equal(run('ip.P.strokes.length'), 2, 'a finger whose end never came: gone with the last touch, drawn on after');
  pe('pointerdown', 8, 0, 4000); pe('pointerdown', 9, 100, 4010); pe('pointerup', 8, 0, 4100); // and again, then a pencil
  pen('pointerdown', 10, 0, 5000); pen('pointermove', 10, 30, 5050, 20); pen('pointerup', 10, 60, 5100);
  assert.equal(run('ip.P.strokes.length'), 3, 'the pencil writes though a finger seems held');
  pe('pointerdown', 11, 500, 6000); pe('pointermove', 11, 520, 6050, 9); // the palm first
  pen('pointerdown', 12, 0, 6100); pe('pointerdown', 13, 400, 6110); pe('pointercancel', 11, 520, 6120); pe('pointerup', 13, 400, 6150);
  pen('pointermove', 12, 30, 6200, 20); pen('pointerup', 12, 60, 6300);
  same(run('ip.P.strokes.at(-1).pts[0]'), [0, 0], 'the pencil over a palm that landed first; the hand let be');
  assert.equal(run('ip.P.strokes.length'), 4, 'the palm drew nothing');
  pe('pointerdown', 14, 0, 7000); pe('pointermove', 14, 30, 7050, 20); pe('pointercancel', 14, 30, 7100);
  assert.equal(run('ip.P.strokes.length'), 4, 'a touch the system took (the palm): no line');
  const before = JSON.stringify(run('ip.P.strokes')), undos = run('ip.P.past.length');
  run('ip.tool = "eraser"'); pe('pointerdown', 15, 0, 8000); pe('pointermove', 15, 5, 8050); pe('pointercancel', 15, 5, 8100);
  assert.equal(JSON.stringify(run('ip.P.strokes')), before, 'a palm the system took with the eraser: nothing erased');
  run('ip.tool = "lasso"; ip.P.sel.add(ip.P.strokes[0].id)'); pe('pointerdown', 16, 50, 9000, 10); pe('pointermove', 16, 90, 9050, 10);
  pen('pointerdown', 17, 300, 9100); pen('pointerup', 17, 300, 9200);
  assert.equal(JSON.stringify(run('ip.P.strokes')), before, 'a move the pencil cut short: put back');
  run('ip.tool = "pen"'); pe('pointerdown', 18, 0, 10000); pe('pointermove', 18, 30, 10050, 20); svg.listeners.touchcancel({touches: []}); pe('pointerup', 18, 30, 10100);
  assert.equal(JSON.stringify(run('ip.P.strokes')), before, 'touches the system took: no line');
  assert.equal(run('ip.P.past.length'), undos, 'and nothing to undo');
  const n = run('ip.P.strokes.length');
  pen('pointerdown', 19, 0, 11000); pen('pointermove', 19, 30, 11050, 20); svg.listeners.touchend({touches: []}); svg.listeners.touchcancel({touches: []});
  pen('pointermove', 19, 60, 11100, 0); pen('pointerup', 19, 60, 11150);
  same(run('ip.P.strokes.at(-1).pts.length'), 3, 'the pencil writes on though a finger lifts or is taken');
  pe('pointerdown', 20, 0, 12000); pe('pointermove', 20, 30, 12050, 20); svg.listeners.touchend({touches: []}); // its pointerup never comes
  assert.equal(run('ip.P.strokes.length'), n + 2, "a finger's line whose end never came: kept, the last touch gone");
  pe('pointerdown', 21, 0, 13000); pe('pointermove', 21, 30, 13050, 20); pe('pointerup', 21, 30, 13100);
  assert.equal(run('ip.P.strokes.length'), n + 3, 'and drawn on after');
  const k = run('ip.P.view.k'); svg.listeners.gesturestart({preventDefault() {}});
  pe('pointerdown', 22, 0, 14000); svg.listeners.gesturechange({scale: 2, clientX: 0, clientY: 0, preventDefault() {}}); pe('pointerup', 22, 0, 14100);
  assert.equal(run('ip.P.view.k'), k, 'a touch down: Safari\'s pinch zooms nothing');
  svg.listeners.gesturestart({preventDefault() {}}); svg.listeners.gesturechange({scale: 2, clientX: 0, clientY: 0, preventDefault() {}});
  assert.equal(run('ip.P.view.k'), k * 2, 'a trackpad: it zooms');
  svg.listeners.pointerdown({type:'pointerdown', pointerId:23, pointerType:'mouse', button:2, clientX:0, clientY:0, timeStamp:15000});
  pe('pointerdown', 24, 0, 16000); pe('pointermove', 24, 30, 16050, 20); pe('pointerup', 24, 30, 16100);
  assert.equal(run('ip.P.strokes.length'), n + 5, 'a right click starts nothing');
  run('ip.tool = "lasso"; ip.P.sel.clear(); ip.P.sel.add(ip.P.strokes[0].id)'); pe('pointerdown', 25, 900, 17000, 900); pe('pointercancel', 25, 900, 17050, 900);
  assert.equal(run('ip.P.sel.size'), 1, 'a palm taken with the lasso: the selection kept');
  run('ip.tool = "pen"');
  // The editor's strokes kept as they are drawn: the page gone, opened again it goes on from them; 完了 or キャンセル drops them
  ctx.editing = [{id:'s1', tool:'pen', color:'ink', width:4, pts:[[0,0],[68,18]]}]; ctx.confirm = () => true; ctx.got = [];
  const hand = 'artitail.hand.test/handwriting/a.ink', openInk = ok => { ctx.ok = ok; return run('inkEdit(editing, {title:"x", draft:"test/handwriting/a.ink", done: async ss => { got.push(ss.length); return ok; }})'); };
  const dot = d => { const pl = d.querySelector('.inkplane'), e = {button:0, pointerId:1, clientX:9, clientY:9, preventDefault(){}}; pl.listeners.pointerdown(e); pl.listeners.pointerup(e); };
  const press = async (d, label) => { await d.querySelector('.inktop').children.find(b => b.textContent === label).onclick(); };
  let d = openInk(false); assert.ok(!saved.has(hand), 'nothing drawn: none'); dot(d); assert.ok(saved.has(hand));
  d = openInk(false); assert.equal(d.querySelector('.inkplane').children[0].children[0].children.length, 2, 'the page dropped: from there');
  await press(d, '完了'); assert.equal(ctx.got.at(-1), 2); assert.ok(saved.has(hand), 'refused: kept');
  d = openInk(true); await press(d, '完了'); assert.ok(!saved.has(hand), 'done');
  d = openInk(true); dot(d); await press(d, 'キャンセル'); assert.ok(!saved.has(hand), 'thrown away');
  { const was = ctx.alert, said = []; ctx.alert = m => said.push(m); failSet = true;
    d = openInk(true); dot(d); dot(d); assert.equal(said.length, 1, 'not kept by this browser: said, once'); failSet = false;
    dot(d); await press(d, 'キャンセル'); assert.equal(said.length, 1); assert.ok(!saved.has(hand)); ctx.alert = was; }
  // Handwriting on a board: edited, a new file; the node keeps its id and scale, moved as its strokes' box moved
  setup({nodes:[{id:'h', type:'file', file:'handwriting/old.ink', x:10, y:20, width:52, height:27}]});
  ctx.oldInk = [{id:'s1', tool:'pen', color:'ink', width:4, pts:[[0,0],[68,18]]}]; // bounds -18 -18 104 54: scale 0.5
  run('bdInkRead = async () => oldInk; inkEdit = (ss, o) => { globalThis.edited = {ss, o}; }');
  await run('bdInk("h")');
  same(run('edited.ss'), ctx.oldInk, 'opened on its strokes');
  assert.equal(run('edited.o.draft'), 'test/handwriting/old.ink', 'kept under its file');
  ctx.newInk = [...ctx.oldInk, {id:'s2', tool:'pen', color:'1', width:4, pts:[[-40,-10]]}]; // bounds -58 -28 144 64
  assert.equal(await run('edited.o.done(newInk)'), true);
  const h = run('bdNode(bd.data,"h")');
  assert.match(h.file, /^handwriting\/[0-9a-f]{16}\.ink$/, 'a new file');
  same([h.x, h.y, h.width, h.height], [-10, 15, 72, 32], 'strokes kept still: moved by the box, same scale');
  same(Object.keys(run('bd.draft.files')), [h.file], 'the draft sends the new file, not the old');
  assert.ok(run('bdFilesOK(bd.draft.files)'), 'and keeps it through a reload');
  same(run('bdInkOf(bd.draft.files[bdNode(bd.data,"h").file])'), ctx.newInk, 'as drawn');
  ctx.bad = {'handwriting/x.ink': 'data:application/json;base64,' + btoa('{"ink":1,"strokes":[{"id":"<x>"}]}')};
  assert.ok(!run('bdFilesOK(bad)'), 'a draft file the server would refuse: not kept');
  run('bdSelect("h"); realBars()');
  assert.ok(run('bd.tools').querySelectorAll('button').some(x => x.textContent === '手書きを編集'), '手書きを編集 among its tools');
  assert.ok(!run('bd.tools').querySelectorAll('button').some(x => x.textContent === '名前'), 'not 名前: it is a picture');
  { const was = ctx.alert, said = []; ctx.alert = m => said.push(m); run('bdStale.add("test")');
    assert.equal(await run('edited.o.done(newInk)'), false); assert.match(said[0], /別のタブ.*再読み込み/, 'another tab\'s now: not told to finish on the latest'); run('bdStale.clear()'); ctx.alert = was; }
  // A new one: in the middle, 480 across at most
  run('bdSelect(null)'); await run('bdInk(null)');
  ctx.wide = [{id:'w', tool:'pen', color:'ink', width:4, pts:[[0,0],[1968,0]]}]; // bounds 2004 wide
  await run('edited.o.done(wide)');
  const w = run('bd.data.nodes.at(-1)');
  assert.equal(w.width, 480); assert.equal(w.type, 'file');
  // Done after the node changed: its handwriting another file now, or the node gone, the strokes are a new node
  setup({nodes:[{id:'h', type:'file', file:'handwriting/old.ink', x:10, y:20, width:52, height:27}]});
  run('bdInkRead = async () => oldInk'); await run('bdInk("h")');
  run('bdEdit(b => { b.nodes[0].file = "handwriting/other.ink"; })');
  await run('edited.o.done(newInk)');
  assert.equal(run('bdNode(bd.data,"h").file'), 'handwriting/other.ink', 'the node changed meanwhile is left as it is');
  assert.equal(run('bd.data.nodes.length'), 2, 'the strokes a new node');
  await run('bdInk("h")'); run('bdEdit(b => { b.nodes[0].x = 110; })');
  await run('edited.o.done(oldInk)');
  assert.equal(run('bdNode(bd.data,"h").x'), 110, 'moved meanwhile: placed from where it is now');
  let told = 0; ctx.alert = () => { told++; };
  await run('bdInk("h")'); run('bd.busy = true');
  assert.equal(await run('edited.o.done(newInk)'), false, 'not while it is saved'); assert.equal(told, 1, 'and said');
  run('bd.busy = false; bd.art = "other"');
  assert.equal(await run('edited.o.done(newInk)'), false, 'not on another board'); assert.equal(told, 2);
  run('bd.art = "test"');
  // Drawn again at each move, its strokes read and their paths made once; two nodes of one file each have its picture
  setup({nodes:[{id:'t', type:'text', text:'t', x:0, y:0, width:9, height:9}]});
  ctx.mine = ctx.newInk;
  run('bdEdit(b => { for (const id of ["i", "j"]) b.nodes.push({id, type:"file", file:"handwriting/m.ink", x:0, y:0, width:9, height:9}); }, false, {"handwriting/m.ink": inkDataURL(mine)}); bdSelect("t")');
  run('globalThis.madeInks = 0; globalThis.inkPictureWas = inkPicture; inkPicture = ss => { madeInks++; return inkPictureWas(ss); }; globalThis.parses = 0; globalThis.inkReadWas = inkRead; inkRead = x => { parses++; return inkReadWas(x); }');
  for (let i = 0; i < 5; i++) run('bdNudge(1, 0)');
  assert.equal(run('madeInks + parses'), 0, 'a move reads and makes no handwriting again');
  assert.deepEqual(run('bd.plane').querySelectorAll('.ink').map(x => x.children[0]?.children.length), [2, 2], 'both drawn');
  assert.equal(new Set(run('bd.plane').querySelectorAll('.ink').map(x => x.children[0])).size, 2, 'each its own');
  run('inkPicture = inkPictureWas; inkRead = inkReadWas');
  // Heavy handwriting: the server's picture of it, not thousands of paths
  ctx.heavy = [{id:'k', tool:'pen', color:'ink', width:4, pts:Array.from({length:6000}, (_, i) => [i, i % 7])}];
  run('bdInkRead = async () => heavy'); const face = run('bdInkFace("handwriting/k.ink")'); await new Promise(r => setTimeout(r));
  assert.equal(face.querySelectorAll('img')[0]?.src, '/files/test/1/handwriting/k.ink?render', 'a picture of it');
  // An older board restored: its handwriting the latest no longer has (edited since) goes with the save, from it
  setup({nodes:[{id:'h', type:'file', file:'handwriting/a.ink', x:0, y:0, width:10, height:10}]});
  ctx.cur = {id:'test', version:3, versions:[{version:1, entry:'b.canvas', files:['b.canvas','handwriting/a.ink']},
    {version:3, entry:'b.canvas', files:['b.canvas','handwriting/b.ink']}]};
  ctx.kind = f => /\.canvas$/.test(f) ? 'ボード' : 'x'; ctx.location = {};
  run('Object.assign(bd, {v:1, want:1, latest:3, newest:3, draft:null, past:[], next:[], busy:false}); bdRestore()');
  assert.equal(run('bd.draft.restored'), 1, 'restored from v1');
  run('bd.v = bd.want = 3; bdEdit(b => { b.nodes[0].x = 5; })');
  assert.equal(run('bd.draft.restored'), 1, 'kept through an edit');
  let got = [], sent = [];
  ctx.fetch = async (url, o = {}) => {
    if (o.method === 'POST') { sent = o.body.getAll('file').map(f => f.name); return {ok:true, status:200, json:async () => ({artifact:{id:'test', version:4}})}; }
    got.push(url); return {ok:true, status:200, blob:async () => new Blob(['{}'])};
  };
  await run('bdSave()');
  same(got, ['/files/test/1/handwriting/a.ink'], 'read from the version restored');
  assert.ok(sent.includes('handwriting/a.ink'), 'and sent');
  // A restored board's handwriting the latest left out: drawn from the version restored, while edited too
  ctx.cur = {id:'test', version:3, versions:[{version:1, entry:'b.canvas', files:['b.canvas','handwriting/a.ink']},
    {version:3, entry:'b.canvas', files:['b.canvas','handwriting/b.ink']}]};
  setup({nodes:[{id:'h', type:'file', file:'handwriting/a.ink', x:0, y:0, width:10, height:10}]});
  run('Object.assign(bd, {v:1, want:1, latest:3, newest:3, draft:null, past:[], next:[], busy:false}); bdRestore(); bd.v = bd.want = 3; bdShow()');
  assert.equal(run('bdVerOf("handwriting/a.ink")'), 1, 'from v1'); assert.equal(run('bdVerOf("b.canvas")'), 3, 'the latest has it: from it');
  // A draft file the server would refuse dropped alone; the others kept
  saved.set('artitail.board.t2', JSON.stringify({base:1, name:'b.canvas', board:{nodes:[]}, files:{'handwriting/x.ink':'data:application/json;base64,' + btoa('{"ink":1,"strokes":[{"id":"<x>"}]}'),
    'handwriting/y.ink':'data:application/json;base64,' + btoa('{"ink":1,"strokes":[]}')}}));
  same(Object.keys(run('bdLoad("t2")').files), ['handwriting/y.ink'], 'the good one kept');
  // A draft found again (made from v1) merged on a conflict with v1 as read, not with itself
  ctx.base = [S('a'), S('b')]; ctx.mine = [S('a'), S('b'), S('n')]; ctx.theirs = [S('a'), S('t')];
  let bodies = [];
  ctx.fetch = async (url, o = {}) => {
    if (o.method === 'POST') { bodies.push([o.body.get('base_version'), await o.body.get('file').text(), o.body.get('over')]); return bodies.length === 1 ? {ok:false, status:409} : {ok:true, status:200, json:async () => ({artifact:{id:'w', version:4}, version:4})}; }
    if (url === '/api/artifacts/w') return {ok:true, json:async () => ({artifact:{id:'w', version:3, versions:[{version:3, entry:'wb.ink'}]}})};
    return {ok:true, text:async () => run('inkText')(url === '/files/w/1/wb.ink' ? ctx.base : ctx.theirs)};
  };
  ctx.confirm = () => { throw Error('asked'); };
  const merged = await run('inkSave("w", "wb.ink", {base:1, strokes:null}, mine)');
  assert.equal(merged.artifact.version, 4, 'the artifact saved'); assert.equal(merged.version, 4);
  same(merged.strokes.map(s => s.id), ['a', 't', 'n'], 'and its strokes');
  assert.equal(bodies[1][0], '3');
  same(run('inkRead')(bodies[1][1]).map(s => s.id), ['a', 't', 'n'], 'their delete of b and add of t, my add of n');
  assert.equal(bodies[1][2], null, 'merged: nothing saved over (their comments done stay done)'); assert.ok(!saved.has('artitail.ink.w.save'), 'answered: nothing to send again');
  // A whiteboard drawn on where it is shown: 保存 only with something to save (a draft), 変更を捨てる throws it away; an
  // older version only looked at, この版から書く its strokes as the latest's draft
  const two = run('inkText')([S('a')]), page = new Element();
  Object.assign(ctx, {$: s => s === '#body' ? page : new Element(), shown: 'w/2', fetch: async () => ({ok:true, text:async () => two}), requestAnimationFrame: () => {},
    parseHash: () => ({id:'w'}), location: {hash:'#w/v1'}, setTimeout, kind: ctx.realKind, show: () => { ctx.reshown = (ctx.reshown || 0) + 1; }, confirm: () => true});
  const W = {id:'w', version:2, title:'W', versions:[{version:1, entry:'wb.ink'}, {version:2, entry:'wb.ink'}]};
  const bar = () => Object.fromEntries(page.querySelector('.inksave').children.map(b => [b.textContent, b]));
  saved.delete('artitail.ink.w');
  await run('whiteboard')(W, {version:2, entry:'wb.ink'});
  assert.ok(bar()['保存'].disabled && bar()['変更を捨てる'].hidden, 'nothing drawn: nothing to save');
  assert.ok(!page.querySelector('.inkbar'), 'no 編集: drawn on as it is');
  saved.set('artitail.ink.w', JSON.stringify({base:2, entry:'wb.ink', text:run('inkText')([S('a'), S('n')])}));
  await run('whiteboard')(W, {version:2, entry:'wb.ink'});
  assert.ok(!bar()['保存'].disabled && !bar()['変更を捨てる'].hidden, 'a draft: to save, or throw away');
  assert.equal(page.querySelector('.inkplane').children[0].children[0].children.length, 2, 'drawn from the draft');
  bar()['変更を捨てる'].onclick();
  assert.ok(!saved.has('artitail.ink.w') && ctx.reshown === 1, 'thrown away, shown again');
  ctx.shown = 'w/1';
  await run('whiteboard')(W, {version:1, entry:'wb.ink'});
  assert.ok(!page.querySelector('.inksave') && !page.querySelector('.inktools'), 'an older version: looked at');
  page.querySelector('.inkbar').children.find(b => b.textContent === 'この版から書く').onclick();
  assert.equal(JSON.parse(saved.get('artitail.ink.w')).base, 2, 'its strokes, a draft of the latest');
  assert.equal(ctx.location.hash, 'w', 'and the latest shown');
  const count = () => page.querySelector('.inkplane').children[0].children[0].children.length;
  const ask = label => page.querySelector('.inkbar').children.find(b => b.textContent === label);
  // The latest is another file now (an agent's version): the draft isn't written over, opened here or thrown away first
  const old = JSON.stringify({base:1, entry:'old.ink', text:run('inkText')([S('a'), S('n'), S('m')])});
  saved.set('artitail.ink.w', old); ctx.shown = 'w/2/2';
  await run('whiteboard')(W, {version:2, entry:'wb.ink'});
  assert.ok(!page.querySelector('.inktools') && ask('下書きを捨てる'), 'asked first, not drawn on');
  assert.equal(saved.get('artitail.ink.w'), old, 'the draft as it was');
  ask('下書きを開く').onclick(); ctx.shown = 'w/2/2';
  await run('whiteboard')(W, {version:2, entry:'wb.ink'});
  assert.equal(count(), 3, 'opened on this one'); assert.ok(!bar()['保存'].disabled);
  // The latest is a page now: the draft on the version it was made from, saved over the page
  const under = {id:'w', version:3, versions:[...W.versions, {version:3, entry:'index.html'}]};
  saved.set('artitail.ink.w', JSON.stringify({base:1, entry:'wb.ink', text:run('inkText')([S('a'), S('n')])}));
  assert.equal(run('bdHome')(under), 1, 'shown on its version');
  ctx.shown = 'w/1/3'; await run('whiteboard')(under, {version:1, entry:'wb.ink'});
  assert.equal(count(), 2); assert.ok(!bar()['保存'].disabled, 'and drawn on there');
  saved.set('artitail.ink.w', JSON.stringify({base:9, entry:'wb.ink', text:two})); assert.equal(run('bdHome')(under), 2, 'its version deleted: the newest of its file');
  saved.delete('artitail.ink.w'); assert.equal(run('bdHome')(under), 3, 'no draft: the page');
  // Not read (offline): said, with a retry, and asked for again at the next refresh; one drawn on stays
  const net = ctx.fetch; ctx.fetch = async () => { throw Error('offline'); };
  page.replaceChildren(); ctx.shown = 'w/2/2'; await run('whiteboard')(W, {version:2, entry:'wb.ink'});
  assert.equal(ctx.shown, '', 'read again'); assert.ok(page.children[0].children.some(b => b.textContent === 'もう一度'), 'or by hand');
  ctx.fetch = net; ctx.shown = 'w/2/2'; await run('whiteboard')(W, {version:2, entry:'wb.ink'});
  const stays = page.children[0]; ctx.fetch = async () => ({ok:false, status:500, text:async () => 'x'}); ctx.shown = 'w/3/3';
  await run('whiteboard')({...W, version:3, versions:[...W.versions, {version:3, entry:'wb.ink'}]}, {version:3, entry:'wb.ink'}); assert.equal(page.children[0], stays); ctx.fetch = net;
  // but not an older one looked at: it would stand as the latest
  ctx.shown = 'w/1/2'; await run('whiteboard')(W, {version:1, entry:'wb.ink'}); assert.ok(ask('この版から書く'));
  ctx.fetch = async () => { throw Error('offline'); }; ctx.shown = 'w/2/2'; await run('whiteboard')(W, {version:2, entry:'wb.ink'});
  assert.ok(page.children[0].children.some(b => b.textContent === 'もう一度')); ctx.fetch = net;
  // A version come before the first was painted (a tab behind): fitted, not left where the plane began
  const painted = []; ctx.requestAnimationFrame = f => painted.push(f); page.replaceChildren();
  for (let i = 0; i < 2; i++) { ctx.shown = 'w/2/2'; await run('whiteboard')(W, {version:2, entry:'wb.ink'}); }
  assert.equal(painted.length, 2); ctx.requestAnimationFrame = () => {};
  // Saved with the answer lost: sent again with its key, it is the version it made, not another's (asked about, or
  // merged into a second); drawn on since, that goes on from it. Overwritten only when said: then over, the comments
  // done in the versions written over open again in the same write
  {
    let there, made = new Map(), posts = [], lost = false, asked = 0, cut = false, bad = false, meanwhile = null, down = '';
    const A = () => ({id:'w', version:there.length, versions:there.map((_, i) => ({version:i + 1, entry:'wb.ink'}))});
    ctx.fetch = async (u, o = {}) => {
      if (o.method === 'POST') {
        const key = o.headers['Idempotency-Key'], base = +o.body.get('base_version'), b = await o.body.get('file').text(), over = o.body.get('over'), sum = b, was = made.get(key);
        posts.push({key, base, over});
        if (cut) { cut = false; return {ok:false, status:408, text:async () => 'stopped'}; }
        if (was) return was.sum === sum ? {ok:true, status:200, json:async () => ({artifact:A(), version:was.v})} : {ok:false, status:400, text:async () => 'reused'};
        if (base !== there.length) return {ok:false, status:409, text:async () => 'behind'};
        there.push(b); made.set(key, {sum, v:there.length});
        meanwhile?.(); meanwhile = null;
        if (bad) { bad = false; return {ok:false, status:502, text:async () => 'bad gateway'}; }
        if (lost) { lost = false; throw Error('offline'); }
        return {ok:true, status:200, json:async () => ({artifact:A(), version:there.length})};
      }
      if (u === down) return {ok:false, status:503, text:async () => 'busy'};
      if (u === '/api/artifacts/w') return {ok:true, json:async () => ({artifact:A()})};
      const text = there[+u.split('/')[3] - 1];
      return text == null ? {ok:false, status:404, text:async () => ''} : {ok:true, text:async () => text};
    };
    ctx.confirm = () => (asked++, true);
    const T = ss => run('inkText')(ss), ids = ss => ss.map(s => s.id), save = (base, mine) => { ctx.mine = mine; return run(`inkSave("w", "wb.ink", {base:${base}, strokes:null}, mine)`); };
    const begin = () => { there = [T([S('a')]), T([S('a')])]; made.clear(); posts = []; asked = 0; saved.delete('artitail.ink.w.save'); };
    begin(); lost = true; await assert.rejects(save(2, [S('a'), S('n')]), /接続できません/); assert.ok(saved.has('artitail.ink.w.save'), 'kept to send again');
    const got = await save(2, [S('a'), S('n')]);
    assert.equal(got.version, 3); assert.equal(there.length, 3, 'one version'); assert.equal(new Set(posts.map(p => p.key)).size, 1, 'the same key'); assert.equal(asked, 0); assert.ok(!saved.has('artitail.ink.w.save'));
    begin(); lost = true; await assert.rejects(save(2, [S('a'), S('n')])); const more = await save(2, [S('a'), S('n'), S('o')]);
    same(ids(run('inkRead')(there[3])), ['a', 'n', 'o'], 'and what was drawn after it, on it'); assert.deepEqual(posts.map(p => p.base), [2, 2, 3]); assert.equal(more.version, 4); assert.equal(asked, 0);
    // Merged with another's, the answer lost, drawn on since: what was sent is the version it made, and the strokes drawn since go on it
    begin(); there.push(T([S('a'), S('t')])); lost = true; await assert.rejects(save(2, [S('a'), S('n')])); same(ids(run('inkRead')(there[3])), ['a', 't', 'n'], 'merged');
    await save(2, [S('a'), S('n'), S('o')]); same(ids(run('inkRead')(there[4])), ['a', 't', 'n', 'o']); assert.equal(there.length, 5); assert.equal(asked, 0); assert.equal(posts.filter(p => p.over).length, 0, 'merged: nothing saved over');
    // Touched on both sides: asked, and saved over theirs (over: the version the draft was made from), sent again as it was
    begin(); there.push(T([S('a', 5)])); lost = true; await assert.rejects(save(2, [S('a', 9)])); await save(2, [S('a', 9)]);
    assert.equal(asked, 1); assert.deepEqual(posts.map(p => [p.base, p.over]), [[2, null], [3, '2'], [3, '2']]); assert.equal(there.length, 4);
    ctx.aiSt = {owner:false}; begin(); there.push(T([S('a', 5)])); await save(2, [S('a', 9)]); assert.equal(posts.at(-1).over, null, 'not the owner: none');
    ctx.aiSt = null; begin(); there.push(T([S('a', 5)])); await save(2, [S('a', 9)]); assert.equal(posts.at(-1).over, '2', 'not known yet: sent'); ctx.aiSt = {owner:true};
    // Its answer cut off as it was read: kept, and sent again
    begin(); {const net = ctx.fetch; ctx.fetch = async (u, o) => { const r = await net(u, o); if (o?.method === 'POST') { ctx.fetch = net; return {...r, json:async () => { throw Error('cut off'); }}; } return r; };
      await assert.rejects(save(2, [S('a'), S('n')]), /接続できません/);} assert.ok(saved.has('artitail.ink.w.save'), 'kept to send again');
    await save(2, [S('a'), S('n')]); assert.equal(there.length, 3, 'one version'); assert.equal(new Set(posts.map(p => p.key)).size, 1);
    // Sent again, its body cut short on the way (408): not answered, kept
    begin(); lost = true; await assert.rejects(save(2, [S('a'), S('n')])); cut = true; await assert.rejects(save(2, [S('a'), S('n')]), /stopped/); assert.ok(saved.has('artitail.ink.w.save'), 'kept');
    await save(2, [S('a'), S('n')]); assert.equal(there.length, 3); assert.equal(new Set(posts.map(p => p.key)).size, 1);
    // Made, and answered with the server's error (502): kept, and sent again it is that one
    begin(); bad = true; await assert.rejects(save(2, [S('a'), S('n')]), /bad gateway/); assert.ok(saved.has('artitail.ink.w.save'), 'kept to send again');
    await save(2, [S('a'), S('n')]); assert.equal(there.length, 3); assert.equal(new Set(posts.map(p => p.key)).size, 1);
    // Another save kept meanwhile (another tab's): not this one's answer to let go of
    begin(); meanwhile = () => saved.set('artitail.ink.w.save', '{"key":"theirs"}'); await save(2, [S('a'), S('n')]); assert.equal(saved.get('artitail.ink.w.save'), '{"key":"theirs"}');
    // Made, drawn on since, and the latest not read: the save is kept, so the next goes on from it, asking nothing
    begin(); lost = true; await assert.rejects(save(2, [S('a'), S('n')])); down = '/api/artifacts/w'; await assert.rejects(save(2, [S('a'), S('n', 7)]), /503/); assert.ok(saved.has('artitail.ink.w.save'), 'kept');
    down = ''; const next = await save(2, [S('a'), S('n', 7)]); assert.equal(asked, 0); same(next.strokes.map(s => s.id + s.pts[0][0]), ['a0', 'n7']); assert.equal(there.length, 4);
    // Another's came, and what it changed can't be read (the artifact, the latest's file, the base's): said, not asked to save
    // over it. The base deleted since: asked, as nothing else can tell
    for (const u of ['/api/artifacts/w', ...[3, 2].map(v => ctx.fileURL('w', v, 'wb.ink'))]) { begin(); there.push(T([S('a'), S('t')])); down = u; await assert.rejects(save(2, [S('a'), S('n')]), /503/, u); assert.equal(asked, 0, u); assert.equal(there.length, 3); }
    down = ''; begin(); there.push(T([S('a'), S('t')])); there[1] = null; await save(2, [S('a'), S('n')]); assert.equal(asked, 1);
    // Saved, the answer lost, another's after it, and drawn on since: mine is in the latest, merged with as it was sent; nothing asked
    begin(); lost = true; await assert.rejects(save(2, [S('a'), S('n')])); there.push(T([S('a'), S('n'), S('t')]));
    const after = await save(2, [S('a'), S('n'), S('o')]); assert.equal(asked, 0); same(ids(after.strokes), ['a', 'n', 't', 'o']); assert.equal(after.version, 5);
    begin(); lost = true; await assert.rejects(save(2, [S('a'), S('n')])); there.push(T([S('a'), S('n'), S('t')]));
    const moved = await save(2, [S('a'), S('n', 7)]); assert.equal(asked, 0, 'mine moved since: no conflict with my own'); same(moved.strokes.map(s => s.id + s.pts[0][0]), ['a0', 'n7', 't0']);
    // and found as another's (no key: v0.106's, or sent again): the stroke put the same on both sides is no conflict
    begin(); there.push(T([S('a'), S('n'), S('t')])); await save(2, [S('a'), S('n'), S('o')]); assert.equal(asked, 0); same(ids(run('inkRead')(there.at(-1))), ['a', 'n', 't', 'o']);
    // v0.106's save (no key) made, its answer lost: the latest is it, saved again as nothing; one with all drawn since, too
    begin(); there.push(T([S('a'), S('n')])); {const was = await save(2, [S('a'), S('n')]); assert.equal(there.length, 3, 'not saved twice'); assert.equal(was.version, 3); same(ids(was.strokes), ['a', 'n']);}
    begin(); lost = true; await assert.rejects(save(2, [S('a'), S('n')])); there.push(T([S('a'), S('n'), S('o')]));
    {const was = await save(2, [S('a'), S('n'), S('o')]); assert.equal(there.length, 4); assert.equal(was.version, 4); assert.equal(asked, 0); assert.ok(!saved.has('artitail.ink.w.save'), 'nothing left to send');}
  }
  ctx.fetch = net; ctx.confirm = () => true;
  // Saved: the draft dropped only if it is the one sent (not one drawn on a whiteboard shown again meanwhile); shown
  // once, by put, and not pulled back to from another artifact looked at now
  const draw = n => { const pl = page.querySelector('.inkplane'); pl.listeners.pointerdown({button:0, pointerId:1, clientX:n, clientY:n, preventDefault(){}, target:pl});
    pl.listeners.pointermove({pointerId:1, clientX:n + 30, clientY:n, preventDefault(){}}); pl.listeners.pointerup({pointerId:1, clientX:n + 30, clientY:n, preventDefault(){}}); };
  // Its answer lost, then read again with that version: sent again by itself, it is saved, nothing left to save. Not made,
  // and another's came (409): a draft as it was, nothing merged nor asked. Drawn on since, or nothing newer there (it never
  // arrived): not sent till 保存
  for (const [what, status, text, want, base = 2] of [['made', 200, 'n', [1, true, 1]], ['another\'s', 409, 'n', [1, false, 0]], ['drawn on since', 200, 'o', [0, false, 0]], ['no answer still', 0, 'n', [1, false, 0]], ['never arrived', 200, 'n', [0, false, 0], 3]]) {
    const T = id => run('inkText')([S('a'), S(id)]), art = {id:'w', version:3, versions:[...W.versions, {version:3, entry:'wb.ink'}]}, posts = [], put = [], alerts = [];
    saved.set('artitail.ink.w', JSON.stringify({base, entry:'wb.ink', text:T(text)})); saved.set('artitail.ink.w.save', JSON.stringify({key:'k', base, text:T('n')}));
    Object.assign(ctx, {shown:'w/3/3', put:x => put.push(x), alert:m => alerts.push(m), confirm:() => { throw Error('asked'); }, fetch:async (u, o) => {
      if (o?.method !== 'POST') return {ok:true, status:200, text:async () => T('n')};
      posts.push(o.headers['Idempotency-Key']); if (!status) throw Error('offline');
      return {ok:status === 200, status, json:async () => ({artifact:art, version:3}), text:async () => 'behind'};
    }});
    page.replaceChildren(); await run('whiteboard')(art, {version:3, entry:'wb.ink'});
    assert.deepEqual([posts.length, bar()['保存'].disabled, put.length], want, what); assert.deepEqual(alerts, [], what); assert.equal(saved.has('artitail.ink.w'), !want[1], what);
    assert.equal(saved.has('artitail.ink.w.save'), what !== 'made' && status !== 409, what);
  }
  saved.delete('artitail.ink.w'); saved.delete('artitail.ink.w.save'); Object.assign(ctx, {fetch:net, confirm:() => true, alert:m => { throw Error(m); }});
  let release, puts = [];
  const V3 = {artifact:{id:'w', version:3, versions:[...W.versions, {version:3, entry:'wb.ink'}]}};
  Object.assign(ctx, {put: x => puts.push(x), inkSave: (id, name, from, mine) => new Promise(r => { release = x => r(x && {...x, version: x.artifact.version, strokes: x.strokes || mine}); })});
  // Saved: drawn on still, the tools, view and undo as they were; the version's own refresh, come first, builds nothing
  saved.delete('artitail.ink.w'); ctx.shown = 'w/2/2'; ctx.location = {hash:'#w'}; page.replaceChildren();
  await run('whiteboard')(W, {version:2, entry:'wb.ink'});
  const tb = label => page.querySelector('.inktools').children.find(b => b.title === label), zoom = () => page.querySelector('.pct').textContent;
  tb('マーカー').onclick(); tb('太さ 8').onclick(); page.querySelector('.inkzoom').children.find(b => b.title === '拡大').onclick(); draw(10);
  const board = page.querySelector('.inkv'), z = zoom(); bar()['保存'].onclick();
  ctx.shown = 'w/3/3'; const came = run('whiteboard')(V3.artifact, {version:3, entry:'wb.ink'});
  await new Promise(r => setTimeout(r)); release(V3); await came;
  assert.equal(page.querySelector('.inkv'), board, 'the same one'); assert.equal(ctx.shown, 'w/3/3'); assert.ok(bar()['保存'].disabled, 'saved');
  assert.ok(tb('マーカー').classList.contains('on') && tb('太さ 8').classList.contains('on') && zoom() === z && !tb('取り消し').disabled);
  tb('取り消し').onclick(); assert.equal(JSON.parse(saved.get('artitail.ink.w')).base, 3, 'undone after it: a draft of the version saved');
  tb('やり直す').onclick(); assert.ok(!saved.has('artitail.ink.w'), 'as saved again: none');
  // Merged with another's: theirs drawn too, and no undo back past them
  draw(50); bar()['保存'].onclick(); release({artifact:{...V3.artifact, version:4}, strokes:[S('a'), S('t'), S('u'), S('v')]}); await new Promise(r => setTimeout(r));
  assert.equal(page.querySelector('.inkv'), board); assert.equal(count(), 4); assert.ok(tb('取り消し').disabled);
  // Another's version: built again once the line being drawn ends, with the tools and view as they were, the line in its draft
  const pl = page.querySelector('.inkplane'); pl.listeners.pointerdown({button:0, pointerId:1, clientX:5, clientY:5, preventDefault(){}, target:pl});
  ctx.shown = 'w/5/5'; const theirs = run('whiteboard')({...V3.artifact, version:5, versions:[...V3.artifact.versions, {version:5, entry:'wb.ink'}]}, {version:5, entry:'wb.ink'});
  await new Promise(r => setTimeout(r, 150)); assert.equal(page.querySelector('.inkv'), board, 'not under the pen');
  pl.listeners.pointerup({pointerId:1, clientX:5, clientY:5, preventDefault(){}}); await theirs;
  assert.notEqual(page.querySelector('.inkv'), board); assert.equal(count(), 5); assert.ok(tb('マーカー').classList.contains('on') && zoom() === z);
  // From #w/v2 (a link): saved, the latest; saved again, the same one still
  const pinned = {id:'w', v:5}, W6 = {...V3.artifact, version:6, versions:[...V3.artifact.versions, {version:5, entry:'wb.ink'}, {version:6, entry:'index.html'}]};
  saved.set('artitail.ink.w', JSON.stringify({base:5, entry:'wb.ink', text:run('inkText')([S('a'), S('n')])}));
  ctx.parseHash = () => pinned; page.replaceChildren(); ctx.shown = 'w/5/6'; await run('whiteboard')(W6, {version:5, entry:'wb.ink'});
  const same1 = page.querySelector('.inkv');
  bar()['保存'].onclick(); release({artifact:{...W6, version:7}}); await new Promise(r => setTimeout(r));
  assert.equal(ctx.location.hash, 'w'); delete pinned.v; draw(90); bar()['保存'].onclick(); release({artifact:{...W6, version:8}}); await new Promise(r => setTimeout(r));
  assert.equal(ctx.shown, 'w/8/8'); assert.ok(bar()['保存'].disabled && page.querySelector('.inkv') === same1); ctx.parseHash = () => ({id:'w'});
  page.replaceChildren(); puts = []; ctx.reshown = 1;
  saved.delete('artitail.ink.w'); ctx.shown = 'w/2/2'; ctx.location = {hash:'#w'};
  await run('whiteboard')(W, {version:2, entry:'wb.ink'});
  draw(10); assert.ok(!bar()['保存'].disabled, 'drawn: to save');
  bar()['保存'].onclick(); page.replaceChildren(); // another looked at, and this one again before the answer: from the draft
  await run('whiteboard')(W, {version:2, entry:'wb.ink'}); draw(200); const later = saved.get('artitail.ink.w');
  release(V3); await new Promise(r => setTimeout(r));
  assert.equal(saved.get('artitail.ink.w'), later, 'the draft drawn meanwhile kept');
  assert.equal(puts.length, 1, 'put'); assert.equal(ctx.reshown, 1, 'and shown by it alone');
  assert.equal(ctx.shown, 'w/2/2', 'the one drawn on meanwhile not built again');
  // The version saved came before the answer: shown again from the draft, not drawn on; the draft dropped, so built again
  await run('whiteboard')(W, {version:2, entry:'wb.ink'}); saved.delete('artitail.ink.w'); draw(10);
  bar()['保存'].onclick(); page.replaceChildren();
  await run('whiteboard')(W, {version:2, entry:'wb.ink'});
  release(V3); await new Promise(r => setTimeout(r));
  assert.ok(!saved.has('artitail.ink.w') && ctx.shown === '', 'built again by put: no 保存 left on for what is saved');
  ctx.shown = 'w/2/2';
  ctx.location = {hash:'#other/v1'}; ctx.parseHash = () => ({id:'other', v:1});
  await run('whiteboard')(W, {version:2, entry:'wb.ink'});
  bar()['保存'].onclick(); page.replaceChildren(); // another artifact looked at
  release(V3); await new Promise(r => setTimeout(r));
  assert.equal(ctx.location.hash, '#other/v1', 'not pulled back from another');
  assert.ok(!saved.has('artitail.ink.w'), 'the draft sent dropped');
  ctx.parseHash = () => ({id:'w'});
  // Storage refused: the draft held here, drawn from when shown again (a version came)
  failSet = true; ctx.alert = () => {};
  await run('whiteboard')(W, {version:2, entry:'wb.ink'});
  draw(10); failSet = false;
  assert.ok(!saved.has('artitail.ink.w'), 'not in storage');
  await run('whiteboard')(W, {version:2, entry:'wb.ink'});
  assert.equal(page.querySelector('.inkplane').children[0].children[0].children.length, 2, 'drawn from the draft held');
  // The keys of the one shown before let go: one keydown at a time
  const live = new Set(), [ad, rm] = [ctx.addEventListener, ctx.removeEventListener];
  Object.assign(ctx, {addEventListener: (k,f) => k === 'keydown' && live.add(f), removeEventListener: (k,f) => k === 'keydown' && live.delete(f)});
  for (let i = 0; i < 3; i++) await run('whiteboard')(W, {version:2, entry:'wb.ink'});
  assert.equal(live.size, 1, 'shown three times: the last one\'s keys alone');
  Object.assign(ctx, {addEventListener: ad, removeEventListener: rm});
  // Another tab wrote this whiteboard's draft: looked at only here, said with 再読み込み, nothing written over it
  await run('whiteboard')(W, {version:2, entry:'wb.ink'}); draw(10); const elsewhere = JSON.stringify({base:2, entry:'wb.ink', text:two}); saved.set('artitail.ink.w', elsewhere);
  keys.storage({key:'artitail.ink.w'});
  assert.ok(page.querySelector('.inkbar')?.children.some(b => b.textContent === '再読み込み'), 'said, with a reload'); assert.ok(bar()['保存'].disabled, 'not saved from here');
  let staleSaid = 0; ctx.alert = () => { staleSaid++; };
  draw(30); assert.equal(saved.get('artitail.ink.w'), elsewhere, 'theirs not written over'); assert.equal(staleSaid, 0, 'nothing said of storage');
  ctx.shown = 'w/3/3'; await run('whiteboard')({...W, version:3, versions:[...W.versions, {version:3, entry:'wb.ink'}]}, {version:3, entry:'wb.ink'});
  assert.ok(page.querySelector('.inkbar')?.children.some(b => b.textContent === '再読み込み'), 'built again (a version came): still said'); assert.ok(bar()['保存'].disabled);
  draw(50); assert.equal(saved.get('artitail.ink.w'), elsewhere); assert.equal(staleSaid, 0);
  run('bdStale.clear()');
  // One only looked at (an older version): nothing to stop, and この版から書く still writes the draft
  ctx.shown = 'w/1/2'; await run('whiteboard')(W, {version:1, entry:'wb.ink'}); keys.storage({key:'artitail.ink.w'}); assert.equal(run('bdStale.size'), 0, 'only looked at: not stopped');
  page.querySelector('.inkbar').children.find(b => b.textContent === 'この版から書く').onclick(); assert.equal(JSON.parse(saved.get('artitail.ink.w')).base, 2); assert.equal(staleSaid, 0, 'nothing said');
  ctx.alert = () => {}; ctx.location = {hash:'#w'};
  // The app told of a whiteboard's draft: as it begins and ends, not at each stroke, nor of a board's
  { const told = []; ctx.webkit = {messageHandlers: {artitail: {postMessage: m => { told.push(typeof m === 'string' ? m : JSON.stringify(m)); }}}};
    saved.delete('artitail.ink.w'); await run('whiteboard')(W, {version:2, entry:'wb.ink'}); draw(10); draw(30); run('inkStore("artitail.board.w", {base:1}); inkStore("artitail.ink.w.save", {base:1})');
    run('inkStore("artitail.ink.w", null)');
    assert.deepEqual(told, [null, 2, null].map(base => JSON.stringify({draft: 'w', base, entry: base && 'wb.ink'}))); delete ctx.webkit; saved.delete('artitail.ink.w.save'); saved.delete('artitail.board.w'); }
  console.log('Ink: read as the server reads it, bounded and drawn alike, merged by stroke, cut into pieces, handwriting edited into a new file, a whiteboard drawn on in place passed.');
}
