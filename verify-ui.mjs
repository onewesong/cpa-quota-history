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
const now=Math.floor(Date.now()/1000), point={key:'weekly',label:'常规额度 · 7 天',used:42,reset:now+1000,at:now-60};
const claudePoint={...point,key:'five_hour',label:'常规额度 · 5 小时',used:25.5};
let drawn=0;
const code=fs.readFileSync(new URL('./dashboard.html',import.meta.url),'utf8').match(/<script>([\s\S]*?)<\/script>/)[1];
const host='127.0.0.1:8317',origin='http://'+host;
function savedAuth(overrides={}){
 const state={apiBase:origin,rememberPassword:true,managementKey:'fixture-key',...overrides};
 const data=Buffer.from(JSON.stringify({state,version:0}));
 const mask=Buffer.from('cli-proxy-api-webui::secure-storage|'+host);
 return 'enc::v2::'+data.map((byte,i)=>byte^mask[i%mask.length]).toString('base64');
}
async function setup(stored=new Map()){
 const nodes=new Map(),listeners=new Map(),requests=[];
 const document={getElementById(id){if(!nodes.has(id))nodes.set(id,new Element());return nodes.get(id)},createElement:()=>new Element()};
 document.getElementById('days').value='7';
 const sandbox={
  document,window:{location:{host,origin},devicePixelRatio:1,addEventListener(name,handle){listeners.set(name,handle)}},
  localStorage:{getItem:key=>stored.get(key)??null},setInterval(){},URL,URLSearchParams,TextEncoder,TextDecoder,atob,
  fetch:async(url,opts)=>{
   assert.equal(opts.mode,'same-origin');
   assert.equal(opts.redirect,'error');
   requests.push([url,opts.headers.Authorization]);
   if(opts.headers.Authorization!=='Bearer fixture-key')return {status:401};
   const accounts=[
    {id:'fixture',auth_index:'auth-A',label:'Codex A',checked:now,success:now,current:[point]},
    {id:'claude',provider:'claude',auth_index:'auth-B',label:'Claude B',checked:now,success:now,current:[claudePoint]}
   ];
   return {ok:true,json:async()=>url.endsWith('/status')?{accounts,interval:300}:url.includes('id=claude')?[claudePoint]:[point]};
  }
 };
 vm.createContext(sandbox);
 await vm.runInContext(code,sandbox);
 return {document,sandbox,requests,listeners};
}
const storage=new Map([['isLoggedIn','true'],['cli-proxy-auth',savedAuth()]]);
const {document,sandbox,requests,listeners}=await setup(storage);
assert.equal(document.getElementById('content').hidden,false);
assert.equal(document.getElementById('credentials').hidden,true);
assert.equal(document.getElementById('key').value,'');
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
storage.delete('isLoggedIn');
await listeners.get('storage')({key:'isLoggedIn'});
assert.equal(document.getElementById('content').hidden,true);
assert.equal(document.getElementById('credentials').hidden,false);
for(const state of [{apiBase:'https://other.example'}, {apiBase:origin+'/other'}, {rememberPassword:false}]){
 const run=await setup(new Map([['isLoggedIn','true'],['cli-proxy-auth',savedAuth(state)]]));
 assert.equal(run.requests.length,0);
}
const missing=await setup(new Map([['cli-proxy-auth',savedAuth()]]));
assert.equal(missing.requests.length,0);
const expired=await setup(new Map([['isLoggedIn','true'],['cli-proxy-auth',savedAuth({managementKey:'expired'})]]));
assert.equal(expired.requests.length,1);
assert.equal(expired.document.getElementById('credentials').hidden,false);
expired.document.getElementById('key').value='fixture-key';
await expired.document.getElementById('connect').onclick();
assert.equal(expired.document.getElementById('key').value,'');
assert.equal(expired.document.getElementById('credentials').hidden,true);
assert.equal(expired.document.getElementById('content').hidden,false);
console.log('PASS: remembered login, logout, same-origin checks, manual fallback, and provider filtering.');
