'use strict';
{const $=q=>document.querySelector(q);
if(matchMedia('(prefers-color-scheme:dark)').matches)document.documentElement.dataset.theme='dark';
const code=location.pathname.split('/').pop(),get=location.origin+'/get/'+code+'/';
$('#win').href=get+'windows';
$('#cmd').textContent='curl -fo media-cluster '+get+'linux && chmod +x media-cluster && ./media-cluster install';
if(/Android|iPhone|iPad/.test(navigator.userAgent)){$('#pc').before($('#web'));$('#go').classList.add('p');$('#win').classList.remove('p')}
$('#name').value=/iPhone|iPad/.test(navigator.userAgent)?'iPhone':/Android/.test(navigator.userAgent)?'Телефон':'Браузер';
$('#go').onclick=async()=>{const b=$('#go');b.disabled=true;$('#msg').textContent='';
 try{const r=await fetch('/web/join',{method:'POST',headers:{'X-Mc':'1'},body:JSON.stringify({code:location.pathname.split('/').pop(),name:$('#name').value})});
  if(r.ok){location.replace('/');return}$('#msg').textContent=(await r.json()).error}catch{$('#msg').textContent='Сервер не отвечает'}
 b.disabled=false}}
