'use strict';
/* Экран «Устройства»: ПК и карты */
const until=d=>d.state.until&&Date.parse(d.state.until)>now()?new Date(d.state.until):null;
function reason(d,c){
 const s=d.state,u=until(d),k=s.cards?.[c.name];
 if(d.off)return'доступ отключён';
 if(!d.online)return'нет связи'+(d.seen?' '+ago((now()-Date.parse(d.seen))/1000):'')+(d.id==L?.device?'':'. Похоже, ПК спит');
 if(k=='off')return'остановлена';
 if(u)return u-now()>365*864e5?'ПК занят хозяином, до отмены':'ПК занят хозяином до '+u.toLocaleString('ru-RU',{day:'numeric',month:'short',hour:'2-digit',minute:'2-digit'});
 if(k=='pause'||s.pause||D.all.pause)return'пауза, память карты занята';
 if(D.all.last||s.last)return'очередь остановлена';
 if(d.busy?.includes(c.name))return'считает чужой файл';
 return'готова, подходящих файлов нет'}
/* обновления: где какая версия и почему остановилось */
const UP={download:'скачивает обновление',wait:'обновится после текущего файла',trial:'запускает новую версию'};
function relLine(){
 const r=D.rel;if(!r)return'';const l=D.devs.filter(d=>d.live),n=l.filter(d=>d.live.version==r.version).length,f=l.find(d=>d.live.failed==r.version),bad=r.bad||(f?`на ПК «${f.name}» версия ${r.version} не заработала, вернулась прежняя`:'');
 if(bad)return`<div class="bar s"><span class=t-err>${ic('err')}</span><span>Обновление остановлено: ${esc(bad)}. Остальные ПК не тронуты.</span>${D.me.owner?'<button class=b data-relretry>Попробовать снова</button>':''}</div>`;
 if(r.server!=r.version)return`<div class="bar s"><span class=t-work>${ic('work')}</span><span>Есть версия ${esc(r.version)}. ${r.manual?'Сервер запущен вручную и сам не обновится: запусти его новой версией.':'Сначала обновляется сервер.'}</span></div>`;
 return n<l.length?`<div class="bar s"><span class=t-work>${ic('work')}</span><span>Обновление до ${esc(r.version)}: готово ${nf(n)} из ${nf(l.length)}. Остальные обновятся сами, когда закончат файл.</span></div>`:''}
