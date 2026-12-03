package main

import (
	"context"
	"os"
	"testing"
	"time"

	"mayoi/locales"
)

func TestLSPFormatTimeout(t *testing.T) {
	for _, manual := range []bool{true, false} {
		name := "save"
		if manual {
			name = "manual"
		}
		t.Run(name, func(t *testing.T) {
			hs := withFakeServer(t)
			a := hs.a
			a.settings.AutoSave = false
			a.settings.FormatOnSave = map[string]bool{"fake": true}
			const text = "late formatting\n"
			d := openHover(hs, "timeout.fake", text)
			version, fails := d.buf.Version(), a.fails
			completed := 0
			then := func() { completed++ }
			if manual {
				a.format(d, 200*time.Millisecond, false, then)
			} else {
				a.saveDoc(d.document, then)
			}
			hs.until("formatting to time out", func() bool { return completed == 1 })
			wantFailures := 0
			if manual {
				wantFailures = 1
				if !told(hs, locales.LspFailed(context.DeadlineExceeded.Error())) {
					t.Fatalf("timeout was not shown: %q", hs.tt.Texts())
				}
			}
			if a.fails-fails != wantFailures {
				t.Fatalf("reported %d failures, want %d", a.fails-fails, wantFailures)
			}
			if string(fakeCall(hs, "test/held")) != "true" {
				t.Fatal("the server did not hold the formatting response")
			}
			fakeCall(hs, "test/release")
			hs.settle()
			if d.buf.String() != text || d.buf.Version() != version || completed != 1 || d.dirty() {
				t.Fatalf("late response changed the document or completed twice: %q, %d", d.buf.String(), completed)
			}
			if got, err := os.ReadFile(d.path); err != nil || string(got) != text {
				t.Fatalf("file after timeout: %q, %v", got, err)
			}
		})
	}
}
