// Полигон: окно, которое показывает настоящие пути перетащенных файлов и папок.
package main

import (
	"flag"
	"fmt"
	"os"

	"mediacluster/internal/window"
)

const page = `<!doctype html><meta charset=utf-8><title>Media Cluster</title>
<style>:root{color-scheme:light dark}body{font:15px "Segoe UI",system-ui;margin:0;height:100vh;display:grid;grid-template-rows:auto 1fr}
#z{margin:16px;border:2px dashed #8888;border-radius:10px;padding:28px;text-align:center}#z.on{border-color:#1b5fc1;background:#1b5fc122}
ul{margin:0 16px 16px;padding:0;list-style:none;overflow:auto}li{padding:7px 4px;border-top:1px solid #8883;word-break:break-all}small{opacity:.7}</style>
<div id=z>Перетащи сюда файлы или папки<br><small>Проверка окна: ничего не копируется и не запускается</small></div><ul id=l></ul>
<script>
const z=document.querySelector('#z'),l=document.querySelector('#l');
addEventListener('dragover',e=>{e.preventDefault();z.className='on'});
addEventListener('dragleave',()=>z.className='');
addEventListener('drop',e=>{e.preventDefault();z.className='';chrome.webview.postMessageWithAdditionalObjects('drop',e.dataTransfer.files)});
chrome.webview.addEventListener('message',e=>{for(const p of e.data){const i=document.createElement('li');i.textContent=(p.dir?'Папка: ':'Файл: ')+p.path;l.prepend(i)}});
</script>`

type item struct {
	Path string `json:"path"`
	Dir  bool   `json:"dir"`
}

func main() {
	data := flag.String("data", "", "папка WebView2")
	flag.Parse()
	err := window.Run(window.Options{Title: "Media Cluster: проверка окна", HTML: page, DataDir: *data, Width: 820, Height: 560,
		Message: func(_ string, paths []string) any {
			out := []item{}
			for _, p := range paths {
				st, err := os.Stat(p)
				out = append(out, item{p, err == nil && st.IsDir()})
				fmt.Println(p)
			}
			return out
		}})
	if err != nil {
		fmt.Println("ОШИБКА:", err)
		os.Exit(1)
	}
}
