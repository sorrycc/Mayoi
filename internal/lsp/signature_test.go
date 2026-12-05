package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSignatureHelpProtocol(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "MAYOI_FAKE_LSP=1")
	c, err := Start(ctx, Options{Cmd: cmd, RootURI: URI(t.TempDir()), InitOptions: json.RawMessage(`{"signatureHelpProvider":{"triggerCharacters":["(",","],"retriggerCharacters":[")"]}}`)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !c.SignatureHelp() || !slices.Equal(c.SignatureTriggers(), []string{"(", ","}) || !slices.Equal(c.SignatureRetriggers(), []string{")"}) {
		t.Fatal("signature capability negotiation")
	}
	uri := "file:///a.fake"
	c.Open(uri, "fake", "outer(1, ")
	help, err := c.SignatureHelpAt(ctx, uri, Position{Character: 9}, SignatureHelpContext{TriggerKind: 2, TriggerCharacter: ","})
	if err != nil || len(help.Signatures) != 2 || help.ActiveParameter != 1 {
		t.Fatalf("response %+v, %v", help, err)
	}
	help.ActiveSignature = 1
	_, err = c.SignatureHelpAt(ctx, uri, Position{Character: 9}, SignatureHelpContext{TriggerKind: 3, IsRetrigger: true, ActiveSignatureHelp: &help})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := c.Call(ctx, "test/snapshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Initialize struct {
			Capabilities struct {
				TextDocument struct {
					SignatureHelp struct {
						ContextSupport       bool
						SignatureInformation struct {
							ActiveParameterSupport bool
							DocumentationFormat    []string
							ParameterInformation   struct{ LabelOffsetSupport bool }
						}
					}
				}
			}
		}
		SignatureRequests []struct {
			Position Position
			Context  SignatureHelpContext
		}
	}
	if err = json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	cap := got.Initialize.Capabilities.TextDocument.SignatureHelp
	if !cap.ContextSupport || !cap.SignatureInformation.ActiveParameterSupport || !cap.SignatureInformation.ParameterInformation.LabelOffsetSupport || !slices.Equal(cap.SignatureInformation.DocumentationFormat, []string{"markdown", "plaintext"}) {
		t.Fatalf("client capabilities %+v", cap)
	}
	if len(got.SignatureRequests) != 2 || got.SignatureRequests[1].Context.ActiveSignatureHelp.ActiveSignature != 1 || !got.SignatureRequests[1].Context.IsRetrigger {
		t.Fatalf("requests %s", raw)
	}
	t.Logf("raw initialization and requests: %s", raw)
}

func TestSignatureHelpResponses(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		count          int
		invalid        bool
	}{
		{"null", "null", 0, false}, {"empty", `{"signatures":[]}`, 0, false}, {"invalid", `"invalid"`, 0, true},
		{"unicode", `{"signatures":[{"label":"函数(😀, 名字)","parameters":[{"label":[3,5]},{"label":"名字"}],"activeParameter":1,"documentation":{"kind":"markdown","value":"**doc**"}}],"activeSignature":0,"activeParameter":0}`, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.Command(os.Args[0])
			cmd.Env = append(os.Environ(), "MAYOI_FAKE_LSP=1")
			c, err := Start(ctx, Options{Cmd: cmd, RootURI: URI(t.TempDir()), InitOptions: json.RawMessage(`{"signatureHelp":` + tc.response + `}`)})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if c.SignatureHelp() {
				t.Fatal("absent capability enabled")
			}
			help, err := c.SignatureHelpAt(ctx, "file:///a.fake", Position{}, SignatureHelpContext{TriggerKind: 1})
			if (err != nil) != tc.invalid || len(help.Signatures) != tc.count {
				t.Fatalf("help %+v error %v", help, err)
			}
			if tc.count > 0 && (*help.Signatures[0].ActiveParameter != 1 || MarkupText(help.Signatures[0].Documentation) != "**doc**") {
				t.Fatalf("lost response fields: %+v", help)
			}
		})
	}
}

func TestSignatureSnapshotCancellation(t *testing.T) {
	w := &heldWriter{
		entered: make(chan struct{}),
		release: make(chan struct{}),
		closed:  make(chan struct{}),
	}
	t.Cleanup(func() { w.Close() })
	c := &Client{
		in:        w,
		documents: map[string]*syncedDocument{},
		opening:   make(chan struct{}, 1),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 2)
	go func() { _, err := c.OpenRequestContext(ctx, "file:///a.fake", "fake", "old"); done <- err }()
	select {
	case <-w.entered:
	case <-time.After(time.Second):
		t.Fatal("document write did not start")
	}
	queued, drop := context.WithCancel(context.Background())
	drop()
	if _, err := c.OpenRequestContext(queued, "file:///a.fake", "fake", "skipped"); err != context.Canceled {
		t.Fatalf("queued synchronization: %v", err)
	}
	cancel()
	go func() {
		_, err := c.OpenRequestContext(context.Background(), "file:///a.fake", "fake", "new")
		done <- err
	}()
	close(w.release)
	for range 2 {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal("cancellation interrupted document write:", err)
			}
		case <-time.After(time.Second):
			t.Fatal("document synchronization did not finish")
		}
	}
	if doc := c.documents["file:///a.fake"]; doc.text != "new" || doc.version != 2 || !doc.synced {
		t.Fatalf("snapshot order: %+v", doc)
	}
	if err := c.Notify("next", nil); err != nil {
		t.Fatal("cancellation closed the transport:", err)
	}
}

