package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultAPIBaseURL = "https://api.telegram.org"
	maxAPIBodyBytes   = 2 * 1024 * 1024
)

// APIError is a Telegram Bot API failure safe for structured diagnostics.
type APIError struct {
	Method      string
	Code        int
	Description string
	RetryAfter  time.Duration
}

func (e *APIError) Error() string {
	if e == nil {
		return "telegram API error"
	}
	if e.Method != "" {
		return fmt.Sprintf("telegram API %s error %d: %s", e.Method, e.Code, e.Description)
	}
	return fmt.Sprintf("telegram API error %d: %s", e.Code, e.Description)
}

type apiEnvelope struct {
	OK          bool               `json:"ok"`
	Result      json.RawMessage    `json:"result"`
	ErrorCode   int                `json:"error_code,omitempty"`
	Description string             `json:"description,omitempty"`
	Parameters  responseParameters `json:"parameters,omitempty"`
}

// Client implements the minimal Telegram Bot API surface used by KitchenOS.
type Client struct {
	token   string
	baseURL string
	http    *http.Client
}

// NewClient creates a production Telegram Bot API client.
func NewClient(token string) (*Client, error) {
	return newClient(token, defaultAPIBaseURL, &http.Client{Timeout: 70 * time.Second})
}

func newClient(token, baseURL string, httpClient *http.Client) (*Client, error) {
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("Telegram bot token is required")
	}
	if strings.TrimSpace(baseURL) == "" {
		return nil, errors.New("Telegram API base URL is required")
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 70 * time.Second}
	}
	return &Client{token: token, baseURL: strings.TrimRight(baseURL, "/"), http: httpClient}, nil
}

// GetMe validates the bot token and returns the bot identity.
func (c *Client) GetMe(ctx context.Context) (User, error) {
	var user User
	err := c.call(ctx, "getMe", struct{}{}, &user)
	return user, err
}

// DeleteWebhook removes a webhook without discarding queued updates.
func (c *Client) DeleteWebhook(ctx context.Context) error {
	var result bool
	return c.call(ctx, "deleteWebhook", map[string]bool{"drop_pending_updates": false}, &result)
}

// GetUpdates long-polls ordinary message updates.
func (c *Client) GetUpdates(ctx context.Context, offset int64, timeoutSeconds int) ([]Update, error) {
	payload := struct {
		Offset         int64    `json:"offset,omitempty"`
		Timeout        int      `json:"timeout"`
		AllowedUpdates []string `json:"allowed_updates"`
	}{Offset: offset, Timeout: timeoutSeconds, AllowedUpdates: []string{"message", "callback_query"}}
	var updates []Update
	err := c.call(ctx, "getUpdates", payload, &updates)
	return updates, err
}

// GetFile resolves a file ID to downloadable metadata.
func (c *Client) GetFile(ctx context.Context, fileID string) (File, error) {
	var file File
	err := c.call(ctx, "getFile", map[string]string{"file_id": fileID}, &file)
	return file, err
}

// DownloadFile downloads at most maxBytes bytes plus one overflow sentinel.
func (c *Client) DownloadFile(ctx context.Context, filePath string, maxBytes int64) ([]byte, error) {
	filePath = strings.TrimPrefix(strings.TrimSpace(filePath), "/")
	if filePath == "" || strings.Contains(filePath, "..") {
		return nil, errors.New("invalid Telegram file path")
	}
	if maxBytes <= 0 {
		return nil, errors.New("Telegram download limit must be positive")
	}
	url := c.baseURL + "/file/bot" + c.token + "/" + filePath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, errors.New("create Telegram file request")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, safeRequestError("download Telegram file", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, &APIError{Method: "downloadFile", Code: resp.StatusCode, Description: "file download failed"}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read Telegram file: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, errImageTooLarge
	}
	return data, nil
}

// SendMessage sends a plain-text private-chat reply.
func (c *Client) SendMessage(ctx context.Context, chatID int64, text string) error {
	_, err := c.SendMessageWithKeyboard(ctx, chatID, text, nil)
	return err
}

// SendMessageWithKeyboard sends text with an optional inline keyboard.
func (c *Client) SendMessageWithKeyboard(ctx context.Context, chatID int64, text string, markup *InlineKeyboardMarkup) (Message, error) {
	payload := struct {
		ChatID      int64                 `json:"chat_id"`
		Text        string                `json:"text"`
		ReplyMarkup *InlineKeyboardMarkup `json:"reply_markup,omitempty"`
	}{ChatID: chatID, Text: text, ReplyMarkup: markup}
	var message Message
	err := c.call(ctx, "sendMessage", payload, &message)
	return message, err
}

// AnswerCallbackQuery acknowledges an inline-button action.
func (c *Client) AnswerCallbackQuery(ctx context.Context, callbackID, text string) error {
	var result bool
	return c.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": callbackID, "text": text}, &result)
}

// EditMessageText replaces a private message and removes its inline keyboard.
func (c *Client) EditMessageText(ctx context.Context, chatID int64, messageID int64, text string) error {
	var message Message
	return c.call(ctx, "editMessageText", map[string]any{"chat_id": chatID, "message_id": messageID, "text": text, "reply_markup": InlineKeyboardMarkup{}}, &message)
}

func (c *Client) call(ctx context.Context, method string, payload, result any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode Telegram %s request: %w", method, err)
	}
	url := c.baseURL + "/bot" + c.token + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create Telegram %s request", method)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return safeRequestError("call Telegram "+method, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIBodyBytes+1))
	if err != nil {
		return fmt.Errorf("read Telegram %s response: %w", method, err)
	}
	if len(data) > maxAPIBodyBytes {
		return fmt.Errorf("Telegram %s response is too large", method)
	}
	var envelope apiEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("decode Telegram %s response: %w", method, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !envelope.OK {
		code := envelope.ErrorCode
		if code == 0 {
			code = resp.StatusCode
		}
		description := strings.TrimSpace(envelope.Description)
		if description == "" {
			description = "request failed"
		}
		return &APIError{Method: method, Code: code, Description: description, RetryAfter: time.Duration(envelope.Parameters.RetryAfter) * time.Second}
	}
	if result == nil || len(envelope.Result) == 0 || string(envelope.Result) == "null" {
		return nil
	}
	if err := json.Unmarshal(envelope.Result, result); err != nil {
		return fmt.Errorf("decode Telegram %s result: %w", method, err)
	}
	return nil
}

func safeRequestError(operation string, err error) error {
	for {
		var urlErr *url.Error
		if !errors.As(err, &urlErr) || urlErr.Err == nil {
			break
		}
		err = urlErr.Err
	}
	if err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return fmt.Errorf("%s: request failed", operation)
}
