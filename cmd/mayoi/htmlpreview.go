package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/bg"
	"mayoi/internal/remote"
	"mayoi/internal/vfs"
	"mayoi/locales"
)

// isHTML reports whether a document is a web page, which previews in the
// system's web view.
func isHTML(d *document) bool {
	if d.path == "" {
		return false
	}
	ext := strings.ToLower(filepath.Ext(d.path))
	return ext == ".html" || ext == ".htm"
}

// htmlShowsUnread reports whether an editor previews its page though its
// text was not read, for a line too long for the editor: the preview takes
// the file from the disk, and the web view lays the line out, not the
// editor, whose text stays refused.
func htmlShowsUnread(d *editor) bool {
	return d.preview != nil && d.preview.html != nil && d.sync == syncLoadFailed && errors.Is(d.loadErr, errLongLine)
}

// htmlDelay is how long after the last edit a page's preview loads it
// again.
const htmlDelay = 300 * time.Millisecond

// htmlServeMax is the largest file the preview's server sends.
const htmlServeMax = 256 << 20

// htmlIdle is how long the preview's server keeps a connection that asks
// for nothing: a browser the page was opened in keeps its own for minutes.
var htmlIdle = 30 * time.Second

// htmlPreview is the preview of a web page: the page, as a server of this
// machine serves it from its folder, in a web view of the window, loaded
// again a moment after an edit of a file of the folder. The web view is
// made as the preview first shows, so that Mayoi starts no web engine
// until a page is previewed.
type htmlPreview struct {
	srv *htmlServer
	// view is the web view, of window win, and page the address of the
	// document in the server.
	view *mygo.WebView
	win  *mygo.Window
	page string
	err  string
	// seen are the open documents of the folder as the page last loaded,
	// and wait the timer of the next load, set at sig, the versions of
	// the documents then.
	seen map[*document]htmlSeen
	wait *time.Timer
	sig  uint64
}

// htmlSeen is a document as the page last loaded: its version, and
// whether the server sent its text, unsaved, in place of its file.
type htmlSeen struct {
	version uint64
	unsaved bool
}

// close destroys the web view, which ends the page's processes, and
// stops serving the texts of the preview's documents.
func (h *htmlPreview) close() {
	if h.wait != nil {
		h.wait.Stop()
		h.wait = nil
	}
	if h.view != nil {
		if !h.view.IsDestroyed() {
			h.view.Destroy()
		}
		h.view, h.win = nil, nil
	}
	if h.srv != nil {
		h.srv.setTexts(h, nil)
	}
	h.seen = nil
}

// htmlRoot is the folder a page's preview serves: the workspace, when it
// holds the page, so that addresses from / reach its files, else the
// page's own folder.
func (a *app) htmlRoot(d *document) string {
	if a.root != "" && remote.Contains(remote.Clean(a.root), d.path) {
		return remote.Clean(a.root)
	}
	return remote.Dir(d.path)
}

// htmlWindow is the window the app shows in, nil without one, as in the
// tests.
func (a *app) htmlWindow() *mygo.Window {
	if h, ok := a.host.(*desktop); ok && h.f != nil {
		return h.f.win
	}
	return nil
}

// htmlOpen loads the page of a preview in its web view, making the web
// view in win first, and again when the page moved: to another window,
// another folder or another name.
func (a *app) htmlOpen(v *viewer, win *mygo.Window) {
	h, d := v.html, v.doc
	root := a.htmlRoot(d)
	rel, err := remote.Rel(root, d.path)
	if err != nil {
		h.err = err.Error()
		return
	}
	page := (&url.URL{Path: "/" + filepath.ToSlash(rel)}).EscapedPath()
	if h.view != nil && h.win == win && h.srv.root == root && h.page == page {
		return
	}
	if h.view != nil && (h.win != win || h.srv.root != root) {
		h.close()
	}
	if h.srv == nil || h.srv.root != root {
		if h.srv != nil {
			h.srv.setTexts(h, nil)
		}
		srv, err := htmlServerFor(root)
		if err != nil {
			h.err = err.Error()
			return
		}
		h.srv = srv
	}
	if h.view == nil {
		wv, err := win.NewWebView(mygo.WebViewOptions{})
		if err != nil {
			h.err = err.Error()
			return
		}
		host := h.srv.host
		wv.Page().OnWillNavigate(func(e *mygo.NavigateEvent) { htmlNavigate(host, e) })
		wv.Page().OnRenderProcessGone(func(string) { wv.Page().Reload() })
		h.view, h.win = wv, win
	}
	h.page = page
	a.htmlRecord(h)
	if err := h.view.Page().LoadURL(h.srv.openURL(page)); err != nil {
		h.err = err.Error()
	}
}

