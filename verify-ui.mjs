import fs from 'node:fs';
import vm from 'node:vm';
import assert from 'node:assert/strict';

class Element {
 constructor() { this.children=[]; this.value=''; this.style={}; this.hidden=true; this.textContent=''; this.clientWidth=375; this.clientHeight=320; }
 set className(v) { this.class=v; }
 append(...xs) { this.children.push(...xs); }
 replaceChildren(...xs) { this.children=xs; if(xs[0]?.value) this.value=xs[0].value; }
 addEventListener() {}
 getContext() { return new Proxy({}, {get:(_,k)=>k==='arc' ? ()=>drawn++ : ()=>{}}); }
}
const nodes=new Map();
const document={getElementById(id){if(!nodes.has(id))nodes.set(id,new Element());return nodes.get(id)},createElement:()=>new Element()};
document.getElementById('days').value='7';
const now=Math.floor(Date.now()/1000), point={key:'weekly',label:'常规额度 · 7 天',used:42,reset:now+1000,at:now-60};
let drawn=0;
const requests=[];
const code=fs.readFileSync(new URL('./dashboard.html',import.meta.url),'utf8').match(/<script>([\s\S]*?)<\/script>/)[1];
const sandbox={document,window:{devicePixelRatio:1,addEventListener(){}},setInterval(){},URLSearchParams,
 fetch:async(url,opts)=>{
  requests.push([url,opts.headers.Authorization]);
  return {ok:true,json:async()=>url.endsWith('/status')?{accounts:[{id:'fixture',auth_index:'auth-A',label:'Codex A',plan:'pro',checked:now,success:now,current:[point]}],interval:300}:[point]};
 }};
vm.createContext(sandbox);
vm.runInContext(code,sandbox);
await vm.runInContext("auth='fixture-key';reload()",sandbox);
assert.equal(document.getElementById('content').hidden,false);
assert.equal(document.getElementById('tiles').children[0].children[1].textContent,'58%');
assert.ok(document.getElementById('pointlist').children[0].textContent.includes('58%'));
assert.ok(drawn>0);
assert.ok(requests[1][0].endsWith('/history?id=fixture&days=7'));
assert.ok(requests.every(([,key])=>key==='Bearer fixture-key'));
console.log('PASS: dashboard data flow, credential selection, history rendering and 42% used → 58% remaining.');
