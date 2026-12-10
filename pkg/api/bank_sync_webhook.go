package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mayswind/ezbookkeeping/pkg/banksync/monobank"
	"github.com/mayswind/ezbookkeeping/pkg/banksync/spool"
	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/log"
	"github.com/mayswind/ezbookkeeping/pkg/models"
)

// MonoWebhookPath is the public path of monobank webhook; the user is the token after it
const MonoWebhookPath = "/mono-webhook"

// errUnknownWebhookToken means nobody owns the token in webhook path
var errUnknownWebhookToken = errors.New("unknown webhook token")

// MonoWebhookHandler serves GET (monobank checks the url on registration) and POST (a statement
// item) of the webhook. A known user is answered 200 for any body, so monobank never retries
// or disables the webhook; only an unknown token (404) or a forged signature (403) is refused.
func (a *BankSyncApi) MonoWebhookHandler(c *core.WebContext) {
	if !a.CurrentConfig().BankSync.Enabled {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}

	uid, err := a.webhookOwner(c, c.Param("token"), c.Request.URL.Path)

	if errors.Is(err, errUnknownWebhookToken) {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}

	if err != nil {
		log.Errorf(c, "[bank_sync.MonoWebhookHandler] failed to find webhook owner, because %s", err.Error())
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}

	if c.Request.Method != http.MethodPost {
		c.Status(http.StatusOK)
		return
	}

	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, monobank.MaxWebhookBodySize))

	if err != nil {
		log.Warnf(c, "[bank_sync.MonoWebhookHandler] failed to read body, because %s", err.Error())
		c.Status(http.StatusOK)
		return
	}

	ctx, cancel := context.WithTimeout(c, 10*time.Second)
	defer cancel()

	err = a.processMonoWebhook(&webhookContext{Context: ctx, parent: c}, uid, c.Request.Header, raw)

	switch {
	case err == nil:
		c.Status(http.StatusOK)
	case errors.Is(err, errForgedWebhook):
		log.Warnf(c, "[bank_sync.MonoWebhookHandler] webhook for user \"uid:%d\" refused, because %s", uid, err.Error())
		c.Status(http.StatusForbidden)
	default:
		log.Errorf(c, "[bank_sync.MonoWebhookHandler] webhook for user \"uid:%d\" lost, because %s (body %d bytes)", uid, err.Error(), len(raw))
		c.Status(http.StatusOK)
	}
}

// ReplaySpoolRequest handles one webhook saved by the reverse proxy while the server was down.
// The signed body is verified as is, so a forged file is discarded.
func (a *BankSyncApi) ReplaySpoolRequest(c core.Context, req spool.Request) error {
	path, _, _ := strings.Cut(req.URI, "?")

	if req.Method != http.MethodPost || (path != MonoWebhookPath && !strings.HasPrefix(path, MonoWebhookPath+"/")) {
		return fmt.Errorf("%w: unexpected %s %s", spool.ErrDiscard, req.Method, req.URI)
	}

	token := strings.TrimPrefix(strings.TrimPrefix(path, MonoWebhookPath), "/")

	if strings.Contains(token, "/") {
		return fmt.Errorf("%w: unexpected path %s", spool.ErrDiscard, path)
	}

	uid, err := a.webhookOwner(c, token, path)

	if errors.Is(err, errUnknownWebhookToken) {
		return fmt.Errorf("%w: %w", spool.ErrDiscard, err)
	}

	if err != nil {
		return err
	}

	err = a.processMonoWebhook(c, uid, req.Header(), []byte(req.Body))

	if errors.Is(err, errForgedWebhook) || errors.Is(err, monobank.ErrInvalidWebhook) {
		return fmt.Errorf("%w: %w", spool.ErrDiscard, err)
	}

	return err
}

// errForgedWebhook means the request is not signed by the bank
var errForgedWebhook = errors.New("webhook signature is missing or invalid")

// processMonoWebhook verifies the signature over the raw body before parsing, then queues the transaction
func (a *BankSyncApi) processMonoWebhook(c core.Context, uid int64, header http.Header, raw []byte) error {
	ok, err := a.verifier.Verify(c, header, raw)

	switch {
	case errors.Is(err, monobank.ErrNoSignature), errors.Is(err, monobank.ErrBadSignatureFormat):
		return fmt.Errorf("%w: %w", errForgedWebhook, err)
	case err != nil:
		return fmt.Errorf("verify signature: %w", err)
	case !ok:
		return errForgedWebhook
	}

	event, err := monobank.ParseStatementItem(raw)

	if err != nil {
		return err
	}

	item := event.Data.StatementItem
	created, err := a.bankSync.Enqueue(c, uid, &models.BankSyncTransaction{
		Source:        models.BANK_SYNC_SOURCE_MONO,
		TxId:          models.BankSyncMonoTxIdPrefix + item.Id,
		BankAccountId: event.Data.Account,
		UnixTime:      item.Time,
		Amount:        item.Amount,
		Mcc:           item.Mcc,
		Description:   item.Description,
		Hold:          item.Hold,
	})

	if err != nil {
		return err
	}

	if created {
		log.Infof(c, "[bank_sync.processMonoWebhook] queued monobank transaction for user \"uid:%d\"", uid)
	}

	return nil
}

// webhookOwner returns the user of webhook token; the legacy path without token belongs to the configured user
func (a *BankSyncApi) webhookOwner(c core.Context, token string, path string) (int64, error) {
	if token == "" {
		legacyUid := a.CurrentConfig().BankSync.LegacyWebhookUid

		if legacyUid <= 0 || strings.TrimSuffix(path, "/") != MonoWebhookPath {
			return 0, errUnknownWebhookToken
		}

		return legacyUid, nil
	}

	uid, err := a.bankSync.GetUidByWebhookToken(c, token)

	if err != nil {
		return 0, err
	}

	if uid <= 0 {
		return 0, errUnknownWebhookToken
	}

	return uid, nil
}

// webhookContext limits the time of processing a live webhook while keeping request id for logs
type webhookContext struct {
	context.Context
	parent core.Context
}

func (c *webhookContext) ClientIP() string        { return c.parent.ClientIP() }
func (c *webhookContext) GetContextId() string    { return c.parent.GetContextId() }
func (c *webhookContext) GetClientLocale() string { return c.parent.GetClientLocale() }

// BindMonoWebhook adapts MonoWebhookHandler to gin with the request body restorable for logging
func BindMonoWebhook(wrap func(*gin.Context) *core.WebContext) gin.HandlerFunc {
	return func(ginCtx *gin.Context) {
		if ginCtx.Request.Body == nil {
			ginCtx.Request.Body = io.NopCloser(bytes.NewReader(nil))
		}

		BankSync.MonoWebhookHandler(wrap(ginCtx))
	}
}
