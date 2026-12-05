// Package lsp is a client of the Language Server Protocol: it starts a
// server, speaks JSON-RPC with it over its standard input and output, and
// keeps it told of the documents open. The app asks it for diagnostics,
// hovers, definitions, completions and formatting.
package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Position is a place in a document: a line and a character in UTF-16
// code units, both from 0.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// Range is a run of a document.
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Location is a range of a document of a URI.
type Location struct {
	URI   string `json:"uri"`
	Range Range  `json:"range"`
}

// Diagnostic is a problem a server found.
type Diagnostic struct {
	Range    Range           `json:"range"`
	Severity int             `json:"severity,omitempty"` // 1 error, 2 warning, 3 info, 4 hint
	Code     json.RawMessage `json:"code,omitempty"`
	Source   string          `json:"source,omitempty"`
	Message  string          `json:"message"`
}

// TextEdit replaces a range with text.
type TextEdit struct {
	Range        Range  `json:"range"`
	NewText      string `json:"newText"`
	AnnotationID string `json:"annotationId,omitempty"`
}

// CompletionItem is a completion a server offers.
type CompletionItem struct {
	Label               string     `json:"label"`
	Kind                int        `json:"kind,omitempty"`
	Detail              string     `json:"detail,omitempty"`
	InsertText          string     `json:"insertText,omitempty"`
	TextEdit            *TextEdit  `json:"textEdit,omitempty"`
	FilterText          string     `json:"filterText,omitempty"`
	SortText            string     `json:"sortText,omitempty"`
	AdditionalTextEdits []TextEdit `json:"additionalTextEdits,omitempty"`
	// InsertTextFormat is 2 for a snippet.
	InsertTextFormat int `json:"insertTextFormat,omitempty"`
}

type CompletionContext struct {
	TriggerKind      int    `json:"triggerKind"`
	TriggerCharacter string `json:"triggerCharacter,omitempty"`
}

type CompletionList struct {
	Items        []CompletionItem `json:"items"`
	IsIncomplete bool             `json:"isIncomplete"`
}

// Handlers are what the client does with what the server sends unasked.
type Handlers struct {
	// Diagnostics replaces the diagnostics of a document.
	Diagnostics func(uri string, items []Diagnostic)
	// Log is a message of the server's, and of the client's about it.
	Log func(level, msg string)
	// Notification receives notifications not otherwise handled by the client.
	Notification func(method string, params json.RawMessage)
}

// Options start a client.
type Options struct {
	// Cmd runs the server; its standard input and output are the client's.
	Cmd *exec.Cmd
	// Stdin, when set, is what writes to Cmd's standard input, which Cmd
	// reads from a pipe of the caller's, as a command of an SSH host does.
	Stdin io.WriteCloser
	// RootURI is the folder of the workspace.
	RootURI string
	// InitOptions are the server's initializationOptions.
	InitOptions json.RawMessage
	// Configuration answers workspace/configuration by section.
	Configuration    map[string]any
	WorkspaceFolders []WorkspaceFolder
	PathMappings     []PathMapping
	// WatchFiles enables dynamic file watches in local workspace folders.
	WatchFiles bool
	Handlers   Handlers
}

// Client is a running server.
type Client struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	h    Handlers
	caps struct {
		Hover, Definition, Completion, Formatting  bool
		TypeDefinition, Implementation, References bool
		Commands                                   []string
		Experimental                               map[string]json.RawMessage
		// Sync is the text document sync kind: 1 full, 2 incremental.
		Sync               int
		CodeActions        bool
		CodeActionKinds    []string
		CompletionTriggers []string

		SignatureHelp       bool
		SignatureTriggers   []string
		SignatureRetriggers []string
	}

	wonce   sync.Once
	writing chan struct{} // one frame writer; acquiring it can be cancelled
	mu      sync.Mutex
	seq     int
	waiting map[int]chan response
	done    chan struct{}
	err     error

	documents map[string]*syncedDocument
	// opening serializes document notifications; acquiring it can be cancelled.
	opening            chan struct{}
	configuration      map[string]any
	folders            []WorkspaceFolder
	toServer, toClient []PathMapping
	watches            *fileWatches
}

