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
const html=fs.readFileSync(new URL('./dashboard.html',import.meta.url),'utf8');
const code=html.match(/<script>([\s\S]*?)<\/script>/)[1];
const host='127.0.0.1:8317',origin='http://'+host;
function savedAuth(overrides={}){
 const state={apiBase:origin,rememberPassword:true,managementKey:'fixture-key',...overrides};
 const data=Buffer.from(JSON.stringify({state,version:0}));
 const mask=Buffer.from('cli-proxy-api-webui::secure-storage|'+host);
 return 'enc::v2::'+data.map((byte,i)=>byte^mask[i%mask.length]).toString('base64');
}
async function setup(stored=new Map(),interval=300){
 const nodes=new Map(),listeners=new Map(),requests=[];
 let refreshPending=false, completedRuns=0;
 const document={getElementById(id){if(!nodes.has(id))nodes.set(id,new Element());return nodes.get(id)},createElement:()=>new Element()};
 document.getElementById('days').value='7';
 const sandbox={
  document,window:{location:{host,origin},devicePixelRatio:1,addEventListener(name,handle){listeners.set(name,handle)}},
  localStorage:{getItem:key=>stored.get(key)??null},setInterval(){},setTimeout(fn){fn()},URL,URLSearchParams,TextEncoder,TextDecoder,atob,
  fetch:async(url,opts)=>{
   assert.equal(opts.mode,'same-origin');
   assert.equal(opts.redirect,'error');
   requests.push([url,opts.headers.Authorization,opts.method]);
   if(opts.headers.Authorization!=='Bearer fixture-key')return {status:401};
   if(url.endsWith('/refresh')){
    assert.equal(opts.method,'POST');
    refreshPending=true;
    return {ok:true,json:async()=>({target_run:completedRuns+1})};
   }
   assert.equal(opts.method,'GET');
   if(url.endsWith('/status')){
    const completed=completedRuns;
    if(refreshPending){completedRuns++;refreshPending=false;}
    const accounts=[
     {id:'fixture',provider:'codex',auth_index:'auth-A',label:'Codex A',checked:now+completed,success:now+completed,current:[point]},
     {id:'claude',provider:'claude',auth_index:'auth-B',label:'Claude B',checked:now+completed,success:now+completed,current:[claudePoint]}
    ];
    return {ok:true,json:async()=>({accounts,interval,completed_runs:completed})};
   }
   return {ok:true,json:async()=>url.includes('id=claude')?[claudePoint]:[point]};
  }
 };
 vm.createContext(sandbox);
 await vm.runInContext(code,sandbox);
 return {document,sandbox,requests,listeners};
}
const storage=new Map([['isLoggedIn','true'],['cli-proxy-auth',savedAuth()]]);
const {document,sandbox,requests,listeners}=await setup(storage);
assert.match(html,/<div class="time-filters">\s*<label for="days">时间范围<\/label><select id="days">[^\n]+<\/select>\s*<div class="refresh-control">\s*<button[^>]+id="refresh"[^>]+aria-describedby="refresh-tooltip"/);
assert.equal(document.getElementById('filters').hidden,false);
assert.equal(document.getElementById('connection').hidden,true);
assert.equal(document.getElementById('refresh-tooltip').textContent,'立即采集 · 后台每 5 分钟采集一次');
assert.equal(document.getElementById('content').hidden,false);
assert.equal(document.getElementById('credentials').hidden,true);
assert.equal(document.getElementById('key').value,'');
assert.equal(document.getElementById('tiles').children[0].children[1].textContent,'58%');
assert.ok(document.getElementById('pointlist').children[0].textContent.includes('58%'));
assert.ok(drawn>0);
assert.ok(requests[1][0].endsWith('/history?id=fixture&days=7'));
const beforeRefresh=requests.length;
const refresh=document.getElementById('refresh');
const updatedBefore=document.getElementById('updated').textContent;
const collecting=refresh.onclick();
assert.equal(refresh.disabled,true);
await refresh.onclick();
await collecting;
assert.equal(refresh.disabled,false);
assert.deepEqual(requests.slice(beforeRefresh).map(([url,,method])=>[url.split('/').at(-1),method]),[
 ['refresh','POST'],['status','GET'],['status','GET'],['history?id=fixture&days=7','GET']
]);
assert.notEqual(document.getElementById('updated').textContent,updatedBefore);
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
assert.equal(document.getElementById('filters').hidden,true);
for(const state of [{apiBase:'https://other.example'}, {apiBase:origin+'/other'}, {rememberPassword:false}]){
 const run=await setup(new Map([['isLoggedIn','true'],['cli-proxy-auth',savedAuth(state)]]));
 assert.equal(run.requests.length,0);
}
const missing=await setup(new Map([['cli-proxy-auth',savedAuth()]]));
assert.equal(missing.requests.length,0);
const expired=await setup(new Map([['isLoggedIn','true'],['cli-proxy-auth',savedAuth({managementKey:'expired'})]]),330);
assert.equal(expired.requests.length,1);
assert.equal(expired.document.getElementById('credentials').hidden,false);
expired.document.getElementById('key').value='fixture-key';
await expired.document.getElementById('connect').onclick();
assert.equal(expired.document.getElementById('key').value,'');
assert.equal(expired.document.getElementById('credentials').hidden,true);
assert.equal(expired.document.getElementById('content').hidden,false);
assert.equal(expired.document.getElementById('refresh-tooltip').textContent,'立即采集 · 后台每 5 分钟 30 秒采集一次');
console.log('PASS: refresh layout and tooltip, remembered login, logout, same-origin checks, manual fallback, and provider filtering.');
