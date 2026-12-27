'use strict';
const $=(s,r=document)=>r.querySelector(s),$$=(s,r=document)=>[...r.querySelectorAll(s)];
// Alles, was von außen kommt (Dateinamen, Programmnamen), läuft durch esc().
const esc=s=>String(s??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));

/* ---------- Verbindung zum Kern ---------- */
const pend={};let seq=0;
window.__reply=(id,r)=>{const p=pend[id];delete pend[id];if(p)r.e?p[1](new Error(r.e)):p[0](r.v)};
const native=()=>typeof window.fwCall==='function';
function api(m,p={}){
  if(native())return new Promise((a,b)=>{const id=++seq;pend[id]=[a,b];window.fwCall(id,m,JSON.stringify(p))});
  return fetch('/call?m='+m,{method:'POST',body:JSON.stringify(p)}).then(r=>r.json()).then(r=>{if(r.e)throw new Error(r.e);return r.v});
}
async function run(m,p,ok){try{const v=await api(m,p);if(ok)toast(ok);return v===undefined||v===null?true:v}catch(e){toast(e.message,'err');return null}}

/* ---------- Formate ---------- */
const nf=(n,d=0)=>n.toLocaleString('en-GB',{maximumFractionDigits:d,minimumFractionDigits:d});
function bytes(n){if(!n)return '0 B';const u=['B','KB','MB','GB','TB'];let i=0;while(n>=999.5&&i<4){n/=1000;i++}return nf(n,i&&n<100?1:0)+' '+u[i]}
const axis=n=>bytes(n).replace('.0 ',' ');
const rate=n=>bytes(n)+'/s';
function ago(t){const s=Math.max(0,S.t-t);if(s<60)return s+' s';if(s<3600)return Math.floor(s/60)+' min';if(s<86400)return Math.floor(s/3600)+' h';return Math.floor(s/86400)+' days'}
const clock=t=>new Date(t*1000).toLocaleString('en-GB',{day:'2-digit',month:'2-digit',hour:'2-digit',minute:'2-digit'});
const clockS=t=>new Date(t*1000).toLocaleString('en-GB',{day:'2-digit',month:'2-digit',hour:'2-digit',minute:'2-digit',second:'2-digit'});
const plural=(n,a,b)=>nf(n)+' '+(n===1?a:b);
const base=p=>p.split(/[\\/]/).pop()||p,dir=p=>{const i=p.lastIndexOf('\\');return i<0?'':p.slice(0,i)};
const OPS={c:'created',r:'read',w:'changed',n:'renamed',d:'deleted',x:'denied'};
const ops=(o,busy)=>[...o].filter(k=>!(k==='w'&&o.includes('c'))).map(k=>`<span class="op ${k}">${OPS[k]}</span>`).join('')+(o?'':`<span class="op">${busy?'in use':'opened'}</span>`);
const ZONES=[['personal','Personal files','net'],['ext','Network and external drives','ext'],['apps','Programs and their data','lan'],['system','Windows','sys']];
const ZN=Object.fromEntries(ZONES.map(z=>[z[0],z[1]]));

/* ---------- Zustand ---------- */
const S={t:0,view:'live',links:[],apps:{},tick:{},info:{},set:{},series:[],alerts:[],icons:{},rules:[],cfa:null,blocked:[],paused:false,
  files:{text:'',scope:'',group:'app',sort:'last',idle:false,place:'',app:''},fdata:null,app:{q:'',sort:'rate'},ptab:'new',usage:24,utab:'vol',log:{q:'',op:''},sev:-1,map:null,place:'',size:'data',drawer:null,rule:null};
const appOf=k=>S.apps[k]||{key:k,name:k.startsWith('#')?k.slice(1):base(k)||'Unknown',exe:base(k),path:k.startsWith('#')?'':k,spark:[],pids:[],signed:0,gone:true};
const appName=a=>a.svc&&a.svc.length?a.name+' ('+a.svc[0]+(a.svc.length>1?' and more':'')+')':a.name;
function icon(a){const i=S.icons[a.key];return i?`<img class="ic" src="${esc(i)}" alt="">`:`<span class="ic x" aria-hidden="true">${esc((a.name||'?')[0].toUpperCase())}</span>`}
const asked={};
async function loadIcons(){const k=Object.values(S.apps).filter(a=>a.icon&&!asked[a.key]).map(a=>a.key);if(!k.length)return;k.forEach(x=>asked[x]=1);const r=await run('icons',{keys:k});if(r)Object.assign(S.icons,r)}

/* Zeilen nur dort austauschen, wo sich etwas geändert hat: Klicks und Fokus bleiben erhalten */
function sync(box,items,tag='div'){
  const old=new Map([...box.children].map(e=>[e.dataset.k,e]));let at=box.firstElementChild;
  for(const it of items){let e=old.get(it.k);
    if(!e){e=document.createElement(tag);e.dataset.k=it.k}else old.delete(it.k);
    if(e._h!==it.h){e.innerHTML=it.h;e._h=it.h}
    if(e.className!==(it.c||''))e.className=it.c||'';
    if(it.a&&e._a!==JSON.stringify(it.a)){e._a=JSON.stringify(it.a);for(const k in it.a)e.setAttribute(k,it.a[k])}
    if(e!==at)box.insertBefore(e,at);else at=at.nextElementSibling}
  old.forEach(e=>e.remove());
}
const put=(e,h)=>{if(e&&e._h!==h){e.innerHTML=h;e._h=h}};

/* ---------- Navigation ---------- */
const NAV=[['live','Live'],['files','Activity'],['apps','Programs'],['map','Folder map'],['protect','Protection'],['alerts','Alerts'],['usage','History'],['settings','Settings']];
function nav(){
  const t=S.tick,m=t.cfa;
  put($('#navlist'),NAV.map(([k,n],i)=>`<button class="nav" data-go="${k}" data-tip="Key ${i+1}" ${S.view===k?'aria-current="page"':''}>${n}${k==='alerts'&&t.unread?`<b class="w${t.worst}">${t.unread}</b>`:''}</button>`).join(''));
  put($('#fwstate'),`<i class="dot ${m===1?'':'na'}"></i>${m===1?'Folder protection is on':m===2?'Folder protection only logs':m===undefined?'Reading protection status':'Folder protection is off'}`);
  const l=$('#lock');l.classList.toggle('on',m===1);put(l,m===1?'Turn protection off':'Protect folders');
}
function go(v){if(!NAV.some(n=>n[0]===v))return;S.view=v;$$('.view').forEach(e=>e.hidden=e.id!=='v-'+v);nav();$('#main').scrollTop=0;open[v]&&open[v]();draw()}
window.__goto=go;

/* ---------- Banner ---------- */
function banner(){
  const b=[],i=S.info,st=Object.values(S.apps).filter(a=>a.paused);
  for(const a of st)b.push(`<div class="crit"><span>${esc(a.name)} is paused. It does nothing until you resume or end it.</span><button class="btn" data-pause="${esc(a.key)}" data-on="">Resume</button></div>`);
  if(i.demo)b.push('<div class="info"><span>Demo mode: all data is made up, and nothing on your PC is changed.</span></div>');
  if(!S.hideWarn)(i.warnings||[]).forEach(w=>b.push(`<div><span>${esc(w)}</span><button class="btn sm" data-do="hidewarn">Dismiss</button></div>`));
  if(S.lostAt&&S.t-S.lostAt<30)b.push('<div><span>Too much is happening at once. Windows had to skip some events, so the list has gaps.</span></div>');
  if(S.paused)b.push('<div class="info"><span>Display paused. Recording continues in the background.</span><button class="btn sm" data-do="pause">Resume</button></div>');
  put($('#banner'),b.join(''));
}

/* ---------- Live ---------- */
const open={},views={};
open.live=()=>{
  if($('#flow'))return;
  $('#v-live').innerHTML=`<div class="livehead"><div><h1 id="say"></h1><p class="soft" id="say2"></p></div>
  <div class="rate"><div class="big num" id="rdn"></div><span class="key"><i></i>Reading</span></div><div class="rate"><div class="big num" id="rup"></div><span class="key"><i class="u"></i>Writing</span></div></div>
  <div id="flow"><div class="zone pc"><span>Programs</span></div>${ZONES.map(z=>`<div class="zone ${z[2]}" id="z-${z[0]}" hidden><span>${z[1]}</span></div>`).join('')}<canvas></canvas><button id="wall" data-go="protect"><span></span></button><div id="nl"></div><div id="nr"></div><div class="empty" id="flowempty" hidden><h2>All quiet</h2>As soon as a program reads or writes a file, its wire pair appears here.</div></div>
  <div class="livefoot"><div><h2>Last ten minutes</h2><canvas id="chart"></canvas></div><div><h2>Latest alerts</h2><div id="lastalerts"></div></div></div>`;
  F.init();chartInit();
};
function sentence(){
  const ap=new Set(),pl=new Set();let top=null,chg=0,n=0;
  for(const l of S.links){ap.add(l.a);pl.add(l.p);n+=l.n;chg+=l.c}
  for(const a of Object.values(S.apps))if(a.rd+a.ru>200000&&(!top||a.rd+a.ru>top.rd+top.ru))top=a;
  let h;
  if(!S.info.traffic&&S.info.version)h='File Watch cannot see file access yet.';
  else if(S.tick.unread&&S.tick.worst>=2)h=S.tick.unread===1?'One alert is waiting for you.':'You have unread alerts.';
  else if(top)h=`${top.name} is ${top.ru>top.rd?'writing':'reading'} the most right now.`;
  else h='Not much file activity right now.';
  let p=`${plural(ap.size,'program','programs')} used ${plural(n,'file','files')} in ${plural(pl.size,'folder','folders')} in the last 45 seconds, ${nf(chg)} of them changed.`;
  if(S.set.quiet)p+=' Windows’ own housekeeping is hidden.';
  if(S.tick.learn>0)p+=` File Watch is still learning which programs are normal for you: ${Math.ceil(S.tick.learn/60)} min left.`;
  return[h,p];
}
views.live=()=>{
  const[a,b]=sentence();put($('#say'),esc(a));put($('#say2'),esc(b));
  const m=S.info.traffic;put($('#rdn'),m?rate(S.tick.dn||0):'–');put($('#rup'),m?rate(S.tick.up||0):'–');
  F.data();chart();
  put($('#lastalerts'),S.alerts.slice(0,4).map(x=>`<button class="mini" data-go="alerts"><span class="tag ${SEV[x.sev][1]}">${SEV[x.sev][0]}</span><span class="el">${esc(x.title)}</span><time>${ago(x.last)}</time></button>`).join('')||'<p class="soft">Nothing unusual so far.</p>');
};

