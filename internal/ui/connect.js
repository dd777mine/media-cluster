'use strict';
/* Подключение к кластеру: первый экран, раздел в настройках, просьбы на главном ПК */
let W=null; /* ожидание ответа главного ПК */
const up=m=>m[0].toUpperCase()+m.slice(1);
const hex=n=>[...crypto.getRandomValues(new Uint8Array(n))].map(x=>x.toString(16).padStart(2,'0')).join('');

function welcome(){
 W=null;
 const how=L.install?'<p class=mut>Программа установится для этого пользователя и будет запускаться вместе с системой. Отключить можно в настройках.</p>':'';
 const offer=L.offer?`<p>Программа скачана с сервера <b>${esc(L.offer)}</b>, адрес и права уже внутри.</p><button class="b p" data-accept>Подключить</button><h3 class=or>Или другой главный ПК</h3>`:'';
 $('#main').innerHTML=`<div class=page style="display:flex"><div class=big><h1>Подключить этот ПК</h1>${offer}
 <p><b>Уже есть главный ПК?</b> Открой на нём программу. Он появится в этом списке.</p><div id=found><p class=mut>Ищу в сети…</p></div>
 <button class=b data-find>Искать снова</button><p id=jm class=t-err role=alert></p>
 <details><summary>Не нашёлся: ввести адрес или ссылку</summary><div class=ln><input type=text id=jl placeholder="192.168.1.5 или ссылка-приглашение" aria-label="Адрес главного ПК или ссылка" style="flex:1"><button class="b p" data-join>Подключить</button></div><p class=mut>Адрес написан на главном ПК: «Настройки», раздел «Кластер».</p></details>
 <h3 class=or>Создать свой кластер</h3><p class=mut>Этот ПК станет главным, а ты его администратором: он хранит очередь, остальные подключаются к нему. Windows может спросить разрешение для сети: разреши «Частные сети».</p><button class=b data-solo>Сделать этот ПК главным</button>${how}</div></div>`;
 search()}

async function search(){
 const box=$('#found');if(!box)return;box.innerHTML='<p class=mut>Ищу в сети…</p>';
 let l=[];try{l=await loc('find')}catch(e){}
 if(!$('#found'))return;
 box.innerHTML=l.length?l.map(f=>`<div class=ln><span class=sp><b>${esc(f.name)}</b> <span class=mut>${esc(f.addr.replace('http://',''))}</span></span><button class="b p" data-to="${esc(f.addr)}" data-nm="${esc(f.name)}">Подключиться</button></div>`).join(''):'<p class=mut>Главный ПК не найден. Проверь, что он включён, в той же сети и на нём открыта программа.</p>'}

/* Просим главный ПК и ждём, пока там нажмут «Разрешить» */
async function request(addr,name){
 const me=W={secret:hex(20)};
 for(let i=0;i<400&&W===me;i++){
  let r;
  try{r=await loc('ask',{addr,secret:me.secret})}catch(e){if(W!==me)return;welcome();$('#jm').textContent=up(e.message);return}
  if(W!==me)return;
  if(r.state=='ok'){W=null;$('#main').innerHTML='<div class=none>Подключено. Открываю…</div>';return location.reload()}
  if(r.state=='no'){welcome();$('#jm').textContent='На главном ПК запрос отклонили';return}
  if(!$('#acode'))$('#main').innerHTML=`<div class=page style="display:flex"><div class=big><h1>Подтверди на главном ПК</h1><p>На «${esc(name)}» вверху окна появился запрос. Сверь код и нажми «Разрешить».</p><p id=acode style="font-size:40px;letter-spacing:6px"><b>${esc(r.code)}</b></p><button class=b data-cancel>Отмена</button></div></div>`;
  await new Promise(res=>setTimeout(res,1500))}
 if(W===me){welcome();$('#jm').textContent='Ответа нет 10 минут. Попробуй ещё раз'}}

/* раздел «Кластер» в настройках */
function clusterSection(){
 if(!L.joined)return'';
 const main=L.solo,open=(L.lan||[]).length;
 const role=main?'Этот ПК главный':'Этот ПК подключён к главному';
 const addr=main?(open?`<div class=ln><label>Адрес для других</label><span>${esc(L.lan.map(a=>a.replace('http://','')).join(', '))}</span></div><p class=mut>На другом ПК открой программу: этот ПК найдётся сам.</p>`:'<div class=ln><label>Другие ПК</label><button class="b p" data-open>Разрешить подключаться</button></div>')
  :`<div class=ln><label>Главный ПК</label><span>${esc((L.addrs||[]).join(', '))}</span></div>`;
 return`<section><h2>Кластер</h2><div class=ln><label>Роль</label><span>${role}</span></div>${addr}<div class=ln><label>Другой кластер</label><button class=b data-leave>Отключиться и выбрать другой…</button></div><p class=mut>Чтобы вставить чужую ссылку или найти другой главный ПК, сначала отключись. ${main?'Позвать устройство к себе: «Устройства», «Подключить ПК».':''}</p></section>`}

function askLine(){
 return(D.asks||[]).map(a=>`${ic('warn')}<span><b>ПК «${esc(a.name)}»</b> (${esc(a.from)}) просит подключиться. Код <b>${esc(a.code)}</b></span><button class="b p" data-yes=${a.id}>Разрешить</button><button class=b data-no=${a.id}>Отклонить</button>`).join('')}

document.addEventListener('click',async e=>{const c=q=>e.target.closest(q);let x;
 if(c('[data-find]'))search();
 if(x=c('[data-to]'))request(x.dataset.to,x.dataset.nm);
 if(c('[data-cancel]'))welcome();
 if(x=c('[data-yes]')){x.disabled=true;ask(web('answer',{id:x.dataset.yes,ok:true}),'Разрешено, ПК сейчас подключится')}
 if(x=c('[data-no]')){x.disabled=true;ask(web('answer',{id:x.dataset.no,ok:false}),'Отклонено')}
 if(x=c('[data-open]')){x.disabled=true;try{await loc('share');for(let i=0;i<20&&!(L.lan||[]).length;i++){await new Promise(r=>setTimeout(r,500));L.lan=(await loc('state')).lan}screens.set()}catch(e){toast(e.message);x.disabled=false}}
 if(c('[data-leave]'))dlg('Отключиться от кластера?',L.solo?'<p><b>Этот ПК главный.</b> Очередь остановится у всех подключённых ПК, пока этот снова не станет главным.</p><p class=mut>Видео и очередь на диске останутся.</p>':'<p>Этот ПК перестанет считать и отправлять файлы. Незаконченное вернётся в очередь.</p><p class=mut>Видео на диске останутся. Подключиться снова можно в любой момент.</p>','<button class=b data-close>Отмена</button><button class="b p" data-leaveok>Отключиться</button>');
 if(x=c('[data-leaveok]')){x.disabled=true;x.textContent='Отключаюсь…';try{await loc('leave');location.reload()}catch(e){toast(e.message);x.disabled=false;x.textContent='Отключиться'}}
 const a=c('[data-join]'),b=c('[data-solo]'),o=c('[data-accept]');x=a||b||o;if(!x)return;
 const v=a?$('#jl').value.trim():'';
 if(a&&!v)return $('#jl').focus();
 if(a&&!v.includes('/i/'))return request(v,v);
 x.disabled=true;$('#jm').textContent='';
 try{
  if(o)await loc('accept');else if(a)await loc('join',{link:v});else{await loc('solo');await loc('share')}
  $('#main').innerHTML='<div class=none>Подключаюсь…</div>';location.reload()}
 catch(e){$('#jm').textContent=up(e.message);x.disabled=false}});
