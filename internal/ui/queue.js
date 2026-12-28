'use strict';
/* Экран «Очередь»: таблица рисует только видимые строки */
let V=[];
/* имя ПК нужно, только когда считают несколько */
const place=j=>(D.devs.filter(d=>d.live?.cards.length).length>1?dname(j.dev)+' · ':'')+short(j.card||'');
const COLS=[
['n','Файл','minmax(230px,1fr)',1,j=>esc(j.n),j=>j.n],
['g','Папка','170px',0,j=>esc(j.dir.split(/[\\/]/).slice(-2).join('\\')),j=>j.dir],
['dev','ПК · карта','162px',1,j=>j.dev?`<span title="${esc(dname(j.dev)+' · '+j.card)}">${esc(place(j))}</span>`:'<span class=mut>—</span>',j=>j.dev?dname(j.dev)+j.card:''],
['st','Статус','178px',1,j=>stat(j),j=>ST[j.st][0]],
['pct','Прогресс','92px',1,j=>j.pct>0&&RUN.includes(j.st)?`<div class=pcell><div class=pb><i style="width:${j.pct}%"></i></div><span>${Math.floor(j.pct)}%</span></div>`:'',j=>j.pct],
['avg','Ср. FPS','58px',1,j=>nf(j.avg||null),j=>j.avg,1],['max','Макс. FPS','68px',0,j=>nf(j.max||null),j=>j.max,1],
['spd','Скорость','64px',1,j=>j.spd?nf(j.spd,1)+'×':'—',j=>j.spd,1],
['in','До','66px',1,j=>size(j.in),j=>j.in,1],['out','После','66px',1,j=>size(j.out),j=>j.out,1],
['br','Битрейт','76px',0,j=>j.out&&j.dur?nf(j.out*8/j.dur/1e6,1)+' Мбит':'—',j=>j.out&&j.dur?j.out/j.dur:null,1],
['pc','% от исх.','62px',1,j=>j.out?nf(j.out/j.in*100)+'%':'—',j=>j.out?j.out/j.in:null,1],
['eta','ETA','54px',1,j=>j.eta?tm(j.eta):'—',j=>j.eta,1],['el','Время','58px',1,j=>tm(j.el),j=>j.el,1],
['res','Кадр, кодек','128px',0,j=>j.info?.in?esc(j.info.in.w+'×'+j.info.in.h+' '+j.info.in.codec):'—',j=>j.info?.in?.w],['dur','Длина','62px',0,j=>tm(j.dur),j=>j.dur,1]];
const colOn=new Set(JSON.parse(localStorage.cols||'null')||COLS.filter(c=>c[3]).map(c=>c[0]));
function stat(j){const s=ST[j.st];return `<span class="t-${s[2]}">${ic(s[1])}</span> <span${s[2]=='wait'?' class=mut':''}>${esc(s[0]+(j.why?' · '+j.why:''))}</span>`}
const RK=j=>RUN.includes(j.st)?0:BAD.includes(j.st)?1:DONE.includes(j.st)?3:2;
function build(){
 const f=FL[S.f][1],q=S.q.toLowerCase(),A=[];
 for(const j of J.values())if(f(j)&&(!q||j.n.toLowerCase().includes(q)||j.dir.toLowerCase().includes(q)))A.push(j);
 const c=S.sort&&COLS.find(x=>x[0]==S.sort),cmp=c?(a,b)=>{const x=c[5](a),y=c[5](b);if(x==null||x==='')return y==null||y===''?0:1;if(y==null||y==='')return-1;return(x<y?-1:x>y?1:0)*(S.desc?-1:1)}:(a,b)=>RK(a)-RK(b)||(RK(a)==2?b.pr-a.pr:0)||a.seq-b.seq;
 V=[];
 if(S.grp=='none'){V=A.sort(cmp);return}
 const m=new Map;for(const j of A){if(!m.has(j.g))m.set(j.g,[]);m.get(j.g).push(j)}
 for(const[g,a]of m){
  /* полностью готовые группы свёрнуты, пока их не открыли руками */
  const o=S.f!='all'||q||S.open.has(g)||!S.col.has(g)&&(m.size==1||a.some(j=>!DONE.includes(j.st)));
  V.push({grp:g,a,o});if(o){a.sort(cmp);for(const j of a)V.push(j)}}
}
const rh=()=>mob()?50:26;
const cw=c=>parseInt(c[2].replace('minmax(',''))+10;
const act=()=>{let l=COLS.filter(c=>colOn.has(c[0]));if(S.f=='bad'&&!mob())l=l.filter(c=>['n','st','dev','in'].includes(c[0])).map(c=>c[0]=='st'?['st','Статус','minmax(300px,1fr)',...c.slice(3)]:c);if(mob()||!$('#side aside'))return l;const w=$('#scroll').clientWidth-10;for(const k of['max','br','dur','res','el','avg','spd','eta','pc','dev']){if(l.reduce((s,c)=>s+cw(c),10)<=w)break;l=l.filter(c=>c[0]!=k)}return l};
let AC=[],GT='';
const cols=()=>{AC=act();GT=AC.map(c=>c[2]).join(' ')+' 0px'};
function rowIn(j){return AC.map(c=>`<div class="c-${c[0]}${c[6]?' r':''}"${c[0]=='n'||c[0]=='st'?` title="${esc(c[0]=='n'?j.raw.path:ST[j.st][0]+(j.why?': '+j.why:''))}"`:''}>${c[4](j)}</div>`).join('')+`<div class="c-m onlym">${RUN.includes(j.st)?Math.floor(j.pct)+'%'+(j.eta?' · '+tm(j.eta):''):j.out?size(j.in)+' → '+size(j.out):size(j.in)}</div><button class=more data-more tabindex=-1 aria-label="Действия">${ic('dots')}</button>`}
function rowH(v,i){
 if(v.grp!=null){const a=v.a;let d=0,x=0,y=0;for(const j of a)if(DONE.includes(j.st)){d++;if(j.raw.kind!='subs'){x+=j.in;y+=j.out||0}}
  return `<div class="grp${S.cur==i?' cur':''}" id="r${i}" data-g data-i="${i}" role=row aria-expanded="${!!v.o}">${ic(v.o?'dn':'rt')}<span class=el title="${esc(a[0].dir)}">${esc(mob()?a[0].dir.split(/[\\/]/).slice(-2).join('\\'):a[0].dir)}</span><span class="mut g2">${esc(dname(a[0].src))}</span><span class=mut>${nf(d)} из ${nf(a.length)}</span><div class="pb ok"><i style="width:${d/a.length*100}%"></i></div><span class="mut g2">${x?size(x)+' → '+size(y):''}</span></div>`}
 return `<div class="row${S.sel.has(v.id)?' sel':''}${S.cur==i?' cur':''}" id="r${i}" data-id="${v.id}" data-i="${i}" role=row aria-selected="${S.sel.has(v.id)}" style="grid-template-columns:${GT}">${rowIn(v)}</div>`}
