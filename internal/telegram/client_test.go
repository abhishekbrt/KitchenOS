package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestClientGetUpdatesAndSendMessage(t *testing.T) {
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body["offset"] != float64(12) || body["timeout"] != float64(30) {
				t.Errorf("getUpdates payload = %#v", body)
			}
			allowed, _ := body["allowed_updates"].([]any)
			if len(allowed) != 2 || allowed[0] != "message" || allowed[1] != "callback_query" {
				t.Errorf("allowed_updates = %#v", allowed)
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":[{"update_id":12,"message":{"message_id":3,"from":{"id":42,"is_bot":false},"chat":{"id":42,"type":"private"},"text":"hi"}}]}`))
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":4,"chat":{"id":42,"type":"private"}}}`))
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	}))
	defer server.Close()
	client, err := newClient("secret", server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	updates, err := client.GetUpdates(context.Background(), 12, 30)
	if err != nil || len(updates) != 1 || updates[0].UpdateID != 12 {
		t.Fatalf("GetUpdates() = %#v, %v", updates, err)
	}
	if err := client.SendMessage(context.Background(), 42, "reply"); err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}
	if len(methods) != 2 {
		t.Fatalf("methods = %#v", methods)
	}
}

func TestClientOnboardingMethods(t *testing.T) {
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.URL.Path)
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			if body["reply_markup"] == nil {
				t.Fatalf("sendMessage omitted inline keyboard: %#v", body)
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":9,"chat":{"id":1,"type":"private"}}}`))
		case strings.HasSuffix(r.URL.Path, "/answerCallbackQuery"):
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		case strings.HasSuffix(r.URL.Path, "/editMessageText"):
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":9,"chat":{"id":1,"type":"private"}}}`))
		default:
			t.Fatalf("unexpected method %q", r.URL.Path)
		}
	}))
	defer server.Close()
	client, _ := newClient("secret", server.URL, server.Client())
	markup := &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{{{Text: "Approve", CallbackData: "approve:opaque"}}}}
	message, err := client.SendMessageWithKeyboard(context.Background(), 1, "request", markup)
	if err != nil || message.MessageID != 9 {
		t.Fatalf("SendMessageWithKeyboard() = %#v, %v", message, err)
	}
	if err := client.AnswerCallbackQuery(context.Background(), "callback", "approved"); err != nil {
		t.Fatal(err)
	}
	if err := client.EditMessageText(context.Background(), 1, 9, "approved"); err != nil {
		t.Fatal(err)
	}
	if len(methods) != 3 {
		t.Fatalf("methods = %#v", methods)
	}
}

func TestClientReturnsRetryAfter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":429,"description":"Too Many Requests","parameters":{"retry_after":3}}`))
	}))
	defer server.Close()
	client, _ := newClient("secret", server.URL, server.Client())
	err := client.SendMessage(context.Background(), 42, "reply")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Method != "sendMessage" || apiErr.Code != 429 || apiErr.RetryAfter != 3*time.Second {
		t.Fatalf("error = %#v", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("error leaked token: %v", err)
	}
}

func TestClientAPIErrorRetainsMethodAndStatus(t *testing.T) {
	tests := []struct {
		method string
		code   int
	}{
		{method: "sendMessage", code: 400},
		{method: "sendMessage", code: 403},
		{method: "sendMessage", code: 500},
		{method: "getUpdates", code: 401},
		{method: "getUpdates", code: 404},
		{method: "getUpdates", code: 409},
	}
	for _, tt := range tests {
		t.Run(tt.method+"/"+fmt.Sprint(tt.code), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.code)
				_, _ = fmt.Fprintf(w, `{"ok":false,"error_code":%d,"description":"failure"}`, tt.code)
			}))
			defer server.Close()
			client, _ := newClient("secret", server.URL, server.Client())
			var err error
			if tt.method == "sendMessage" {
				err = client.SendMessage(context.Background(), 42, "reply")
			} else {
				_, err = client.GetUpdates(context.Background(), 0, 1)
			}
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Method != tt.method || apiErr.Code != tt.code {
				t.Fatalf("error = %#v", err)
			}
		})
	}
}

func TestClientDownloadFileIsBounded(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("123456"))
	}))
	defer server.Close()
	client, _ := newClient("secret", server.URL, server.Client())
	_, err := client.DownloadFile(context.Background(), "photos/a.jpg", 5)
	if !errors.Is(err, errImageTooLarge) {
		t.Fatalf("DownloadFile() error = %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestClientNetworkErrorsDoNotLeakTokenURL(t *testing.T) {
	httpClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return nil, &url.Error{Op: "Post", URL: req.URL.String(), Err: errors.New("connection refused")}
	})}
	client, _ := newClient("secret-token", "https://api.telegram.invalid", httpClient)
	_, err := client.GetMe(context.Background())
	if err == nil || strings.Contains(err.Error(), "secret-token") || strings.Contains(err.Error(), "api.telegram.invalid") {
		t.Fatalf("unsafe network error = %v", err)
	}
}