// htmlNavigate keeps a preview's page on the server: a link out of it
// opens in the browser, as one clicked, and the page stays.
func htmlNavigate(host string, e *mygo.NavigateEvent) {
	u, err := url.Parse(e.URL)
	if err != nil {
		e.PreventDefault()
		return
	}
	scheme := strings.ToLower(u.Scheme)
	switch {
	case scheme == "about" || scheme == "data" || scheme == "blob":
		return
	case scheme == "http" && u.Host == host:
		return
	}
	e.PreventDefault()
	if e.UserInitiated && (scheme == "http" || scheme == "https" || scheme == "mailto") {
		go mygo.Shell.OpenExternal(e.URL)
	}
}

// htmlState compares the open documents of a preview's folder with what
// the page last loaded: whether one changed, or one unsaved closed,
// whether those are stylesheets only, and the versions now.
func (a *app) htmlState(h *htmlPreview) (changed, styles bool, sig uint64) {
	styles = true
	for _, d := range a.docs {
		if d.path == "" || d.unread() || !remote.Contains(h.srv.root, d.path) {
			// Of one not read, its file is what the page has.
			continue
		}
		ver := d.buf.Version()
		sig = sig*31 + ver + 1
		s, ok := h.seen[d]
		if ok && s.version == ver || !ok && ver == d.saved {
			// As loaded, or opened since and as its file is.
			continue
		}
		changed = true
		if !strings.EqualFold(filepath.Ext(d.path), ".css") {
			styles = false
		}
	}
	for d, s := range h.seen {
		if s.unsaved && !slices.Contains(a.docs, d) {
			// Closed unsaved: its file is what the page has now.
			changed, styles = true, false
		}
	}
	return changed, styles, sig
}

// htmlRecord notes the open documents of a preview's folder as the page
// loads now, and has the server send the texts of those unsaved.
func (a *app) htmlRecord(h *htmlPreview) {
	seen := map[*document]htmlSeen{}
	texts := map[string]string{}
	for _, d := range a.docs {
		if d.path == "" || d.unread() || !remote.Contains(h.srv.root, d.path) {
			// One not read has no text but its file's.
			continue
		}
		unsaved := d.buf.Version() != d.saved
		seen[d] = htmlSeen{version: d.buf.Version(), unsaved: unsaved}
		if unsaved {
			texts[htmlKey(d.path)] = d.buf.String()
		}
	}
	h.seen = seen
	h.srv.setTexts(h, texts)
}

// htmlRestyle loads the page's own stylesheets again, each replaced as
// its new one loads, so that the page keeps its state and does not flash.
const htmlRestyle = `for (const l of document.querySelectorAll('link[rel~="stylesheet"][href]')) {
  const u = new URL(l.href, location.href);
  if (u.origin !== location.origin) continue;
  u.searchParams.set("mayoi-reload", Date.now());
  const n = l.cloneNode();
  n.href = u.href;
  n.onload = n.onerror = () => l.remove();
  l.after(n);
}`

