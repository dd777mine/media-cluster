// Пакет ui: страницы интерфейса. Одни и те же для окна на ПК и для браузера.
package ui

import (
	"embed"
	"encoding/json"
	"errors"
	"net/http"

	"mediacluster/internal/access"
	"mediacluster/internal/queue"
)

//go:embed *.html *.css *.js
var files embed.FS

// Calls — что странице разрешено вызывать у hub.
var Calls = []string{"pulse", "job", "act", "control", "access", "member", "group", "device", "invite", "revoke", "release-put", "answer"}

func headers(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-cache")
}

// Handler раздаёт страницы.
func Handler() http.Handler {
	fs := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "", http.StatusMethodNotAllowed)
			return
		}
		headers(w)
		fs.ServeHTTP(w, r)
	})
}

// Page отдаёт одну страницу по любому адресу.
func Page(w http.ResponseWriter, name string) {
	headers(w)
	b, _ := files.ReadFile(name)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(b)
}

// Reply отвечает странице: данные или понятная причина отказа.
func Reply(w http.ResponseWriter, v any, err error) {
	headers(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		code := http.StatusBadGateway
		switch {
		case errors.Is(err, access.ErrUnknown), errors.Is(err, access.ErrOff):
			code = http.StatusUnauthorized
		case queue.IsRefusal(err), errors.Is(err, access.ErrInvite), errors.Is(err, access.ErrAbsent):
			code = http.StatusBadRequest
		}
		w.WriteHeader(code)
		v = map[string]string{"error": err.Error()}
	}
	json.NewEncoder(w).Encode(v)
}