/* Adernpaare: jeder Zugriff ist ein verdrilltes Paar aus Lesen (blau) und Schreiben (orange) */
const F={colAt:null,nodes:{l:[],r:[]},links:[],sm:{},ph:0,hover:null,
  init(){this.box=$('#flow');this.cv=$('canvas',this.box);this.cx=this.cv.getContext('2d');new ResizeObserver(()=>this.size()).observe(this.box);this.size();
    this.box.addEventListener('mouseover',e=>{const n=e.target.closest('.node');this.hover=n?n.dataset.k:null;this.dim()});
    this.box.addEventListener('mouseleave',()=>{this.hover=null;this.dim()});
    this.calm=matchMedia('(prefers-reduced-motion:reduce)').matches;let last=0;
    const loop=t=>{requestAnimationFrame(loop);if(S.view!=='live'||document.hidden||t-last<30)return;const dt=Math.min(100,t-last);last=t;this.frame(dt)};requestAnimationFrame(loop)},
  size(){const r=this.box.getBoundingClientRect(),d=devicePixelRatio||1;this.w=r.width;this.h=r.height;this.cv.width=r.width*d;this.cv.height=r.height*d;this.cx.setTransform(d,0,0,d,0,0);this.pick=0;this.data()},
  data(){
    if(!this.h)return;
    const ls={},A={},T={};
    for(const c of S.links){const k=c.a+'\n'+c.p;ls[k]={k,a:c.a,t:c.p,rd:c.rd,ru:c.ru,n:c.n,bad:c.bad};
      const t=T[c.p]||(T[c.p]={k:c.p,name:c.p,z:c.z,v:0,n:0,c:0,f:c.f,bad:false});t.v+=c.rd+c.ru;t.n+=c.n;t.c+=c.c;t.bad=t.bad||c.bad;if(c.rd+c.ru)t.f=c.f;
      const a=A[c.a]||(A[c.a]={k:c.a,v:0,n:0});a.v+=c.rd+c.ru;a.n+=c.n}
    for(const a of Object.values(S.apps))if(a.paused){const x=A[a.key]||(A[a.key]={k:a.key,v:0,n:0});x.stop=true}
    for(const k in A)A[k].s=this.sm['a'+k]=(this.sm['a'+k]||0)*.85+(A[k].v+A[k].n*3000+(A[k].stop?1e12:0))*.15;
    for(const k in T)T[k].s=this.sm['t'+k]=(this.sm['t'+k]||0)*.85+(T[k].v+T[k].n*3000)*.15;
    for(const k in this.sm)if(!(k[0]==='a'?A:T)[k.slice(1)])delete this.sm[k];
    const re=!this.pick||S.t-this.pick>=6,choose=(all,cur,n)=>{all=all.sort((a,b)=>b.s-a.s);
      // Reihenfolge nur alle paar Sekunden neu bestimmen, sonst springt das Bild
      if(re)return all.slice(0,n);const h=new Map(all.map(x=>[x.k,x])),keep=cur.map(x=>h.get(x.k)).filter(Boolean),ks=new Set(keep);return keep.concat(all.filter(x=>!ks.has(x))).slice(0,n)};
    const cap=Math.max(4,Math.min(11,Math.floor((this.h-26)/40)));
    const l=choose(Object.values(A),this.nodes.l,Math.min(Math.floor((this.h-26)/42),9));
    // Jede Zone bekommt mindestens einen Platz, persönliche Dateien zuerst
    const zs=ZONES.map(z=>({z:z[0],all:Object.values(T).filter(t=>t.z===z[0])})).filter(z=>z.all.length);let left=cap-zs.length;zs.forEach(z=>z.n=1);
    for(let on=true;left>0&&on;){on=false;for(const z of zs)if(left>0&&z.n<z.all.length){z.n++;left--;on=true}}
    const r=[],H=this.h;
    for(const z of zs){z.pick=choose(z.all,this.nodes.r.filter(t=>t.z===z.z),z.n);
      if(z.all.length>z.n){z.pick.pop();const keep=new Set(z.pick.map(t=>t.k)),rest=z.all.filter(t=>!keep.has(t.k)),m={k:'\n'+z.z,more:true,name:plural(rest.length,'more folder','more folders'),z:z.z,v:0,n:0,c:0};
        const gone=new Set(rest.map(t=>t.k));rest.forEach(t=>{m.v+=t.v;m.n+=t.n;m.c+=t.c;m.bad=m.bad||t.bad});z.pick.push(m);
        for(const k in ls){const x=ls[k];if(!gone.has(x.t))continue;delete ls[k];const nk=x.a+'\n\n'+z.z,o=ls[nk]||(ls[nk]={k:nk,a:x.a,t:m.k,rd:0,ru:0,n:0,bad:false});o.rd+=x.rd;o.ru+=x.ru;o.n+=x.n;o.bad=o.bad||x.bad}}
      r.push(...z.pick)}
    if(re)this.pick=S.t||1;
    const top=24,y=(arr,a,b)=>arr.forEach((n,i)=>n.y=a+(i+.5)*(b-a)/arr.length),slot=(H-top*zs.length)/Math.max(1,r.length);
    y(l,top,H);let at=0;ZONES.forEach(z=>$('#z-'+z[0]).hidden=true);
    zs.forEach((z,i)=>{const h=i===zs.length-1?H-at:Math.round(top+slot*z.pick.length),e=$('#z-'+z.z);y(z.pick,at+top-3,at+h);e.hidden=false;e.style.top=at+'px';e.style.height=h+'px';at+=h});
    this.nodes={l,r};const L=new Map(l.map(n=>[n.k,n])),R=new Map(r.map(n=>[n.k,n])),old=new Map(this.links.map(x=>[x.k,x]));
    this.links=Object.values(ls).filter(x=>L.has(x.a)&&R.has(x.t)).map(x=>{const o=old.get(x.k),y1=L.get(x.a).y,y2=R.get(x.t).y;return{...x,ty1:y1,ty2:y2,y1:o?o.y1:y1,y2:o?o.y2:y2,wd:o?o.wd:0,wu:o?o.wu:0,ph:o?o.ph:Math.random()*6,run:o?o.run:Math.random()}});
    this.stops=l.filter(n=>n.stop);
    sync($('#nl'),l.map(n=>{const a=appOf(n.k);return{k:n.k,c:'node l',a:{style:`top:${n.y-17}px`,'data-app':n.k},h:`${icon(a)}<span class="t"><b>${esc(a.name)}</b><small class="num">${n.stop?'paused':n.v>2000?rate(n.v):plural(n.n,'file','files')}</small></span>`}}),'button');
    sync($('#nr'),r.map(n=>({k:n.k,c:'node r',a:{style:`top:${n.y-17}px`,'data-place':n.more?'\n'+n.z:n.name},h:`<span class="t"><b>${esc(n.name)}</b><small class="num">${n.bad?'<span class="tag crit">secrets read</span>':n.v>2000?rate(n.v)+(n.f?', '+esc(n.f):''):plural(n.n,'file','files')+(n.c?`, ${nf(n.c)} changed`:'')}</small></span>`})),'button');
    $('#flowempty').hidden=l.length>0;
    const w=$('#wall'),m=S.tick.cfa;w.className=m===1?'':'off';put($('span',w),m===1?'Folder protection on':'Folder protection off');
    this.dim();if(this.calm)this.frame(16)},
  dim(){const h=this.hover,on=new Set([h]);if(h)for(const l of this.links)if(l.a===h||l.t===h){on.add(l.a);on.add(l.t)}$$('.node',this.box).forEach(n=>n.classList.toggle('dim',!!h&&!on.has(n.dataset.k)))},
  frame(dt){
    const x=this.cx,W=this.w,css=getComputedStyle(document.documentElement),col=n=>css.getPropertyValue(n).trim();
    if(this.colAt!==document.documentElement.dataset.dark){this.colAt=document.documentElement.dataset.dark;this.c={dn:col('--dn'),up:col('--up'),line:col('--idle'),crit:col('--crit')}}
    const C=this.c;x.clearRect(0,0,W,this.h);
    const nw=W<830?180:212,x1=nw+8,x2=W-nw-8,mid=W/2,ease=1-Math.pow(.002,dt/1000);
    const wid=v=>v<1?0:Math.min(6,.9+Math.log10(1+v/3000)*1.05);
    const curve=(l,u)=>{ // zwei Bögen, die sich in der Mitte treffen
      const ym=(l.y1+l.y2)/2;const left=u<.5,s=left?u*2:(u-.5)*2,e=s*s*(3-2*s);
      return left?[x1+(mid-x1)*s,l.y1+(ym-l.y1)*e]:[mid+(x2-mid)*s,ym+(l.y2-ym)*e]};
    const order=[...this.links].sort((a,b)=>(a.rd+a.ru)-(b.rd+b.ru));
    for(const l of order){
      l.y1+=(l.ty1-l.y1)*ease;l.y2+=(l.ty2-l.y2)*ease;l.wd+=(wid(l.rd)-l.wd)*ease;l.wu+=(wid(l.ru)-l.wu)*ease;
      const act=l.wd+l.wu>.3;if(!this.calm)l.run=(l.run+dt/1000*(.12+.06*Math.max(l.wd,l.wu)))%1;
      const dim=this.hover&&l.a!==this.hover&&l.t!==this.hover;x.globalAlpha=dim?.12:act?1:.75;
      const stop=appOf(l.a).paused,N=170,end=stop?.485:1,amp=act?2.6+Math.max(l.wd,l.wu)*.75:2.2,turns=(x2-x1)/46;
      const strand=(sg,width,color)=>{x.beginPath();for(let i=0;i<=N;i++){const u=i/N*end,[px,py]=curve(l,u),k=Math.min(1,u*12,(1-u)*12),o=Math.sin(u*turns*Math.PI*2+l.ph)*amp*sg*k;i?x.lineTo(px,py+o):x.moveTo(px,py+o)}x.lineWidth=width;x.strokeStyle=color;x.stroke()};
      x.lineCap='round';x.lineJoin='round';
      strand(1,Math.max(1,l.wd),l.bad||stop?C.crit:l.wd>.3?C.dn:C.line);strand(-1,Math.max(1,l.wu),l.bad||stop?C.crit:l.wu>.3?C.up:C.line);
      if(act&&!stop&&!this.calm){ // Impulse zeigen die Richtung
        const pulse=(sg,wd,color,dir)=>{for(let q=0;q<3;q++){let u=(l.run+q/3)%1;if(dir<0)u=1-u;const[px,py]=curve(l,u),k=Math.min(1,u*12,(1-u)*12);x.beginPath();x.arc(px,py+Math.sin(u*turns*Math.PI*2+l.ph)*amp*sg*k,wd/2+1.6,0,7);x.fillStyle=color;x.fill()}};
        if(l.wd>.3)pulse(1,l.wd,C.dn,-1);if(l.wu>.3)pulse(-1,l.wu,C.up,1)}
      x.globalAlpha=1}
    for(const n of this.stops||[]){x.strokeStyle=C.crit;x.lineWidth=2;x.beginPath();x.moveTo(x1,n.y);x.lineTo(mid-24,n.y);x.stroke();x.beginPath();x.moveTo(mid-24,n.y-9);x.lineTo(mid-24,n.y+9);x.lineWidth=5;x.stroke()}
  }};