type response struct {
	result json.RawMessage
	err    error
}

type message struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method,omitempty"`
	Params  json.RawMessage  `json:"params,omitempty"`
	Result  json.RawMessage  `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// Start starts the server and initializes it.
func Start(ctx context.Context, opts Options) (*Client, error) {
	in := opts.Stdin
	if in == nil {
		var err error
		if in, err = opts.Cmd.StdinPipe(); err != nil {
			return nil, err
		}
	}
	// A pipe of its own, not StdoutPipe, which Wait closes as the command
	// ends: what the server wrote as it quit, as its answer to initialize,
	// is read all the same.
	out, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	opts.Cmd.Stdout = w
	stderr, _ := opts.Cmd.StderrPipe()
	err = opts.Cmd.Start()
	w.Close()
	if err != nil {
		out.Close()
		return nil, err
	}
	c := &Client{cmd: opts.Cmd, in: in, h: opts.Handlers, waiting: map[int]chan response{}, done: make(chan struct{}),
		documents: map[string]*syncedDocument{}, opening: make(chan struct{}, 1), configuration: opts.Configuration, folders: opts.WorkspaceFolders,
		toServer: sortedMappings(opts.PathMappings, true), toClient: sortedMappings(opts.PathMappings, false)}
	if c.folders == nil {
		c.folders = []WorkspaceFolder{{URI: opts.RootURI, Name: filepath.Base(Path(opts.RootURI))}}
	}
	if opts.WatchFiles {
		c.watches = newFileWatches(c)
	}
	if stderr != nil {
		go c.logLines(stderr)
	}
	read := make(chan struct{})
	go func() {
		c.read(bufio.NewReader(out))
		close(read)
	}()
	go func() {
		err := opts.Cmd.Wait()
		// The answers it wrote before it ended come first, for so long: a
		// child of its, which holds the pipe, need not end with it.
		select {
		case <-read:
		case <-time.After(time.Second):
		}
		out.Close()
		c.mu.Lock()
		if c.err == nil {
			c.err = &StoppedError{err}
		}
		for id, ch := range c.waiting {
			ch <- response{nil, c.err}
			delete(c.waiting, id)
		}
		c.mu.Unlock()
		close(c.done)
		if c.watches != nil {
			c.watches.close()
		}
	}()
	workspaceCaps := map[string]any{"workspaceFolders": true, "configuration": true,
		"workspaceEdit": map[string]any{"documentChanges": true}}
	if c.watches != nil && len(c.watches.roots) > 0 {
		workspaceCaps["didChangeWatchedFiles"] = map[string]bool{"dynamicRegistration": true, "relativePatternSupport": true}
	}
	var initOpts any
	if len(opts.InitOptions) > 0 {
		initOpts = opts.InitOptions
	}
	params := map[string]any{
		"processId":             nil,
		"rootUri":               opts.RootURI,
		"workspaceFolders":      c.folders,
		"initializationOptions": initOpts,
		"capabilities": map[string]any{
			"general": map[string]any{"positionEncodings": []string{"utf-16"}},
			"textDocument": map[string]any{
				"synchronization":    map[string]any{"didSave": true},
				"hover":              map[string]any{"contentFormat": []string{"markdown", "plaintext"}},
				"definition":         map[string]any{"linkSupport": false},
				"typeDefinition":     map[string]any{"linkSupport": true},
				"implementation":     map[string]any{"linkSupport": true},
				"references":         map[string]any{},
				"completion":         map[string]any{"contextSupport": true, "completionItem": map[string]any{"snippetSupport": true}},
				"formatting":         map[string]any{},
				"publishDiagnostics": map[string]any{"relatedInformation": false, "versionSupport": true, "dataSupport": true},
				"codeAction": map[string]any{"codeActionLiteralSupport": map[string]any{
					"codeActionKind": map[string]any{"valueSet": []string{OrganizeImports, FixAll}},
				}},
				"signatureHelp": map[string]any{"contextSupport": true, "signatureInformation": map[string]any{
					"documentationFormat": []string{"markdown", "plaintext"}, "activeParameterSupport": true,
					"parameterInformation": map[string]any{"labelOffsetSupport": true},
				}},
			},
			"workspace": workspaceCaps,
		},
		"clientInfo": map[string]any{"name": "Mayoi"},
	}
	res, err := c.Call(ctx, "initialize", params)
	if err != nil {
		c.Close()
		// One that quit says how, rather than that its pipe broke; one that
		// answered why it would not start, and quit, says why.
		var answered *ResponseError
		c.mu.Lock()
		if ctx.Err() == nil && c.err != nil && !errors.As(err, &answered) {
			err = c.err
		}
		c.mu.Unlock()
		return nil, err
	}
	var init struct {
		Capabilities struct {
			HoverProvider          json.RawMessage `json:"hoverProvider"`
			DefinitionProvider     json.RawMessage `json:"definitionProvider"`
			TypeDefinitionProvider json.RawMessage `json:"typeDefinitionProvider"`
			ImplementationProvider json.RawMessage `json:"implementationProvider"`
			ReferencesProvider     json.RawMessage `json:"referencesProvider"`
			ExecuteCommandProvider struct {
				Commands []string `json:"commands"`
			} `json:"executeCommandProvider"`
			SignatureHelpProvider      json.RawMessage `json:"signatureHelpProvider"`
			CompletionProvider         json.RawMessage `json:"completionProvider"`
			DocumentFormattingProvider json.RawMessage `json:"documentFormattingProvider"`
			CodeActionProvider         json.RawMessage `json:"codeActionProvider"`
			TextDocumentSync           json.RawMessage `json:"textDocumentSync"`
			Experimental               json.RawMessage `json:"experimental"`
		} `json:"capabilities"`
	}
	json.Unmarshal(res, &init)
	on := func(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "false" && string(raw) != "null" }
	cp := init.Capabilities
	c.caps.Hover, c.caps.Definition, c.caps.Completion, c.caps.Formatting =
		on(cp.HoverProvider), on(cp.DefinitionProvider), on(cp.CompletionProvider), on(cp.DocumentFormattingProvider)
	var completion struct {
		TriggerCharacters []string `json:"triggerCharacters"`
	}
	_ = json.Unmarshal(cp.CompletionProvider, &completion)
	c.caps.CompletionTriggers = completion.TriggerCharacters
	c.caps.SignatureHelp = on(cp.SignatureHelpProvider)
	var signature struct {
		Triggers   []string `json:"triggerCharacters"`
		Retriggers []string `json:"retriggerCharacters"`
	}
	_ = json.Unmarshal(cp.SignatureHelpProvider, &signature)
	c.caps.SignatureTriggers, c.caps.SignatureRetriggers = signature.Triggers, signature.Retriggers
	c.caps.TypeDefinition = on(cp.TypeDefinitionProvider)
	c.caps.Implementation = on(cp.ImplementationProvider)
	c.caps.References = on(cp.ReferencesProvider)
	c.caps.CodeActions = on(cp.CodeActionProvider)
	var actions struct {
		Kinds []string `json:"codeActionKinds"`
	}
	_ = json.Unmarshal(cp.CodeActionProvider, &actions)
	c.caps.CodeActionKinds = actions.Kinds
	c.caps.Commands = cp.ExecuteCommandProvider.Commands
	_ = json.Unmarshal(cp.Experimental, &c.caps.Experimental)
	c.caps.Sync = 1
	var kind int
	if json.Unmarshal(cp.TextDocumentSync, &kind) != nil {
		var o struct {
			Change int `json:"change"`
		}
		json.Unmarshal(cp.TextDocumentSync, &o)
		kind = o.Change
	}
	c.caps.Sync = kind
	c.Notify("initialized", map[string]any{})
	return c, nil
}

// Hover, Definition, Completion and Formatting report what the server
// answers.
func (c *Client) Hover() bool                  { return c.caps.Hover }
func (c *Client) Definition() bool             { return c.caps.Definition }
func (c *Client) Completion() bool             { return c.caps.Completion }
func (c *Client) CompletionTriggers() []string { return c.caps.CompletionTriggers }
func (c *Client) Formatting() bool             { return c.caps.Formatting }

func (c *Client) SignatureHelp() bool           { return c.caps.SignatureHelp }
func (c *Client) SignatureTriggers() []string   { return c.caps.SignatureTriggers }
func (c *Client) SignatureRetriggers() []string { return c.caps.SignatureRetriggers }

// Done is closed once the server stopped.
func (c *Client) Done() <-chan struct{} { return c.done }

// ResponseError is a server's answer to a request that failed, as its
// message says.
type ResponseError struct {
	Code    int
	Message string
}

func (e *ResponseError) Error() string { return e.Message }

// StoppedError is what a client whose server stopped answers with: Err is
// how its command ended, an *exec.ExitError when it exited, nil when it
// exited with 0.
type StoppedError struct{ Err error }

func (e *StoppedError) Error() string {
	if e.Err == nil {
		return "the server stopped"
	}
	return fmt.Sprintf("the server stopped: %v", e.Err)
}
func (e *StoppedError) Unwrap() error { return e.Err }

// Close asks the server to shut down, and stops it after a moment; it
// returns once its process is gone.
func (c *Client) Close() {
	select {
	case <-c.done:
		return
	default:
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := c.Call(ctx, "shutdown", nil); err == nil {
		c.send(ctx, "exit", nil, nil)
	}
	c.in.Close()
	select {
	case <-c.done:
	case <-time.After(2 * time.Second):
		if c.cmd.Process != nil {
			c.cmd.Process.Kill()
		}
		<-c.done
	}
}

func (c *Client) logLines(r io.Reader) {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64<<10), 1<<20)
	for s.Scan() {
		if c.h.Log != nil {
			c.h.Log("debug", s.Text())
		}
	}
}

// write waits as long as the server takes to read: a busy server may not read
// a large document for a while, and a deadline would close its input.
func (c *Client) write(m any) error {
	return c.writeContext(context.Background(), m)
}

// A cancelled queued writer must leave the shared stream intact. Once a frame
// starts writing, a timeout closes the stream because a partial frame cannot be
// safely followed by another message.
func (c *Client) writeContext(ctx context.Context, m any) error {
	return c.writeFrame(ctx, m, false)
}

func (c *Client) writeFrame(ctx context.Context, m any, finishStarted bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.wonce.Do(func() { c.writing = make(chan struct{}, 1) })
	select {
	case c.writing <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-c.writing }()
	if err := ctx.Err(); err != nil {
		return err
	}
	if finishStarted {
		writeCtx := context.WithoutCancel(ctx)
		if deadline, ok := ctx.Deadline(); ok {
			var cancel context.CancelFunc
			writeCtx, cancel = context.WithDeadline(writeCtx, deadline)
			defer cancel()
		}
		ctx = writeCtx
	}
	closed := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { c.in.Close(); close(closed) })
	if _, err = fmt.Fprintf(c.in, "Content-Length: %d\r\n\r\n", len(data)); err == nil {
		_, err = c.in.Write(data)
	}
	if !stop() {
		// The callback may already be running. Finish it before releasing
		// ownership so it cannot close a later writer's stream.
		<-closed
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// Call sends a request and waits for its result.
func (c *Client) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return nil, err
	}
	c.seq++
	id := c.seq
	ch := make(chan response, 1)
	c.waiting[id] = ch
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.waiting, id); c.mu.Unlock() }()
	if err := c.send(ctx, method, params, &id); err != nil {
		return nil, err
	}
	select {
	case r := <-ch:
		return mapResult(method, r.result, c.toClient, false), r.err
	case <-ctx.Done():
		// Cancellation must not turn a response deadline into an unbounded write.
		go func() {
			cancelCtx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_ = c.send(cancelCtx, "$/cancelRequest", map[string]any{"id": id}, nil)
		}()
		return nil, ctx.Err()
	}
}

// Notify sends a notification.
func (c *Client) Notify(method string, params any) error {
	return c.send(context.Background(), method, params, nil)
}

func (c *Client) send(ctx context.Context, method string, params any, id *int) error {
	m := map[string]any{"jsonrpc": "2.0", "method": method}
	if id != nil {
		m["id"] = *id
	}
	if params != nil || id != nil {
		m["params"] = mapParameterValues(method, params, c.toServer)
	}
	// Signature help cancels on each edit; a started frame must stay intact.
	return c.writeFrame(ctx, m, method == "textDocument/signatureHelp")
}

// read reads the server's messages until it stops.
func (c *Client) read(r *bufio.Reader) {
	// A child can exit while os/exec is still copying stdin from a caller's
	// pipe. Closing the writer unblocks that copy so Wait and Done complete.
	defer c.in.Close()
	for {
		n := -1
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if v, ok := strings.CutPrefix(strings.ToLower(line), "content-length:"); ok {
				n, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
		if n < 0 || n > 64<<20 {
			return
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			return
		}
		var m message
		if json.Unmarshal(body, &m) != nil {
			continue
		}
		m.Params = mapParams(m.Method, m.Params, c.toClient, false)
		switch {
		case m.ID != nil && m.Method == "":
			var id int
			json.Unmarshal(*m.ID, &id)
			c.mu.Lock()
			ch := c.waiting[id]
			delete(c.waiting, id)
			c.mu.Unlock()
			if ch != nil {
				if m.Error != nil {
					ch <- response{nil, &ResponseError{m.Error.Code, m.Error.Message}}
				} else {
					ch <- response{m.Result, nil}
				}
			}
		case m.ID != nil:
			c.answer(*m.ID, m.Method, m.Params)
		default:
			c.notified(m.Method, m.Params)
		}
	}
}

// answer answers a request of the server's.
func (c *Client) answer(id json.RawMessage, method string, params json.RawMessage) {
	var result any
	switch method {
	case "client/registerCapability", "client/unregisterCapability":
		if c.watches != nil {
			c.watches.update(method, params)
		}
	case "workspace/configuration":
		var p struct {
			Items []struct {
				Section string `json:"section"`
			} `json:"items"`
		}
		json.Unmarshal(params, &p)
		values := make([]any, len(p.Items))
		for i, item := range p.Items {
			var value any = c.configuration
			if item.Section != "" {
				for _, part := range strings.Split(item.Section, ".") {
					if object, ok := value.(map[string]any); ok {
						value = object[part]
					} else {
						value = nil
						break
					}
				}
			}
			values[i] = value
		}
		result = values
	case "workspace/workspaceFolders":
		result = c.folders
	}
	raw, err := json.Marshal(result)
	if err == nil {
		c.write(map[string]any{"jsonrpc": "2.0", "id": id, "result": mapResult(method, raw, c.toServer, true)})
	}
}

func (c *Client) notified(method string, params json.RawMessage) {
	switch method {
	case "textDocument/publishDiagnostics":
		c.publishedDiagnostics(params)
	case "window/logMessage", "window/showMessage":
		var p struct {
			Type    int    `json:"type"`
			Message string `json:"message"`
		}
		if json.Unmarshal(params, &p) == nil && c.h.Log != nil {
			level := "info"
			switch p.Type {
			case 1:
				level = "error"
			case 2:
				level = "warn"
			}
			c.h.Log(level, p.Message)
		}
	default:
		if c.h.Notification != nil {
			c.h.Notification(method, params)
		}
	}
}

// LanguageID is the protocol's identifier of a language Mayoi names, as
// the highlighter does, for the document at uri: "c++" is "cpp", and JSX
// and TSX are their own, which servers parse by it.
func LanguageID(language, uri string) string {
	switch strings.ToLower(filepath.Ext(uri)) {
	case ".jsx":
		return "javascriptreact"
	case ".tsx":
		return "typescriptreact"
	}
	switch language {
	case "c++":
		return "cpp"
	case "react":
		return "javascriptreact"
	}
	return language
}

// Open synchronizes a document with full-text updates, skipping unchanged text.
func (c *Client) Open(uri, language, text string) {
	_, _ = c.OpenContext(context.Background(), uri, language, text)
}

// IsOpen reports whether the server was told of a document.
func (c *Client) IsOpen(uri string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.documents[uri]
	return ok
}

// Saved tells the server a document was saved.
func (c *Client) Saved(uri string) {
	if c.IsOpen(uri) {
		c.Notify("textDocument/didSave", map[string]any{"textDocument": map[string]any{"uri": uri}})
	}
}

// Closed tells the server a document closed.
func (c *Client) Closed(uri string) {
	c.opening <- struct{}{}
	defer func() { <-c.opening }()
	c.mu.Lock()
	doc, open := c.documents[uri]
	delete(c.documents, uri)
	if open {
		close(doc.changed)
	}
	c.mu.Unlock()
	if open {
		c.Notify("textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": uri}})
	}
}

func docPos(uri string, pos Position) map[string]any {
	return map[string]any{"textDocument": map[string]any{"uri": uri}, "position": pos}
}

// Hover is what a server says of a place: Markdown, and the range of the
// text it is of, nil when it names none.
type Hover struct {
	Markdown string
	Range    *Range
}

// HoverAt is the hover of a place, its Markdown "" for none.
func (c *Client) HoverAt(ctx context.Context, uri string, pos Position) (Hover, error) {
	res, err := c.Call(ctx, "textDocument/hover", docPos(uri, pos))
	if err != nil || len(res) == 0 || string(res) == "null" {
		return Hover{}, err
	}
	var h struct {
		Contents json.RawMessage `json:"contents"`
		Range    *Range          `json:"range"`
	}
	json.Unmarshal(res, &h)
	return Hover{Markdown: MarkupText(h.Contents), Range: h.Range}, nil
}

// MarkupText reads documentation and hover contents as Markdown: MarkupContent, its
// plaintext escaped; a MarkedString, a string of Markdown or code in a
// language; or a list of them.
func MarkupText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var mc struct {
		Kind     string `json:"kind"`
		Value    string `json:"value"`
		Language string `json:"language"`
	}
	if json.Unmarshal(raw, &mc) == nil && mc.Value != "" {
		switch {
		case mc.Language != "":
			return "```" + mc.Language + "\n" + mc.Value + "\n```"
		case mc.Kind == "plaintext":
			return PlainMarkdown(mc.Value)
		}
		return mc.Value
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		var parts []string
		for _, item := range list {
			if t := MarkupText(item); t != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, "\n\n")
	}
	return ""
}

// PlainMarkdown is Markdown that reads as plain text does: its marks
// escaped, each of its lines a line and its indents kept.
func PlainMarkdown(text string) string {
	var b strings.Builder
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	for i, line := range lines {
		if i > 0 {
			if line != "" && lines[i-1] != "" {
				b.WriteString("\\")
			}
			b.WriteString("\n")
		}
		rest := strings.TrimLeft(line, " ")
		b.WriteString(strings.Repeat("\u00a0", len(line)-len(rest)))
		for _, r := range rest {
			if r < 0x80 && strings.ContainsRune("\\`*_{}[]()<>#+-.!|~&\"'=", r) {
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