// followHTML loads a preview's page again a moment after the last edit
// of a document of its folder: its stylesheets alone when only those
// changed, else the whole page, which keeps where it was scrolled.
func (a *app) followHTML(v *viewer) {
	h := v.html
	if h.view == nil || h.wait != nil {
		return
	}
	changed, _, sig := a.htmlState(h)
	if !changed {
		return
	}
	h.sig = sig
	var fire func()
	fire = func() {
		a.post(func() {
			h.wait = nil
			if h.view == nil {
				return
			}
			changed, styles, sig := a.htmlState(h)
			switch {
			case !changed:
			case sig != h.sig:
				// Edited since: wait for the edits to stop.
				h.sig = sig
				h.wait = time.AfterFunc(htmlDelay, fire)
			default:
				a.htmlRecord(h)
				pg := h.view.Page()
				if !styles {
					pg.Reload()
					return
				}
				// Eval waits for the page, away from the UI thread.
				bg.Go(func() {
					defer recoverCrash()
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					pg.EvalContext(ctx, htmlRestyle)
				})
			}
		})
	}
	h.wait = time.AfterFunc(htmlDelay, fire)
}

// htmlView is the pane of a page's preview: the web view, or why it
// cannot show.
func (a *app) htmlView(c *ui.Context, v *viewer, name string) {
	p := a.pal
	h := v.html
	if win := a.htmlWindow(); win != nil && h.err == "" {
		a.htmlOpen(v, win)
	}
	a.followHTML(v)
	ui.Column(c.Key("html")).Bind(&v.pane).Fill().AlignItems(ui.Stretch).Background(p.editor).
		Focusable().FocusRing(false).Label(locales.PreviewLabel(name)).Children(func() {
		switch {
		case h.err != "":
			ui.Column(c).Grow(1).Center().Padding(24).Children(func() {
				ui.Icon(c, iconFileCode).FontSize(32).TextColor(p.faint)
				ui.Text(c, locales.PluginWebviewFailed(h.err)).FontSize(13).TextColor(p.muted).
					TextAlign(ui.Center).Margin(12, 0, 0, 0).MaxWidth(420)
			})
		case h.view != nil:
			ui.WebView(c.Key("page"), h.view).Grow(1)
		}
	})
}

// htmlInBrowser opens a preview's page in the browser, which the server
// lets in as it does the preview.
func (a *app) htmlInBrowser(h *htmlPreview) {
	if h.srv == nil || h.page == "" {
		return
	}
	u := h.srv.openURL(h.page)
	go mygo.Shell.OpenExternal(u)
}

// closeHTMLPreviews closes the web views of the app's page previews, as
// its project closes and its window stays.
func (a *app) closeHTMLPreviews() {
	for _, t := range a.editorTabs() {
		if t.ed != nil && t.ed.preview != nil && t.ed.preview.html != nil {
			t.ed.preview.html.close()
		}
	}
}

// The server

// htmlServer serves the files of a folder to the previews of its pages,
// at an address of this machine that the web view does not trust: a page
// calls no method of Mayoi's and gets no permission it did not ask for.
// It answers requests that name its address, which keeps out pages of
// other names that point at it, and that carry its cookie, which the
// address openURL gives sets.
type htmlServer struct {
	root   string
	host   string // 127.0.0.1:port
	cookie string
	mu     sync.Mutex
	// texts are the unsaved documents' texts of each preview, by their
	// keys, which it sends in place of their files.
	texts map[*htmlPreview]map[string]string
}

// htmlServers are the servers, by their folders, made as a preview of a
// page of each first shows, and kept until Mayoi quits.
var htmlServers = struct {
	sync.Mutex
	token  string
	byRoot map[string]*htmlServer
}{byRoot: map[string]*htmlServer{}}

// htmlServerFor returns the server of a folder, starting it the first
// time.
func htmlServerFor(root string) (*htmlServer, error) {
	htmlServers.Lock()
	defer htmlServers.Unlock()
	if s := htmlServers.byRoot[root]; s != nil {
		return s, nil
	}
	if htmlServers.token == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		htmlServers.token = hex.EncodeToString(b)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	s := &htmlServer{
		root:   root,
		host:   ln.Addr().String(),
		cookie: "mayoi-preview-" + port,
		texts:  map[*htmlPreview]map[string]string{},
	}
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: htmlIdle}
	go srv.Serve(ln)
	htmlServers.byRoot[root] = s
	return s, nil
}