/* Durchsatz: Lesen nach oben, Schreiben nach unten, gleiche Skala */
function chartInit(){const c=$('#chart');c.addEventListener('mousemove',e=>{const r=c.getBoundingClientRect(),i=Math.round((e.clientX-r.left-CH.l)/(r.width-CH.l)*599)-(600-S.series.length),v=S.series[i];CH.x=e.clientX-r.left;chart();
  if(v)tip(`${ago(S.t-(S.series.length-1-i))} ago<br>Read ${rate(v[0])}<br>Written ${rate(v[1])}`,e.clientX,e.clientY);else tip()});c.addEventListener('mouseleave',()=>{CH.x=null;tip();chart()})}
const CH={l:62,x:null};
function fit(c){const r=c.getBoundingClientRect(),d=devicePixelRatio||1;if(c.width!==Math.round(r.width*d)||c.height!==Math.round(r.height*d)){c.width=Math.round(r.width*d);c.height=Math.round(r.height*d)}const x=c.getContext('2d');x.setTransform(d,0,0,d,0,0);x.clearRect(0,0,r.width,r.height);return[x,r.width,r.height]}
const css=n=>getComputedStyle(document.documentElement).getPropertyValue(n).trim();
function nice(m){const p=Math.pow(10,Math.floor(Math.log10(m)));return[1,2,5,10].map(k=>k*p).find(v=>v>=m)}
function chart(){
  const c=$('#chart');if(!c||!c.offsetWidth)return;const[x,W,H]=fit(c),s=S.series;let u=0,d=0;for(const v of s){d=Math.max(d,v[0]);u=Math.max(u,v[1])}
  const top=nice(Math.max(d,20000)),bot=Math.min(top,nice(Math.max(u,top/8))),base=8+(H-24)*top/(top+bot),k=(H-24)/(top+bot),L=CH.l,X=i=>L+(W-L)*(i+600-s.length)/599;
  x.font='12px "Segoe UI",sans-serif';x.textAlign='right';x.textBaseline='middle';x.lineWidth=1;
  for(const[v,y]of[[top,base-top*k],[top/2,base-top/2*k],[0,base]]){x.strokeStyle=css(v?'--hair':'--line');x.beginPath();x.moveTo(L,Math.round(y)+.5);x.lineTo(W,Math.round(y)+.5);x.stroke();x.fillStyle=css('--soft');x.fillText(v?axis(v)+'/s':'0',L-8,y)}
  for(const[j,sg,cl]of[[0,-1,css('--dn')],[1,1,css('--up')]]){if(s.length<2)continue;x.beginPath();s.forEach((v,i)=>{const y=base+sg*v[j]*k;i?x.lineTo(X(i),y):x.moveTo(X(i),y)});x.strokeStyle=cl;x.lineWidth=2;x.lineJoin='round';x.stroke();x.lineTo(X(s.length-1),base);x.lineTo(X(0),base);x.globalAlpha=.16;x.fillStyle=cl;x.fill();x.globalAlpha=1}
  x.fillStyle=css('--soft');x.textAlign='left';x.fillText('10 min ago',L,H-6);x.textAlign='right';x.fillText('now',W,H-6);
  if(CH.x>L){x.strokeStyle=css('--ink');x.lineWidth=1;x.beginPath();x.moveTo(CH.x,4);x.lineTo(CH.x,H-16);x.stroke()}
}

/* ---------- Aktivität ---------- */
open.files=()=>{const f=S.files;if(!$('#cq'))$('#v-files').innerHTML=`<h1>Activity</h1><div class="bar">
  <input id="cq" class="field grow" type="search" placeholder="Search file, folder, program or type">
  <span class="seg" id="cscope"></span><select id="cgroup" class="field" aria-label="Group"><option value="">No grouping</option><option value="app">By program</option><option value="place">By folder</option><option value="kind">By file type</option></select>
  <button class="btn" data-do="idle" id="cidle" data-tip="Files that a program only opened, without reading or writing"></button><button class="btn" data-do="pause" id="cpause"></button><button class="btn" data-do="export-files">Save as CSV</button></div>
  <div id="cfilter"></div>
  <div class="grid" style="--c:minmax(140px,1.2fr) minmax(220px,3fr) minmax(100px,1fr) 96px 86px 86px 60px"><div class="ghead" id="chead"></div><div id="crows"></div></div>`;
  $('#cq').value=f.text;$('#cq').oninput=e=>{f.text=e.target.value;loadFiles()};$('#cgroup').value=f.group;$('#cgroup').onchange=e=>{f.group=e.target.value;loadFiles()};S.fdata=null;loadFiles()};
let ldF=0;
async function loadFiles(){const n=++ldF,r=await run('files',S.files);if(n===ldF&&r&&r!==true){S.fdata=r;if(S.view==='files')drawFiles()}}
views.files=()=>{if(!S.paused)loadFiles();else drawFiles()};
const fileCell=r=>`<div><span class="el" ${r.from?`data-tip="Before: ${esc(r.from)}"`:''}>${esc(base(r.path)||r.path)}${r.bad?' <span class="tag crit">secret</span>':''}</span><span class="sub el path"><bdi>${esc(dir(r.path)||ZN[r.z])}</bdi></span></div>`;
function drawFiles(){
  const f=S.files,d=S.fdata;
  put($('#cscope'),[['','All'],['personal','Personal'],['changes','Changes'],['denied','Denied'],['system','Windows']].map(([k,n])=>`<button data-scope="${k}" aria-pressed="${f.scope===k}">${n}</button>`).join(''));
  put($('#cidle'),f.idle?'Hide opened only':'Show opened only');put($('#cpause'),S.paused?'Resume':'Pause');
  put($('#cfilter'),f.place||f.app?`<p style="margin-bottom:10px">Only ${esc(f.place||appOf(f.app).name)} <button class="btn sm" data-do="nofilter">Show everything</button></p>`:'');
  put($('#chead'),[['app','Program'],['file','File'],['ops','Access'],['kind','Type'],['dn','Read','r'],['up','Written','r'],['last','Last','r']].map(([k,n,c])=>`<button class="${c||''}" data-sort="${k}" ${f.sort===k?'aria-sort="descending"':''}>${n}</button>`).join(''));
  if(!d)return;
  const row=r=>{const a=appOf(r.app);return{k:r.id,c:'row'+(r.bad?' bad':''),a:{role:'button',tabindex:0,'data-file':r.path},h:`<div class="two">${icon(a)}<div><span class="el">${esc(a.name)}</span><span class="sub el">${esc(a.svc&&a.svc.length?a.svc.join(', '):a.exe)}</span></div></div>${fileCell(r)}<div>${ops(r.ops,r.busy)}</div><span class="el soft">${esc(r.dir?'Folder':r.k||'')}</span><span class="r num">${r.dn?bytes(r.dn):''}</span><span class="r num">${r.up?bytes(r.up):''}</span><span class="r num soft">${ago(r.l)}</span>`}};
  let items;
  if(f.group){const by={};for(const r of d.rows){const k=f.group==='app'?r.app:f.group==='place'?r.p:r.k||'Other files';(by[k]=by[k]||[]).push(r)}
    const nm=g=>f.group==='app'?appOf(g.k).name:g.k;
    items=[...d.groups].sort((a,b)=>nm(a).localeCompare(nm(b))||a.k.localeCompare(b.k)).flatMap(g=>{const l=by[g.k]||[];return[{k:'g'+g.k,c:'group',h:`${f.group==='app'?esc(appName(appOf(g.k))):esc(g.k)} <span class="soft">${plural(g.n,'file','files')}${g.r?', '+rate(g.r):''}</span>`},...l.map(row),...(g.n>l.length?[{k:'m'+g.k,c:'',h:`<p style="padding:7px 8px"><button class="btn sm" data-more="${esc(g.k)}">Show all ${nf(g.n)}</button></p>`}]:[])]})}
  else items=d.rows.map(row);
  if(!d.total)items=[{k:'none',c:'empty',h:f.text||f.scope||f.place||f.app?'<h2>No matches</h2>Change the search or the filter.':'<h2>No file activity</h2>Nothing has been read or written yet.'}];
  else if(!f.group&&d.total>d.rows.length)items.push({k:'more',c:'empty',h:`${nf(d.total-d.rows.length)} more. Narrow the list with the search.`});
  sync($('#crows'),items);
}
function showFiles(o){S.files={text:'',scope:'',group:'',sort:'last',idle:false,place:'',app:'',...o};closeDrawer();$('#v-files').innerHTML='';go('files')}

/* ---------- Programme ---------- */
const SIG=[['Signature unchecked',''],['Valid signature','good'],['Unsigned','warn'],['Invalid signature','crit']];
const sig=a=>`<span class="tag ${SIG[a.signed][1]}">${a.path?SIG[a.signed][0]:'Windows'}</span>`;
function spark(v,w=110,h=26){const m=Math.max(...v,1),n=v.length;if(n<2||m<2)return`<svg width="${w}" height="${h}" aria-hidden="true"><path d="M0 ${h-1}H${w}" stroke="var(--hair)" stroke-width="2"/></svg>`;
  return`<svg width="${w}" height="${h}" aria-hidden="true"><polyline fill="none" stroke="var(--soft)" stroke-width="1.5" points="${v.map((y,i)=>((i+60-n)*w/59).toFixed(1)+','+(h-2-y/m*(h-4)).toFixed(1)).join(' ')}"/></svg>`}
