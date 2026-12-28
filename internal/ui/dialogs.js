'use strict';
/* Добавление файлов и настройки сжатия */
const PN={'мой':'Мой: 28,5','качество':'Архив: качество','баланс':'Архив: баланс','место':'Экономия места','h264':'Совместимость H.264','максимум':'Максимум качества','турбо':'30 FPS Турбо'};
const pname=k=>PN[k]||k;
const AU={copy:'Копировать',160:'AAC 160k',128:'AAC 128k',none:'Без звука'},CD={hevc:'HEVC',h264:'H.264'};
const ptext=(p,k)=>k=='subs'?'субтитры':p?`${CD[p.codec]} · CQ ${nf(p.cq,1)} · ${p.preset}${p.height?' · до '+p.height:''} · звук: ${AU[p.audio].toLowerCase()}${p.turbo?' · 30 fps':''}`:'проверочная работа';
const profiles=()=>L?{...Object.fromEntries(Object.keys(PN).filter(k=>L.presets[k]).map(k=>[k,L.presets[k]])),...L.presets,...L.prefs.mine}:{};
const same=(a,b)=>['cq','preset','codec','audio'].every(k=>a[k]==b[k])&&(a.height||0)==(b.height||0)&&!a.turbo==!b.turbo;
const opts=(o,v)=>Object.entries(o).map(([k,t])=>`<option value="${esc(k)}"${k==v?' selected':''}>${esc(t)}`).join('');
function form(p){
 const all=profiles(),cur=Object.keys(all).find(k=>same(all[k],p))||'';
 return `<div class=fg><label class=w2>Профиль<select id=fp title="Сразу выставляет все настройки">${opts({...Object.fromEntries(Object.keys(all).map(k=>[k,pname(k)])),'':'Свои настройки'},cur)}</select></label>
 <label title="Меньше = лучше и больше файл. 28,5 = эталон, 31 = экономия, 33 = агрессивно">CQ (качество)<input type=number id=fcq min=1 max=51 step=0.5 value=${p.cq}></label>
 <label title="p1 быстрее, p7 лучше сжимает">Пресет<select id=fpre>${opts(Object.fromEntries([1,2,3,4,5,6,7].map(i=>['p'+i,'p'+i])),p.preset)}</select></label>
 <label title="H.265 экономичнее, H.264 открывается везде">Кодек<select id=fcd>${opts(CD,p.codec)}</select></label>
 <label title="Меньшая сторона кадра">Макс. высота<select id=fh>${opts({0:'Без ограничения',720:'720',1080:'1080',1440:'1440',2160:'2160'},p.height||0)}</select></label>
 <label class=w2 title="Копировать = без потерь">Звук<select id=fa>${opts(AU,p.audio)}</select></label></div>
 <div class=ln><label class=c><input type=checkbox id=ft${p.turbo?' checked':''}>30 кадров, быстрее всего</label>${L?'<button class="b q" data-svprof>Сохранить как свой профиль…</button>':''}</div><div id=fnote class=mut style="margin-top:6px">${note(p)}</div>`}
const note=p=>p.turbo?'Видео 60 fps станет 30 fps, лишние кадры не вернуть.':'';
const read=()=>({cq:+$('#fcq').value.replace(',','.'),preset:$('#fpre').value,codec:$('#fcd').value,height:+$('#fh').value||undefined,audio:$('#fa').value,turbo:$('#ft').checked||undefined});
function formCh(t){
 if(t.id=='fp'){const p=profiles()[t.value];if(p)$('#fbox').innerHTML=form(p)}
 else if(t.closest('#fbox')&&/^f(cq|pre|cd|h|a|t)$/.test(t.id)){const p=read(),all=profiles();$('#fp').value=Object.keys(all).find(k=>same(all[k],p))||'';$('#fnote').textContent=note(p)}}
const box=p=>`<div class=fs id=fbox>${form(p)}</div>`;
async function savePrefs(x){const p={...L.prefs,...x};await loc('prefs',p);L.prefs=p}
async function keepProfile(p){const all=profiles();await savePrefs({params:p,profile:Object.keys(all).find(k=>same(all[k],p))||'Свои настройки'})}

/* ---------- добавить ---------- */
let AD={paths:[],seq:0};
async function choose(folder){
 if(!L)return;
 if(!L.native)return dlgAdd([]);
 try{const l=await loc('pick',{folder});if(l.length)dlgAdd(l)}catch(e){toast(e.message)}}
function dlgAdd(paths){
 AD={paths:[...new Set(paths)],seq:0};
 dlg('Добавить видео',`<div class=fs><h3>Откуда</h3><ul class=paths id=apaths></ul><div class=ln>${L.native?'<button class=b data-more1=0>Файлы…</button><button class=b data-more1=1>Папка…</button>':''}<input type=text id=apath placeholder="Путь к файлу или папке" aria-label="Путь" class=sp><button class=b data-addpath>Добавить путь</button></div><div id=afound style="margin-top:10px" role=status></div></div>${addExtra()}${box(L.prefs.params)}<p class=mut style="margin:0">Результат появится рядом с оригиналом. Оригинал не меняется.</p>`,
 '<button class=b data-close>Отмена</button><button class=b data-aadd=0 disabled>Добавить</button><button class="b p" data-aadd=1 disabled>Добавить и начать</button>');inspect()}
