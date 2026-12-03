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
const claudePoint={...point,key:'five_hour',label:'常规额度 · 5 小时',used:25.5};
let drawn=0;
const requests=[];
const code=fs.readFileSync(new URL('./dashboard.html',import.meta.url),'utf8').match(/<script>([\s\S]*?)<\/script>/)[1];
const sandbox={document,window:{devicePixelRatio:1,addEventListener(){}},setInterval(){},URLSearchParams,
 fetch:async(url,opts)=>{
  requests.push([url,opts.headers.Authorization]);
  const accounts=[
   {id:'fixture',auth_index:'auth-A',label:'Codex A',checked:now,success:now,current:[point]},
   {id:'claude',provider:'claude',auth_index:'auth-B',label:'Claude B',checked:now,success:now,current:[claudePoint]}
  ];
  return {ok:true,json:async()=>url.endsWith('/status')?{accounts,interval:300}:url.includes('id=claude')?[claudePoint]:[point]};
 }};
vm.createContext(sandbox);
vm.runInContext(code,sandbox);
await vm.runInContext("auth='fixture-key';reload()",sandbox);
assert.equal(document.getElementById('content').hidden,false);
assert.equal(document.getElementById('tiles').children[0].children[1].textContent,'58%');
assert.ok(document.getElementById('pointlist').children[0].textContent.includes('58%'));
assert.ok(drawn>0);
assert.ok(requests[1][0].endsWith('/history?id=fixture&days=7'));
assert.deepEqual(document.getElementById('provider').children.map(o=>o.textContent),['Codex','Claude']);
document.getElementById('provider').value='claude';
await document.getElementById('provider').onchange();
assert.deepEqual(document.getElementById('cred').children.map(o=>o.value),['claude']);
assert.equal(document.getElementById('tiles').children[0].children[1].textContent,(74.5).toLocaleString()+'%');
assert.ok(requests.at(-1)[0].endsWith('/history?id=claude&days=7'));
await vm.runInContext('reload()',sandbox);
assert.equal(document.getElementById('provider').value,'claude');
assert.equal(document.getElementById('cred').value,'claude');
assert.ok(requests.every(([,key])=>key==='Bearer fixture-key'));
console.log('PASS: Codex and Claude provider selection, isolated history, and remaining quota.');