func htmlToken() string {
	htmlServers.Lock()
	defer htmlServers.Unlock()
	return htmlServers.token
}

// openURL is the address that lets a web view in, its cookie set, and
// then shows the page at page, an escaped path of the server.
func (s *htmlServer) openURL(page string) string {
	q := url.Values{"t": {htmlToken()}, "to": {page}}
	return "http://" + s.host + "/__mayoi/open?" + q.Encode()
}

// setTexts has the server send the unsaved texts of a preview, nil for
// none.
func (s *htmlServer) setTexts(h *htmlPreview, texts map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if texts == nil {
		delete(s.texts, h)
		return
	}
	s.texts[h] = texts
}

// text returns the unsaved text of the file at p, if a preview has one.
func (s *htmlServer) text(p string) (string, bool) {
	k := htmlKey(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, texts := range s.texts {
		if t, ok := texts[k]; ok {
			return t, true
		}
	}
	return "", false
}

// htmlKey is a path as the server knows it: clean, and in lower case on
// Windows, whose names are.
func htmlKey(p string) string {
	p = remote.Clean(p)
	if runtime.GOOS == "windows" && !remote.Is(p) {
		p = strings.ToLower(p)
	}
	return p
}

// htmlDevices are the names Windows takes as devices in any folder.
var htmlDevices = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true, "CONIN$": true, "CONOUT$": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true}

// file returns the path of the file an address names, false for one out
// of the folder or that no file can have.
func (s *htmlServer) file(urlPath string) (string, bool) {
	rel := path.Clean("/" + urlPath)
	if strings.ContainsAny(rel, "\\\x00") {
		return "", false
	}
	if runtime.GOOS == "windows" && !remote.Is(s.root) {
		if strings.Contains(rel, ":") {
			return "", false
		}
		for seg := range strings.SplitSeq(rel, "/") {
			name, _, _ := strings.Cut(strings.ToUpper(strings.TrimRight(seg, ". ")), ".")
			if htmlDevices[name] {
				return "", false
			}
		}
	}
	if rel == "/" {
		return s.root, true
	}
	p := remote.Join(s.root, strings.TrimPrefix(rel, "/"))
	return p, remote.Contains(s.root, p)
}