const devTabs=()=>`<div class=seg role=group aria-label="Раздел"><button data-acc=0 aria-pressed=${!S.acc}>ПК и карты</button><button data-acc=1 aria-pressed=${!!S.acc}>Доступ</button></div>`;
screens.dev=()=>{
 if(S.acc)return access();
 const m=$('#main'),top=$('.page',m)?.scrollTop||0,me=D.devs.find(d=>d.id==L?.device),jobs=[...J.values()].filter(j=>j.raw.status=='leased');
 m.innerHTML=`<div class="bar wrapm">${devTabs()}${D.me.owner?`<button class="b p" data-a=invite>${ic('plus')}Подключить ПК</button>`:''}${me&&D.devs.length>1?`<button class=b data-dm=${me.id} aria-haspopup=menu>${until(me)?'Этот ПК занят':'Занять этот ПК'}${ic('dn')}</button>`:''}<div class=sp></div></div>${relLine()}
 <div class=page><table class=g><thead><tr><th style="width:52px"><th>Карта<th>Сейчас<th class=r>Готово<th class=r>Кодировщик<th class=r>Температура<th class=r>Память занята<th></thead><tbody>${D.devs.map(d=>{const u=until(d),l=d.live;return `<tr class=pc><td colspan=8 class=full><div class=pcl><b>${esc(d.name)}</b>${d.id==L?.device?'<span class=mut>этот ПК</span>':''}<span class=${d.online?'t-ok':'t-wait'}>${ic(d.online?'ok':'hold')} ${d.online?'на связи':'нет связи'}</span>${l?`<span class=mut>версия ${esc(l.version)}${l.update?', '+UP[l.update]:''}</span>${l.note?`<span class=t-warn>${esc(l.note)}</span>`:''}${d.online?`<span class=mut>свободно ${size(l.free)}</span>`:''}`:''}${u?'<span class=t-warn>занят хозяином</span>':''}<span class=sp></span>${d.may?`<button class=b data-dm=${d.id} aria-haspopup=menu>${u?'Вернуть или продлить':'Занять ПК'}${ic('dn')}</button>`:''}</div>`+
  (l?.cards||[]).map(c=>{const j=jobs.find(j=>j.dev==d.id&&j.card==c.name),k=d.state.cards?.[c.name],off=k=='off';let n=0;for(const x of J.values())if(x.dev==d.id&&x.card==c.name&&DONE.includes(x.st))n++;const on=d.online;
   return `<tr><td><button class=sw role=switch aria-checked=${!off} data-ctl=${off?'run':'off'} data-dev=${d.id} data-card="${esc(c.name)}" aria-label="${esc(short(c.name))} считает"${d.may?'':' disabled'}></button><td class=name>${esc(short(c.name))}<td class="wrap full">${j?`${stat(j)} ${Math.floor(j.pct)}% <span class=mut>${esc(j.n)}</span>`:`<span class=mut>${esc(reason(d,c))}</span>`}<td class=r data-l="Готово:">${nf(n)}<td class=r data-l="Кодировщик:">${on&&c.total?(c.load||0)+'%':'—'}<td class=r>${on&&c.temp?c.temp+' °C':'—'}<td class=r data-l="Память:">${on&&c.total?nf((c.total-(c.free||0))/1024,1)+' из '+nf(c.total/1024)+' ГБ':'—'}<td class=r>${d.may&&!off?`<button class=tiny data-ctl=${k=='pause'?'run':'pause'} data-dev=${d.id} data-card="${esc(c.name)}" aria-label="${k=='pause'?'Продолжить':'Пауза'}" title="${k=='pause'?'Продолжить':'Пауза этой карты'}">${ic(k=='pause'?'play':'pause','f')}</button>`:''}`}).join('')+(l&&!l.cards.length?'<tr><td><td colspan=7 class="mut full">Подходящей видеокарты нет: этот ПК только отдаёт и принимает свои файлы.':!l?'<tr><td><td colspan=7 class="mut full">Ещё не выходил на связь после запуска сервера.':'')}).join('')}</tbody></table>${D.devs.length?'':'<div class=none>Пока ни одного ПК.</div>'}</div>`;
 $('.page',m).scrollTop=top};
function devMenu(e,id){const d=dev(id);if(!d)return;const u=until(d),mo=(24+8-new Date().getHours())%24||24;
 menu(e,[...(u?[['Вернуть в работу',()=>ask(ctl(id,'','run'),'ПК снова считает'),'']]:[]),'Файлы сразу уйдут другим, память карт освободится',['Занять на 2 часа',()=>ask(ctl(id,'','reserve',{hours:2}),'ПК занят на 2 часа')],['Занять до утра',()=>ask(ctl(id,'','reserve',{hours:mo}),'ПК занят до утра'),'8:00'],['Занять, пока не верну',()=>ask(ctl(id,'','reserve',{hours:0}),'ПК занят до отмены')],
 0,['Считать только на этом ПК',()=>onlyPC(id),'',!!boss()],['Считать на всех ПК',()=>onlyPC(''),'',!!boss()]])}
async function onlyPC(id){for(const d of D.devs)for(const c of d.live?.cards||[]){const off=d.state.cards?.[c.name]=='off',want=id&&d.id!=id;if(off!=!!want)if(await ask(ctl(d.id,c.name,want?'off':'run'))===undefined)return}toast(id?'Считает только «'+dname(id)+'»':'Считают все ПК')}
document.addEventListener('click',e=>{const c=q=>e.target.closest(q);let x;
 if(x=c('[data-acc]')){S.acc=+x.dataset.acc;screens.dev()}
 if(c('[data-relretry]'))ask(web('release-put',{retry:true}),'Пробуем снова');
 if(x=c('[data-dm]')){e.stopImmediatePropagation();devMenu(e,x.dataset.dm)}
 if(x=c('[data-ctl]'))ask(ctl(x.dataset.dev,x.dataset.card,x.dataset.ctl),{off:'Карта остановлена, файл вернулся в очередь',pause:'Карта на паузе',run:'Карта работает'}[x.dataset.ctl])},true);
