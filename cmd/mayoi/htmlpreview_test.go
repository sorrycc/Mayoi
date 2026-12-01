package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mayoi/internal/settings"
	"mayoi/locales"
)

// longLinePage is a page whose table is on one line, too long for the
// editor, as a program may write a report.
func longLinePage() string {
	return "<!doctype html><title>Report</title>\n<table>" +
		strings.Repeat("<tr><td>row</td></tr>", maxLineBytes/20+1) + "</table>\n"
}

func TestHTMLPreviewOfALongLine(t *testing.T) {
	hs := newHarness(t, true)
	a, tt := hs.a, hs.tt
	page := hs.path("report.html")
	if err := os.WriteFile(page, []byte(longLinePage()), 0o644); err != nil {
		t.Fatal(err)
	}
	a.openFile(page, true)
	hs.until("the refusal", func() bool { d := a.activeEditor(); return d != nil && d.sync == syncLoadFailed })
	d := a.activeEditor()
	refusal := locales.FailLongLine("report.html")
	if !errors.Is(d.loadErr, errLongLine) || !tt.HasText(refusal) {
		t.Fatalf("not refused: %v, %q", d.loadErr, tt.Texts())
	}

	// The preview shows the page, and the text stays refused.
	if err := tt.Click("Show Preview (⇧⌘V)"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if d.preview == nil || d.preview.html == nil || tt.HasText(refusal) {
		t.Fatalf("the refusal hides the preview: %q", tt.Texts())
	}
	if _, ok := tt.Find(locales.PreviewLabel("report.html")); !ok {
		t.Fatal("no preview pane")
	}
	if d.sync != syncLoadFailed || d.buf.Len() != 0 {
		t.Fatal("the text was read")
	}

	// The server sends the file, not the empty text the editor has.
	h := d.preview.html
	srv, err := htmlServerFor(a.htmlRoot(d.document))
	if err != nil {
		t.Fatal(err)
	}
	h.srv = srv
	a.htmlRecord(h)
	if _, ok := srv.text(page); ok {
		t.Fatal("an empty text sent in place of the file")
	}
	if changed, _, _ := a.htmlState(h); changed {
		t.Fatal("changed as it loaded")
	}

	// Its source is refused again.
	a.togglePreview()
	hs.settle()
	if d.preview != nil || !tt.HasText(refusal) {
		t.Fatalf("the source shows: %q", tt.Texts())
	}
}

func TestHTMLPreviewOfALongLineRestores(t *testing.T) {
	root := workspaceFixture(t)
	page := filepath.Join(root, "report.html")
	if err := os.WriteFile(page, []byte(longLinePage()), 0o644); err != nil {
		t.Fatal(err)
	}
	s := settings.Default()
	w := s.NewWindow()
	w.Folder = root
	w.Columns = []settings.Column{{Tabs: []settings.Tab{{File: page, Preview: true}}, Active: 0, Weight: 1}}
	a := newApp(&fakeHost{folder: root}, s, w)
	t.Cleanup(a.shutdown)
	tt := ui.NewTester(a.view, 1200, 760)
	hs := &harness{t: t, a: a, tt: tt}
	hs.until("the refusal", func() bool { return a.cols[0].tabs[0].ed.sync == syncLoadFailed })
	d := a.cols[0].tabs[0].ed
	if d.preview == nil || d.preview.html == nil || tt.HasText(locales.FailLongLine("report.html")) {
		t.Fatalf("the preview is not restored: %q", tt.Texts())
	}
	// Turned off, it is remembered off, though the tab is not read.
	a.setPreview(d, false)
	if got := a.window.Columns[0].Tabs[0]; got.Preview {
		t.Fatalf("remembered previewed: %+v", got)
	}
}

// htmlGet fetches a page of a preview's server, failing the test when
// it cannot.
func htmlGet(t *testing.T, c *http.Client, url string, host string) (int, string, string) {
	t.Helper()
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Content-Type"), string(body)
}

func TestHTMLServer(t *testing.T) {
	top := t.TempDir()
	dir := filepath.Join(top, "site")
	files := map[string]string{
		"page.html":       "<h1>你好</h1>",
		"app.js":          "console.log(1)",
		"sub/index.html":  "<p>sub</p>",
		"legacy.html":     "<p>\xc4\xe3\xba\xc3</p>", // GBK, which its meta tag would say
		"../outside.html": "<p>secret</p>",
	}
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := htmlServerFor(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := htmlServerFor(dir); again != s {
		t.Fatal("a second server for the folder")
	}
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	base := "http://" + s.host

	// Without the cookie, with a wrong token, or by another name for the
	// address, it lets nothing out.
	if code, _, _ := htmlGet(t, c, base+"/page.html", ""); code != http.StatusForbidden {
		t.Fatalf("without the cookie: %d", code)
	}
	if code, _, _ := htmlGet(t, c, base+"/__mayoi/open?t=wrong&to=/page.html", ""); code != http.StatusForbidden {
		t.Fatalf("a wrong token: %d", code)
	}
	if code, _, _ := htmlGet(t, c, s.openURL("//example.com/"), ""); code != http.StatusForbidden {
		t.Fatalf("away from the server: %d", code)
	}

	// The address it gives sets the cookie and shows the page, in UTF-8.
	code, typ, body := htmlGet(t, c, s.openURL("/page.html"), "")
	if code != 200 || body != files["page.html"] || typ != "text/html; charset=utf-8" {
		t.Fatalf("opened: %d %q %q", code, typ, body)
	}
	if code, _, _ := htmlGet(t, c, base+"/page.html", "rebound.example"); code != http.StatusForbidden {
		t.Fatalf("by another name: %d", code)
	}
	if _, typ, _ := htmlGet(t, c, base+"/app.js", ""); typ != "text/javascript; charset=utf-8" {
		t.Fatalf("a script is %q", typ)
	}
	// A page in another encoding says it with its meta tag.
	if _, typ, _ := htmlGet(t, c, base+"/legacy.html", ""); typ != "text/html" {
		t.Fatalf("a page in GBK is %q", typ)
	}
	// A folder shows its index, at its address with a slash.
	if code, _, body := htmlGet(t, c, base+"/sub", ""); code != 200 || body != files["sub/index.html"] {
		t.Fatalf("the folder: %d %q", code, body)
	}

	// Out of the folder is not found.
	for _, p := range []string{"/../outside.html", "/..%2Foutside.html", "/..%5Coutside.html", "/sub/..%5C..%5Coutside.html"} {
		if code, _, body := htmlGet(t, c, base+p, ""); code != http.StatusNotFound {
			t.Errorf("%s: %d %q", p, code, body)
		}
	}

	// An editor's unsaved text shows in place of its file, until it goes.
	h := &htmlPreview{srv: s}
	s.setTexts(h, map[string]string{htmlKey(filepath.Join(dir, "page.html")): "<p>unsaved</p>"})
	if _, typ, body := htmlGet(t, c, base+"/page.html", ""); body != "<p>unsaved</p>" || typ != "text/html; charset=utf-8" {
		t.Fatalf("unsaved: %q %q", typ, body)
	}
	s.setTexts(h, nil)
	if _, _, body := htmlGet(t, c, base+"/page.html", ""); body != files["page.html"] {
		t.Fatalf("saved: %q", body)
	}
}

func TestHTMLServerClosesIdleConnections(t *testing.T) {
	idle := htmlIdle
	htmlIdle = 200 * time.Millisecond
	t.Cleanup(func() { htmlIdle = idle })
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "page.html"), []byte("<p>hi</p>"), 0o644)
	s, err := htmlServerFor(dir)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("tcp", s.host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "GET /page.html HTTP/1.1\r\nHost: %s\r\nCookie: %s=%s\r\n\r\n", s.host, s.cookie, htmlToken())
	r := bufio.NewReader(conn)
	resp, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "<p>hi</p>" || resp.Close {
		t.Fatalf("not kept alive: %d %q, close %v", resp.StatusCode, body, resp.Close)
	}
	// Kept alive and asking for nothing more, the connection is closed by
	// the server, not left to the browser.
	start := time.Now()
	conn.SetReadDeadline(start.Add(5 * time.Second))
	if _, err := r.ReadByte(); err != io.EOF {
		t.Fatalf("still open after %v: %v", time.Since(start), err)
	}
}

