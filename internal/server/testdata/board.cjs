const fs = require('fs'), vm = require('vm'), assert = require('assert/strict');
class Element {
  constructor(tag = 'div', props = {}, ...children) {
    Object.assign(this, {tag, children: [], style: {setProperty() {}}, dataset: {}, attrs: {}, listeners: {}, isConnected: true, clientWidth: 900, clientHeight: 700}, props);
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
  contains(e) { return e === this || this.children.some(c => c instanceof Element && c.contains(e)); }
}
const body = new Element(), keys = {}, saved = new Map();
const ctx = vm.createContext({console, structuredClone, Set, Map, WeakMap, URL, Uint8Array,
  crypto: require('crypto').webcrypto, document: {createElementNS: (_,tag) => new Element(tag), body, activeElement: body},
  $: s => s === '#body' ? body : null, el: (...args) => new Element(...args), icon: () => new Element(), t: s => s,
  addEventListener: (k,f) => keys[k] = f,
  localStorage: {getItem: k => saved.get(k), setItem: (k,v) => saved.set(k,v), removeItem: k => saved.delete(k)}, kind: () => '', fileURL: () => ''});
vm.runInContext(fs.readFileSync('ui/js/14-board.js','utf8'), ctx);
const run = s => vm.runInContext(s,ctx);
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