func TestSignatureSnapshotDeadline(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	c := &Client{
		in:        writer,
		documents: map[string]*syncedDocument{},
		opening:   make(chan struct{}, 1),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.OpenRequestContext(ctx, "file:///a.fake", "fake", "blocked"); err != context.DeadlineExceeded {
		t.Fatalf("blocked synchronization: %v", err)
	}
}

func TestSignatureRequestCancellation(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	stop := time.AfterFunc(5*time.Second, func() { reader.CloseWithError(context.DeadlineExceeded) })
	defer stop.Stop()
	c := &Client{
		in:      writer,
		waiting: map[int]chan response{},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := c.SignatureHelpAt(ctx, "file:///a.fake", Position{}, SignatureHelpContext{TriggerKind: 1})
		done <- err
	}()
	r := bufio.NewReader(reader)
	readHeader := func() int {
		t.Helper()
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		var n int
		if _, err := fmt.Sscanf(line, "Content-Length: %d", &n); err != nil {
			t.Fatal(err)
		}
		if line, err := r.ReadString('\n'); err != nil || line != "\r\n" {
			t.Fatalf("frame separator %q: %v", line, err)
		}
		return n
	}
	readBody := func(n int) message {
		t.Helper()
		data := make([]byte, n)
		if _, err := io.ReadFull(r, data); err != nil {
			t.Fatal("signature cancellation interrupted a frame:", err)
		}
		var m message
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	// The header has reached the server; the body cannot finish until it reads.
	n := readHeader()
	cancel()
	if m := readBody(n); m.Method != "textDocument/signatureHelp" {
		t.Fatalf("request method %q", m.Method)
	}
	select {
	case err := <-done:
		if err != context.Canceled {
			t.Fatalf("cancelled request: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("signature request did not observe cancellation after its frame finished")
	}
	if m := readBody(readHeader()); m.Method != "$/cancelRequest" {
		t.Fatalf("cancellation method %q", m.Method)
	}
	go func() { done <- c.Notify("next", nil) }()
	if m := readBody(readHeader()); m.Method != "next" {
		t.Fatalf("next method %q", m.Method)
	}
	if err := <-done; err != nil {
		t.Fatal("reusing connection:", err)
	}
	if len(c.waiting) != 0 {
		t.Fatal("cancelled signature request leaked")
	}
}

func TestSignatureQueuedRequestCancellation(t *testing.T) {
	w := &heldWriter{
		entered: make(chan struct{}),
		release: make(chan struct{}),
		closed:  make(chan struct{}),
	}
	t.Cleanup(func() { w.Close() })
	c := &Client{
		in:      w,
		waiting: map[int]chan response{},
	}
	owner := make(chan error, 1)
	go func() { owner <- c.Notify("owner", nil) }()
	select {
	case <-w.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first writer did not start")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	queued := make(chan error, 1)
	go func() {
		_, err := c.SignatureHelpAt(ctx, "file:///a.fake", Position{}, SignatureHelpContext{TriggerKind: 1})
		queued <- err
	}()
	drop := time.AfterFunc(50*time.Millisecond, cancel)
	defer drop.Stop()
	select {
	case err := <-queued:
		if err != context.Canceled {
			t.Fatalf("queued signature request: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("queued signature request did not observe cancellation")
	}
	close(w.release)
	if err := <-owner; err != nil {
		t.Fatal("cancellation interrupted the other writer:", err)
	}
	if err := c.Notify("next", nil); err != nil {
		t.Fatal("reusing connection:", err)
	}
	if strings.Contains(w.String(), "textDocument/signatureHelp") || len(c.waiting) != 0 {
		t.Fatal("queued signature request was not dropped")
	}
}

func TestSignatureRequestDeadline(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	c := &Client{
		in:      writer,
		waiting: map[int]chan response{},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := c.SignatureHelpAt(ctx, "file:///a.fake", Position{}, SignatureHelpContext{TriggerKind: 1})
		done <- err
	}()
	select {
	case err := <-done:
		if err != context.DeadlineExceeded {
			t.Fatalf("blocked signature request: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("signature write ignored its deadline")
	}
	if len(c.waiting) != 0 {
		t.Fatal("timed-out signature request leaked")
	}
}
