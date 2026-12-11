package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"
)

// Sender sends one text message. key is an idempotency key: sending twice
// with the same key must deliver at most once.
type MessageSender interface {
	Send(ctx context.Context, to, body, key string) (providerID string, err error)
}

// errPermanent marks a send that must not be retried (bad number, blocked
// recipient, account limits).
type errPermanent struct{ msg string }

func (e errPermanent) Error() string { return e.msg }

func isPermanent(err error) bool {
	var p errPermanent
	return errors.As(err, &p)
}

// koreaAITel sends through the provider's message API:
// POST {base}/v1/accounts/{accountId}/messages with a Bearer API key.
// Type is left out so the provider picks SMS or LMS by length.
type koreaAITel struct {
	base, accountID, apiKey, from string
	http                          *http.Client
}

func newKoreaAITel(base, accountID, apiKey, from string) *koreaAITel {
	return &koreaAITel{base: base, accountID: accountID, apiKey: apiKey, from: from, http: &http.Client{Timeout: 20 * time.Second}}
}

func (k *koreaAITel) Send(ctx context.Context, to, body, key string) (string, error) {
	payload, err := json.Marshal(map[string]string{
		"To":             to,
		"From":           k.from,
		"Body":           body,
		"IdempotencyKey": key,
	})
	if err != nil {
		return "", err
	}
	u := k.base + "/v1/accounts/" + url.PathEscape(k.accountID) + "/messages"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+k.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := k.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 == 2 {
		var out struct {
			MessageID string `json:"messageId"`
			Status    string `json:"status"`
		}
		_ = json.Unmarshal(raw, &out)
		return out.MessageID, nil
	}
	var e struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	_ = json.Unmarshal(raw, &e)
	msg := fmt.Sprintf("provider: %d %s", resp.StatusCode, e.Code)
	// 429 and 5xx are worth another try; other 4xx will fail the same way.
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return "", errors.New(msg)
	}
	return "", errPermanent{msg}
}

// logSender is the dry-run provider: it sends nothing and logs only the
// masked recipient and the length, so development runs need no account.
type logSender struct{}

func (logSender) Send(_ context.Context, to, body, key string) (string, error) {
	log.Printf("dry-run send to %s: %d chars (key %s)", maskPhone(to), len([]rune(body)), key)
	return "dry-run", nil
}