func (s *htmlServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != s.host {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	token := htmlToken()
	if r.URL.Path == "/__mayoi/open" {
		q := r.URL.Query()
		to := q.Get("to")
		if q.Get("t") != token || !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: s.cookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, to, http.StatusFound)
		return
	}
	if c, err := r.Cookie(s.cookie); err != nil || c.Value != token {
		http.Error(w, "Open this page from Mayoi's preview.", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	p, ok := s.file(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if t, ok := s.text(p); ok {
		// An editor's text is UTF-8.
		htmlServe(w, r, p, time.Time{}, strings.NewReader(t), true)
		return
	}
	info, err := vfs.Stat(p)
	if err == nil && info.IsDir() {
		if !strings.HasSuffix(r.URL.Path, "/") {
			http.Redirect(w, r, r.URL.EscapedPath()+"/", http.StatusMovedPermanently)
			return
		}
		p = remote.Join(p, "index.html")
		if t, ok := s.text(p); ok {
			htmlServe(w, r, p, time.Time{}, strings.NewReader(t), true)
			return
		}
		info, err = vfs.Stat(p)
	}
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	if info.Size() > htmlServeMax {
		http.Error(w, "Too Large", http.StatusRequestEntityTooLarge)
		return
	}
	if remote.Is(p) {
		// A host's file comes whole, in one round trip.
		_, data, err := vfs.ReadFileInfo(p, htmlServeMax)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		htmlServe(w, r, p, info.ModTime(), bytes.NewReader(data), htmlTextFile(p) && utf8.Valid(data))
		return
	}
	// A file of this machine streams, in ranges as asked, so that a large
	// one takes no more memory than a small one.
	f, err := os.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	utf := false
	if htmlTextFile(p) {
		if utf, err = htmlUTF8(f, info.Size()); err != nil {
			http.NotFound(w, r)
			return
		}
	}
	htmlServe(w, r, p, info.ModTime(), f, utf)
}

// htmlServe sends a file, its type from its name, with the charset of
// text in UTF-8, or from its first bytes when the name says nothing.
func htmlServe(w http.ResponseWriter, r *http.Request, p string, mod time.Time, content io.ReadSeeker, utf bool) {
	if t := htmlContentType(p, utf); t != "" {
		w.Header().Set("Content-Type", t)
	}
	http.ServeContent(w, r, path.Base(filepath.ToSlash(p)), mod, content)
}

// htmlSniffAll is the largest text file all of whose bytes tell whether
// it is UTF-8; of a larger one, its first htmlSniff bytes do.
const (
	htmlSniffAll = 1 << 20
	htmlSniff    = 64 << 10
)

// htmlUTF8 reports whether a text file of size bytes is UTF-8, reading
// all of a small one, and the start of a larger one: the output of a
// program, such as JSON, which is always UTF-8, or a bundle of scripts.
// It leaves f at its start.
func htmlUTF8(f io.ReadSeeker, size int64) (bool, error) {
	n := size
	if size > htmlSniffAll {
		n = htmlSniff
	}
	head := make([]byte, n)
	m, err := io.ReadFull(f, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return false, err
	}
	head = head[:m]
	if size > htmlSniffAll {
		// The start may end within a rune, whose bytes are left out.
		for i := 1; i < utf8.UTFMax && i <= len(head); i++ {
			if utf8.RuneStart(head[len(head)-i]) {
				if !utf8.FullRune(head[len(head)-i:]) {
					head = head[:len(head)-i]
				}
				break
			}
		}
	}
	_, err = f.Seek(0, io.SeekStart)
	return utf8.Valid(head), err
}

// htmlTypes are the types of the files of the web, whatever the system
// says: Windows' registry may call a script text/plain, which a module
// script cannot be.
var htmlTypes = map[string]string{
	".html": "text/html", ".htm": "text/html", ".css": "text/css",
	".js": "text/javascript", ".mjs": "text/javascript", ".cjs": "text/javascript",
	".json": "application/json", ".map": "application/json", ".webmanifest": "application/manifest+json",
	".svg": "image/svg+xml", ".xml": "application/xml", ".txt": "text/plain", ".md": "text/markdown", ".csv": "text/csv",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".avif": "image/avif", ".ico": "image/x-icon", ".bmp": "image/bmp",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".mp4": "video/mp4", ".webm": "video/webm", ".mp3": "audio/mpeg", ".wav": "audio/wav", ".ogg": "audio/ogg",
	".wasm": "application/wasm", ".pdf": "application/pdf",
}

// htmlTextFile reports whether a file is text, whose charset the server
// tells when it is UTF-8.
func htmlTextFile(p string) bool {
	t := htmlTypes[strings.ToLower(path.Ext(filepath.ToSlash(p)))]
	return strings.HasPrefix(t, "text/") || strings.HasSuffix(t, "json") || strings.HasSuffix(t, "xml")
}

// htmlContentType is the type of a file of the server by its name, "" when
// the name says nothing, with the charset of text in UTF-8. A page's meta
// tag then says the charset only of a file in another encoding.
func htmlContentType(p string, utf bool) string {
	ext := strings.ToLower(path.Ext(filepath.ToSlash(p)))
	t := htmlTypes[ext]
	if t == "" {
		t = mime.TypeByExtension(ext)
	}
	if t != "" && utf && !strings.Contains(t, "charset") && htmlTextFile(p) {
		t += "; charset=utf-8"
	}
	return t
}