open.apps=()=>{if(!$('#aq'))$('#v-apps').innerHTML=`<h1>Programs</h1><div class="bar"><input id="aq" class="field grow" type="search" placeholder="Search programs"><select id="asort" class="field" aria-label="Sort"><option value="rate">Most active first</option><option value="sum">Most data first</option><option value="chg">Most changed files first</option><option value="pers">Most personal files first</option><option value="name">By name</option><option value="new">Newest first</option></select></div>
  <div class="grid" style="--c:minmax(180px,2fr) 114px minmax(120px,1fr) 64px 74px 76px 82px 82px 92px"><div class="ghead"><span>Program</span><span>Last minute</span><span>Origin</span><span class="r">Files</span><span class="r">Changed</span><span class="r">Personal</span><span class="r">Read</span><span class="r">Written</span><span></span></div><div id="arows"></div></div>`;
  $('#aq').oninput=e=>{S.app.q=e.target.value;views.apps()};$('#asort').value=S.app.sort;$('#asort').onchange=e=>{S.app.sort=e.target.value;views.apps()}};
views.apps=()=>{
  const q=S.app.q.toLowerCase(),nm=(a,b)=>a.name.localeCompare(b.name)||a.key.localeCompare(b.key),sp=a=>a.spark.reduce((x,y)=>x+y,0),so={rate:(a,b)=>sp(b)-sp(a)||b.n-a.n||nm(a,b),sum:(a,b)=>b.dn+b.up-a.dn-a.up||nm(a,b),chg:(a,b)=>b.c-a.c||nm(a,b),pers:(a,b)=>b.pn-a.pn||nm(a,b),name:nm,new:(a,b)=>b.first-a.first||nm(a,b)}[S.app.sort];
  const l=Object.values(S.apps).filter(a=>!q||(a.name+a.exe+a.path+(a.svc||[])).toLowerCase().includes(q)).sort(so);
  sync($('#arows'),l.length?l.map(a=>({k:a.key,c:'row',a:{role:'button',tabindex:0,'data-app':a.key},h:`<div class="two">${icon(a)}<div><span class="el">${esc(a.name)}</span><span class="sub el">${esc(a.exe)}</span></div></div>${spark(a.spark)}
   <div>${sig(a)}<span class="sub el">${esc(a.company||'')}</span></div><span class="r num">${nf(a.n)}</span><span class="r num">${a.c?nf(a.c):''}</span><span class="r num">${a.pn?nf(a.pn):''}</span><span class="r num">${bytes(a.dn)}</span><span class="r num">${bytes(a.up)}</span>
   <span class="r">${a.sys?'':a.paused?`<button class="btn sm" data-pause="${esc(a.key)}" data-on="">Resume</button>`:a.pids.length?`<button class="btn sm red" data-pause="${esc(a.key)}" data-on="1">Pause</button>`:''}</span>`})):[{k:'none',c:'empty',h:'<h2>No matches</h2>Change the search.'}]);
};

/* ---------- Ordnerkarte: Fläche nach Menge, Farbe nach Zone ---------- */
open.map=()=>{if(!$('#tree')){$('#v-map').innerHTML=`<h1>Where your files are used</h1><p class="soft" id="mapsub"></p>
  <div class="bar"><span class="seg" id="msize"></span>${ZONES.map(z=>`<span class="key"><span class="sw ${z[0]}"></span>${z[1]}</span>`).join('')}</div>
  <div class="mapwrap"><div><div id="tree"></div><div class="drives" id="drives"></div></div><div><h2 id="mapt"></h2><div id="maplist"></div></div></div>`;new ResizeObserver(()=>drawMap()).observe($('#tree'))}loadMap()};
async function loadMap(){const r=await run('folders');if(r&&r!==true){S.map=r;if(S.view==='map')drawMap()}}
views.map=()=>{if(!S.paused)loadMap()};
function squarify(items,x,y,w,h){ // Kacheln mit möglichst quadratischen Seiten
  const out=[];let i=0,sum=items.reduce((s,t)=>s+t.v,0);
  while(i<items.length&&w>0&&h>0&&sum>0){const side=Math.min(w,h),k=w*h/sum;let row=[],rs=0,best=1/0;
    for(;i+row.length<items.length;){const v=items[i+row.length].v,ns=rs+v,len=ns*k/side,wr=Math.max(...[...row,items[i+row.length]].map(t=>{const b=t.v*k/len;return Math.max(len/b,b/len)}));if(row.length&&wr>best)break;best=wr;row.push(items[i+row.length]);rs=ns}
    const len=rs*k/side;let p=0;for(const t of row){const b=t.v*k/len;out.push(w<=h?{t,x:x+p,y,w:b,h:len}:{t,x,y:y+p,w:len,h:b});p+=b}
    if(w<=h){y+=len;h-=len}else{x+=len;w-=len}i+=row.length;sum-=rs}
  return out}
function drawMap(){
  const d=S.map,box=$('#tree');if(!d||!box||!box.offsetWidth)return;
  put($('#mapsub'),`Files used in the last ${d.min} minutes. The larger a tile, the more was read and written there.`.replace('more was read and written',S.size==='data'?'more was read and written':'more files were used'));
  put($('#msize'),[['data','By data'],['files','By number of files']].map(([k,n])=>`<button data-size="${k}" aria-pressed="${S.size===k}">${n}</button>`).join(''));
  const val=f=>S.size==='data'?f.dn+f.up:f.n,all=d.folders.map(f=>({...f,v:val(f)})).filter(f=>f.v>0).sort((a,b)=>b.v-a.v),tot=all.reduce((s,f)=>s+f.v,0);
  let big=all.filter((f,i)=>i<40&&f.v/tot>.004);const rest=all.filter(f=>!big.includes(f));
  if(rest.length)big=[...big,{p:plural(rest.length,'smaller folder','smaller folders'),z:'none',more:true,v:Math.max(tot*.012,rest.reduce((s,f)=>s+f.v,0)),dn:rest.reduce((s,f)=>s+f.dn,0),up:rest.reduce((s,f)=>s+f.up,0),n:rest.reduce((s,f)=>s+f.n,0)}].sort((a,b)=>b.v-a.v);
  const tx=f=>S.size==='data'?bytes(f.dn+f.up):plural(f.n,'file','files');
  sync(box,big.length?squarify(big,0,0,box.clientWidth,box.clientHeight).map(({t,x,y,w,h})=>{const s=Math.max(1,t.dn+t.up);return{k:t.more?'more':t.p,c:`tile ${t.z}${S.place===t.p?' pick':''}`,a:{style:`left:${x.toFixed(1)}px;top:${y.toFixed(1)}px;width:${w.toFixed(1)}px;height:${h.toFixed(1)}px`,...(t.more?{}:{'data-tile':t.p}),'data-tip':`${t.p}: ${bytes(t.dn)} read, ${bytes(t.up)} written, ${plural(t.n,'file','files')}`},h:w>54&&h>34?`<b style="font-size:${w>190&&h>90?18:14}px">${esc(t.p)}</b>${h>56?`<small class="num">${tx(t)}</small>`:''}${t.dn+t.up?`<span class="meter"><i style="width:${(t.dn/s*100).toFixed(0)}%"></i><i class="u" style="width:${(t.up/s*100).toFixed(0)}%"></i></span>`:''}`:''}}):[{k:'none',c:'empty',h:'<h2>No file activity</h2>Nothing has been read or written yet.'}],'button');
  const p=S.place&&d.folders.find(f=>f.p===S.place);
  put($('#mapt'),p?`${esc(p.p)} <button class="btn sm" data-tile="">All folders</button>`:plural(all.length,'folder','folders'));
  if(p)sync($('#maplist'),[{k:'sum',c:'',h:`<p class="soft" style="margin:4px 0 8px">${bytes(p.dn)} read, ${bytes(p.up)} written. ${plural(p.n,'file','files')}, ${nf(p.c)} changed.</p>`},...Object.entries(p.apps).sort((a,b)=>b[1][1]+b[1][2]-a[1][1]-a[1][2]||b[1][0]-a[1][0]).slice(0,30).map(([k,v])=>({k,c:'row',a:{role:'button',tabindex:0,'data-app':k,style:'--c:1fr auto'},h:`<div class="two">${icon(appOf(k))}<div><span class="el">${esc(appOf(k).name)}</span><span class="sub el">${plural(v[0],'file','files')}</span></div></div><span class="num soft">${bytes(v[1]+v[2])}</span>`})),{k:'go',c:'',h:`<div style="margin-top:12px;display:grid;gap:8px"><button class="btn" data-place="${esc(p.p)}">Show files</button>${/^([A-Z]:\\|\\\\)/i.test(p.root)?`<button class="btn" data-watch="${esc(p.root)}">Watch this folder…</button><button class="btn" data-open="${esc(p.root)}">Open in Explorer</button>`:''}</div>`}]);
  else{const mx=Math.max(1,...all.map(f=>f.v));sync($('#maplist'),all.slice(0,25).map(f=>({k:'f'+f.p,c:'row',a:{role:'button',tabindex:0,'data-tile':f.p,style:'--c:1fr auto'},h:`<div><div class="two"><span class="sw ${f.z}"></span><span class="el">${esc(f.p)}</span></div><div class="meter">${f.dn+f.up?`<i style="width:${(f.v/mx*f.dn/(f.dn+f.up)*98).toFixed(1)}%"></i><i class="u" style="width:${(f.v/mx*f.up/(f.dn+f.up)*98).toFixed(1)}%"></i>`:''}</div></div><span class="num soft">${tx(f)}</span>`})))}
  put($('#drives'),d.drives.filter(x=>x.total).map(x=>{const u=1-x.free/x.total;return`<div><span class="el"><b>${esc(x.name)}</b> ${esc(x.label)}</span><div class="meter"><i class="${u>.95?'full':''}" style="width:${(u*100).toFixed(0)}%"></i></div><span class="sub num">${bytes(x.free)} free of ${bytes(x.total)}</span></div>`}).join(''));
}