// DefinitionAt is where what is at a place is defined.
func (c *Client) DefinitionAt(ctx context.Context, uri string, pos Position) ([]Location, error) {
	return c.NavigateAt(ctx, Definition, uri, pos)
}

// CompletionAt are the completions at a place.
func (c *Client) CompletionAt(ctx context.Context, uri string, pos Position, trigger *CompletionContext) (CompletionList, error) {
	params := docPos(uri, pos)
	if trigger != nil {
		params["context"] = trigger
	}
	res, err := c.Call(ctx, "textDocument/completion", params)
	if err != nil || len(res) == 0 || string(res) == "null" {
		return CompletionList{}, err
	}
	var list CompletionList
	if res[0] == '[' {
		err = json.Unmarshal(res, &list.Items)
	} else {
		err = json.Unmarshal(res, &list)
	}
	return list, err
}

// Format are the edits that format a document.
func (c *Client) Format(ctx context.Context, uri string, tabSize int, spaces bool) ([]TextEdit, error) {
	res, err := c.Call(ctx, "textDocument/formatting", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"options":      map[string]any{"tabSize": tabSize, "insertSpaces": spaces},
	})
	if err != nil {
		return nil, err
	}
	var edits []TextEdit
	json.Unmarshal(res, &edits)
	return edits, nil
}

// URI is the file: URI of a path the server sees.
func URI(path string) string {
	p := filepath.ToSlash(path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// Path is the path of a file: URI, "" for another scheme.
func Path(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	p := u.Path
	// "/C:/a" is C:\a on Windows.
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.FromSlash(p)
}