function paint(){
 const s=$('#scroll');if(!s)return;const h=rh(),hh=mob()?0:27,n=V.length;
 $('#vh').style.height=n*h+'px';
 const a=Math.max(0,Math.floor((s.scrollTop-hh)/h)-6),b=Math.min(n,Math.ceil((s.scrollTop+s.clientHeight)/h)+6);
 const w=$('#vwin');w.style.top=hh+a*h+'px';let o='';for(let i=a;i<b;i++)o+=rowH(V[i],i);
 w.innerHTML=o||'<div class=none>Ничего не найдено. <button class=b data-a=clr>Сбросить фильтр</button></div>';
 s.setAttribute('aria-rowcount',n);s.setAttribute('aria-activedescendant',S.cur>=0?'r'+S.cur:'')}
function patch(j){const e=$(`#vwin [data-id="${j.id}"]`);if(e){e.innerHTML=rowIn(j);const i=+e.dataset.i;if(V[i]?.id==j.id)V[i]=j}if(S.sel.size==1&&S.sel.has(j.id)){const p=$('#pst');if(p)p.innerHTML=stat(j)}}
function head(){
 cols();const e=$('#hd');if(!e)return;e.style.gridTemplateColumns=GT;
 e.innerHTML=AC.map(c=>`<button class="${c[6]?'r':''}" data-sort="${c[0]}"${S.sort==c[0]?` aria-sort="${S.desc?'descending':'ascending'}"`:''}>${c[1]}${S.sort==c[0]?ic(S.desc?'dn':'up'):''}</button>`).join('');
 $('#inner').style.minWidth=mob()?0:AC.reduce((s,c)=>s+cw(c),10)+'px'}
