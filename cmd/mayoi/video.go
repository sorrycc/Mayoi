package main

import (
	"crypto/rand"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/remote"
	"mayoi/locales"
)

var videoTypes = map[string]string{
	"mp4": "video/mp4", "m4v": "video/mp4",
	"mov": "video/quicktime", "webm": "video/webm", "ogv": "video/ogg",
	"mkv": "video/x-matroska", "avi": "video/x-msvideo",
	"mpg": "video/mpeg", "mpeg": "video/mpeg",
	"3gp": "video/3gpp", "3g2": "video/3gpp2",
}

func videoType(path string) string {
	return videoTypes[strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))]
}

func isLocalVideo(path string) bool {
	return !remote.Is(path) && videoType(path) != ""
}

type videoPlayer struct {
	page   *mygo.WebView
	server *http.Server
}

func (p *videoPlayer) close() {
	if p.page != nil {
		p.page.Destroy()
		p.page = nil
	}
	if p.server != nil {
		p.server.Close()
		p.server = nil
	}
}

func (a *app) videoView(c *ui.Context, v *viewer, name string) {
	p := v.video
	h, ok := a.host.(*desktop)
	if ok && h.f != nil && h.f.win != nil {
		if p.page != nil && p.page.Window() != h.f.win {
			p.close()
		}
		if p.page == nil && v.err == "" {
			if err := p.open(h.f.win, v.path); err != nil {
				p.close()
				v.err = err.Error()
			}
		}
	}
	if v.err != "" {
		ui.Text(c, locales.FailOpen(name, v.err)).TextColor(a.pal.dangerFg).Padding(12, 16)
		return
	}
	if p.page == nil {
		return
	}
	ui.WebView(c.Key("video"), p.page).Bind(&v.pane).Label(locales.PreviewLabel(name)).Grow(1)
}

func (p *videoPlayer) open(win *mygo.Window, path string) error {
	page, err := win.NewWebView(mygo.WebViewOptions{})
	if err != nil {
		return err
	}
	p.page = page
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	// Give the system player byte ranges for just this file, without granting
	// a page file access or putting a workspace path in a URL.
	base := "/" + rand.Text() + "/"
	p.server = &http.Server{Handler: videoHandler(base, path), ReadHeaderTimeout: 5 * time.Second}
	go p.server.Serve(listener)
	return page.Page().LoadURL("http://" + listener.Addr().String() + base)
}

func videoHandler(base, path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		switch r.URL.Path {
		case base:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, videoHTML)
		case base + "media":
			if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
				http.NotFound(w, r)
				return
			}
			f, err := os.Open(path)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer f.Close()
			info, err := f.Stat()
			if err != nil || !info.Mode().IsRegular() {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", videoType(path))
			w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
			http.ServeContent(w, r, filepath.Base(path), info.ModTime(), f)
		default:
			http.NotFound(w, r)
		}
	})
}

const videoHTML = `<!doctype html><meta charset="utf-8">
<style>
html,body,video{width:100%;height:100%;margin:0;background:black;color:white}
video{display:block;object-fit:contain}p{position:absolute;top:40%;width:100%;text-align:center;font:menu}
</style>
<video controls playsinline preload="metadata"></video><p role="alert" hidden></p>
<script>
const video = document.querySelector('video');
video.onerror = () => {
  const message = document.querySelector('p');
  message.textContent = video.error.message || 'MediaError ' + video.error.code;
  message.hidden = false;
};
video.src = 'media';
document.addEventListener('visibilitychange', () => { if (document.hidden) video.pause(); });
</script>`
