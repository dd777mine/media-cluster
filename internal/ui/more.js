'use strict';
/* «Внимание», настройки, первый запуск */
screens.att=()=>{
 const m=new Map;for(const j of J.values())if(BAD.includes(j.st)){const t=j.st=='okm'?'Проверь дату съёмки':j.st=='broken'?'Битый исходник: '+j.why:j.why||'Ошибка';if(!m.has(t))m.set(t,[]);m.get(t).push(j)}
 const g=[...m];screens.att.g=g;
 $('#main').innerHTML=`<div class=page>${g.length?g.map(([t,l],i)=>{const k=l[0].st,ex=l.slice(0,3).map(j=>esc(j.n)).join(', ')+(l.length>3?' и ещё '+nf(l.length-3):'');
  return `<div class=att><span class=${k=='okm'?'t-warn':'t-err'}>${ic(k=='okm'?'warn':'err')}</span><div><b>${esc(t[0].toUpperCase()+t.slice(1))}</b>: ${files(l.length)}<p>${k=='okm'?'Видео целое, но дата в результате отличается от оригинала.':k=='broken'?'Сжимать нечего, повторов не будет. Оригинал не тронут.':'Программа уже пробовала несколько раз. Оригинал не тронут.'}</p><p class=mut>${ex}</p></div><div class=acts>${k=='okm'?`<button class="b p" data-ab=seen data-ai=${i}>Всё верно</button>`:k=='err'?`<button class="b p" data-ab=retry data-ai=${i}>Повторить</button>`:''}<button class=b data-ab=show data-ai=${i}>Показать</button>${k=='okm'?'':`<button class=b data-ab=remove data-ai=${i}>Убрать из списка</button>`}</div></div>`}).join(''):'<div class=none>Всё в порядке. Здесь появится только то, что нужно решить тебе.</div>'}</div>`};
document.addEventListener('click',e=>{const x=e.target.closest('[data-ab]');if(!x)return;const l=screens.att.g[x.dataset.ai][1],a=x.dataset.ab;
 if(a=='show'){S.f='bad';S.q='';S.sel=new Set(l.map(j=>j.id));go('queue')}else doAct(a,l.map(j=>j.id),{seen:'Отмечено как верное',retry:'Повторим',remove:'Убрано из списка, файлы на месте'}[a])});

const theme=t=>{document.documentElement.dataset.theme=t||(matchMedia('(prefers-color-scheme:dark)').matches?'dark':'light')};
screens.set=()=>{const t=localStorage.theme||'';
 $('#main').innerHTML=`<div class=page><div class=set><section><h2>Вид</h2><div class=ln><label for=sth>Тема</label><select id=sth>${opts({'':'Как в системе',light:'Светлая',dark:'Тёмная'},t)}</select></div></section>
 ${L?`${clusterSection()}${extraSection()}<section><h2>Этот ПК</h2><div class=ln><label>Имя в кластере</label><span>${esc(dname(L.device))}</span></div><div class=ln><label>Рабочая часть</label><span>${L.agent?'работает, закрытие окна её не останавливает. Закрыть совсем: значок возле часов, «Выход»':'не запущена'}</span></div>${L.install?`<div class=ln><label for=sauto>Запуск</label><label class=c><input type=checkbox id=sauto${L.auto?' checked':''}>вместе с системой</label></div>`:''}<div class=ln><label>Версия</label><span>${esc(L.version)}</span></div></section>
 <section><h2>Папки, доступные программе</h2><p class=mut>Сервер не может попросить у этого ПК ничего за их пределами. Папка попадает сюда, когда ты из неё что-то добавляешь.</p>${(L.roots||[]).map(r=>`<div>${esc(r)}</div>`).join('')||'<span class=mut>Пока нет</span>'}</section>
 <section><h2>Исключения сканера</h2><div class=ln><label for=snm>Папки по имени</label><input type=text id=snm value="${esc(L.prefs.names||'')}" placeholder="WhatsApp*; Viber; Instagram" style="flex:1"><button class=b data-snames>Сохранить</button></div>${(L.prefs.excluded||[]).map((p,i)=>`<div class=ln><button class=tiny data-unex=${i} aria-label="Вернуть" title="Вернуть">${ic('x')}</button><span class=sp>${esc(p)}</span></div>`).join('')}</section>`:''}</div></div>`};
document.addEventListener('change',async e=>{if(e.target.id=='sauto')try{await loc('auto',{on:e.target.checked});L.auto=e.target.checked;toast('Сохранено')}catch(x){e.target.checked=!e.target.checked;toast(x.message)}
 if(e.target.id=='sth'){localStorage.theme=e.target.value;theme(e.target.value)}});
document.addEventListener('click',async e=>{const c=q=>e.target.closest(q);let x;
 if(c('[data-snames]'))try{await savePrefs({names:$('#snm').value});toast('Сохранено')}catch(e){toast(e.message)}
 if(x=c('[data-unex]'))try{await savePrefs({excluded:L.prefs.excluded.filter((_,i)=>i!=x.dataset.unex)});screens.set()}catch(e){toast(e.message)}});
