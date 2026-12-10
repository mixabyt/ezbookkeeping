package monobank

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// MaxWebhookBodySize is the max size of webhook body read from request
const MaxWebhookBodySize = 1 << 20

// ErrInvalidWebhook means the webhook body is not a statement item
var ErrInvalidWebhook = errors.New("monobank: invalid webhook")

// StatementItemEvent is the body of monobank personal webhook
type StatementItemEvent struct {
	Type string `json:"type"`
	Data struct {
		Account       string `json:"account"`
		StatementItem struct {
			Id          string `json:"id"`
			Time        int64  `json:"time"`
			Description string `json:"description"`
			Mcc         int32  `json:"mcc"`
			Amount      int64  `json:"amount"` // minor units of account currency, negative is expense
			Hold        bool   `json:"hold"`
		} `json:"statementItem"`
	} `json:"data"`
}

// ParseStatementItem parses webhook body, the signature must be checked before
func ParseStatementItem(raw []byte) (*StatementItemEvent, error) {
	event := &StatementItemEvent{}

	if err := json.Unmarshal(raw, event); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidWebhook, err)
	}

	if event.Data.StatementItem.Id == "" || event.Data.Account == "" {
		return nil, fmt.Errorf("%w: empty transaction or account id (type %q)", ErrInvalidWebhook, event.Type)
	}

	return event, nil
}

// Registration errors
var (
	ErrBadToken    = errors.New("monobank: personal token rejected")
	ErrRateLimited = errors.New("monobank: rate limited")
	ErrRejected    = errors.New("monobank: webhook url rejected")
	ErrUnavailable = errors.New("monobank: unavailable")
)

const setWebhookPath = "/personal/webhook"

// Registrar registers webhook url with a personal token. Monobank checks the url with a GET
// before answering, so the timeout is generous.
type Registrar struct {
	baseUrl string
	client  *http.Client
}

// NewRegistrar returns a registrar calling baseUrl
func NewRegistrar(baseUrl string) *Registrar {
	return &Registrar{baseUrl: baseUrl, client: &http.Client{Timeout: 20 * time.Second}}
}

// SetWebhook registers webhookUrl. The token is used only for this request and never stored or logged.
func (r *Registrar) SetWebhook(ctx context.Context, token string, webhookUrl string) error {
	body, err := json.Marshal(struct {
		WebHookUrl string `json:"webHookUrl"`
	}{WebHookUrl: webhookUrl})

	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseUrl+setWebhookPath, bytes.NewReader(body))

	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Token", strings.TrimSpace(token))

	resp, err := r.client.Do(req)

	if err != nil {
		if errors.Is(err, context.Canceled) {
			return err
		}

		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}

	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<12))

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return ErrBadToken
	case resp.StatusCode == http.StatusTooManyRequests:
		return ErrRateLimited
	case resp.StatusCode >= 500:
		return fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	default:
		return fmt.Errorf("%w: status %d", ErrRejected, resp.StatusCode)
	}
}