const SEL=()=>[...S.sel].map(i=>J.get(i)).filter(Boolean);

screens.queue=()=>{
 const m=$('#main');
 if(!J.size){m.innerHTML=`<div class=page style="display:flex"><div class=empty><h1 style="font-size:20px">Очередь пуста</h1>
  ${L?`<div class=drop><h2>${L.native?'Перетащи сюда видео или папку':'Добавь видео или папку'}</h2><div class=acts><button class="b p" data-a=pickf>${ic('plus')}Файлы…</button><button class=b data-a=pickd>Папка…</button><button class=b data-go=folders>Сканер папок</button></div><p class=mut style="margin:14px 0 0">Оригиналы не меняются и не двигаются. Сжатая копия появится рядом, в папке compressed.</p></div>`:'<p class=mut>Видео добавляют с ПК, на котором оно лежит. Здесь появится ход работы.</p>'}
  <h3>Кто считает</h3><ul class=chk>${D.devs.filter(d=>d.live).flatMap(d=>d.live.cards.map(c=>`<li><span class=${d.online?'t-ok':'t-wait'}>${ic(d.online?'ok':'hold')}</span>${esc(short(c.name))}<span>${esc(d.name)}${d.online?'':', нет связи'}</span></li>`)).join('')||'<li class=mut>Пока ни одной видеокарты. Первая проверка занимает несколько секунд.</li>'}</ul></div></div>`;return}
 m.innerHTML=`<div class="bar wrapm" id=cmd></div><div id=active></div><div class="bar s" id=flt></div>
 <div class=work><div id=scroll tabindex=0 role=grid aria-label="Файлы" aria-multiselectable=true><div id=inner><div class=hd id=hd role=row></div><div id=vh></div><div id=vwin></div></div></div><div id=side style="display:contents"></div></div><footer id=foot></footer>`;
 paintBar();paintFilters();side();head();build();paintActive();paintFoot();paint();
 let raf;$('#scroll').addEventListener('scroll',()=>{cancelAnimationFrame(raf);raf=requestAnimationFrame(paint)})};
function paintBar(){
 const e=$('#cmd');if(!e)return;let hold=0,run=0;for(const j of J.values()){if(j.st=='hold'||j.st=='stop')hold++;if(j.raw.status=='leased')run++}
 const p=D.all.pause,l=D.all.last,b=boss();let g='';
 if(hold)g+=`<button class="b p" data-a=start title="Запустить файлы, которые ждут старта. F9">${ic('play','f')}Старт${hold?' · '+nf(hold):''}</button>`;
 if(b&&!l)g+=`<button class="b${p?' on':''}" data-a=pause aria-label="${p?'Продолжить':'Пауза'}" title="Процессы замирают, файл не портится. Память карты остаётся занятой">${ic(p?'play':'pause','f')}<span class=hidem>${p?'Продолжить':'Пауза'}</span></button>`;
 if(b&&l)g+=`<button class="b on" data-a=unlast>${run?'Стоп после файла: '+run+'. Отменить':'Очередь остановлена. Продолжить'}</button>`;
 else if(run)g+=`<button class=b data-a=stopm aria-haspopup=menu>${ic('stop','f')}Стоп${ic('dn')}</button>`;
 const x=L?.prefs.params;
 const h=`${L?`<button class=b data-a=addm aria-haspopup=menu aria-label="Добавить">${ic('plus')}<span class=hidem>Добавить</span>${ic('dn')}</button>`:''}${g}
 ${L?`<button class="b q prof hidem" data-a=profile title="Настройки для новых файлов"><b>${esc(pname(L.prefs.profile))}</b><span class="mut el x">${esc(ptext(x))}</span>${ic('dn')}</button>`:''}
 <div class="sp hidem"></div><input type=search id=q placeholder="Найти файл или папку" title="Ctrl+F" aria-label="Поиск" value="${esc(S.q)}" class=hidem style="width:210px">`;
 if(e.dataset.h!=h&&document.activeElement?.id!='q'){e.dataset.h=h;e.innerHTML=h}}
