const fs=require('fs'),vm=require('vm'),assert=require('assert/strict');
class Element { constructor(tag='div',props={},...children){Object.assign(this,{tag,children,hidden:false,textContent:'',value:'',listeners:{},dataset:{mode:'cm'},classList:{contains:()=>false}},props)} addEventListener(k,f){this.listeners[k]=f} replaceChildren(...c){this.children=c} }
process.exitCode=1; // till the end is reached: an await never answered ends node quietly
const elements=new Map(), pending=[];
let poll;
const $=k=>{if(!elements.has(k))elements.set(k,new Element());return elements.get(k)};
const ctx=vm.createContext({$,rowHeld(){},rowsAnew:(box,rows)=>box.replaceChildren(...rows),el:(...a)=>{const e=new Element(...a);if(e.id)elements.set('#'+e.id,e);return e},t:(s,...args)=>s.replace(/\{(\d+)\}/g,(_,n)=>args[+n]),ago:s=>s,mmss:s=>s,cur:null,aiSt:{owner:true},document:{visibilityState:'visible'},setInterval:f=>{poll=f},AbortController,matchMedia:()=>({matches:false}),videoAt:()=>null,player:()=>null,navigator:{},fetch:(url,opts)=>new Promise(resolve=>pending.push({url,opts,resolve})),Set,console,aiFor:'',bd:null,idOf:s=>s.split('/')[0],bdNode:(b,id)=>b.nodes.find(n=>n.id===id),bdLine:(b,id)=>b.edges.find(e=>e.id===id),bdSpot:c=>c.node?'メモ「'+c.node+'」':'線',bdOnLatest:()=>ctx.bd.want===ctx.bd.latest,bdNewID:()=>(++ids).toString(16).padStart(8,'0').padEnd(16,'0')});
let ids=0;ctx.BroadcastChannel=class{postMessage(){}};
// What is typed and not sent, kept by the browser: 12-ask.js's part of it
const store=new Map(), idb=new Map(); let full=false;
ctx.localStorage={getItem:k=>store.get(k)??null,setItem:(k,v)=>store.set(k,v),removeItem:k=>store.delete(k)};
const ask=fs.readFileSync('ui/js/12-ask.js','utf8'), part=ask.match(/^const drafts = new Map[^]*?^for \(const q of .*addEventListener\("input".*$/m)[0].replace(/^const idOf.*$/m,'').replace('const drafts','var drafts');
vm.runInContext(part,ctx);vm.runInContext(ask.match(/^function aiLong[^]*?^}$/m)[0],ctx);vm.runInContext(ask.match(/^function aiReset[^]*?^}$/m)[0],ctx);
ctx.indexedDB={open(){const o={};setImmediate(()=>{o.result={close(){},transaction(){let no=false;const tx={objectStore:()=>({get:k=>{const r={result:idb.get(k)};queueMicrotask(()=>r.onsuccess?.());return r},put:(v,k)=>{if(full)no=true;else idb.set(k,v);return {result:k}},delete:k=>{idb.delete(k);return {}}})};setImmediate(()=>no?tx.onabort():tx.oncomplete());return tx}};o.onsuccess()});return o}};
vm.runInContext(fs.readFileSync('ui/js/01-shared.js', 'utf8').match(/^const errWords[^]*?^const reach.*$/m)[0],ctx);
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
 // show() at a refresh hands a new artifact, equal to the one drawn: the rows stay, their times said anew
 ctx.cur={...base,versions:base.versions.map(v=>({...v})),comments:base.comments.map(c=>({...c}))};ctx.ago=()=>'a while ago';evalJS('renderCm()');
 assert.equal($('#cm-log').children[0],originalRow,'a refresh must keep the comment row');assert.match(flat(originalRow),/a while ago/);
 ctx.cur=base;ctx.ago=s=>s;evalJS('renderCm()');assert.equal($('#cm-log').children[0],originalRow);
 ctx.cur.comments[0].done_in=2;evalJS('renderCm()');assert.notEqual($('#cm-log').children[1],originalRow,'a changed comment is drawn anew');assert.equal($('#cm-delivery').hidden,true);assert.match(flat($('#cm-log')),/<img src=x onerror=bad\(\)>/);
 evalJS('cmReadDelivery()');const fromA=pending.shift();ctx.cur={...base,id:'b'};evalJS('renderCm()');pending.shift().resolve({ok:true,json:async()=>({delivery:null})});await flush();
 fromA.resolve({ok:true,json:async()=>({delivery:{state:'queued',comments:['c1']}})});await flush();assert.equal($('#cm-delivery').hidden,true);
 // A reply slower than several poll intervals must still reach the page, then allow another poll.
 $('#ai').open=true;ctx.cur.comments[1].done_in=undefined;
 poll();const slow=pending.shift();
 for(let i=0;i<3;i++)poll();
 assert.equal(pending.length,0);assert.equal(slow.opts.signal.aborted,false);
 slow.resolve({ok:true,json:async()=>({delivery:{state:'dispatched',sent_at:'now',dispatched_at:'later',comments:['c2']}})});await flush();
 assert.match($('#cm-delivery').textContent,/配信済み/);
 poll();assert.equal(pending.length,1);
 pending.shift().resolve({ok:false,status:503});await flush();assert.match($('#cm-delivery').textContent,/取得できません/);
 poll();const beforeSend=pending.shift();evalJS('cmReadDelivery()');const afterSend=pending.shift();
 assert.equal(beforeSend.opts.signal.aborted,true,'an explicit refresh supersedes the pending poll');
 beforeSend.resolve({ok:true,json:async()=>({delivery:null})});await flush();
 poll();assert.equal(pending.length,0,'an older completion must not clear the new request');
 $('#ai').listeners.close();assert.equal(afterSend.opts.signal.aborted,true);
 poll();assert.equal(pending.length,1,'an aborted request must not block reopening');
 pending.shift().resolve({ok:true,json:async()=>({delivery:null})});await flush();
 // The node (line) selected goes with a comment only when the version it goes on has it, and till 指定をやめる
 ctx.bd={box:{isConnected:true},read:{nodes:[{id:'n1'}],edges:[{id:'e1'}]},data:null,art:'b',v:2,want:2,latest:2,many:new Set(),sel:'n2',line:null};ctx.aiFor='b/2';
 assert.equal(evalJS('cmOn()'),null,'a node only in the draft');
 ctx.bd.sel='n1';assert.equal(evalJS('JSON.stringify(cmOn())'),'{"node":"n1"}');
 evalJS('cmOnShow()');assert.equal($('#cm-on').hidden,false);
 const spot=ctx.bdSpot;ctx.bdSpot=(c,b)=>b===ctx.bd.read?'as read':'as drafted';evalJS('cmOnShow()');assert.match($('#cm-on span').textContent,/as read/,'named as in the version');ctx.bdSpot=spot;
 Object.assign(ctx.bd,{v:1,want:1});ctx.aiFor='b/1';assert.equal(evalJS('cmOn()'),null,'an older version shown (the selection kept from the latest)');Object.assign(ctx.bd,{v:2,want:2});ctx.aiFor='b/2';
 ctx.aiFor='b/1';assert.equal(evalJS('cmOn()'),null,'another version');ctx.aiFor='b/2';
 ctx.bd.many=new Set(['n1','n2']);assert.equal(evalJS('cmOn()'),null,'several');ctx.bd.many=new Set();
 ctx.bd.sel=null;ctx.bd.line='e1';assert.equal(evalJS('JSON.stringify(cmOn())'),'{"edge":"e1"}');
 $('#cm-on button').listeners.click();assert.equal(evalJS('cmOn()'),null,'指定をやめる');assert.equal($('#cm-on').hidden,true);
 ctx.bd.line=null;ctx.bd.sel='n1';assert.equal(evalJS('JSON.stringify(cmOn())'),'{"node":"n1"}','another one selected after 指定をやめる');
 ctx.bd.sel=null;ctx.bd.line='e1';assert.equal(evalJS('JSON.stringify(cmOn())'),'{"edge":"e1"}','the dropped one selected again');
 ctx.cur.comments=[{id:'c9',version:2,node:'n1',text:'x',created:'2026-12-12'}];evalJS('renderCm()');assert.match(flat($('#cm-log')),/メモ「n1」/);
 // Pictures: kept for the artifact they were added on, sent with its comment, shown with it
 const alerts=[], seen=[];
 Object.assign(ctx,{alert:s=>alerts.push(s),load(){},put(){},videoAt:()=>null,player:()=>null,bd:null,viewPhotos:(i,l)=>seen.push([i,l.length]),
  shrunkPic:async f=>f.name==='bad'?{url:''}:{url:'data:image/jpeg;base64,'+f.name}});
 const strip=()=>$('#cm-pics').children.map(c=>c.children[0].src.split(',')[1]).join(), file=name=>({name,type:'image/png'});
 ctx.aiFor='a/2';ctx.cur={...base,id:'a'};ctx.files=['p1','bad','p2'].map(file);
 await evalJS('cmPicAdd(files)');assert.equal(strip(),'p1,p2');assert.equal(alerts.length,1,'one that is no picture: said, the others added');
 $('#cm-pics').children[0].children[1].onclick();assert.equal(strip(),'p2','one taken off');
 ctx.files=['p3','p4','p5','p6','p7'].map(file);await evalJS('cmPicAdd(files)');assert.equal(strip(),'p2,p3,p4,p5');assert.equal(alerts.length,2,'four at most, said once');
 ctx.aiFor='b/2';evalJS('cmPicsShow()');assert.equal(strip(),'','not on another artifact');
 $('#cm-q').value=' ';pending.length=0;await evalJS('cmAdd()');assert.equal(pending.length,0,'nothing to send');
 ctx.aiFor='a/2';evalJS('cmPicsShow()');assert.equal(strip(),'p2,p3,p4,p5','kept for its own');
 let adding=evalJS('cmAdd()');let req=pending.pop();assert.deepEqual(JSON.parse(req.opts.body),{id:'00000001',version:2,text:'',images:['p2','p3','p4','p5']},'an id of 8');
 req.resolve({ok:false,status:500,text:async()=>'no'});await adding;assert.equal(strip(),'p2,p3,p4,p5','not sent: kept');
 $('#cm-pics').children[3].children[1].onclick();adding=evalJS('cmAdd()');req=pending.pop();
 ctx.files=[file('late')];await evalJS('cmPicAdd(files)');$('#cm-q').value='next';
 req.resolve({ok:true,json:async()=>({artifact:ctx.cur})});await adding;assert.equal(strip(),'late','sent ones go, one added meanwhile stays');assert.equal($('#cm-q').value,'next','and what was written meanwhile');
 const paste=(files,text)=>{let no=false;$('#cm-q').listeners.paste({clipboardData:{files,getData:()=>text},preventDefault(){no=true}});return no};
 assert.equal(paste([file('x')],'a\tb\nc'),false,'lines with a picture of themselves: text');assert.equal(paste([],'a'),false);assert.equal(paste([file('x')],''),true);await flush();assert.equal(strip(),'late,x');
 const drop=mode=>{$('#ai').dataset.mode=mode;let own=false;$('#ai').listeners.drop({dataTransfer:{types:['Files'],files:[]},preventDefault(){},stopPropagation(){own=true}});return own};
 assert.equal(drop('cm'),true);assert.equal(drop('ask'),false,'dropped on a question: added, as anywhere');
 ctx.cur.comments=[{id:'c7',version:2,text:'',images:2,created:'2026-12-12'}];evalJS('renderCm()');
 const thumbs=$('#cm-log').children[0].children.find(c=>c.className==='cm-i').children;
 assert.equal(thumbs.map(b=>b.children[0].src).join(),'/api/artifacts/a/comments/c7/images/1,/api/artifacts/a/comments/c7/images/2');
 thumbs[1].onclick();assert.equal(seen.join(),'1,2');assert.equal($('#cm-log').children[0].children.some(c=>c.className==='cm-t'),false,'no empty line for no text');
 // Kept by the browser till sent: a page opened again has the words and the pictures, and none of what was sent
 const type=(q,s)=>{$(q).value=s;$(q).listeners.input()}, again=()=>evalJS('drafts.clear();cmPics.clear()'), settle=async()=>{for(let i=0;i<6;i++)await flush();await evalJS('cmPicsWork')};
 ctx.aiFor='k/2';ctx.cur={...base,id:'k'};type('#cm-q','大きく ');type('#ai-q','なぜ？');
 ctx.files=[file('q1'),file('q2')];await evalJS('cmPicAdd(files)');await settle();again();
 assert.equal(evalJS('drafted("k","#cm-q")'),'大きく ');assert.equal(evalJS('drafted("k","#ai-q")'),'なぜ？');assert.equal(evalJS('drafted("a","#cm-q")'),'','another artifact: none');
 evalJS('cmPicsShow()');await settle();assert.equal(strip(),'q1,q2','the pictures too');
 pending.length=0;adding=evalJS('cmAdd()');pending.pop().resolve({ok:true,json:async()=>({artifact:ctx.cur})});await adding;await settle();again();
 assert.equal(evalJS('drafted("k","#cm-q")'),'','sent');evalJS('cmPicsShow()');await settle();assert.equal(strip(),'');
 // Pictures this browser has no room for: said, till they are taken off or kept
 const mode=$('#ai').dataset.mode;$('#ai').dataset.mode='cm';full=true;ctx.files=[file('q3')];await evalJS('cmPicAdd(files)');await settle();assert.equal($('#ai-long').hidden,false,'not kept: said');
 full=false;evalJS('cmPicsEdit("k",l=>l)');await settle();assert.equal(idb.get('k')?.length,1,'the one not kept before');assert.equal($('#ai-long').hidden,true,'kept');
 full=true;evalJS('cmPicsEdit("k",l=>l)');await settle();full=false;evalJS('cmPicsEdit("k",()=>[])');await settle();assert.equal($('#ai-long').hidden,true,'taken off');$('#ai').dataset.mode=mode;
 // Another tab's: written there, it stays when this one goes to another artifact; sent there, it doesn't come back; its pictures stay when a comment without any goes from here
 $('#ai-log');ctx.aiCtl=null;ctx.aiHist=[];const reset=k=>evalJS('aiReset('+JSON.stringify(k)+')'), key='artitail.text.k#cm-q';
 ctx.aiFor='k/2';$('#cm-q').value='';store.set(key,'other tab');reset('a/2');assert.equal(store.get(key),'other tab');
 reset('k/2');assert.equal($('#cm-q').value,'other tab');store.delete(key);reset('a/2');assert.equal(store.has(key),false);
 reset('k/2');await settle();idb.set('k',['data:image/jpeg;base64,t']);type('#cm-q','here');pending.length=0;adding=evalJS('cmAdd()');pending.pop().resolve({ok:true,json:async()=>({artifact:ctx.cur})});await adding;await settle();
 assert.equal(idb.get('k')?.length,1);
 // Gone on with after the page was opened again: still about its node, or its moment, till 指定をやめる
 const brd={box:{isConnected:true},read:{nodes:[{id:'n1'}],edges:[]},data:null,art:'k',v:2,want:2,latest:2,many:new Set(),sel:'n1',line:null};
 ctx.bd={...brd};type('#cm-q','大きく');ctx.bd={...brd,sel:null};assert.equal(evalJS('JSON.stringify(cmOn())'),'{"node":"n1"}');
 ctx.bd=null;type('#cm-q','大きくして');ctx.bd={...brd,sel:null};pending.length=0;adding=evalJS('cmAdd()');req=pending.pop();assert.equal(JSON.parse(req.opts.body).node,'n1');
 req.resolve({ok:true,json:async()=>({artifact:ctx.cur})});await adding;assert.equal(evalJS('cmOn()'),null,'sent: nothing kept');
 ctx.bd={...brd};type('#cm-q','x');ctx.bd={...brd,sel:null};$('#cm-on button').listeners.click();assert.equal(evalJS('cmOn()'),null);
 ctx.bd=null;let now=42;Object.assign(ctx,{videoAt:()=>now,player:()=>({})});type('#cm-q','ここ');now=0;pending.length=0;adding=evalJS('cmAdd()');req=pending.pop();assert.equal(JSON.parse(req.opts.body).at,42);
 req.resolve({ok:true,json:async()=>({artifact:ctx.cur})});await adding;Object.assign(ctx,{videoAt:()=>null,player:()=>null});
 // Begun on v2 at 0:15: about that, though the video went on and a new version came, till the owner makes it now's
 const vs=n=>({...base,id:'k',version:n,versions:[1,2,3].slice(0,n).map(version=>({version})),comments:[]}), body=()=>JSON.parse(pending.pop().opts.body), ok=async()=>{pending.at(-1).resolve({ok:true,json:async()=>({artifact:ctx.cur})});};
 now=15.4;Object.assign(ctx,{videoAt:()=>now,player:()=>({}),cur:vs(2),aiFor:'k/2'});$('#cm-on').hidden=true;
 type('#cm-q','こ');assert.equal($('#cm-on').hidden,true,'at the moment shown: nothing to say');
 now=60;type('#cm-q','ここ');assert.equal($('#cm-on').hidden,false);assert.match($('#cm-on span').textContent,/15\.4/);
 pending.length=0;adding=evalJS('cmAdd()');assert.deepEqual([JSON.parse(pending.at(-1).opts.body).version,JSON.parse(pending.at(-1).opts.body).at],[2,15.4]);await ok();await adding;
 type('#cm-q','ここ');now=70;ctx.cur=vs(3);ctx.aiFor='k/3';evalJS('cmOnShow()');assert.match($('#cm-on span').textContent,/v2 60/);
 pending.length=0;adding=evalJS('cmAdd()');assert.deepEqual([JSON.parse(pending.at(-1).opts.body).version,JSON.parse(pending.at(-1).opts.body).at],[2,60]);await ok();await adding;
 ctx.cur=vs(2);ctx.aiFor='k/2';type('#cm-q','ここ');ctx.cur=vs(3);ctx.aiFor='k/3';now=5;evalJS('cmOnShow()');$('#cm-on button').listeners.click();assert.equal($('#cm-on').hidden,true);
 pending.length=0;adding=evalJS('cmAdd()');assert.deepEqual([JSON.parse(pending.at(-1).opts.body).version,JSON.parse(pending.at(-1).opts.body).at],[3,5]);await ok();await adding;
 ctx.cur=vs(2);ctx.aiFor='k/2';now=0;type('#cm-q','頭');now=30;pending.length=0;adding=evalJS('cmAdd()');assert.equal(JSON.parse(pending.at(-1).opts.body).at,0,'begun at the very start');await ok();await adding;
 ctx.aiFor='k/2';type('#cm-q','消えた版');ctx.cur={...vs(3),versions:[{version:3}]};ctx.aiFor='k/3';now=7;pending.length=0;adding=evalJS('cmAdd()');assert.deepEqual([JSON.parse(pending.at(-1).opts.body).version,JSON.parse(pending.at(-1).opts.body).at],[3,7],'its version deleted: what is shown');await ok();await adding;
 // Its answer lost: sent again with its id (the server makes it once); changed since and made already (409): sent as another
 Object.assign(ctx,{videoAt:()=>null,player:()=>null,cur:{...vs(2),comments:[]},aiFor:'k/2'});
 const send=async(answer)=>{pending.length=0;adding=evalJS('cmAdd()');await flush();const q=pending.at(-1),b=JSON.parse(q.opts.body);q.resolve(answer);await adding;return b;}, lost=Promise.reject(Error('offline')), made={ok:true,json:async()=>({artifact:ctx.cur})}, taken={ok:false,status:409,text:async()=>'used for another'};
 lost.catch(()=>{});
 type('#cm-q','直して');const first=await send(lost);assert.equal($('#cm-q').value,'直して');again();
 assert.equal((await send(made)).id,first.id,'sent again: the same id');assert.equal($('#cm-q').value,'');assert.equal(evalJS('drafted("k","#cm-id")'),'','answered: let go');
 type('#cm-q','直して');const two=await send(lost);type('#cm-q','');type('#cm-q','直して');assert.notEqual((await send(made)).id,two.id,'emptied, begun again: another comment');
 type('#cm-q','直して');await send({ok:false,status:502,text:async()=>'bad gateway'});const kept=evalJS('drafted("k","#cm-id")');assert.equal((await send(made)).id,kept,'an error on the way: kept');
 type('#cm-q','直して');await send({ok:false,status:408,text:async()=>'stopped'});{const kept=evalJS('drafted("k","#cm-id")');assert.ok(kept);assert.equal((await send(made)).id,kept,'its body cut short on the way (408): kept');}
 // ponytail: v0.106's, sent with no id and not heard (#cm-tried: the comments there were then): found made, not sent again;
 // not there, sent; not known now, neither
 {const tried=JSON.stringify(['c1']),k='artitail.text.k#cm-tried',read=async a=>{pending.length=0;type('#cm-q','前の');store.set(k,tried);adding=evalJS('cmAdd()');await flush();const q=pending.pop();assert.match(q.url,/\/api\/artifacts\/k$/);q.resolve(a);await flush();await flush();};
  await read({ok:true,json:async()=>({artifact:{...ctx.cur,comments:[{id:'c1',text:'前の'},{id:'c2',text:'前の'}]}})});await adding;
  assert.equal(pending.length,0,'made: not sent twice');assert.equal($('#cm-q').value,'');assert.equal(store.has(k),false);
  await read({ok:true,json:async()=>({artifact:{...ctx.cur,comments:[{id:'c1',text:'前の'}]}})});{const q=pending.pop();assert.equal(JSON.parse(q.opts.body).text,'前の','not there: sent');q.resolve(made);}await adding;assert.equal(store.has(k),false);
  await read({ok:false,status:503});await adding;assert.equal(pending.length,0);assert.equal($('#ai-st').textContent,'送れませんでした');assert.equal(store.get(k),tried,'kept');
  type('#cm-q','');assert.equal(store.has(k),false,'emptied: another comment');}
 // Its version deleted after it was sent, the answer lost: sent again as it was (made, the same comment); never made, the
 // server's 404 lets its id go, and it goes on the version shown
 {const gone={ok:false,status:404,text:async()=>'not found'},on2=()=>{ctx.cur=vs(2);ctx.aiFor='k/2';},on3=()=>{ctx.cur={...vs(3),versions:[{version:3}]};ctx.aiFor='k/3';};
  on2();type('#cm-q','消える版');const was=await send(lost);on3();{const b=await send(made);assert.deepEqual([b.id,b.version],[was.id,2],'the same comment');}
  on2();type('#cm-q','消える版');const never=await send(lost);on3();{const b=await send(gone);assert.deepEqual([b.id,b.version],[never.id,2]);}
  assert.equal(evalJS('drafted("k","#cm-id")'),'');{const b=await send(made);assert.notEqual(b.id,never.id);assert.equal(b.version,3,'then on the one shown');}}
 // About a node still selected as a new version came: sent again as it was sent, about that node of v2; another node
 // selected since, about that one
 {const brd=n=>({box:{isConnected:true},read:{nodes:[{id:'n1'},{id:'n2'}],edges:[]},data:null,art:'k',v:n,want:n,latest:n,many:new Set(),sel:'n1',line:null});
  ctx.bd=brd(2);ctx.cur=vs(2);ctx.aiFor='k/2';type('#cm-q','ここを');const was=await send(lost);assert.deepEqual([was.version,was.node],[2,'n1']);
  ctx.bd=brd(3);ctx.cur=vs(3);ctx.aiFor='k/3';{const b=await send(made);assert.deepEqual([b.id,b.version,b.node],[was.id,2,'n1'],'the same comment');}
  ctx.bd=brd(2);ctx.cur=vs(2);ctx.aiFor='k/2';type('#cm-q','ここを');await send(lost);ctx.bd={...brd(3),sel:'n2'};ctx.cur=vs(3);ctx.aiFor='k/3';
  {const b=await send(made);assert.deepEqual([b.version,b.node],[3,'n2'],'another chosen since');}
  ctx.bd=null;}
 // Sent at 0:15 (the video not read yet as it was typed), the answer lost, the video gone on: sent again about 0:15;
 // made now's (いま見ているところにする): about that, the same comment still
 now=null;Object.assign(ctx,{videoAt:()=>now,player:()=>({})});type('#cm-q','ここ');now=15;const at=await send(lost);now=40;
 {const b=await send(made);assert.deepEqual([b.id,b.at],[at.id,15],'what it was sent about');}
 now=null;type('#cm-q','そこ');now=15;const at2=await send(lost);now=40;evalJS('cmOnShow()');assert.equal($('#cm-on').hidden,false,'said it is about 0:15');$('#cm-on button').listeners.click();
 {const b=await send(made);assert.deepEqual([b.id,b.at],[at2.id,40],'made now\'s');}
 now=null;type('#cm-q','どこ');const none=await send(lost);assert.equal(none.at,undefined);now=12;{const b=await send(made);assert.deepEqual([b.id,b.at],[none.id,undefined],'sent without a moment: again without one');}
 Object.assign(ctx,{videoAt:()=>null,player:()=>null});
 // Changed after it was sent: refused for that id (it was made as it was), then sent once more as a new one
 type('#cm-q','直して');const was=await send(lost);type('#cm-q','直してください');
 pending.length=0;adding=evalJS('cmAdd()');await flush();{const q=pending.pop();assert.equal(JSON.parse(q.opts.body).id,was.id);q.resolve(taken);}await flush();await flush();
 {const q=pending.pop(),b=JSON.parse(q.opts.body);assert.notEqual(b.id,was.id,'a new id');assert.equal(b.text,'直してください');q.resolve(made);}await adding;
 assert.equal($('#cm-q').value,'');assert.equal(evalJS('drafted("k","#cm-id")'),'');assert.equal(pending.length,0,'once');
 // Another opened as the first was refused (409): the new one goes to its own artifact, not the one open now
 type('#cm-q','直して');await send(lost);type('#cm-q','直してね');
 pending.length=0;adding=evalJS('cmAdd()');await flush();{const was=ctx.cur;ctx.cur={...vs(1),id:'other'};pending.pop().resolve(taken);await flush();await flush();const q=pending.pop();assert.match(q.url,/\/api\/artifacts\/k\/comments$/,'to its own');q.resolve(made);await adding;ctx.cur=was;}
 // Longer than the server takes: kept whole, said, and not sent
 $('#ai').dataset.mode='cm';$('#cm-q').dataset={max:'1000'};type('#cm-q','😀'.repeat(1000));assert.equal($('#ai-long').hidden,true,'counted as the server does');
 type('#cm-q','あ'.repeat(1203));assert.equal($('#ai-long').hidden,false);assert.match($('#ai-long').textContent,/1203/);pending.length=0;await evalJS('cmAdd()');assert.equal(pending.length,0);assert.equal(evalJS('drafted("k","#cm-q")').length,1203);
 type('#cm-q','短く');assert.equal($('#ai-long').hidden,true);
 const page=fs.readFileSync('ui/index.html','utf8');for(const [q,n] of [['ai-q',2000],['cm-q',1000]]){const tag=page.match(new RegExp('<textarea id="'+q+'"[^>]*>'))[0];assert.ok(tag.includes('data-max="'+n+'"')&&!tag.includes('maxlength'),q);}
 ctx.localStorage=null;type('#cm-q','x');assert.equal(evalJS('drafted("k","#cm-q")'),'x','a browser that keeps nothing: till the page goes');
 // Done by a version: which, and what it changed; marked done by the owner: only that
 ctx.cur={id:'h',version:2,versions:[{version:1},{version:2,change_note:'bigger'}],comments:[{id:'v',version:1,text:'v',created:'2',done_in:2},{id:'h',version:1,text:'h',created:'1',done_in:2,by_hand:true}]};evalJS('renderCm()');
 {const [v,h]=$('#cm-log').children.map(flat);assert.match(v,/v2 で対応.*bigger/);assert.match(h,/対応済み/);assert.doesNotMatch(h,/v2 で対応|bigger/);}
 process.exitCode=0;
 console.log('Comment UI: sent-comment labels, stale responses, literal version notes and artifact switching passed.');
})().catch(e=>{console.error(e);process.exitCode=1});