/* ---------- Schutz ---------- */
async function loadRules(){const r=await run('rules');if(r&&r!==true){S.rules=r;if(S.view==='protect'&&S.ptab!=='new')views.protect()}}
async function loadCfa(force){const r=await run('cfa',{on:!!force});if(r&&r!==true){S.cfa=r.cfa;S.blocked=r.blocked;if(S.view==='protect'&&S.ptab!=='new')P[S.ptab].draw()}}
open.protect=()=>{if(!$('#pbody'))$('#v-protect').innerHTML='<h1>Protection</h1><div class="tabs" role="tablist" id="ptabs"></div><div id="pbody"></div>';S.pshown='';loadRules();loadCfa()};
views.protect=()=>{
  put($('#ptabs'),[['new','New rule'],['rules','Rules'],['win','Folder protection'],['block','Blocked']].map(([k,n])=>`<button role="tab" data-tab="${k}" aria-selected="${S.ptab===k}">${n}</button>`).join(''));
  if(S.pshown!==S.ptab){S.pshown=S.ptab;$('#pbody').innerHTML='';$('#pbody')._h=null;P[S.ptab].open()}else if(S.ptab!=='new')P[S.ptab].draw();
};
const OPN={any:'reads or changes',read:'reads',change:'changes',delete:'deletes'};
const P={
  new:{open(){ruleEditor()}},
  rules:{open(){$('#pbody').innerHTML='<div class="grid" style="--c:46px minmax(240px,3fr) 150px 70px 110px 90px;margin-top:12px"><div class="ghead"><span>On</span><span>Rule</span><span>Reaction</span><span class="r">Hits</span><span class="r">Last hit</span><span></span></div><div id="rrows"></div></div>';this.draw()},
    draw(){sync($('#rrows'),S.rules.length?S.rules.map(r=>({k:r.id,c:'row',h:`<input type="checkbox" class="switch" data-rule="${r.id}" ${r.on?'checked':''} aria-label="Rule ${esc(r.name)}"><div><span class="el">${esc(r.name)}</span><span class="sub el">${esc(r.path||'All folders')}${r.expires?`, expires ${clock(r.expires)}`:''}</span></div><span class="tag ${r.pause?'crit':''}" style="justify-self:start">${r.pause?'Pause and alert':'Alert'}</span><span class="r num">${nf(r.hits)}</span><span class="r num soft">${r.last?ago(r.last)+' ago':'never'}</span><span class="r"><button class="btn sm red" data-del="${r.id}">Delete</button></span>`})):[{k:'none',c:'empty',h:'<h2>No rules yet</h2>Create one under “New rule”, for example for your documents or a single file.'}])}},
  win:{open(){$('#pbody').innerHTML='<div id="cfabody"><p class="soft" style="margin-top:18px">Asking Windows Defender. This takes a few seconds.</p></div>';this.draw()},
    draw(){const c=S.cfa,b=$('#cfabody');if(!c||!b||b.contains(document.activeElement)&&document.activeElement.tagName==='INPUT'&&document.activeElement.type==='text')return;
      if(!c.ok)return put(b,`<div class="empty"><h2>Not available</h2>${esc(c.why)} <p style="margin-top:12px"><button class="btn" data-do="cfareload">Try again</button></p></div>`);
      const list=(w,l,none)=>`<div class="plist">${l.length?l.map(x=>`<div class="row" style="--c:1fr auto"><span class="el" data-tip="${esc(x)}">${esc(x)}</span><button class="btn sm" data-cfadel="${w}" data-arg="${esc(x)}">Remove</button></div>`).join(''):`<p class="soft">${none}</p>`}</div>`;
      put(b,`<div class="steps"><div class="set"><b>Folder protection</b><input type="checkbox" class="switch" data-do="cfa" ${c.mode===1?'checked':''} aria-label="Folder protection"><span class="soft">Built into Windows Defender (“Controlled folder access”). Only programs that Microsoft considers trustworthy, or that you allow below, can change files in protected folders. Reading stays possible. It works even when File Watch is closed.</span></div>
      ${c.why?`<p class="hint">${esc(c.why)}</p>`:''}${c.mode===2?'<p class="hint">Windows currently only logs violations and does not block anything.</p>':''}
      <h2>Protected folders</h2><p class="soft">Windows always includes Documents, Pictures, Videos, Music and Favorites. Add others here.</p>${list('folder',c.folders,'No additional folders.')}<div class="adder"><input class="field" type="text" id="addfolder" placeholder="D:\\Photos" aria-label="Folder"><button class="btn" data-cfaadd="folder">Protect folder</button></div>
      <h2>Allowed programs</h2><p class="soft">These can change files in protected folders in addition to the ones Microsoft trusts.</p>${list('app',c.apps,'No additional programs.')}<div class="adder"><input class="field" type="text" id="addapp" placeholder="C:\\Tools\\program.exe" list="applist" aria-label="Program"><datalist id="applist">${Object.values(S.apps).filter(a=>a.path&&!a.sys).map(a=>`<option value="${esc(a.path)}">`).join('')}</datalist><button class="btn" data-cfaadd="app">Allow program</button></div></div>`)}},
  block:{open(){$('#pbody').innerHTML='<p class="soft" style="margin:16px 0 8px">Changes that Windows folder protection has blocked in the last seven days.</p><div class="grid" style="--c:minmax(170px,1.2fr) minmax(240px,3fr) 70px 90px 110px"><div class="ghead"><span>Program</span><span>File</span><span class="r">Count</span><span class="r">Last seen</span><span></span></div><div id="brow"></div></div>';this.draw()},
    draw(){const al=new Set((S.cfa&&S.cfa.apps||[]).map(x=>x.toLowerCase()));sync($('#brow'),S.blocked.length?S.blocked.map(r=>({k:r.path+'|'+r.file,c:'row',h:`<span class="el" data-tip="${esc(r.path)}">${esc(r.app)}</span><div><span class="el">${esc(base(r.file))}</span><span class="sub el path"><bdi>${esc(dir(r.file))}</bdi></span></div><span class="r num">${r.count}</span><span class="r num soft">${ago(r.last)}</span><span class="r">${al.has(r.path.toLowerCase())?'<span class="tag good">Allowed</span>':`<button class="btn sm" data-allow="${esc(r.path)}">Allow…</button>`}</span>`})):[{k:'none',c:'empty',h:S.tick.cfa===1?'<h2>Nothing blocked</h2>No program has tried to change a protected folder without permission.':'<h2>Folder protection is off</h2>While it is off, Windows does not block anything.'}])}}
};

