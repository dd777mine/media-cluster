'use strict';
/* Запуск, мышь, клавиши, перетаскивание */
document.addEventListener('click',e=>{
 const c=q=>e.target.closest(q);let x;
 if(!$('#menu').hidden&&!c('#menu')&&!c('[aria-haspopup=menu]')&&!c('[data-a=rowmenu]')&&!c('[data-more]'))$('#menu').hidden=true;
 if(x=c('[data-go]')){go(x.dataset.go);return}
 if(c('[data-close]')){$('#dlg').close();return}
 if(x=c('[data-a]')){A[x.dataset.a]?.(e);return}
 if(x=c('[data-f1]')){S.f=x.dataset.f1;S.cur=-1;$('#scroll').scrollTop=0;refresh();return}
 if(x=c('[data-sort]')){const k=x.dataset.sort;if(S.sort==k){if(S.desc)S.sort=null;S.desc=!S.desc&&!!S.sort}else{S.sort=k;S.desc=0}build();head();paint();return}
 if(x=c('#vwin [data-i]')){const i=+x.dataset.i;if(c('[data-more]')){if(!S.sel.has(V[i].id)){S.sel=new Set([V[i].id])}paint();rowMenu(e);return}pick(i,e)}});
document.addEventListener('dblclick',e=>{const x=e.target.closest('#vwin [data-id]');if(x&&!mob()){const j=J.get(x.dataset.id);open1(j?.out&&DONE.includes(j.st)?'out':'src','open')}});
document.addEventListener('contextmenu',e=>{const x=e.target.closest('#vwin [data-i]');if(!x){if(!/INPUT|TEXTAREA/.test(e.target.tagName))e.preventDefault();return}e.preventDefault();const v=V[x.dataset.i];
 if(v.grp!=null){S.sel=new Set(v.a.map(j=>j.id));selCh()}else if(!S.sel.has(v.id)){S.sel=new Set([v.id]);S.cur=+x.dataset.i;selCh()}rowMenu(e)});
document.addEventListener('input',e=>{if(e.target.id=='q'){S.q=e.target.value;build();paint()}});
document.addEventListener('change',e=>{if(e.target.id=='grp'){S.grp=e.target.value;build();paint()}});
document.addEventListener('keydown',e=>{
 const m=$('#menu'),t=/INPUT|SELECT|TEXTAREA/.test(e.target.tagName),C=e.ctrlKey||e.metaKey,k=e.key;
 if(!m.hidden){const l=$$('button:not(:disabled)',m),i=l.indexOf(document.activeElement);if(k=='ArrowDown'||k=='ArrowUp'){e.preventDefault();l[(i+(k=='ArrowDown'?1:-1)+l.length)%l.length]?.focus()}else if(k=='Escape'||k=='Tab'){e.preventDefault();m.hidden=true;$('#scroll')?.focus()}return}
 if($('#dlg').open||!D.ready)return;
 if(e.altKey&&k>='1'&&k<='4'){e.preventDefault();$$('#nav button')[k-1]?.click();return}
 if(C&&e.code=='KeyO'&&L){e.preventDefault();choose(e.shiftKey);return}
 if(S.scr!='queue'||!J.size)return;
 if(k=='F9'){e.preventDefault();const b=$('[data-a=start]')||$('[data-a=pause]');b?.click();return}
 if(C&&e.code=='KeyF'){e.preventDefault();$('#q').focus();return}
 if(k=='Escape'){if(t)e.target.blur();if(S.q){S.q='';paintBar();build();paint();$('#q').value=''}else if(S.sel.size){S.sel.clear();selCh()}return}
 if(t||!$('#scroll'))return;
 const n=Math.max(1,Math.floor($('#scroll').clientHeight/rh())-2),mv={ArrowDown:1,ArrowUp:-1,PageDown:n,PageUp:-n,Home:-1e9,End:1e9}[k];
 if(C&&(k=='ArrowUp'||k=='ArrowDown')){e.preventDefault();k=='ArrowUp'?A.first():A.lastq()}
 else if(mv&&!e.target.closest('header,.bar')){e.preventDefault();moveTo(S.cur+mv,e)}
 else if((k=='ArrowLeft'||k=='ArrowRight')&&V[S.cur]?.grp!=null){if(V[S.cur].o==(k=='ArrowLeft'))pick(S.cur)}
 else if(C&&e.code=='KeyA'){e.preventDefault();selAll()}
 else if(C&&e.code=='KeyC'&&S.sel.size&&!String(getSelection())){e.preventDefault();A.copyo()}
 else if(k=='Delete'&&S.sel.size)A.del();
 else if(k==' '&&e.target.id=='scroll'){e.preventDefault();A.panel()}
 else if(k=='Enter'&&e.target.id=='scroll'){if(V[S.cur]?.grp!=null)pick(S.cur);else e.shiftKey?A.openo():A.openr()}
 else if(k=='F10'&&e.shiftKey||k=='ContextMenu'){e.preventDefault();const r=$('#vwin .cur')?.getBoundingClientRect();rowMenu({clientX:r?r.left+80:200,clientY:r?r.bottom:200,type:'contextmenu'})}});
addEventListener('resize',()=>{if(D.ready&&S.scr=='queue'&&$('#scroll')){head();paint()}});
document.addEventListener('visibilitychange',()=>{if(!document.hidden&&D.ready)kick()});
matchMedia('(prefers-color-scheme:dark)').addEventListener('change',()=>theme(localStorage.theme));

/* перетаскивание: настоящие пути знает только окно программы */
const wv=window.chrome?.webview;
addEventListener('dragover',e=>{e.preventDefault();if(L?.native&&D.ready)$('#drop').hidden=false});
addEventListener('dragleave',e=>{if(!e.relatedTarget)$('#drop').hidden=true});
addEventListener('drop',e=>{e.preventDefault();$('#drop').hidden=true;if(D.ready&&e.dataTransfer.files.length){if(wv)wv.postMessageWithAdditionalObjects('drop',e.dataTransfer.files);else toast('В браузере путь к файлу не виден. Укажи его через «Добавить»')}});
wv?.addEventListener('message',e=>{const l=e.data.drop||[];if(!l.length)return;if($('#dlg').open&&$('#afound')){AD.paths=[...new Set([...AD.paths,...l])];inspect()}else dlgAdd(l)});

async function local(){try{L={...await loc('state')}}catch(e){L=null}await loadSettings()}
async function start(){
 await local();
 if(L&&!L.joined)return welcome();
 beat()}
/* состояние рабочей части этого ПК меняется редко */
setInterval(async()=>{if(!L?.joined||document.hidden)return;try{const x=await loc('state');Object.assign(L,{agent:x.agent,roots:x.roots,name:x.name,lan:x.lan})}catch{}},5000);
theme(localStorage.theme);start();
