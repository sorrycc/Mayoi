package main

import (
	"bytes"
	"encoding/json"
	"go/parser"
	"go/token"
	"path"
	"strings"

	"github.com/alecthomas/chroma/v2/lexers"

	"mayoi/internal/highlight"
	"mayoi/internal/keymap"
)

func (a *app) detectPastedLanguage(d *document, text string) {
	if d.buf.Snapshot().Len() != 0 || d.language != "" || d.markdown {
		return
	}
	if d.hl.Lexer() != nil || pluginLanguage(d.path) != "" {
		return
	}
	if language := pastedLanguage(text); language != "" {
		a.setDocumentLanguage(d, nil, language)
		d.pastedLanguage = true
	}
}

func pastedLanguage(text string) string {
	// Detection runs before insertion on the UI goroutine, so even trimming
	// whitespace must stay bounded. Large clips keep the current language.
	if len(text) > 64<<10 {
		return ""
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if text[0] == '{' || text[0] == '[' || text[0] == '/' {
		data := []byte(text)
		if json.Valid(data) {
			return "json"
		}
		jsonc := bytes.TrimSpace(keymap.StripJSONC(data))
		if len(jsonc) > 0 && (jsonc[0] == '{' || jsonc[0] == '[') && json.Valid(jsonc) {
			return "jsonc"
		}
	}
	// Weak analyser scores match ordinary prose. Only explicit signatures
	// and a parsed Go package with imports count as evidence here.
	return pastedCodeLanguage(text[:min(len(text), 4<<10)])
}

func pastedCodeLanguage(text string) string {
	switch {
	case strings.HasPrefix(text, "#!"):
		line, _, _ := strings.Cut(text[2:], "\n")
		words := strings.Fields(line)
		if len(words) > 1 && path.Base(words[0]) == "env" {
			words = words[1:]
		}
		if len(words) > 0 {
			switch path.Base(words[0]) {
			case "bash", "zsh", "sh", "ksh":
				return highlight.ID(lexers.Get("bash"))
			}
		}
	case strings.HasPrefix(text, "<?xml"):
		return "xml"
	case strings.HasPrefix(strings.ToLower(text), "<!doctype "):
		declaration, _, closed := strings.Cut(text, ">")
		words := strings.Fields(declaration)
		if closed && len(words) > 1 {
			if strings.EqualFold(words[1], "html") {
				return "html"
			}
			return "xml"
		}
	}
	if file, err := parser.ParseFile(token.NewFileSet(), "", text, parser.ImportsOnly); err == nil && len(file.Imports) > 0 {
		return highlight.ID(lexers.Go)
	}
	return ""
}
