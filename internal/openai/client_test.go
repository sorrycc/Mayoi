package openai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// endpoint is a fake OpenAI-compatible API. Its handler is set by each
// test.
type endpoint struct {
	*httptest.Server
	status int
	body   string
	header http.Header
	// asked is the last request.
	asked struct {
		Model     string    `json:"model"`
		MaxTokens int       `json:"max_tokens"`
		Stream    bool      `json:"stream"`
		Messages  []Message `json:"messages"`
	}
	auth string
}

func newEndpoint(t *testing.T) *endpoint {
	f := &endpoint{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.auth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &f.asked)
		if f.status != 0 {
			for k, v := range f.header {
				w.Header()[k] = v
			}
			w.WriteHeader(f.status)
			io.WriteString(w, f.body)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(data string) {
			io.WriteString(w, "data: "+data+"\n\n")
			w.(http.Flusher).Flush()
		}
		send(`{"choices":[{"delta":{"role":"assistant"}}]}`)
		for _, s := range []string{"Fix", " it"} {
			q, _ := json.Marshal(s)
			send(`{"choices":[{"delta":{"content":` + string(q) + `}}]}`)
		}
		send(`[DONE]`)
	}))
	t.Cleanup(f.Close)
	return f
}

func TestStreamChat(t *testing.T) {
	f := newEndpoint(t)
	c := New(f.URL+"/v1", "sk-test")
	var got []string
	text, err := c.StreamChat(context.Background(), Request{
		Model: "gpt-test", MaxTokens: 512, System: "Write well.",
		Messages: []Message{{Role: "user", Content: "Write a commit message."}},
	}, func(s string) { got = append(got, s) })
	if err != nil {
		t.Fatal(err)
	}
	if text != "Fix it" || !reflect.DeepEqual(got, []string{"Fix", " it"}) {
		t.Errorf("text %q, pieces %q", text, got)
	}
	if f.auth != "Bearer sk-test" {
		t.Errorf("authorization %q", f.auth)
	}
	if f.asked.Model != "gpt-test" || f.asked.MaxTokens != 512 || !f.asked.Stream {
		t.Errorf("asked %+v", f.asked)
	}
	if want := []Message{{"system", "Write well."}, {"user", "Write a commit message."}}; !reflect.DeepEqual(f.asked.Messages, want) {
		t.Errorf("messages %+v", f.asked.Messages)
	}
}

func TestStreamChatWithoutAPIKey(t *testing.T) {
	f := newEndpoint(t)
	c := New(f.URL+"/v1", "")
	if _, err := c.StreamChat(context.Background(), Request{
		Model: "local", Messages: []Message{{Role: "user", Content: "Hi"}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if f.auth != "" {
		t.Errorf("authorization %q", f.auth)
	}
}

func TestStreamChatEndpoint(t *testing.T) {
	for _, tc := range []struct{ base, want string }{
		{"https://api.openai.com/v1", "https://api.openai.com/v1/chat/completions"},
		{"https://api.openai.com/v1/", "https://api.openai.com/v1/chat/completions"},
		{"https://api.openai.com/v1/chat/completions", "https://api.openai.com/v1/chat/completions"},
		{"https://x.example/chat/completions?api-version=1", "https://x.example/chat/completions?api-version=1"},
	} {
		if got := New(tc.base, "").endpoint(); got != tc.want {
			t.Errorf("New(%q).endpoint() = %q, want %q", tc.base, got, tc.want)
		}
	}
}

func TestStreamChatErrors(t *testing.T) {
	f := newEndpoint(t)
	c := New(f.URL+"/v1", "sk-test")
	ask := func() (string, error) {
		return c.StreamChat(context.Background(), Request{
			Model: "m", Messages: []Message{{Role: "user", Content: "Hi"}},
		}, nil)
	}

	f.status, f.body = http.StatusTooManyRequests, `{"error":{"message":"10 requests a minute"}}`
	f.header = http.Header{"Retry-After": {"12"}}
	_, err := ask()
	var limit *RateLimitError
	if !errors.As(err, &limit) || limit.RetryAfter != 12*time.Second || limit.Message != "10 requests a minute" {
		t.Errorf("over the limit: %v", err)
	}

	f.status, f.header = http.StatusUnauthorized, nil
	f.body = `{"error":{"message":"bad key","type":"invalid_request_error","code":"invalid_api_key"}}`
	_, err = ask()
	var refused *Error
	if !errors.As(err, &refused) || refused.Status != http.StatusUnauthorized || refused.Code != "invalid_api_key" {
		t.Errorf("refused: %v", err)
	}
	if strings.Contains(err.Error(), "not signed in") {
		t.Errorf("Mon's error shape: %v", err)
	}

	// A body that is not the API's error shape still says what came.
	f.status, f.body = http.StatusBadGateway, "upstream unavailable"
	if _, err = ask(); !strings.Contains(err.Error(), "upstream unavailable") {
		t.Errorf("plain body: %v", err)
	}
}
