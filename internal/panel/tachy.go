package panel

// Окно Tachyscribe внутри Media Cluster: его же веб-клиент из скачанного пакета.
// Запросы к движку идут через нас, ключ доступа странице не отдаётся.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"mediacluster/internal/agent"
	"mediacluster/internal/asr"
	"mediacluster/internal/fsx"
	"mediacluster/internal/hub"
	"mediacluster/internal/intake"
	"mediacluster/internal/queue"
)

const tachyCSP = "default-src 'none'; script-src 'self'; worker-src blob:; style-src 'self' 'unsafe-inline'; connect-src 'self' blob:; media-src 'self' blob:; img-src 'self' data: blob:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// Добавка к странице Tachyscribe: дорога назад и открытие файла из очереди.
const tachyJS = `'use strict';
(async()=>{
 const a=document.createElement('a');a.href='/';a.textContent='← Media Cluster';a.style.cssText='margin-right:12px;color:inherit';
 document.querySelector('header').prepend(a);
 const id=new URLSearchParams(location.search).get('job');if(!id)return;
 const say=t=>{const e=document.getElementById('error');e.textContent=t;e.hidden=!t};
 // Видео не грузим в память целиком: клиент Tachyscribe умеет читать по адресу кусками.
 const url=location.origin+'/tachy/file?id='+encodeURIComponent(id),own=URL.createObjectURL.bind(URL),post=send;
 URL.createObjectURL=o=>o&&o.url?o.url:own(o);
 send=async(body,name,note)=>post(body.url?await(await fetch(body.url)).blob():body,name,note);
 say('Открываю файл…');
 try{const r=await fetch(url,{method:'HEAD'});if(!r.ok)throw new Error('Файл не на этом ПК или папка не разрешена');say('');
  run({url,name:decodeURIComponent(r.headers.get('X-Name')),type:r.headers.get('Content-Type')||'',size:+r.headers.get('Content-Length')})}
 catch(e){say(e.message)}
})();`

func (p *Panel) tachy(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", tachyCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-cache")
	// Чужая страница не должна ничего отправлять движку от нашего имени.
	if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "same-origin" && s != "none" {
		http.Error(w, "", http.StatusForbidden)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/tachy/")
	switch name {
	case "health", "languages", "inference":
		p.engine(w, r, name)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "", http.StatusMethodNotAllowed)
		return
	}
	switch name {
	case "mc.js":
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write([]byte(tachyJS))
		return
	case "engine.js": // адрес движка странице задаём параметром
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		return
	case "file":
		p.tachyFile(w, r)
		return
	}
	web, err := asr.Web(p.dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if name == "" {
		if r.URL.Query().Get("engine") != "/tachy" {
			q := r.URL.Query()
			q.Set("engine", "/tachy")
			http.Redirect(w, r, "/tachy/?"+q.Encode(), http.StatusSeeOther)
			return
		}
		b, err := os.ReadFile(filepath.Join(web, "index.html"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		h.Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(strings.Replace(string(b), "</body>", `<script src="mc.js"></script></body>`, 1)))
		return
	}
	http.ServeFile(w, r, filepath.Join(web, path.Base(name)))
}

// engine передаёт запрос своему движку или серверу из настроек.
func (p *Panel) engine(w http.ResponseWriter, r *http.Request, name string) {
	addr, key, err := asr.Endpoint(context.WithoutCancel(r.Context()), p.dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	to, err := url.Parse(addr)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	(&httputil.ReverseProxy{Rewrite: func(q *httputil.ProxyRequest) {
		q.SetURL(to)
		q.Out.URL.Path = strings.TrimRight(to.Path, "/") + "/" + name
		q.Out.Header.Del("Cookie")
		q.Out.Header.Del("Origin")
		q.Out.Header.Del("Authorization")
		if key != "" {
			q.Out.Header.Set("Authorization", "Bearer "+key)
		}
	}}).ServeHTTP(w, r)
}

// tachyFile отдаёт оригинал задачи: только этого ПК и только из разрешённых папок.
func (p *Panel) tachyFile(w http.ResponseWriter, r *http.Request) {
	f, err := p.source(r.Context(), r.URL.Query().Get("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("X-Name", url.PathEscape(filepath.Base(f)))
	http.ServeFile(w, r, f)
}

func (p *Panel) source(ctx context.Context, id string) (string, error) {
	c, err := p.hub()
	if err != nil {
		return "", err
	}
	var j queue.Job
	if err := c.Call(ctx, "/api/job", hub.JobReq{ID: id}, &j); err != nil {
		return "", err
	}
	conf, err := agent.Load(p.dir)
	if err != nil {
		return "", err
	}
	if j.Source != conf.Device || !intake.IsVideo(j.Path) || !fsx.Inside(j.Path, conf.Roots) {
		return "", errors.New("файл не на этом ПК или папка не разрешена")
	}
	return j.Path, nil
}
