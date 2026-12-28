'use strict';
/* Панель файла, меню и действия */
const mine=j=>L&&j.src==L.device;
function side(){
 const e=$('#side');if(!e)return;const l=SEL();
 if(!S.panel&&!mob()||l.length!=1||mob()&&!S.mside){e.innerHTML='';return}
 const j=l[0],i=j.info,a=i?.in,b=i?.out,done=DONE.includes(j.st)&&!!b,bad=j.st=='err'||j.st=='broken',r=j.raw;
 const k=(t,f)=>`<tr><th>${t}<td>${a?f(a):'—'}<td>${b?f(b):'—'}`;
 const date=x=>x.created?new Date(x.created).toLocaleString('ru-RU'):'—';
 const top=$('aside',e)?.dataset.id==j.id?$('aside',e).scrollTop:0,opened=$('details',e)?.open;
 e.innerHTML=`<aside aria-label="Файл" data-id=${j.id}><div style="display:flex;gap:8px"><h2 class=sp>${esc(j.n)}</h2><button class="b q ic" data-a=pclose aria-label="Закрыть">${ic('x')}</button></div>
 <div id=pst style="margin-top:4px">${stat(j)}</div><div class=mut style="overflow-wrap:anywhere">${esc(dname(j.src)+' · '+j.dir)}</div>
 ${bad?`<div class="why err">${esc(j.why||'Причина неизвестна')}<br><span class=mut>Оригинал не изменился.</span><div class=acts><button class="b p" data-a=retry>Повторить</button><button class=b data-a=del>Убрать из списка</button></div></div>`:''}
 ${j.st=='okm'?`<div class=why>${esc(i.note)}. Сравни строку «Снято» ниже.<div class=acts><button class="b p" data-a=seen>Всё верно</button></div></div>`:''}
 <div class=acts>${mine(j)?`${done?'<button class=b data-a=openr title=Enter>Открыть результат</button>':''}<button class=b data-a=openo title="Shift+Enter">Открыть оригинал</button><button class="b${j.raw.kind=='subs'?' p':''}" data-tachy=${j.id}>Текст и субтитры</button>`:''}<button class="b ic" data-a=rowmenu aria-label="Ещё">${ic('dots')}</button></div>
 ${a?`<section><table class=kv><thead><tr><th><th>Оригинал<th>Результат</thead><tbody>${k('Размер',x=>size(x.size))}${k('Поток',x=>x.dur?nf(x.size*8/x.dur/1e6,1)+' Мбит/с':'—')}${k('Кодек',x=>esc(x.codec+' '+(x.pix||'')))}${k('Кадр',x=>x.w+'×'+x.h)}${k('Поворот',x=>(x.rot||0)+'°')}${k('Частота',x=>nf(x.fps,x.fps%1?2:0)+' fps')}${k('Звук',x=>esc((x.audio||[]).join(', ')||'нет'))}${k('Длина',x=>tm(x.dur))}${k('Снято',date)}</tbody></table></section>`:`<section><div class=mut>Размер ${size(j.in)}. Кодек и длину программа узнает, когда возьмёт файл.</div></section>`}
 ${done&&!i.kept?`<section><h3>Проверка пройдена</h3><ul class=chk>${['Длина совпадает','Последние секунды читаются','Все дорожки звука на месте','Размер и хеш сверены'].map(x=>`<li><span class=t-ok>${ic('ok')}</span>${x}</li>`).join('')}</ul></section>`:''}
 <section><h3>Настройки файла</h3><div class=mut>${i?.kept?'Без перекодирования: '+esc(j.why):esc(ptext(r.params,r.kind))+(i?.cq&&i.cq!=r.params?.cq?'. Сжато сильнее, с CQ '+nf(i.cq,1):'')}</div></section>
 <section><details${opened?' open':''}><summary>Подробности</summary><pre>${esc([['Добавлен',r.added],['Начат',(r.by||r.lease)?.at],['Готов',r.finished]].filter(x=>x[1]).map(x=>x[0]+': '+new Date(x[1]).toLocaleString('ru-RU')).join('\n')+(j.dev?'\nСчитал: '+dname(j.dev)+' · '+j.card:'')+Object.entries(r.fails||{}).map(x=>'\nНе вышло на '+dname(x[0])+': '+x[1]).join('')+(r.error?'\n'+r.error:'')+'\n'+r.path+'\n'+r.out)}</pre></details></section></aside>`;
 $('aside',e).scrollTop=top}