function paintActive(){
 const e=$('#active');if(!e)return;const on=[...J.values()].filter(j=>j.raw.status=='leased').sort((a,b)=>(a.dev+a.card<b.dev+b.card?-1:1));
 const busy=new Set(on.map(j=>j.dev+j.card)),idle=D.devs.flatMap(d=>(d.live?.cards||[]).filter(c=>!busy.has(d.id+c.name)).map(c=>[d,c,reason(d,c)]));
 const may=j=>dev(j.dev)?.may;
 const sig=on.map(j=>j.id+j.st+may(j)).join()+'|'+idle.map(x=>x[0].id+x[1].name+x[2]).join();
 if(e.dataset.sig!=sig){e.dataset.sig=sig;e.innerHTML=on.map(j=>`<div class=ar data-d=${j.id}><b class="el dv">${esc(place(j))}</b><span class="el fn" data-f=fn></span><div class=pbw><div class=pb><i></i></div></div><span class="r pc_" data-f=p></span><span class="r mut fp" data-f=fp title="Сейчас / в среднем"></span><span class="r sx" data-f=sx></span><span class="r et" data-f=et></span><span class="r mut wr" data-f=wr title="Записано"></span><span class="r ct">${may(j)?`<button class=tiny data-ctl="${j.st=='pause'?'run':'pause'}" data-dev=${j.dev} data-card="${esc(j.card)}" aria-label="${j.st=='pause'?'Продолжить':'Пауза'}" title="Пауза этой карты">${ic(j.st=='pause'?'play':'pause','f')}</button><button class=tiny data-ctl=off data-dev=${j.dev} data-card="${esc(j.card)}" aria-label="Стоп" title="Остановить карту. Файл вернётся в очередь">${ic('stop','f')}</button>`:''}</span></div>`).join('')+(idle.length||!on.length?`<div class=idle>${on.length?'':'<b>Сейчас ничего не кодируется.</b>'}${idle.map(x=>`<span>${esc(x[0].name+' · '+short(x[1].name)+': '+x[2])}</span>`).join('')}</div>`:'')}
 for(const j of on){const r=$(`[data-d="${j.id}"]`,e);if(!r)continue;const s=(f,t)=>{const x=$(`[data-f=${f}]`,r);if(x.textContent!==t)x.textContent=t},z=j.st=='enc';
  s('fn',(z?'':ST[j.st][0]+': ')+j.n);s('p',Math.floor(j.pct)+'%');s('fp',z&&j.now?nf(j.now)+' / '+nf(j.avg)+' fps':'—');s('sx',z&&j.spd?nf(j.spd,1)+'×':'—');s('et',z&&j.eta?tm(j.eta):'—');s('wr',size(j.got||null));$('i',r).style.width=j.pct+'%'}}
function paintFilters(){
 const e=$('#flt');if(!e)return;let h;
 if(S.sel.size>1){let z=0;SEL().forEach(j=>z+=j.in);
  h=`<b style="white-space:nowrap">Выбрано ${nf(S.sel.size)} · ${size(z)}</b><button class="b q" data-a=desel>Снять</button><div class=sp></div><button class=b data-a=only>${ic('play','f')}Только выбранные</button><button class=b data-a=first>Следующими</button><button class=b data-a=edit>Настройки…</button><button class=b data-a=recode>Перекодировать</button><button class=b data-a=del>Убрать</button>`}
 else{const n={};for(const k in FL)n[k]=0;for(const j of J.values())for(const k in FL)if(FL[k][1](j))n[k]++;
  h=`<div class=seg role=group aria-label="Фильтр">${Object.keys(FL).map(k=>`<button data-f1=${k} aria-pressed=${S.f==k}>${FL[k][0]} <b>${nf(n[k])}</b></button>`).join('')}</div><div class=sp></div>
 <label class="c mut hidem">Группы <select id=grp><option value=folder ${S.grp=='folder'?'selected':''}>по папкам</option><option value=none ${S.grp=='none'?'selected':''}>без групп</option></select></label><button class="b hidem" data-a=cols aria-haspopup=menu>Колонки</button><button class="b ic hidem${S.panel?' on':''}" data-a=panel title="Панель файла (пробел)" aria-label="Панель файла" aria-pressed=${!!S.panel}>${ic('panel')}</button>`}
 if(e.dataset.h!=h){e.dataset.h=h;e.innerHTML=h}}