/* Regel als Satz */
const RULE0=()=>({pause:false,app:'',op:'change',where:'docs',path:'',except:'windows',minutes:0});
S.rule=RULE0();
const folders=()=>{const h=S.info.home||'';return[['docs','Documents',h+'\\Documents'],['desk','Desktop',h+'\\Desktop'],['pics','Pictures',h+'\\Pictures'],['down','Downloads',h+'\\Downloads'],['home','my whole user folder',h]]};
function ruleEditor(){
  const r=S.rule,ap=Object.values(S.apps).filter(a=>a.path).sort((a,b)=>a.name.localeCompare(b.name)),known=ap.some(a=>a.path===r.app);
  const sel=(k,o,c='')=>`<select data-r="${k}" class="${c}" aria-label="${k}">${o.map(([v,n])=>`<option value="${esc(v)}" ${String(r[k])===String(v)?'selected':''}>${esc(n)}</option>`).join('')}</select>`;
  const custom=S.ruleCustom||r.app&&!known;
  $('#pbody').innerHTML=`<div class="quick"><span class="soft">Templates:</span><button class="btn sm" data-tpl="docs">Watch my documents</button><button class="btn sm" data-tpl="del">Report deleted photos</button><button class="btn sm" data-tpl="app">Follow one program</button><button class="btn sm" data-tpl="file">Guard a single file</button></div>
  <div class="sentence">${sel('pause',[[false,'Alert me'],[true,'Pause the program and alert me']],r.pause?'v-block':'')} when<br>${custom?`<input data-r="app" value="${esc(r.app)}" placeholder="C:\\Path\\program.exe" size="30" aria-label="Program path"> <button class="btn sm" data-do="applist">List</button>`:`<select data-r="app" aria-label="Program"><option value="">any program</option>${ap.map(a=>`<option value="${esc(a.path)}" ${a.path===r.app?'selected':''}>${esc(appName(a))}</option>`).join('')}<option value="?">Other program…</option></select>`}
  ${sel('op',Object.entries(OPN))} files<br>in ${sel('where',[...folders(),...(r.app?[['','any folder']]:[]),['own','a specific folder or file']])} ${r.where==='own'?`<input data-r="path" value="${esc(r.path)}" placeholder="D:\\Projects or a file" size="30" aria-label="Path">`:''}<br>
  ${r.app?'':sel('except',[['windows','except Windows itself,'],['trusted','except Windows and programs I trust,'],['none','without exception,']])} ${sel('minutes',[[0,'permanently'],[60,'for one hour'],[480,'for eight hours'],[1440,'for one day']])}.</div>
  <div id="rprev" class="preview"></div><div class="bar"><button class="btn pri" data-do="addrule" id="addrule">Create rule</button><button class="btn" data-do="resetrule">Reset</button></div>`;
  $$('[data-r]',$('#pbody')).forEach(e=>{const h=()=>{let v=e.value;const k=e.dataset.r;if(k==='app'&&v==='?'){S.ruleCustom=true;r.app='';return ruleEditor()}if(k==='pause')v=v==='true';if(k==='minutes')v=+v;r[k]=v;if(k==='app'&&!v&&!r.where)r.where='docs';if(e.tagName==='SELECT')ruleEditor(),$(`[data-r=${k}]`)?.focus();else preview()};e.addEventListener(e.tagName==='SELECT'?'change':'input',h)});preview();
}
function ruleReq(){const r=S.rule,a=Object.values(S.apps).find(x=>x.path&&x.path===r.app),who=a?a.name:r.app?base(r.app):'Any program',f=folders().find(x=>x[0]===r.where),path=r.where==='own'?r.path.trim():f?f[2]:'',wh=f?f[1]:path?base(path.replace(/["\\]+$/,''))||path:'any folder';
  return{pause:r.pause,app:r.app,op:r.op,path,except:r.except,minutes:r.minutes,name:`${who} ${OPN[r.op]} ${wh}`}}
let pvT;function preview(){clearTimeout(pvT);pvT=setTimeout(async()=>{const r=S.rule,v=await run('rule.preview',{rule:ruleReq()}),b=$('#rprev');if(!b||!v||v===true)return;
  const fresh=r.where==='own'&&!r.path;b.classList.toggle('err',!!v.error&&!fresh);$('#addrule').disabled=!!v.error||fresh;if(fresh)return put(b,'Enter a folder or a file. In Explorer, right-click it and choose “Copy as path”.');if(v.error)return put(b,esc(v.error)+'.');
  put(b,`<div>File Watch reports each program at most every ten minutes and counts every hit. Rules only work while File Watch is running.</div>${v.hints.map(h=>`<div class="hint">${esc(h)}</div>`).join('')}`)},150)}
function editRule(o){S.rule={...RULE0(),...o};S.ruleCustom=false;S.ptab='new';S.pshown='';closeDrawer();go('protect')}

/* ---------- Warnungen ---------- */
const SEV=[['Info',''],['Notice',''],['Warning','warn'],['Critical','crit']];
async function loadAlerts(){const r=await run('alerts');if(r&&r!==true){S.alerts=r;if(S.view==='alerts')views.alerts();if(S.view==='live')views.live()}}
open.alerts=()=>{if(!$('#alist'))$('#v-alerts').innerHTML='<h1>Alerts</h1><div class="bar"><span class="seg" id="asev"></span><span class="grow"></span><button class="btn" data-do="readall">Mark all as read</button><button class="btn" data-do="clearalerts">Clear list</button></div><div id="alist"></div>'};
views.alerts=()=>{
  put($('#asev'),[[-1,'All'],[1,'Notice and up'],[2,'Warning and up']].map(([k,n])=>`<button data-sev="${k}" aria-pressed="${S.sev===k}">${n}</button>`).join(''));
  const l=S.alerts.filter(a=>a.sev>=S.sev);
  sync($('#alist'),l.length?l.map(a=>{const p=a.path&&S.apps[a.path];return{k:a.id,c:'alert s'+a.sev,h:`<header><span class="tag ${SEV[a.sev][1]}">${SEV[a.sev][0]}</span><h2 class="${a.read?'read':''}">${esc(a.title)}</h2><time>${clock(a.last)}${a.count>1?`, ${nf(a.count)} times`:''}</time></header><p>${esc(a.text)}</p><p class="soft">${esc(a.advice)}</p><div class="acts">
   ${p&&!p.sys&&a.kind!=='cfa'?(p.paused?`<button class="btn sm" data-pause="${esc(a.path)}" data-on="">Resume program</button>`:p.pids.length?`<button class="btn sm ${a.sev>1?'red':''}" data-pause="${esc(a.path)}" data-on="1">Pause program</button>`:''):''}${a.kind==='cfa'||a.kind==='cfaoff'?'<button class="btn sm" data-ptab="'+(a.kind==='cfa'?'block':'win')+'">Open Protection</button>':''}
   ${p?`<button class="btn sm" data-app="${esc(a.path)}">View program</button>`:''}${a.file&&!/^[A-Z]:$/i.test(a.file)?`<button class="btn sm" data-open="${esc(a.file)}">Show file in Explorer</button>`:''}${p&&a.sev<3&&!p.trusted&&a.kind!=='rule'?`<button class="btn sm" data-trust="${esc(a.path)}">Trust this program</button>`:''}${a.read?'':`<button class="btn sm" data-read="${a.id}">Mark as read</button>`}</div>`}}):[{k:'none',c:'empty',h:'<h2>Nothing unusual</h2>File Watch reports access to passwords, mass changes to your files, new autostart entries and hits of your rules here.'}]);
};

/* ---------- Verlauf ---------- */
open.usage=()=>{if(!$('#ubody'))$('#v-usage').innerHTML='<h1>History</h1><div class="tabs" role="tablist" id="utabs"></div><div id="ubody"></div>';
  put($('#utabs'),[['vol','Data volume'],['log','File log']].map(([k,n])=>`<button role="tab" data-utab="${k}" aria-selected="${S.utab===k}">${n}</button>`).join(''));U[S.utab]()};
const LOGH='<div class="grid" style="--c:112px minmax(140px,1.1fr) minmax(220px,3fr) 170px 82px 82px;margin-top:6px"><div class="ghead"><span>Time</span><span>Program</span><span>File</span><span>Access</span><span class="r">Read</span><span class="r">Written</span></div><div id="lrows"></div></div>';
const U={
  async log(){if(!$('#lq')){$('#ubody').innerHTML=`<div class="bar"><input id="lq" class="field grow" type="search" placeholder="Which file, folder or program are you looking for?"><span class="seg" id="lop"></span><button class="btn" data-do="searchlog">Search</button><button class="btn" data-do="export-log">Save as CSV</button></div><p class="soft" id="linfo"></p>${LOGH}`;
      $('#lq').value=S.log.q;$('#lq').oninput=e=>S.log.q=e.target.value;$('#lq').onkeydown=e=>{if(e.key==='Enter')U.log()}}
    put($('#lop'),[['','All'],['r','Read'],['c','Changed'],['d','Deleted'],['x','Denied']].map(([k,n])=>`<button data-lop="${k}" aria-pressed="${S.log.op===k}">${n}</button>`).join(''));
    const d=await run('log',{q:S.log.q,op:S.log.op});if(!d||d===true||!$('#lrows'))return;
    put($('#linfo'),S.set.journal?`Personal files completely, changes everywhere else. Kept for ${plural(S.set.journalDays,'day','days')}, currently ${bytes(d.size)}.`:'The file log is off. Turn it on in Settings to look up later who used a file.');
    sync($('#lrows'),d.rows.length?[...d.rows.map((r,i)=>({k:i+'|'+r.t+r.a+r.p,c:'row',a:{role:'button',tabindex:0,'data-file':r.p},h:`<span class="num soft">${clockS(r.t)}</span><div class="two">${icon({...appOf(r.a),name:r.n})}<span class="el" data-tip="${esc(r.a)}">${esc(r.n)}</span></div>${fileCell({path:r.p,from:r.f})}<div>${ops(r.o)}</div><span class="r num">${r.r?bytes(r.r):''}</span><span class="r num">${r.w?bytes(r.w):''}</span>`})),...(d.more?[{k:'more',c:'empty',h:'Only the newest 300 entries are shown. Narrow the search, or save as CSV for more.'}]:[])]:[{k:'none',c:'empty',h:S.log.q||S.log.op?'<h2>No matches</h2>Try part of the file name.':'<h2>Still empty</h2>Entries appear here within a minute.'}])},
  async vol(){if(!$('#bars')){$('#ubody').innerHTML='<div class="bar"><span class="seg" id="urange"></span><span class="key"><i></i>Read</span><span class="key"><i class="u"></i>Written</span><span class="grow"></span><button class="btn" data-do="export-usage">Save as CSV</button></div><canvas id="bars"></canvas><div class="usage"><div><h2>Programs</h2><div id="uapps"></div></div><div><h2>Folders</h2><div id="uhosts"></div></div></div>';
  const c=$('#bars');c.onmousemove=e=>{const u=S.udata;if(!u)return;const r=c.getBoundingClientRect(),i=Math.floor((e.clientX-r.left-62)/(r.width-62)*u.buckets.length),b=u.buckets[i];if(b&&i>=0)tip(`${bucket(b.t,u.daily,1)}<br>Read ${bytes(b.dn)}<br>Written ${bytes(b.up)}`,e.clientX,e.clientY);else tip()};c.onmouseleave=()=>tip()}
  put($('#urange'),[[24,'24 hours'],[168,'7 days'],[720,'30 days']].map(([k,n])=>`<button data-range="${k}" aria-pressed="${S.usage===k}">${n}</button>`).join(''));
  const u=await run('usage',{hours:S.usage});if(!u||u===true||!$('#bars'))return;S.udata=u;S.uat=S.t;
  const list=(l,app)=>{const m=Math.max(1,...l.map(x=>x.dn+x.up));return l.slice(0,20).map(x=>`<div class="urow"><span class="el">${esc(app?(S.apps[x.key]?.name||base(x.name)):x.name)}</span><span class="num soft">${bytes(x.dn+x.up)}</span><div class="meter"><i style="width:${(x.dn/m*98).toFixed(1)}%"></i><i class="u" style="width:${(x.up/m*98).toFixed(1)}%"></i></div></div>`).join('')||'<p class="soft">No measurements for this period yet.</p>'};
  put($('#uapps'),list(u.apps,true));put($('#uhosts'),list(u.places));bars()}};
const bucket=(t,d,l)=>{const x=new Date(t*1000);return d?x.toLocaleDateString('en-GB',l?{weekday:'long',day:'numeric',month:'long'}:{day:'numeric',month:'numeric'}):x.getHours()+':00'+(l?' to '+(x.getHours()+1)%24+':00':'')};
function bars(){const u=S.udata,c=$('#bars');if(!u||!c.offsetWidth)return;const[x,W,H]=fit(c),n=u.buckets.length,L=62,top=nice(Math.max(1e6,...u.buckets.map(b=>b.dn+b.up))),k=(H-36)/top,bw=(W-L)/n,base=H-24,w=Math.min(34,bw-3);
  x.font='12px "Segoe UI",sans-serif';x.textBaseline='middle';for(const v of[0,top/2,top]){const y=Math.round(base-v*k)+.5;x.strokeStyle=css(v?'--hair':'--line');x.beginPath();x.moveTo(L,y);x.lineTo(W,y);x.stroke();x.fillStyle=css('--soft');x.textAlign='right';x.fillText(v?axis(v):'0',L-8,y)}
  u.buckets.forEach((b,i)=>{const X=L+i*bw+(bw-w)/2,d=b.dn*k,p=b.up*k;x.fillStyle=css('--dn');if(d>.5)x.fillRect(X,base-d,w,d);x.fillStyle=css('--up');if(p>.5)x.fillRect(X,base-d-p-(d>.5?2:0),w,p);
    const st=Math.ceil(52/bw);if((n-1-i)%st===0){x.fillStyle=css('--soft');x.textAlign='center';x.fillText(i===n-1?(u.daily?'today':'now'):bucket(b.t,u.daily),Math.min(W-16,X+w/2),H-8)}})}
views.usage=()=>{if(S.utab!=='vol')return;if(S.t-(S.uat||0)>=20)U.vol();else bars()};

/* ---------- Einstellungen ---------- */
open.settings=async()=>{
  const s=S.set,i=S.info,st=await run('status')||{};
  const sw=(k,t,d,on=s[k],dis)=>`<label class="set"><b>${t}</b><input type="checkbox" class="switch" data-set="${k}" ${on?'checked':''} ${dis?'disabled':''}><span class="soft">${d}</span></label>`;
  const se=(k,t,d,o)=>`<label class="set"><b>${t}</b><select class="field" data-set="${k}">${o.map(([v,n])=>`<option value="${esc(v)}" ${String(s[k])===String(v)?'selected':''}>${esc(n)}</option>`).join('')}</select><span class="soft">${d}</span></label>`;
  const nu=(k,t,d,min,max,unit)=>`<label class="set"><b>${t}</b><span><input class="field num" type="number" min="${min}" max="${max}" data-set="${k}" value="${s[k]}" style="width:92px"> ${unit}</span><span class="soft">${d}</span></label>`;
  $('#v-settings').innerHTML=`<h1>Settings</h1><h2>General</h2>
  ${se('theme','Appearance','Automatic follows the Windows setting.',[['auto','Automatic'],['hell','Light'],['dunkel','Dark']])}
  ${sw('autostart','Start with Windows','Starts in the notification area at sign-in, without a User Account Control prompt.',st.autostart,!i.admin)}
  ${sw('tray','Keep monitoring when closed','The window disappears, and File Watch stays active next to the clock.')}
  ${sw('quiet','Hide Windows’ own housekeeping in Live','Windows constantly reads and writes its own files. Activity always shows everything.')}
  ${se('listMin','Keep files in Activity for','How long a file stays in the list after the last access.',[[5,'5 minutes'],[10,'10 minutes'],[30,'30 minutes'],[60,'One hour']])}
  <h2>Alerts</h2>
  ${se('notify','Windows notifications','The list always shows every alert.',[['wichtig','Warnings and critical only'],['alles','Everything'],['aus','None']])}
  ${sw('secrets','Report access to passwords and keys','For example when another program reads the passwords saved in your browser.')}
  ${sw('alertNewApp','Report new programs','Reports every program that uses your personal files for the first time.')}
  ${nu('massFiles','Report mass changes from','Existing documents, pictures and media files that one program changes or deletes within one minute. The check for ransomware endings always runs.',20,10000,'files')}
  ${nu('writeGb','Report heavy writing from','Per program within five minutes, and only if it is clearly more than before.',1,10000,'GB')}
  <h2>Data</h2>
  ${sw('journal','Keep a file log','Lets you look up later which program used a file. It contains file names and stays on this PC.')}
  ${se('journalDays','Keep file log for',`Currently ${bytes(st.logSize||0)}.`,[[1,'One day'],[7,'7 days'],[30,'30 days'],[90,'90 days']])}
  ${se('keepDays','Keep data volumes for','Only amounts per program and folder. File Watch sends no data anywhere.',[[7,'7 days'],[31,'31 days'],[90,'90 days'],[365,'One year']])}
  <div class="set"><b>Data folder</b><button class="btn" data-open="">Open</button><span class="soft sel">${esc(i.dataDir)}</span></div>
  <div class="set"><b>Delete history</b><button class="btn red" data-do="wipe">Delete</button><span class="soft">Removes the file log and all measured data volumes. Alerts and rules stay.</span></div>
  <p class="soft" style="margin-top:20px">File Watch ${esc(i.version)}. ${nf(st.events||0)} events since the start, ${nf(st.lost||0)} skipped. Keys: 1 to 8 switch sections, Space pauses the display, Ctrl+F searches.</p>`;
};
function theme(){const t=S.set.theme,d=t==='dunkel'||t!=='hell'&&matchMedia('(prefers-color-scheme:dark)').matches;if(d)document.documentElement.dataset.dark='1';else delete document.documentElement.dataset.dark;if(native())window.fwCall(0,'ui.dark',String(d))}
matchMedia('(prefers-color-scheme:dark)').addEventListener('change',()=>{theme();draw()});

/* ---------- Einzelheiten ---------- */
function closeDrawer(){S.drawer=null;$('#drawer').hidden=true}
async function openDrawer(d){S.drawer=d;$('#drawer')._h=null;await feed();$('#drawer').scrollTop=0}
async function feed(){const d=S.drawer;if(!d)return;
  const r=d.file?await run('file',{path:d.file}):await run('files',{app:d.app,sort:'last',limit:60});if(S.drawer!==d||!r||r===true)return;d.rows=d.file?r:r.rows;d.total=d.file?r.length:r.total;drawer()}
function drawer(){
  const d=S.drawer,b=$('#drawer');if(!d||!d.rows)return;b.hidden=false;let h='';
  if(d.file){const l=d.rows,r=l[0],p=d.file,disk=/^([A-Z]:\\|\\\\)/i.test(p);
    h=`<header><h2>${esc(base(p)||p)}</h2><button class="btn sm" data-do="close">Close</button></header>${r&&l.some(x=>x.bad)?`<span class="tag crit">Contains ${esc(l.find(x=>x.bad).bad)}</span>`:''}
    <dl><dt>Folder</dt><dd>${esc(dir(p)||p)}</dd>${r?`${r.k?`<dt>Type</dt><dd>${esc(r.k)}</dd>`:''}<dt>Belongs to</dt><dd>${esc(ZN[r.z])}</dd>${r.from?`<dt>Before</dt><dd>${esc(r.from)}</dd>`:''}`:''}</dl>
    <h3>${l.length?`Used by ${plural(l.length,'program','programs')}`:'Not used recently'}</h3>${l.length?l.map(x=>{const a=appOf(x.app);return`<div class="row" role="button" tabindex="0" data-app="${esc(x.app)}" style="--c:1fr auto"><div class="two">${icon(a)}<div><span class="el">${esc(a.name)}</span><span>${ops(x.ops,x.busy)}</span></div></div><span class="num soft" style="text-align:right">${ago(x.l)}<br>${x.dn+x.up?bytes(x.dn+x.up):''}</span></div>`}).join(''):'<p class="soft">The file log can show older access.</p>'}
    ${d.users?`<h3>Open right now in</h3>${d.users.length?d.users.map(u=>`<div class="row" style="--c:1fr auto"><span class="el">${esc(u.name)}, PID ${u.pid}</span><button class="btn sm red" data-kill="${u.pid}">End…</button></div>`).join(''):'<p class="soft">No program is holding this file open.</p>'}`:''}
    <div class="acts">${disk?`<button class="btn" data-users="${esc(p)}">Who is locking this file?</button>`:''}<button class="btn" data-logof="${esc(p)}">Search the file log</button>${disk?`<button class="btn" data-watch="${esc(p)}">Watch this file…</button><button class="btn" data-watch="${esc(dir(p))}">Watch this folder…</button><button class="btn" data-open="${esc(p)}">Show file in Explorer</button>`:''}<button class="btn" data-copy="${esc(p)}">Copy path</button></div>`;
  }else{const a=appOf(d.app);
    h=`<header>${icon(a)}<h2>${esc(a.name)}</h2><button class="btn sm" data-do="close">Close</button></header>${sig(a)} ${a.paused?'<span class="tag crit">Paused</span>':''} ${a.trusted?'<span class="tag good">Trusted</span>':''}
    <dl><dt>Publisher</dt><dd>${esc(a.company||'not stated')}</dd><dt>File</dt><dd>${esc(a.path||a.exe)}</dd>${a.svc?`<dt>Services</dt><dd>${esc(a.svc.join(', '))}</dd>`:''}<dt>Processes</dt><dd>${a.pids.join(', ')||'none active'}</dd>${a.first?`<dt>First seen</dt><dd>${clock(a.first)}</dd>`:''}<dt>Read</dt><dd class="num">${bytes(a.dn||0)}, now ${rate(a.rd||0)}</dd><dt>Written</dt><dd class="num">${bytes(a.up||0)}, now ${rate(a.ru||0)}</dd></dl>${spark(a.spark,364,44)}
    <div class="acts">${a.sys||!a.pids.length?'':`<button class="btn ${a.paused?'':'red'}" data-pause="${esc(a.key)}" data-on="${a.paused?'':1}">${a.paused?'Resume program':'Pause program'}</button>`}${a.path?`<button class="btn" data-ruleapp="${esc(a.path)}">Create a rule for this program…</button><button class="btn" data-open="${esc(a.path)}">Show program in Explorer</button>`:''}<button class="btn" data-trust="${esc(a.key)}" data-off="${a.trusted?1:''}">${a.trusted?'Stop trusting':'Trust and stop alerting'}</button>${a.path&&a.pids.length===1&&!a.sys?`<button class="btn red" data-kill="${a.pids[0]}">End process…</button>`:''}</div>
    <h3>${plural(d.total,'file','files')} recently</h3>${d.rows.slice(0,40).map(r=>`<div class="row" role="button" tabindex="0" data-file="${esc(r.path)}" style="--c:1fr auto">${fileCell(r)}<span style="text-align:right">${ops(r.ops,r.busy)}</span></div>`).join('')}${d.total>40?`<p style="margin-top:10px"><button class="btn" data-more="${esc(d.app)}">Show all</button></p>`:''}`}
  if(b._h!==h){const y=b.scrollTop;b.innerHTML=h;b._h=h;b.scrollTop=y}
}

/* ---------- Hinweise ---------- */
function toast(t,c='',act){const e=document.createElement('div');e.className='toast '+c;e.innerHTML=`<span>${esc(t)}</span>${act?`<button>${esc(act[0])}</button>`:''}`;if(act)$('button',e).onclick=()=>{e.remove();act[1]()};$('#toasts').append(e);setTimeout(()=>e.remove(),c==='err'?9000:6500)}
function tip(h,x,y){const t=$('#tip');if(!h){t.hidden=true;return}t.innerHTML=h;t.hidden=false;const r=t.getBoundingClientRect();t.style.left=Math.min(innerWidth-r.width-8,x+14)+'px';t.style.top=Math.min(innerHeight-r.height-8,y+16)+'px'}
function ask(title,text,ok,cls='pri'){return new Promise(res=>{const d=$('#dialog');d.innerHTML=`<h2>${esc(title)}</h2><p>${esc(text)}</p><div class="acts"><button class="btn" value="">Cancel</button><button class="btn ${cls}" value="1">${esc(ok)}</button></div>`;d.onclose=()=>res(d.returnValue==='1');d.returnValue='';$$('button',d).forEach(b=>b.onclick=()=>d.close(b.value));d.showModal()})}

/* ---------- Aktionen ---------- */
async function pauseApp(k,on){const a=appOf(k);
  if(on&&!await ask(`Pause ${a.name}?`,'The program freezes immediately and can no longer read or write. Unsaved work is kept. It stays frozen until you resume or end it, even if you close File Watch.','Pause program','red'))return;
  if(await run('app.pause',{key:k,on})!==null){a.paused=on;toast(on?`${a.name} is paused.`:`${a.name} is running again.`,'',on?['Resume',()=>pauseApp(k,false)]:null);banner();draw()}}
async function protect(on){
  if(on?!await ask('Turn on folder protection?','Windows Defender will then only let trusted programs change Documents, Pictures, Videos, Music and the folders you add. Some games and small tools may no longer be able to save there until you allow them. File Watch shows what was blocked.','Turn on'):!await ask('Turn off folder protection?','Every program will be able to change your protected folders again, including ransomware.','Turn off','red'))return false;
  toast('Windows Defender is applying the change.');
  if(await run('cfa.set',{what:'mode',on},on?'Folder protection is on.':'Folder protection is off.')===null){loadCfa();return false}
  S.tick.cfa=on?1:0;nav();loadCfa();return true}
async function cfaSet(what,on,path,msg){if(await run('cfa.set',{what,on,path},msg)!==null){await loadCfa();return true}return false}
const saved=f=>f&&toast('Saved: '+f,'',['Show',()=>run('open',{path:f})]);
const DO={pause(){S.paused=!S.paused;banner();draw()},hidewarn(){S.hideWarn=true;banner()},close:closeDrawer,
  idle(){S.files.idle=!S.files.idle;loadFiles()},nofilter(){S.files.place=S.files.app='';loadFiles()},searchlog(){U.log()},cfareload(){S.cfa=null;S.pshown='';views.protect();loadCfa(true)},
  async 'export-files'(){saved(await run('export',{...S.files,kind:'files'}))},async 'export-usage'(){saved(await run('export',{kind:'usage',hours:S.usage}))},async 'export-log'(){saved(await run('export',{kind:'log',q:S.log.q,op:S.log.op}))},
  applist(){S.ruleCustom=false;S.rule.app='';ruleEditor()},resetrule(){S.rule=RULE0();S.ruleCustom=false;ruleEditor()},
  async addrule(){const id=await run('rule.add',{rule:ruleReq()});if(id!==null){toast('Rule created.','',['Undo',()=>run('rule.delete',{id},'Rule removed.')]);S.rule=RULE0();S.ptab='rules';views.protect();loadRules()}},
  readall(){run('alerts.read',{})},async clearalerts(){if(await ask('Clear the list?','All alerts will be deleted. Rules and history stay.','Clear','red'))run('alerts.clear')},
  async wipe(){if(await ask('Delete history?','The file log and all measured data volumes will be deleted. This cannot be undone.','Delete','red'))if(await run('wipe',{},'History deleted.')!==null)open.settings()}};
document.addEventListener('click',async e=>{
  const t=e.target.closest('button,[role=button],[data-do]');if(!t||t.closest('dialog')||t.closest('.toast'))return;const d=t.dataset;
  if(d.do==='cfa')return;
  if(t.id==='lock')return protect(S.tick.cfa!==1);
  if(d.do)return DO[d.do]&&DO[d.do]();
  if(d.go)return go(d.go);
  if('pause'in d)return pauseApp(d.pause,!!d.on);
  if(d.cfaadd){const i=$('#add'+d.cfaadd),v=i.value.trim();if(!v)return i.focus();t.disabled=true;const ok=await cfaSet(d.cfaadd,true,v,d.cfaadd==='app'?'Program allowed.':'Folder protected.');t.disabled=false;if(ok){i.value='';i.blur();P.win.draw()}return}
  if(d.cfadel){const w=d.cfadel;t.disabled=true;await cfaSet(w,false,d.arg,w==='app'?'Program removed.':'Folder removed.');t.disabled=false;return}
  if(d.allow){if(await ask('Allow this program?',`${d.allow} will be able to change all files in protected folders. Only allow programs you know.`,'Allow'))cfaSet('app',true,d.allow,'Program allowed.');return}
  if(d.users){const x=S.drawer,u=await run('file.users',{path:d.users});if(u&&u!==true&&S.drawer===x){x.users=u;drawer()}return}
  if(d.logof){S.log={q:d.logof,op:''};S.utab='log';closeDrawer();$('#v-usage').innerHTML='';return go('usage')}
  if(d.watch)return editRule({where:'own',path:d.watch,op:'any'});
  if(d.ruleapp)return editRule({app:d.ruleapp,where:'docs',op:'any'});
  if(d.kill){if(await ask('End process?','Unsaved work in this program will be lost.','End process','red')){await run('proc.kill',{pid:+d.kill},'Process ended.');if(S.drawer)delete S.drawer.users}return}
  if('trust'in d){await run('app.trust',{key:d.trust,on:!d.off},d.off?'File Watch will alert you about this program again.':'Only critical alerts and your own rules will be shown for this program.');return}
  if(d.copy){navigator.clipboard?.writeText(d.copy).then(()=>toast('Copied.'),()=>copyOld(d.copy))||copyOld(d.copy);return}
  if('open'in d)return run('open',{path:d.open});
  if(d.del){const r=S.rules.find(x=>x.id===+d.del);if(await ask('Delete rule?',r?r.name:'','Delete','red')){await run('rule.delete',{id:+d.del},'Rule deleted.');loadRules()}return}
  if(d.tab){S.ptab=d.tab;views.protect();if(d.tab!=='new'&&d.tab!=='rules')loadCfa();return}
  if(d.ptab){S.ptab=d.ptab;return go('protect')}
  if(d.utab){S.utab=d.utab;$('#ubody').innerHTML='';return open.usage()}
  if('lop'in d){S.log.op=d.lop;return U.log()}
  if(d.tpl){S.rule={...RULE0(),...{docs:{},del:{op:'delete',where:'pics',except:'none'},app:{op:'any',app:S.rule.app||(Object.values(S.apps).find(a=>a.path&&!a.sys)||{}).path||'',where:''},file:{op:'any',where:'own'}}[d.tpl]};if(!S.rule.app&&!S.rule.where)S.rule.where='docs';S.ruleCustom=false;return ruleEditor()}
  if(d.read)return run('alerts.read',{id:+d.read});
  if(d.sev){S.sev=+d.sev;return views.alerts()}
  if(d.range){S.usage=+d.range;return U.vol()}
  if(d.size){S.size=d.size;return drawMap()}
  if('scope'in d){S.files.scope=d.scope;return loadFiles()}
  if(d.sort){S.files.sort=S.files.sort===d.sort?'last':d.sort;return loadFiles()}
  if(d.more){const g=S.drawer?'app':S.files.group;return g==='kind'?showFiles({text:d.more,scope:S.files.scope}):showFiles({[g]:d.more,scope:S.drawer?'':S.files.scope})}
  if('tile'in d){S.place=d.tile;return drawMap()}
  if(d.place)return d.place[0]==='\n'?showFiles({group:'place',scope:{personal:'personal',ext:'personal',system:'system',apps:'apps'}[d.place.slice(1)]}):showFiles({place:d.place,group:'app'});
  if(d.app)return openDrawer({app:d.app});
  if(d.file)return openDrawer({file:d.file});
});
function copyOld(t){const a=document.createElement('textarea');a.value=t;document.body.append(a);a.select();const ok=document.execCommand('copy');a.remove();toast(ok?'Copied.':'Copying is not possible.',ok?'':'err')}
document.addEventListener('change',async e=>{const t=e.target,d=t.dataset;
  if(d.rule){const r=await run('rule.toggle',{id:+d.rule,on:t.checked},t.checked?'Rule turned on.':'Rule turned off.');if(r===null)t.checked=!t.checked;return loadRules()}
  if(d.do==='cfa'){if(!await protect(t.checked))t.checked=!t.checked;return}
  if(d.set){const k=d.set,v=t.type==='checkbox'?t.checked:['theme','notify'].includes(k)?t.value:+t.value;
    if(k==='autostart'){if(await run('autostart',{on:v},v?'File Watch will start with Windows.':'Autostart removed.')===null)t.checked=!v;return}
    const r=await run('settings',{settings:{[k]:v}});if(r&&r!==true){S.set=r;theme();if(t.type==='number')t.value=r[k]}else if(t.type==='checkbox')t.checked=!v}});
document.addEventListener('keydown',e=>{const f=/INPUT|SELECT|TEXTAREA/.test(e.target.tagName);
  if(e.key==='Escape')return closeDrawer();
  if((e.ctrlKey||e.metaKey)&&e.key==='f'){e.preventDefault();const q=$('#v-'+S.view+' input[type=search]');if(q)q.focus();else{go('files');$('#cq').focus()}return}
  if((e.key==='Enter'||e.key===' ')&&e.target.getAttribute('role')==='button'){e.preventDefault();return e.target.click()}
  if(f||e.ctrlKey||e.altKey||$('#dialog').open)return;
  if(e.key>='1'&&e.key<='8')return go(NAV[e.key-1][0]);
  if(e.key===' '&&e.target.tagName!=='BUTTON'){e.preventDefault();DO.pause()}});
document.addEventListener('mouseover',e=>{const t=e.target.closest('[data-tip]');if(t&&t.dataset.tip)tip(esc(t.dataset.tip),e.clientX,e.clientY);else if(!e.target.closest('canvas'))tip()});

/* ---------- Takt ---------- */
function draw(){if(views[S.view])views[S.view]();if(S.drawer)feed()}
let aRev=-1,rRev=-1,cMode;
window.__tick=t=>{
  S.series.push([t.dn,t.up]);if(S.series.length>600)S.series.shift();
  const alCh=t.alertRev!==aRev,ruCh=t.ruleRev!==rRev,cCh=t.cfa!==cMode;aRev=t.alertRev;rRev=t.ruleRev;cMode=t.cfa;S.t=t.t;
  const l=t.links,a=t.apps;delete t.links;delete t.apps;S.tick=t;if(t.lost)S.lostAt=t.t;
  if(!S.paused||!Object.keys(S.apps).length){S.links=l;S.apps=Object.fromEntries(a.map(x=>[x.key,x]))}
  nav();banner();loadIcons();
  if(alCh)loadAlerts();if(ruCh)loadRules();if(cCh&&S.view==='protect')loadCfa();
  if(S.view==='protect'&&S.ptab==='rules'&&t.t%5===0)loadRules();
  if(!S.paused&&!(S.view==='protect'&&S.ptab==='new'))draw();
};
window.addEventListener('resize',()=>{if(S.view==='live')chart();if(S.view==='usage'&&S.utab==='vol')bars()});
(async()=>{
  const i=await run('init')||{};S.info=i===true?{}:i;S.set=S.info.settings||{};S.series=S.info.series||[];theme();go('live');
  if(!native()){const p=async()=>{try{const r=await fetch('/tick');const t=await r.json();if(t.t!==S.t)window.__tick(t)}catch{}};setInterval(p,1000);p()}
})();
