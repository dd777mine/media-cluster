'use strict';
/* Субтитры, папки, слежение и проба на 20 секунд */
const WHAT={video:'Сжать',subs:'Субтитры',both:'Сжать и субтитры'};
let SET=null;

let ASR=null;
async function loadSettings(){if(L)try{SET=await loc('settings');ASR=await loc('asrstate')}catch{}}

/* распознавание на этом ПК: скачать одной кнопкой */
function asrLine(){
 const a=ASR;if(!a||!SET)return'';
 if(SET.asr)return'<span class=mut>Речь распознаёт сервер по адресу из настроек.</span>';
 if(a.installed)return'<span class=t-ok>Распознавание на этом ПК готово.</span>';
 if(a.busy)return`<span class=mut>Скачиваю распознавание: ${a.pct}%</span>`;
 if(!a.can)return'<span class=mut>На этом ПК нет видеокарты NVIDIA: субтитры посчитает другой ПК кластера.</span>';
 return`<button class=b data-asr>Скачать распознавание (около 50 МБ)</button>${a.error?`<span class=t-err>${esc(a.error)}</span>`:''}`}
function asrShow(){$$('[data-asrline]').forEach(e=>e.innerHTML=asrLine())}
async function asrWait(){
 while(ASR?.busy){await new Promise(r=>setTimeout(r,1000));try{ASR=await loc('asrstate')}catch{return}asrShow()}
 if(ASR?.installed){toast('Распознавание готово');ask(loc('wake'))}}

function extraSection(){
 if(!SET)return'';
 const s=SET;
 return `<section><h2>Куда складывать результат</h2><div class=ln><label for=xdir>Папка рядом с видео</label><input type=text id=xdir value="${esc(s.out_dir)}"></div><div class=ln><label for=xsuf>Приписка к имени</label><input type=text id=xsuf value="${esc(s.suffix)}"></div><p class=mut>Пример: ${esc(s.out_dir)}/отпуск${esc(s.suffix)}.mp4. Оригинал не меняется никогда.</p></section>
<section><h2>Субтитры (речь в текст)</h2><div class=ln data-asrline>${asrLine()}</div><div class=ln><label for=xasr>Другой сервер (необязательно)</label><input type=text id=xasr value="${esc(s.asr)}" placeholder="пусто: считать на этом ПК" style="flex:1"></div><div class=ln><label for=xkey>Ключ, если нужен</label><input type=password id=xkey value="${esc(s.asr_key||'')}"></div><div class=ln><label for=xlang>Язык речи</label><select id=xlang>${opts({auto:'Определять самому',ru:'Русский',uk:'Українська',en:'English'},s.lang)}</select></div><p class=mut>Распознаёт программа Tachyscribe, нужна видеокарта NVIDIA и около 1,8 ГБ видеопамяти. Файл .srt появится рядом с видео.</p></section>
<div class=ln><button class="b p" data-xsave>Сохранить папки и субтитры</button></div>
<section><h2>Следить за папками</h2><p class=mut>Новые видео из этих папок встают в очередь сами.</p>${(s.watch||[]).map((w,i)=>`<div class=ln><button class=tiny data-wdel=${i} aria-label="Перестать следить" title="Перестать следить">${ic('x')}</button><span class=sp>${esc(w.path)}</span><span class=mut>${WHAT[w.what]||WHAT.video}</span></div>`).join('')}<div class=ln><input type=text id=wpath placeholder="Путь к папке${L.native?' или пусто, чтобы выбрать':''}" aria-label="Папка" style="flex:1"><select id=wwhat aria-label="Что делать">${opts(WHAT,'video')}</select><button class=b data-wadd>Следить</button></div></section>`}

/* в окне «Добавить»: что делать и проба */
const addExtra=()=>`<div class=fs><div class=ln><label for=awhat>Что сделать</label><select id=awhat>${opts(WHAT,'video')}</select></div><div class=ln data-asrline id=aasr hidden>${asrLine()}</div><div class=ln><button class=b data-trial>Проба 20 секунд</button><span class=mut>Покажет размер и качество до запуска</span></div><div id=trial role=status></div></div>`;

async function runTrial(){
 const e=$('#trial');if(!e||!AD.paths.length)return toast('Сначала выбери видео');
 e.innerHTML='<span class=mut>Сжимаю кусок из середины…</span>';
 try{const r=await loc('trial',{paths:AD.paths,params:read()});if(!$('#trial'))return;
  e.innerHTML=`<p><b>${esc(r.name)}</b>: кусок был ${size(r.before)}, стал ${size(r.after)}. Весь файл ${size(r.full)} выйдет примерно ${size(r.estimate)}.${r.note?'<br><span class=t-warn>'+esc(r.note)+'</span>':''}</p><div class=ln><button class=b data-topen=before>Смотреть «до»</button><button class=b data-topen=after>Смотреть «после»</button></div>`}
 catch(x){if($('#trial'))e.innerHTML=`<span class=t-err>${esc(x.message)}</span>`}}

/* окно Tachyscribe: текст, плеер, поиск, выгрузка */
function openTachy(id){if(!ASR?.installed){toast('Сначала скачай распознавание');return go('set')}location.href='/tachy/?engine=/tachy&ui='+((localStorage.lang||'ru')=='en'?'en':'ru')+(id?'&job='+id:'')}
function tachyNav(){const n=$('#nav');if(!L||!n||$('[data-tachy=""]',n))return;const b=document.createElement('button');b.dataset.tachy='';b.textContent='Речь в текст';n.append(b)}
new MutationObserver(tachyNav).observe($('#nav'),{childList:true});

document.addEventListener('click',async e=>{const c=q=>e.target.closest(q);let x;
 if(x=c('[data-tachy]'))openTachy(x.dataset.tachy);
 if(c('[data-trial]'))runTrial();
 if(c('[data-asr]')){const v=await ask(loc('asrinstall'));if(v){ASR=v;asrShow();asrWait()}}
 if(x=c('[data-topen]'))ask(loc('trialopen',{what:x.dataset.topen}));
 if(c('[data-xsave]')){const v=await ask(loc('setsettings',{out_dir:$('#xdir').value,suffix:$('#xsuf').value,asr:$('#xasr').value,asr_key:$('#xkey').value,lang:$('#xlang').value}),'Сохранено');if(v){SET=v;screens.set()}}
 if(c('[data-wadd]')){const what=$('#wwhat').value,v=await ask(loc('watchadd',{path:$('#wpath').value.trim().replace(/^"|"$/g,''),what,params:what=='subs'?undefined:L.prefs.params}));if(v){SET=v;screens.set()}}
 if(x=c('[data-wdel]')){const v=await ask(loc('watchdel',SET.watch[+x.dataset.wdel]),'Больше не слежу');if(v){SET=v;screens.set()}}
});
