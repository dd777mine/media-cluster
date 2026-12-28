'use strict';
/* Общее: помощники, связь, данные */
const $=(q,r=document)=>r.querySelector(q),$$=(q,r=document)=>[...r.querySelectorAll(q)];
const esc=s=>String(s??'').replace(/[&<>"]/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]));
const ic=(n,c='')=>`<svg class="i ${c}" aria-hidden="true"><use href="#${n}"/></svg>`;
const nf=(v,d=0)=>v==null||!isFinite(v)?'—':v.toLocaleString('ru-RU',{minimumFractionDigits:d,maximumFractionDigits:d});
const size=b=>{if(b==null||b<0)return'—';const m=b/1048576;return m>=1048576?nf(m/1048576,1)+' ТБ':m>=1024?nf(m/1024,m>=102400?0:1)+' ГБ':m<1&&b?nf(Math.max(1,b/1024))+' КБ':nf(m,m<10?1:0)+' МБ'};
const tm=s=>{if(s==null||!isFinite(s))return'—';s=Math.round(s);const h=s/3600|0,m=(s%3600)/60|0,x=s%60,p=n=>String(n).padStart(2,'0');return h?`${h}:${p(m)}:${p(x)}`:`${m}:${p(x)}`};
const pl=(n,a,b,c)=>{const d=n%10,h=n%100;return nf(n)+' '+(d==1&&h!=11?a:d>1&&d<5&&(h<11||h>14)?b:c)};
const files=n=>pl(n,'файл','файла','файлов');
const ago=s=>s<90?'меньше минуты':s<5400?Math.round(s/60)+' мин':s<172800?Math.round(s/3600)+' ч':Math.round(s/86400)+' дн.';
const mob=()=>innerWidth<=760;
const cut=p=>{const i=Math.max(p.lastIndexOf('\\'),p.lastIndexOf('/'));return[p.slice(0,i)||p,p.slice(i+1)]};

async function post(url,body={}){
 let r;try{r=await fetch(url,{method:'POST',headers:{'X-Mc':'1'},body:JSON.stringify(body)})}catch{const e=new Error('Программа не отвечает');e.net=1;throw e}
 let v=null;try{v=await r.json()}catch{}
 if(!r.ok){const e=new Error(v?.error||'Не получилось');e.status=r.status;throw e}
 return v}
const web=(n,b)=>post('/web/'+n,b),loc=(n,b)=>post('/local/'+n,b);
/* ask: действие по кнопке. Ошибку показываем, а не глотаем */
async function ask(p,ok){try{const v=await p;if(ok)toast(typeof ok=='function'?ok(v):ok);kick();return v}catch(e){toast(e.message);return undefined}}

/* L — сведения этого ПК, null в обычном браузере */
let L=null;
const D={me:{},device:'',devs:[],all:{},rev:0,off:0,ready:0,skew:0};
const J=new Map;
const dev=id=>D.devs.find(d=>d.id==id),dname=id=>dev(id)?.name||'другой ПК';
const short=c=>c.replace(/^(NVIDIA GeForce|NVIDIA|AMD Radeon|AMD) /,'').replace(/ #\w+$/,'');
const boss=()=>D.me.owner||D.me.control;
const now=()=>Date.now()+D.skew;

const ST={hold:['Ждёт старта','hold','wait'],queue:['В очереди','wait','wait'],send:['Передаётся','work','work'],enc:['Кодируется','work','work'],pause:['Пауза','pause','warn'],check:['Проверяется','work','work'],back:['Возвращается','work','work'],
ok:['Готово','ok','ok'],okm:['Готово (проверь метаданные)','warn','warn'],orig:['Оригинал','same','ok'],stop:['Остановлено','stop','wait'],err:['Ошибка','err','err'],broken:['Битый исходник','err','err']};
const RUN=['send','enc','pause','check','back'],DONE=['ok','okm','orig'],BAD=['err','broken','okm'];
const FL={all:['Все',()=>1],run:['В работе',j=>RUN.includes(j.st)],wait:['Ждут',j=>['hold','queue','stop'].includes(j.st)],done:['Готово',j=>DONE.includes(j.st)],bad:['Внимание',j=>BAD.includes(j.st)]};
const STAGE={'скачивание':'send','проверка':'check','отправка':'back'};

function frozen(j){const d=dev(j.lease.device);return D.all.pause||d?.state.pause||d?.state.cards?.[j.lease.card]=='pause'}
/* view: задача hub → строка таблицы */
function view(j){
 const[dir,n]=cut(j.path),p=j.progress||{},i=j.result?.info||{},v={id:j.id,seq:j.seq,raw:j,n,dir,g:j.source+'|'+dir,src:j.source,in:j.size,pr:j.prio||0,why:'',pct:0,out:null,avg:null,max:null,spd:null,eta:null,el:null,now:null};
 const by=j.by||j.lease;if(by){v.dev=by.device;v.card=by.card}
 switch(j.status){
 case'hold':v.st='hold';break;
 case'queued':v.st=j.want?'send':'queue';if(j.error)v.why='повтор: '+j.error;break;
 case'stopped':v.st='stop';break;
 case'failed':v.st=/^битый/.test(j.error||'')?'broken':'err';v.why=(j.error||'').replace(/^битый исходник: /,'');break;
 case'deliver':v.st='back';v.pct=100;if(!dev(j.source)?.online)v.why='ждёт ПК «'+dname(j.source)+'»';break;
 case'done':v.pct=100;v.st=i.kept?'orig':i.note&&!j.seen?'okm':'ok';if(i.kept)v.why=i.note.replace('оставлен оригинал: ','');break;
 case'leased':v.st=frozen(j)?'pause':STAGE[p.stage]||'enc';v.pct=p.pct||0;v.avg=p.fps;v.now=p.now||p.fps;v.spd=p.speed;v.eta=p.eta;v.got=p.bytes;v.el=j.lease.at?(now()-Date.parse(j.lease.at))/1000:null}
 if(j.result){v.out=j.kind=='subs'?null:j.result.size;v.avg=i.fps;v.max=i.max;v.spd=i.speed;v.info=i;v.dur=i.in?.dur;if(j.by?.at&&j.finished)v.el=(Date.parse(j.finished)-Date.parse(j.by.at))/1000}
 return v}

/* ---------- обновление данных ---------- */
let kicked=null,beating=0;
const kick=()=>{clearTimeout(kicked);kicked=setTimeout(beat,30)};
async function beat(){
 if(beating){beating=2;return}beating=1;clearTimeout(kicked);
 const ch=[];let shape=0;
 try{
  for(;;){
   const r=await web('pulse',{since:D.rev});
   if(r.full&&D.rev){J.clear();shape=1}
   D.rev=r.rev;D.me=r.me;D.device=r.device;D.all=r.all;D.devs=r.devices;D.rel=r.release;D.asks=r.asks||[];D.skew=Date.parse(r.now)-Date.now();
   for(const id of r.removed||[])if(J.delete(id)){S.sel.delete(id);shape=1}
   for(const x of r.jobs||[]){const o=J.get(x.id),v=view(x);if(!o||o.st!=v.st||o.pr!=v.pr||o.raw.params!=v.raw.params&&0)shape=1;J.set(x.id,v);ch.push(v)}
   if(!r.more)break}
  /* пауза карты меняет вид задачи, хотя сама задача не менялась */
  for(const j of J.values())if(j.raw.status=='leased'){const v=view(j.raw);if(v.st!=j.st)shape=1;J.set(j.id,v);if(!ch.some(c=>c.id==j.id))ch.push(v)}
  if(D.off||!D.ready)shape=1;D.off=0;D.at=Date.now();
  if(!D.ready){D.ready=1;go(S.scr);if(L?.open?.length){dlgAdd(L.open);L.open=null}}
 }catch(e){
  if(e.status==401&&!L)return lost(e.message);
  if(!D.off){D.off=1;D.since=D.at;shape=1}
  if(!D.ready&&!$('#main').innerHTML)$('#main').innerHTML='<div class=none>Нет связи с сервером. Пробую ещё…</div>'}
 finally{const again=beating==2;beating=0;kicked=setTimeout(beat,again?30:document.hidden?5000:1000)}
 if(D.ready)redraw(ch,shape)}

function redraw(ch,shape){
 nav();
 if(S.scr=='queue'){
  if(!!J.size!=!!$('#scroll'))return screens.queue();
  if(!J.size){const s=D.devs.map(d=>d.name+d.online+(d.live?.cards||[]).map(c=>c.name)).join();if(D.sig!=s){D.sig=s;screens.queue()}return}
  if((shape||S.dirty)&&!$('#menu').hidden)S.dirty=1;
  else if(shape||S.dirty){S.dirty=0;build();paint();paintBar();paintFilters();side()}else ch.forEach(patch);
  paintActive();paintFoot()}
 else if($('#menu').hidden&&!$('#dlg').open&&(S.scr=='dev'&&!S.acc||S.scr=='att'&&shape)&&!/INPUT|SELECT/.test(document.activeElement?.tagName))screens[S.scr]()}

/* ---------- экраны ---------- */
const S={scr:'queue',f:'all',grp:'folder',sort:null,desc:0,q:'',sel:new Set,cur:-1,anc:-1,col:new Set,open:new Set,panel:1,acc:0};
const screens={};
const bads=()=>{let n=0;for(const j of J.values())if(BAD.includes(j.st))n++;return n};
function nav(){
 const n=bads(),h=[['queue','Очередь'],...(L?[['folders','Папки']]:[]),['dev','Устройства'],['att','Внимание']].map(x=>`<button data-go=${x[0]}${S.scr==x[0]?' aria-current=page':''}>${x[1]}${x[0]=='att'&&n?` <span class=bad>${n>99?'99+':n}</span>`:''}</button>`).join('');
 const e=$('#nav');if(e.dataset.h!=h){e.dataset.h=h;e.innerHTML=h}
 const k=D.off?`<span class=t-warn>${ic('warn')}</span><span>Нет связи</span>`:`<span class=t-ok>${ic('ok')}</span><span>Связь есть</span>`;if($('#hub').dataset.h!=k){$('#hub').dataset.h=k;$('#hub').innerHTML=k}
 const b=!D.off&&D.asks?.length?askLine():D.off?`${ic('warn')}<b>Нет связи с сервером.</b> <span>Этот ПК доделает текущий файл и сдаст его сам. Данные на ${new Date(D.since||Date.now()).toLocaleTimeString('ru-RU',{hour:'2-digit',minute:'2-digit'})}.</span>`:L&&L.agent===false&&performance.now()>15000?`${ic('warn')}<span>Этот ПК не считает: рабочая часть программы не запущена.</span><button class=b data-a=wake>Запустить</button>`:'';
 if($('#banner').dataset.h!=b){$('#banner').dataset.h=b;$('#banner').innerHTML=b}}
function go(s){S.scr=s;if(!mob())S.mside=0;$('#menu').hidden=true;screens[s]();nav()}
function lost(m){clearTimeout(kicked);beating=1;$('#nav').innerHTML='';$('#main').innerHTML=`<div class=page style="display:flex"><div class=big><h1>Этот браузер не подключён</h1><p>${esc(m)}.</p><p class=mut>Попроси у владельца ссылку: «Устройства», «Доступ», «Пригласить». Открой её здесь.</p></div></div>`}

function toast(t){const e=$('#toast');e.innerHTML=`<span>${esc(t)}</span>`;e.hidden=false;clearTimeout(toast.t);toast.t=setTimeout(()=>e.hidden=true,4500)}
function menu(e,items){
 const m=$('#menu');m.innerHTML=items.map((x,i)=>!x?'<hr>':typeof x=='string'?`<p>${esc(x)}</p>`:`<button role=menuitem data-m=${i}${x[3]===false?' disabled':''}>${esc(x[0])}${x[2]&&!(mob()&&/Ctrl|Enter|Del|Проб/.test(x[2]))?`<span>${esc(x[2])}</span>`:''}</button>`).join('');
 m.hidden=false;m.onclick=ev=>{const b=ev.target.closest('[data-m]');if(!b)return;m.hidden=true;items[b.dataset.m][1](ev);if(m.hidden&&!$('#dlg').open)$('#scroll')?.focus({preventScroll:true})};
 let x,y;const t=e?.target?.closest?.('button');
 if(e?.type!='contextmenu'&&t?.isConnected){const r=t.getBoundingClientRect();x=r.left;y=r.bottom+3}else{x=e?.clientX||menu.x||60;y=e?.clientY||menu.y||120}
 menu.x=x;menu.y=y;m.style.left=Math.max(6,Math.min(x,innerWidth-m.offsetWidth-6))+'px';m.style.top=Math.max(6,Math.min(y,innerHeight-m.offsetHeight-6))+'px';
 $('button:not(:disabled)',m)?.focus({preventScroll:true})}
function dlg(t,b,f='<button class="b p" data-close>Закрыть</button>'){const d=$('#dlg');d.innerHTML=`<div class=dh><h2 class=sp id=dlgt>${esc(t)}</h2><button class="b q ic" data-close aria-label="Закрыть">${ic('x')}</button></div><div class=db>${b}</div><div class=df><div class="sp hidem"></div>${f}</div>`;if(!d.open)d.showModal()}
/* в обычном браузере по HTTP буфер обмена доступен только так */
function copy(t,msg='Скопировано'){const a=document.createElement('textarea');a.value=t;(($('#dlg').open&&$('#dlg'))||document.body).append(a);a.select();const ok=document.execCommand('copy');a.remove();toast(ok?msg:'Не скопировалось')}