async function inspect(){
 const e=$('#afound');if(!e)return;const seq=++AD.seq;
 $('#apaths').innerHTML=AD.paths.map((p,i)=>`<li><button class=tiny data-unpath=${i} aria-label="Убрать">${ic('x')}</button>${esc(p)}</li>`).join('');
 $$('[data-aadd]').forEach(b=>b.disabled=true);
 if(!AD.paths.length){e.textContent=L.native?'Выбери файлы или папку, можно просто перетащить.':'Укажи путь.';return}
 e.textContent='Смотрю, что внутри…';
 try{const r=await loc('inspect',{paths:AD.paths,what:$('#awhat').value});if(seq!=AD.seq||!$('#afound'))return;
  const sk=Object.entries(r.skip).map(([k,n])=>`${esc(k)}: ${nf(n)}`).join(', ');
  e.innerHTML=`<b>${r.count?'Нашлось: '+files(r.count)+', '+size(r.size):'Подходящих видео нет'}</b>${sk?`<div class=mut>Не попадут — ${sk}</div>`:''}${r.count&&r.free>=0&&r.free<r.size?`<div class=t-warn>На диске свободно ${size(r.free)}. Если видео почти не сожмутся, места не хватит.</div>`:''}`;
  $$('[data-aadd]').forEach(b=>b.disabled=!r.count)}
 catch(x){if(seq==AD.seq&&$('#afound'))e.innerHTML=`<span class=t-err>${esc(x.message)}</span>`}}
async function sendAdd(start,b){
 const params=read(),what=$('#awhat').value;$$('[data-aadd]').forEach(x=>x.disabled=true);b.textContent='Добавляю…';
 try{await keepProfile(params);
  if(start&&boss()&&(D.all.pause||D.all.last))await ctl('*','','run');
  const r=await loc('add',{paths:AD.paths,params,start,what});$('#dlg').close();toast('Добавлено: '+files(r.added)+(r.skipped?', пропущено: '+nf(r.skipped):''));if(S.scr!='queue')go('queue');kick()}
 catch(e){$('#afound').innerHTML=`<span class=t-err>${esc(e.message)}</span>`;$$('[data-aadd]').forEach(x=>x.disabled=false);b.textContent=start?'Добавить и начать':'Добавить'}}
function dlgProfile(){
 const n=[...J.values()].filter(j=>['hold','stop'].includes(j.st)).length;
 dlg('Настройки для новых файлов',box(L.prefs.params)+(n?`<div class=fs><label class=c><input type=checkbox id=fall checked>Применить и к тем, что ждут старта: ${nf(n)}</label></div>`:''),'<button class=b data-close>Отмена</button><button class="b p" data-psave>Сохранить</button>')}
function dlgEdit(){
 const l=ids(j=>['hold','queued','stopped','failed'].includes(j.raw.status));if(!l.length)return toast('Эти файлы уже в работе или готовы. Готовые можно перекодировать заново');
 AD.ids=l;dlg('Настройки: '+files(l.length),box(J.get(l[0]).raw.params||L?.prefs.params||{cq:28.5,preset:'p4',codec:'hevc',audio:'copy'}),'<button class=b data-close>Отмена</button><button class="b p" data-esave>Сохранить</button>')}

document.addEventListener('change',e=>{if(e.target.id=='awhat'){$('#fbox').hidden=e.target.value=='subs';$('#aasr').hidden=e.target.value=='video';return inspect()}formCh(e.target)});
document.addEventListener('click',async e=>{const c=q=>e.target.closest(q);let x;
 if(x=c('[data-more1]')){try{const l=await loc('pick',{folder:x.dataset.more1=='1'});AD.paths=[...new Set([...AD.paths,...l])];inspect()}catch(e){toast(e.message)}}
 if(c('[data-addpath]')&&$('#apath').value.trim()){AD.paths=[...new Set([...AD.paths,$('#apath').value.trim().replace(/^"|"$/g,'')])];$('#apath').value='';inspect()}
 if(x=c('[data-unpath]')){AD.paths.splice(+x.dataset.unpath,1);inspect()}
 if(x=c('[data-aadd]'))sendAdd(x.dataset.aadd=='1',x);
 if(c('[data-psave]')){const p=read(),l=$('#fall')?.checked?[...J.values()].filter(j=>['hold','stop'].includes(j.st)).map(j=>j.id):[];try{await keepProfile(p);$('#dlg').close();toast('Сохранено');if(l.length)await ask(web('act',{action:'edit',ids:l,params:p}));refresh()}catch(e){toast(e.message)}}
 if(c('[data-esave]')){const p=read();if(await ask(web('act',{action:'edit',ids:AD.ids,params:p}),n=>'Настройки изменены: '+files(n))!==undefined)$('#dlg').close()}
 if(c('[data-svprof]')&&!$('#pfn')){const d=document.createElement('div');d.className='ln';d.innerHTML='<input type=text id=pfn placeholder="Имя профиля" aria-label="Имя профиля" maxlength=40><button class=b data-svgo>Сохранить профиль</button>';$('#fbox').append(d);$('#pfn').focus()}
 if(c('[data-svgo]')){const n=$('#pfn').value.trim(),p=read();if(!n||L.presets[n])return toast('Такое имя не подходит');try{await savePrefs({mine:{...L.prefs.mine,[n]:p}});$('#fbox').innerHTML=form(p);toast('Профиль сохранён')}catch(e){toast(e.message)}}
});