function paintFoot(){
 const e=$('#foot');if(!e)return;let d=0,x=0,y=0,fr=0,sec=0,left=0,rate=0,fps=0;
 for(const j of J.values()){
  if(DONE.includes(j.st)){d++;if(j.raw.kind!='subs'){x+=j.in;y+=j.out||0}const i=j.info;if(i?.fps&&i.in){const f=i.in.dur*(i.in.fps||30);fr+=f;sec+=f/i.fps}}
  else if(j.st=='queue'||j.raw.status=='leased')left+=j.in*(1-j.pct/100);
  if(j.st=='enc'){fps+=j.now||0;if(j.spd&&j.eta&&j.pct<99)rate+=j.in*(1-j.pct/100)/j.eta}}
 const n=J.size,t=rate?left/rate:null;
 e.innerHTML=`<div class="pb ok" role=progressbar aria-label="Готово" aria-valuenow=${Math.round(d/n*100)}><i style="width:${d/n*100}%"></i></div><span><b>${nf(d)}</b> из ${nf(n)}</span>${x?`<span title="Только готовые файлы">${size(x)} → ${size(y)} <b>−${nf((1-y/x)*100)}%</b>, меньше на ${size(x-y)}</span>`:''}<span class=hidem>Σ ${fps?nf(fps):'—'} fps${sec?` <span class=mut>(ср. ${nf(fr/sec)})</span>`:''}</span>${fr?`<span class="mut hidem kf">${fr>1e6?nf(fr/1e6,1)+' млн':nf(fr)} кадров</span>`:''}<div class="sp hidem"></div><span title="По измеренной скорости работающих карт">Осталось ≈ <b>${t?t<60?'меньше минуты':ago(t):'—'}</b></span>`}

/* ---------- выбор ---------- */
function pick(i,e={}){const v=V[i];if(!v)return;
 if(v.grp!=null){S.cur=i;if(e.key){paint();return}if(v.o){S.col.add(v.grp);S.open.delete(v.grp)}else{S.col.delete(v.grp);S.open.add(v.grp)}build();paint();return}
 if(e.shiftKey&&S.anc>=0){if(!e.ctrlKey)S.sel.clear();const[a,b]=[Math.min(S.anc,i),Math.max(S.anc,i)];for(let k=a;k<=b;k++)if(V[k]?.id)S.sel.add(V[k].id)}
 else if(e.ctrlKey||e.metaKey||mob()&&S.mselect){S.sel.has(v.id)?S.sel.delete(v.id):S.sel.add(v.id);S.anc=i;if(!S.sel.size)S.mselect=0}
 else{S.sel.clear();S.sel.add(v.id);S.anc=i;if(mob())S.mside=1}
 S.cur=i;selCh()}
function selCh(){side();head();paint();paintFilters()}
function moveTo(i,e){i=Math.max(0,Math.min(V.length-1,i));const s=$('#scroll'),h=rh(),y=i*h,hh=mob()?0:27;if(y<s.scrollTop)s.scrollTop=y;else if(y+h+hh>s.scrollTop+s.clientHeight)s.scrollTop=y+h+hh-s.clientHeight;pick(i,{key:1,shiftKey:e.shiftKey})}
function selAll(){S.sel=new Set(V.filter(v=>v.id).map(v=>v.id));V.forEach(v=>v.grp!=null&&!v.o&&v.a.forEach(j=>S.sel.add(j.id)));selCh()}
function refresh(){if(S.scr=='queue'&&J.size&&$('#scroll')){build();side();head();paint();paintBar();paintFilters();paintActive();paintFoot()}else screens[S.scr]();nav()}