const ids=(f=()=>1)=>SEL().filter(f).map(j=>j.id);
const doAct=(action,l,msg,x={})=>l.length?ask(web('act',{action,ids:l,...x}),n=>msg+': '+files(n)):toast('Нет подходящих файлов');
const open1=(what,how)=>{const j=SEL()[0];if(!j)return;if(!mine(j))return toast('Файл лежит на ПК «'+dname(j.src)+'»');loc('open',{id:j.id,what,how}).catch(e=>toast(e.message))};
const ctl=(device,card,d,x={})=>web('control',{device,card,do:d,...x});
const A={
 addm:e=>menu(e,[['Файлы…',A.pickf,'Ctrl+O'],['Папка…',A.pickd,'Ctrl+Shift+O'],['Из сканера…',()=>go('folders')]]),
 pickf:()=>choose(false),pickd:()=>choose(true),
 start:async()=>{if(boss()&&(D.all.pause||D.all.last))await ask(ctl('*','','run'));ask(web('act',{action:'start',all:true}),n=>n?'Запущено: '+files(n):'Очередь работает')},
 pause:()=>ask(ctl('*','',D.all.pause?'run':'pause'),D.all.pause?'Продолжаем':'Пауза на всех картах. Память карт остаётся занятой'),
 unlast:()=>ask(ctl('*','','run'),'Очередь продолжает работу'),
 stopm:e=>{const l=[...J.values()].filter(j=>j.raw.status=='leased').map(j=>j.id);menu(e,[['Стоп после файла',()=>ask(ctl('*','','last')),'ничего не теряется',boss()],['Стоп сейчас',async()=>{if(boss())await ask(ctl('*','','last'));doAct('stop',l,'Остановлено, начнутся заново')},files(l.length)+' заново']])},
 profile:()=>dlgProfile(),edit:()=>dlgEdit(),desel:()=>{S.sel.clear();S.mselect=0;selCh()},clr:()=>{S.f='all';S.q='';refresh()},
 panel:()=>{S.panel=!S.panel;refresh()},pclose:()=>{if(mob()){S.mside=0;S.sel.clear()}else S.panel=0;refresh()},
 only:async()=>{const s=new Set(S.sel);await ask(web('act',{action:'hold',ids:[...J.values()].filter(j=>j.raw.status=='queued'&&!s.has(j.id)).map(j=>j.id)}));const l=ids(j=>['hold','stop','queue'].includes(j.st));await ask(web('act',{action:'first',ids:l}));if(boss()&&(D.all.pause||D.all.last))await ask(ctl('*','','run'));await ask(web('act',{action:'start',ids:l}));toast('Кодируются только выбранные: '+nf(l.length)+'. Остальные ждут старта')},
 first:()=>doAct('first',ids(),'Пойдут следующими'),lastq:()=>doAct('last',ids(),'Перенесено в конец'),
 recode:()=>{const l=ids(j=>j.raw.status!='leased'&&j.raw.status!='deliver');if(l.length)ask(web('act',{action:'retry',ids:l}),'Перекодируем заново. Старый результат останется, пока новый не пройдёт проверку')},
 retry:()=>doAct('retry',ids(j=>j.raw.status=='failed'),'Повторим следующими'),
 stopf:()=>doAct('stop',ids(j=>['leased','queued'].includes(j.raw.status)),'Остановлено'),
 del:()=>{const l=ids();S.mside=0;doAct('remove',l,'Убрано из списка, сами файлы на месте')},
 deldone:()=>ask(web('act',{action:'clean',all:true}),n=>'Убрано завершённых: '+nf(n)),
 seen:()=>doAct('seen',ids(),'Отмечено как верное'),
 openr:()=>open1('out','open'),openo:()=>open1('src','open'),
 copyo:()=>copy(SEL().map(j=>j.raw.path).join('\r\n'),'Скопировано путей: '+nf(S.sel.size)),copyr:()=>copy(SEL().filter(j=>j.out).map(j=>j.raw.out).join('\r\n')),
 rowmenu:e=>rowMenu(e),wake:()=>ask(loc('wake'),'Запускаю'),
 cols:e=>menu(e,COLS.slice(1).map(c=>[(colOn.has(c[0])?'✓ ':'    ')+c[1],()=>{colOn.has(c[0])?colOn.delete(c[0]):colOn.add(c[0]);localStorage.cols=JSON.stringify([...colOn]);head();paint();A.cols(e)}])),
};
function rowMenu(e){
 const l=SEL(),j=l[0];if(!j)return;const res=l.some(x=>x.out&&DONE.includes(x.st)),run=l.some(x=>x.raw.status=='leased'),q=l.some(x=>['leased','queued'].includes(x.raw.status)),n=l.length>1?` (${nf(l.length)})`:'';
 menu(e,[...(mine(j)?[['Открыть результат',A.openr,'Enter',res],['Открыть оригинал',A.openo,'Shift+Enter'],['Показать результат в Проводнике',()=>open1('out','show'),'',res],['Показать оригинал в Проводнике',()=>open1('src','show')],['Открыть папку результата',()=>open1('out','dir'),'',res],['Открыть папку оригинала',()=>open1('src','dir')]]:['Файл на ПК «'+dname(j.src)+'»']),
 0,['Закодировать только выбранные'+n,A.only],['Следующими в очереди',A.first,'Ctrl+↑'],['В конец очереди',A.lastq,'Ctrl+↓'],['Остановить файл',A.stopf,'',q],['Перекодировать заново',A.recode,'',!run],['Изменить настройки…',A.edit,'',!run],
 0,['Сравнение и метаданные',()=>{S.panel=1;S.mside=1;S.sel=new Set([j.id]);refresh()},'Пробел'],['Копировать путь результата',A.copyr,'',res],['Копировать путь оригинала',A.copyo,'Ctrl+C'],
 0,...(mob()?[['Выбрать несколько',()=>{S.mselect=1;S.mside=0;refresh()}]]:[]),['Убрать из списка'+n,A.del,'Delete'],['Убрать все завершённые',A.deldone]])}
