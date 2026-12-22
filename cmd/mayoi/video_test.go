package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestMP4WorkspacePreview(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	path := hs.path("a #1.MP4")
	if err := os.WriteFile(path, []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	a.previewFile(path)
	tab := a.activeTab()
	if tab.view == nil || tab.view.video == nil || !tab.transient || len(a.docs) != 0 {
		t.Fatal("MP4 did not open in the workspace preview tab")
	}
	a.openFile(path, true)
	if a.activeTab() != tab || tab.transient || len(a.column().tabs) != 1 {
		t.Fatal("opening the preview did not keep its tab")
	}
	a.split(false)
	if v := a.activeViewer(); v == nil || v.video == nil || v.video == tab.view.video {
		t.Fatal("split did not get its own player")
	}
	h := videoHandler("/key/", path)
	r := httptest.NewRequest(http.MethodGet, "/key/media", nil)
	r.Header.Set("Range", "bytes=4-6")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusPartialContent || w.Body.String() != "456" || w.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("seek returned %d %v %q", w.Code, w.Header(), w.Body.String())
	}
	for _, path := range []string{"/media", "/key/another.mp4"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s returned %d", path, w.Code)
		}
	}
}

func TestVideoFileTypes(t *testing.T) {
	dir := t.TempDir()
	for ext, want := range map[string]string{
		"MP4": "video/mp4", "M4V": "video/mp4", "MoV": "video/quicktime",
		"webm": "video/webm", "ogv": "video/ogg", "mkv": "video/x-matroska",
		"avi": "video/x-msvideo", "mpg": "video/mpeg", "mpeg": "video/mpeg",
		"3gp": "video/3gpp", "3g2": "video/3gpp2",
	} {
		path := filepath.Join(dir, "clip."+ext)
		if !isLocalVideo(path) {
			t.Errorf("no preview for %s", path)
		}
		if icon, _ := fileIcon(paletteFor("", false), path); icon != iconVideo {
			t.Errorf("no video icon for %s", path)
		}
		if err := os.WriteFile(path, []byte("video"), 0600); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		videoHandler("/key/", path).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/key/media", nil))
		if got := w.Header().Get("Content-Type"); got != want {
			t.Errorf("%s MIME type is %q, want %q", ext, got, want)
		}
	}
	if isLocalVideo("clip.m4v.txt") {
		t.Error("text file recognized as a video")
	}
}
