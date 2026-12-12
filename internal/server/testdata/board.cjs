const fs = require('fs'), vm = require('vm'), assert = require('assert/strict');
class Element {
  constructor(tag = 'div', props = {}, ...children) {
    Object.assign(this, {tag, tagName: tag.toUpperCase(), children: [], style: {setProperty() {}}, dataset: {}, attrs: {}, listeners: {}, isConnected: true, clientWidth: 900, clientHeight: 700}, props);
    const classes = new Set((this.className || '').split(' '));
    this.classList = {contains: c => classes.has(c), add: c => classes.add(c), remove: c => classes.delete(c), toggle: (c,on) => on ? classes.add(c) : classes.delete(c)};
    this.append(...children);
  }
  append(...children) { for (const c of children) { this.children.push(c); if (c && typeof c === 'object') c.parent = this; } }
  replaceChildren(...children) { this.children = []; this.append(...children); }
  remove() { if (this.parent) this.parent.children = this.parent.children.filter(c => c !== this); }
  matches(s) { return s.startsWith('.') ? this.classList.contains(s.slice(1)) : this.tag === s; }
  closest(s) { return s.split(',').some(x => this.matches(x.trim())) ? this : this.parent?.closest(s); }
  querySelectorAll(s) { return this.children.flatMap(c => c instanceof Element ? [...(c.matches(s) ? [c] : []), ...c.querySelectorAll(s)] : []); }
  querySelector(s) { return this.querySelectorAll(s)[0]; }
  setAttribute(k,v) { this.attrs[k] = v; if (k === 'class') { for (const c of v.split(' ')) this.classList.add(c); } }
  getAttribute(k) { return this.attrs[k]; }
  addEventListener(k,f) { this.listeners[k] = f; }
  getBoundingClientRect() { return {left: 0, top: 0}; }
  setPointerCapture() {}
  focus() { ctx.document.activeElement = this; }
  select() { this.selectionStart = 0; this.selectionEnd = this.value.length; }
  contains(e) { return e === this || this.children.some(c => c instanceof Element && c.contains(e)); }
}
const body = new Element(), keys = {}, saved = new Map();
let failSet = false, failRemove = false;
const ctx = vm.createContext({console, structuredClone, Set, Map, WeakMap, URL, Uint8Array,
  FormData, Blob, crypto: require('crypto').webcrypto, document: {createElementNS: (_,tag) => new Element(tag), body, activeElement: body},
  $: s => s === '#body' ? body : null, el: (...args) => new Element(...args), icon: () => new Element(), t: (s,...args) => s.replace(/\{(\d+)\}/g,(_,n)=>args[+n]),
  addEventListener: (k,f) => keys[k] = f,
  localStorage: {getItem: k => saved.get(k), setItem: (k,v) => { if (failSet) throw Error('quota'); saved.set(k,v); }, removeItem: k => { if (failRemove) throw Error('storage disabled'); saved.delete(k); }}, kind: () => '', fileURL: () => ''});
vm.runInContext(fs.readFileSync('ui/js/14-board.js','utf8'), ctx);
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
  // While another board is shown, settlement rebases later edits instead of deleting them.
  setup(); failSet=true; run('bdEdit(b => b.nodes[0].text="sending")');
  let complete;
  ctx.fetch=()=>new Promise(resolve=>complete=resolve);
  const saving=run('bdSave()');
  run('bdStore("test", {...bd.draft,board:{...bd.data,nodes:bd.data.nodes.map(n=>({...n,text:"later"}))}}); bd.art="another"');
  complete({ok:true,status:200,json:async()=>({artifact:{id:'test',version:3}})});
  await saving;
  assert.equal(run('bdLoad("test").base'),3); assert.equal(run('bdLoad("test").board.nodes[0].text'),'later');
  assert.equal(run('bd.art'),'another');
  run('bdStore("another",null)'); // success for another artifact never clears test's pending edit
  assert.equal(run('bdUnstored.has("test")'),true);
  failSet=false; run('bd.art="test"; bdRetryStorage()');
  assert.equal(JSON.parse(saved.get('artitail.board.test')).board.nodes[0].text,'later');
  console.log('Board storage: failure notice, memory fallback, latest-edit retry, cleanup and async publication passed.');
})().catch(e=>{console.error(e);process.exitCode=1;});
