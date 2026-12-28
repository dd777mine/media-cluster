'use strict';
/* Экран «Папки»: сканер этого ПК */
let F={list:[],busy:false},FS={sel:new Set,sort:'path',desc:0,done:1,timer:0};
function fstate(f){
 if(f.off)return['Исключено','same','wait'];const n=FS.queue?.get(f.path)||0;
 if(n)return['В очереди ('+nf(n)+')','work','work'];
 return f.done>=f.n?['Сжато','ok','ok']:f.done?['Сжато частично','warn','warn']:['Найдено','hold','wait']}
screens.folders=async()=>{
 if(!L)return go('queue');
 $('#main').innerHTML=`<div class="bar wrapm"><label class=mut for=froot>Папка</label><input type=text id=froot value="${esc(L.prefs.root||'')}" placeholder="Например, E:\\Media" style="flex:1;max-width:460px">${L.native?'<button class=b data-fpick>…</button>':''}<button class="b p" data-fscan>Сканировать</button><div class=sp></div><label class="c mut"><input type=checkbox id=fdone${FS.done?' checked':''}>Показывать сжатые</label></div><div class="bar s" id=fbar></div><div class=page id=flist></div>`;
 await loadF()};
async function loadF(){
 clearTimeout(FS.timer);try{F=await loc('folders')}catch(e){return toast(e.message)}
 if(S.scr!='folders')return;paintF();if(F.busy)FS.timer=setTimeout(loadF,600)}
function paintF(){
 FS.queue=new Map;for(const j of J.values())if(j.src==L.device&&!DONE.includes(j.st))FS.queue.set(j.dir,(FS.queue.get(j.dir)||0)+1);
 const val={path:f=>f.path.toLowerCase(),n:f=>f.n,size:f=>f.size,done:f=>f.done/f.n,st:f=>fstate(f)[0]}[FS.sort];
 const l=F.list.filter(f=>FS.done||f.done<f.n).sort((a,b)=>(val(a)<val(b)?-1:val(a)>val(b)?1:0)*(FS.desc?-1:1));FS.view=l;
 const s=F.list.filter(f=>FS.sel.has(f.path)),left=s.reduce((x,f)=>x+f.n-f.done,0);
 $('#fbar').innerHTML=s.length?`<b>Выбрано ${pl(s.length,'папка','папки','папок')}, не сжато: ${files(left)}</b><div class=sp></div><button class="b p" data-fadd${left?'':' disabled'}>В очередь…</button><button class=b data-fex>${s.every(f=>f.off)?'Вернуть':'Исключить'}</button>`:
  F.busy?`<span>Ищу видео… найдено ${nf(F.seen)}</span>`:F.error?`<span class=t-err>${esc(F.error)}</span>`:F.at?`<span class=mut>${esc(F.root)} · ${new Date(F.at).toLocaleString('ru-RU',{dateStyle:'short',timeStyle:'short'})} · ${pl(F.list.length,'папка','папки','папок')}, ${files(F.list.reduce((x,f)=>x+f.n,0))}, ${size(F.list.reduce((x,f)=>x+f.size,0))}, сжато ${nf(F.list.reduce((x,f)=>x+f.done,0))}</span>`:'<span class=mut>Укажи папку и нажми «Сканировать». Ничего не меняется и не запускается.</span>';
 const h=(k,t,r)=>`<th${r?' class=r':''}${FS.sort==k?` aria-sort=${FS.desc?'descending':'ascending'}`:''}><button data-fsort=${k}>${t}${FS.sort==k?(FS.desc?' ↓':' ↑'):''}</button>`;
 const top=$('#flist').scrollTop;
 $('#flist').innerHTML=l.length?`<table class=g><thead><tr><th style="width:34px"><input type=checkbox id=fall1 aria-label="Выбрать все"${l.every(f=>FS.sel.has(f.path))?' checked':''}>${h('path','Папка')}${h('n','Видео',1)}${h('size','Размер',1)}${h('done','Сжато',1)}${h('st','Состояние')}</thead><tbody>${l.slice(0,3000).map((f,i)=>{const t=fstate(f);return `<tr data-fi=${i}${FS.sel.has(f.path)?' class=sel':''}><td><input type=checkbox data-fc=${i} aria-label="Выбрать"${FS.sel.has(f.path)?' checked':''}><td class="name full">${esc(f.path)}<td class=r data-l="Видео:">${nf(f.n)}<td class=r>${size(f.size)}<td class=r data-l="Сжато:">${nf(f.done)} из ${nf(f.n)}<td><span class="t-${t[2]}">${ic(t[1])}</span> ${t[0]}`}).join('')}</tbody></table>${l.length>3000?`<p class=none>Показаны первые 3 000 из ${nf(l.length)}. Уточни папку.</p>`:''}`:F.at&&!F.busy?'<div class=none>Видео не нашлось.</div>':'';
 $('#flist').scrollTop=top}
document.addEventListener('click',async e=>{if(S.scr!='folders')return;const c=q=>e.target.closest(q);let x;
 if(c('[data-fpick]')){try{const l=await loc('pick',{folder:true});if(l[0])$('#froot').value=l[0]}catch(e){toast(e.message)}}
 if(c('[data-fscan]')){try{await loc('scan',{root:$('#froot').value});L.prefs.root=$('#froot').value;FS.sel.clear();loadF()}catch(e){toast(e.message)}}
 if(x=c('[data-fsort]')){const k=x.dataset.fsort;FS.desc=FS.sort==k?!FS.desc:k!='path';FS.sort=k;paintF()}
 if((x=c('[data-fi]'))&&!c('input')){const p=FS.view[x.dataset.fi].path;FS.sel.has(p)?FS.sel.delete(p):FS.sel.add(p);paintF()}
 if(c('[data-fadd]'))dlgAdd([...FS.sel]);
 if(c('[data-fex]')){const s=F.list.filter(f=>FS.sel.has(f.path)),back=s.every(f=>f.off);let l=L.prefs.excluded||[];l=back?l.filter(p=>!s.some(f=>f.path==p||f.path.startsWith(p))):[...new Set([...l,...s.map(f=>f.path)])];
  try{await savePrefs({excluded:l});FS.sel.clear();await loadF();toast(back?'Папки возвращены':'Папки исключены вместе с вложенными. Вернуть можно здесь же')}catch(e){toast(e.message)}}
});
document.addEventListener('dblclick',e=>{const x=S.scr=='folders'&&e.target.closest('[data-fi]');if(x)loc('opendir',{path:FS.view[x.dataset.fi].path}).catch(e=>toast(e.message))});
document.addEventListener('change',e=>{if(S.scr!='folders')return;const t=e.target;
 if(t.id=='fdone'){FS.done=t.checked;paintF()}
 if(t.dataset.fc!=null){const p=FS.view[t.dataset.fc].path;t.checked?FS.sel.add(p):FS.sel.delete(p);paintF()}
 if(t.id=='fall1'){FS.view.forEach(f=>t.checked?FS.sel.add(f.path):FS.sel.delete(f.path));paintF()}});
