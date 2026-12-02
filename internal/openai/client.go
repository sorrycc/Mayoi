// Package openai asks an OpenAI-compatible chat completions API to write,
// streaming the answer as it comes.
//
//	c := openai.New("https://api.openai.com/v1", key)
//	text, err := c.StreamChat(ctx, openai.Request{
//		Model: "gpt-4o-mini", MaxTokens: 4096,
//		Messages: []openai.Message{{Role: "user", Content: "Hello"}},
//	}, func(s string) { fmt.Print(s) })
package openai

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client asks an OpenAI-compatible endpoint.
type Client struct {
	// BaseURL ends before "/chat/completions", as
	// https://api.openai.com/v1.
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
}

// New returns a client of the endpoint at baseURL, with apiKey when it is
// not empty.
func New(baseURL, apiKey string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), APIKey: apiKey, HTTPClient: &http.Client{Timeout: 30 * time.Second}}
}

// Message is a turn of the conversation: Role is "system", "user" or
// "assistant".
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Request asks the endpoint for an answer. System, if not empty, goes
// first as the conversation's system message.
type Request struct {
	Model     string
	MaxTokens int
	System    string
	Messages  []Message
}

// Error is an error response from the endpoint.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	msg := e.Message
	if e.Code != "" {
		if msg != "" {
			msg = e.Code + ": " + msg
		} else {
			msg = e.Code
		}
	}
	// An error in the stream's events has no status, as the answer's own
	// came 200.
	if e.Status != http.StatusOK {
		msg = fmt.Sprintf("HTTP %d: %s", e.Status, msg)
	}
	if msg == "" {
		return "openai: unknown error"
	}
	return "openai: " + msg
}

// RateLimitError is returned by StreamChat when the endpoint turned the
// request down over its limit. RetryAfter is how long to wait, 0 when the
// endpoint did not say.
type RateLimitError struct {
	RetryAfter time.Duration
	Message    string
}

func (e *RateLimitError) Error() string {
	if e.Message != "" {
		return "openai: " + e.Message
	}
	return "openai: over the endpoint's limit"
}

// StreamChat sends req and calls onText, if not nil, with each piece of
// the answer as it arrives. It returns the whole text. It fails with a
// *RateLimitError over the endpoint's limit and an *Error for anything
// else it refused.
func (c *Client) StreamChat(ctx context.Context, req Request, onText func(string)) (string, error) {
	messages := req.Messages
	if req.System != "" {
		messages = append([]Message{{Role: "system", Content: req.System}}, messages...)
	}
	body, err := json.Marshal(struct {
		Model     string    `json:"model"`
		MaxTokens int       `json:"max_tokens"`
		Stream    bool      `json:"stream"`
		Messages  []Message `json:"messages"`
	}{req.Model, req.MaxTokens, true, messages})
	if err != nil {
		return "", err
	}
	hr, err := http.NewRequestWithContext(ctx, "POST", c.endpoint(), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "text/event-stream")
	if c.APIKey != "" {
		hr.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	// An answer can take longer than the client's timeout for the rest of
	// the API: ctx bounds it instead.
	hc := http.Client{}
	if c.HTTPClient != nil {
		hc = *c.HTTPClient
		hc.Timeout = 0
	}
	resp, err := hc.Do(hr)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return "", responseError(resp, raw)
	}

	var text strings.Builder
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			return text.String(), nil
		}
		var ev struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
				Type    string `json:"type"`
				Code    string `json:"code"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		if ev.Error != nil {
			return text.String(), &Error{Status: http.StatusOK, Code: cmp.Or(ev.Error.Code, ev.Error.Type), Message: ev.Error.Message}
		}
		for _, ch := range ev.Choices {
			if ch.Delta.Content == "" {
				continue
			}
			text.WriteString(ch.Delta.Content)
			if onText != nil {
				onText(ch.Delta.Content)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return text.String(), err
	}
	return text.String(), io.ErrUnexpectedEOF
}

// endpoint is the URL of the chat completions API under BaseURL: the URL
// as it is when it already names one, as a gateway's with a query may.
func (c *Client) endpoint() string {
	if u, err := url.Parse(c.BaseURL); err == nil && strings.HasSuffix(u.Path, "/chat/completions") {
		return c.BaseURL
	}
	return c.BaseURL + "/chat/completions"
}

// responseError is the error of a refused request.
func responseError(resp *http.Response, raw []byte) error {
	var b struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	json.Unmarshal(raw, &b)
	msg := b.Error.Message
	if msg == "" {
		msg = strings.TrimSpace(string(raw))
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
	}
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		e := &RateLimitError{Message: msg}
		if secs, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && secs > 0 {
			e.RetryAfter = time.Duration(secs) * time.Second
		}
		return e
	}
	return &Error{Status: resp.StatusCode, Code: cmp.Or(b.Error.Code, b.Error.Type), Message: msg}
}