// htmlDiscard is a response written nowhere, which counts its bytes.
type htmlDiscard struct {
	header http.Header
	code   int
	n      int64
	sum    []byte // its first bytes, to compare
}

func (d *htmlDiscard) Header() http.Header  { return d.header }
func (d *htmlDiscard) WriteHeader(code int) { d.code = code }
func (d *htmlDiscard) Write(b []byte) (int, error) {
	if d.n == 0 {
		d.sum = append(d.sum, b[:min(len(b), 16)]...)
	}
	d.n += int64(len(b))
	return len(b), nil
}

func TestHTMLServerLargeText(t *testing.T) {
	dir := t.TempDir()
	row := `{"id":1,"name":"ok"},` + "\n"
	ascii := strings.Repeat(row, htmlSniff/len(row)+1)[:htmlSniff-1]
	files := map[string]string{
		// Large: its start alone tells, here with a rune across its end.
		"big.json": ascii + "铭" + strings.Repeat(row, (htmlSniffAll+1<<20)/len(row)),
		// Large, and in another encoding from its start.
		"legacy.csv": "\xc4\xe3\xba\xc3\n" + strings.Repeat("a,b\n", htmlSniffAll/4+1),
		// Small: all of it tells, past where a large one's start ends.
		"small.css": ascii + "a{}" + "\n/* \xc4\xe3 */\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := htmlServerFor(dir)
	if err != nil {
		t.Fatal(err)
	}
	get := func(name string) *htmlDiscard {
		req := httptest.NewRequest("GET", "/"+name, nil)
		req.Host = s.host
		req.AddCookie(&http.Cookie{Name: s.cookie, Value: htmlToken()})
		d := &htmlDiscard{header: http.Header{}, code: 200}
		s.ServeHTTP(d, req)
		return d
	}
	for name, want := range map[string]string{
		"big.json":   "application/json; charset=utf-8",
		"legacy.csv": "text/csv",
		"small.css":  "text/css",
	} {
		d := get(name)
		body := files[name]
		if d.code != 200 || d.n != int64(len(body)) || string(d.sum) != body[:16] {
			t.Errorf("%s: %d, %d of %d bytes", name, d.code, d.n, len(body))
		}
		if got := d.header.Get("Content-Type"); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}

	// A large file streams: what it takes does not grow with it.
	big := filepath.Join(dir, "huge.json")
	if err := os.WriteFile(big, []byte(strings.Repeat(row, (16<<20)/len(row))), 0o644); err != nil {
		t.Fatal(err)
	}
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	d := get("huge.json")
	runtime.ReadMemStats(&m1)
	if alloc := m1.TotalAlloc - m0.TotalAlloc; d.n < int64(16<<20-len(row)) || alloc > 4<<20 {
		t.Fatalf("sent %d bytes, taking %d", d.n, alloc)
	}
}

func TestHTMLServerFileNames(t *testing.T) {
	dir := t.TempDir()
	s := &htmlServer{root: dir}
	if p, ok := s.file("/a/b.html"); !ok || p != filepath.Join(dir, "a", "b.html") {
		t.Fatalf("a page: %q %v", p, ok)
	}
	if p, ok := s.file("/"); !ok || p != dir {
		t.Fatalf("the folder: %q %v", p, ok)
	}
	bad := []string{"/a\\..\\..\\x", "/a\x00.html"}
	if runtime.GOOS == "windows" {
		bad = append(bad, "/C:/Windows/win.ini", "/con", "/sub/NUL.html", "/aux.", "/com1.txt", "/page.html:stream")
	}
	for _, name := range bad {
		if p, ok := s.file(name); ok {
			t.Errorf("%q is %q", name, p)
		}
	}
}

func TestHTMLPreview(t *testing.T) {
	hs := newHarness(t, true)
	a, tt := hs.a, hs.tt
	page, style := hs.path("site/index.html"), hs.path("site/style.css")
	os.MkdirAll(filepath.Dir(page), 0o755)
	os.WriteFile(page, []byte(`<link rel="stylesheet" href="style.css"><h1>Hi</h1>`), 0o644)
	os.WriteFile(style, []byte("h1 { color: red }\n"), 0o644)
	a.openFile(style, true)
	hs.settle()
	css := a.activeEditor()
	a.openFile(page, true)
	hs.settle()
	d := a.activeEditor()
	if d == nil || d.preview != nil || !tt.HasText("Show Preview (⇧⌘V)") {
		t.Fatalf("not opened as text: %v", d)
	}
	if err := tt.Click("Show Preview (⇧⌘V)"); err != nil {
		t.Fatal(err)
	}
	hs.until("the preview", func() bool { return d.preview != nil && d.preview.html != nil })
	h := d.preview.html
	if h.view != nil {
		t.Fatal("a web view without a window")
	}
	if got := a.window.Columns[0].Tabs[len(a.window.Columns[0].Tabs)-1]; !got.Preview {
		t.Errorf("preview not remembered: %+v", got)
	}

	// The workspace is the folder served, so that /style.css is its own.
	root := a.htmlRoot(d.document)
	if root != filepath.Clean(hs.root) {
		t.Fatalf("serves %q, not the workspace %q", root, hs.root)
	}
	srv, err := htmlServerFor(root)
	if err != nil {
		t.Fatal(err)
	}
	h.srv = srv
	a.htmlRecord(h)
	if changed, _, _ := a.htmlState(h); changed {
		t.Fatal("changed as it loaded")
	}

	// An edit of the stylesheet restyles the page, and the server sends
	// the unsaved text.
	css.buf.Replace(0, 0, "body { margin: 0 }\n")
	changed, styles, sig := a.htmlState(h)
	if !changed || !styles {
		t.Fatalf("after a style's edit: changed %v, styles %v", changed, styles)
	}
	a.htmlRecord(h)
	if text, ok := srv.text(style); !ok || text != css.buf.String() {
		t.Fatalf("the unsaved style is %q, %v", text, ok)
	}
	if _, ok := srv.text(page); ok {
		t.Fatal("the saved page sent as unsaved")
	}

	// An edit of the page loads it again, whole.
	d.buf.Replace(0, 0, "<!doctype html>\n")
	if changed, styles, sig2 := a.htmlState(h); !changed || styles || sig2 == sig {
		t.Fatalf("after the page's edit: changed %v, styles %v", changed, styles)
	}
	a.htmlRecord(h)

	// Back to its text, the preview stops serving its texts.
	a.togglePreview()
	hs.settle()
	if d.preview != nil {
		t.Fatal("still previewed")
	}
	if _, ok := srv.text(style); ok || h.seen != nil {
		t.Fatal("still serving the unsaved texts")
	}

	// An unsaved document closed loads the page again, from the file.
	h = &htmlPreview{srv: srv}
	a.htmlRecord(h)
	h.seen[&document{}] = htmlSeen{unsaved: true}
	if changed, styles, _ := a.htmlState(h); !changed || styles {
		t.Fatalf("after a document closed unsaved: changed %v, styles %v", changed, styles)
	}
}
