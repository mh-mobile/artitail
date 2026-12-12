const fs=require('fs'),vm=require('vm'),assert=require('assert/strict');
class Element { constructor(tag='div',props={},...children){Object.assign(this,{tag,children,hidden:false,textContent:'',listeners:{},dataset:{mode:'cm'},classList:{contains:()=>false}},props)} addEventListener(k,f){this.listeners[k]=f} replaceChildren(...c){this.children=c} }
const elements=new Map(), pending=[];
const $=k=>{if(!elements.has(k))elements.set(k,new Element());return elements.get(k)};
const ctx=vm.createContext({$,el:(...a)=>{const e=new Element(...a);if(e.id)elements.set('#'+e.id,e);return e},t:(s,...args)=>s.replace(/\{(\d+)\}/g,(_,n)=>args[+n]),ago:s=>s,mmss:s=>s,cur:null,aiSt:{owner:true},document:{visibilityState:'visible'},setInterval:()=>{},AbortController,matchMedia:()=>({matches:false}),navigator:{},fetch:(url,opts)=>new Promise(resolve=>pending.push({url,opts,resolve})),Set,console});
vm.runInContext(fs.readFileSync('ui/js/13-comments.js','utf8'),ctx);
const evalJS=s=>vm.runInContext(s,ctx), flush=()=>new Promise(r=>setImmediate(r));
(async()=>{
 const base={id:'a',version:2,versions:[{version:1},{version:2,change_note:'<img src=x onerror=bad()>'}],comments:[{id:'c1',version:1,text:'first',created:'2026-12-12'},{id:'c2',version:2,text:'later',created:'2026-12-12'}]};
 ctx.cur=base;evalJS('renderCm()');assert.equal(pending.length,1);
 pending.shift().resolve({ok:true,json:async()=>({delivery:{state:'queued',sent_at:'now',comments:['c1']}})});await flush();
 const flat=e=>[e.textContent,...(e.children||[]).flatMap(flat)].join(' ');
 assert.match(flat($('#cm-log').children[0]),/待機中/);assert.doesNotMatch(flat($('#cm-log').children[1]),/待機中/);
 const originalRow = $('#cm-log').children[0], selectedText = originalRow.children[1], focusedButton = originalRow.children.at(-1).children[0];
 evalJS('cmReadDelivery()');const old=pending.shift();
 evalJS('cmReadDelivery()');pending.shift().resolve({ok:true,json:async()=>({delivery:{state:'dispatched',sent_at:'now',dispatched_at:'later',comments:['c1']}})});await flush();
 old.resolve({ok:true,json:async()=>({delivery:{state:'queued',comments:['c1']}})});await flush();assert.match($('#cm-delivery').textContent,/配信済み/);
 assert.equal($('#cm-log').children[0],originalRow,'polling must keep the comment row');
 assert.equal(originalRow.children[1],selectedText,'polling must keep the selected text');
 assert.equal(originalRow.children.at(-1).children[0],focusedButton,'polling must keep the focused button');
 ctx.cur.comments[0].done_in=2;evalJS('renderCm()');assert.equal($('#cm-delivery').hidden,true);assert.match(flat($('#cm-log')),/<img src=x onerror=bad\(\)>/);
 evalJS('cmReadDelivery()');const fromA=pending.shift();ctx.cur={...base,id:'b'};evalJS('renderCm()');pending.shift().resolve({ok:true,json:async()=>({delivery:null})});await flush();
 fromA.resolve({ok:true,json:async()=>({delivery:{state:'queued',comments:['c1']}})});await flush();assert.equal($('#cm-delivery').hidden,true);
 console.log('Comment UI: sent-comment labels, stale responses, literal version notes and artifact switching passed.');
})().catch(e=>{console.error(e);process.exitCode=1});
