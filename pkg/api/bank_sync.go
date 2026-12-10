package api

import (
	"errors"
	"strconv"
	"time"

	"github.com/mayswind/ezbookkeeping/pkg/banksync/monobank"
	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/errs"
	"github.com/mayswind/ezbookkeeping/pkg/log"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/services"
	"github.com/mayswind/ezbookkeeping/pkg/settings"
)

// BankSyncApi represents bank sync api
type BankSyncApi struct {
	ApiUsingConfig
	bankSync  *services.BankSyncService
	verifier  *monobank.Verifier
	registrar *monobank.Registrar
}

// Initialize a bank sync api singleton instance
var (
	BankSync = &BankSyncApi{
		ApiUsingConfig: ApiUsingConfig{
			container: settings.Container,
		},
		bankSync:  services.BankSync,
		verifier:  monobank.NewVerifier(monobank.DefaultBaseUrl),
		registrar: monobank.NewRegistrar(monobank.DefaultBaseUrl),
	}
)

func (a *BankSyncApi) checkEnabled() *errs.Error {
	if !a.CurrentConfig().BankSync.Enabled {
		return errs.ErrBankSyncNotEnabled
	}

	return nil
}

// SettingsGetHandler returns bank sync settings of current user
func (a *BankSyncApi) SettingsGetHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	uid := c.GetCurrentUid()
	setting, err := a.bankSync.GetUserSetting(c, uid)

	if err != nil {
		log.Errorf(c, "[bank_sync.SettingsGetHandler] failed to get settings for user \"uid:%d\", because %s", uid, err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	return &models.BankSyncSettingsResponse{
		Enabled:                   true,
		MappingMode:               setting.MappingMode,
		WebhookUrl:                a.bankSync.WebhookUrl(setting),
		MonoWebhookRegisteredTime: setting.MonoWebhookRegisteredUnixTime,
	}, nil
}

// SettingsUpdateHandler switches mapping mode of current user
func (a *BankSyncApi) SettingsUpdateHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	var req models.BankSyncSettingsUpdateRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		log.Warnf(c, "[bank_sync.SettingsUpdateHandler] parse request failed, because %s", err.Error())
		return nil, errs.NewIncompleteOrIncorrectSubmissionError(err)
	}

	uid := c.GetCurrentUid()

	if err := a.bankSync.SetMappingMode(c, uid, req.MappingMode); err != nil {
		log.Errorf(c, "[bank_sync.SettingsUpdateHandler] failed to set mapping mode for user \"uid:%d\", because %s", uid, err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	log.Infof(c, "[bank_sync.SettingsUpdateHandler] user \"uid:%d\" switched mapping mode to %s", uid, req.MappingMode)

	return a.SettingsGetHandler(c)
}

// MonoWebhookRegisterHandler registers the webhook url of current user in monobank.
// The monobank token is used for this one request and never stored or logged.
func (a *BankSyncApi) MonoWebhookRegisterHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	var req models.BankSyncMonoWebhookRegisterRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		return nil, errs.NewIncompleteOrIncorrectSubmissionError(errors.New("token is required"))
	}

	uid := c.GetCurrentUid()
	setting, err := a.bankSync.GetUserSetting(c, uid)

	if err != nil {
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	webhookUrl := a.bankSync.WebhookUrl(setting)

	if webhookUrl == "" {
		return nil, errs.ErrBankSyncWebhookNotConfigured
	}

	err = a.registrar.SetWebhook(c, req.Token, webhookUrl)

	switch {
	case err == nil:
	case errors.Is(err, monobank.ErrBadToken):
		return nil, errs.ErrBankSyncMonoTokenInvalid
	case errors.Is(err, monobank.ErrRateLimited):
		return nil, errs.ErrBankSyncMonoRateLimited
	case errors.Is(err, monobank.ErrRejected):
		return nil, errs.ErrBankSyncMonoRejected
	default:
		log.Warnf(c, "[bank_sync.MonoWebhookRegisterHandler] monobank is unavailable for user \"uid:%d\", because %s", uid, err.Error())
		return nil, errs.ErrBankSyncMonoUnavailable
	}

	if err := a.bankSync.SetMonoWebhookRegistered(c, uid, time.Now().Unix()); err != nil {
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	log.Infof(c, "[bank_sync.MonoWebhookRegisterHandler] user \"uid:%d\" registered monobank webhook", uid)

	return a.SettingsGetHandler(c)
}

// PendingListHandler returns everything waiting for current user
func (a *BankSyncApi) PendingListHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	uid := c.GetCurrentUid()
	pending, err := a.bankSync.GetPending(c, uid)

	if err != nil {
		log.Errorf(c, "[bank_sync.PendingListHandler] failed to get pending list for user \"uid:%d\", because %s", uid, err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	return pending, nil
}

// PendingCountHandler returns how many jobs wait for current user (zeros when bank sync is disabled, for menu badges)
func (a *BankSyncApi) PendingCountHandler(c *core.WebContext) (any, *errs.Error) {
	if !a.CurrentConfig().BankSync.Enabled {
		return &models.BankSyncPendingCountResponse{}, nil
	}

	count, err := a.bankSync.GetPendingCount(c, c.GetCurrentUid())

	if err != nil {
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	return count, nil
}

// JobConfirmHandler confirms the category of a job waiting for review
func (a *BankSyncApi) JobConfirmHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	var req models.BankSyncJobConfirmRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		return nil, errs.NewIncompleteOrIncorrectSubmissionError(err)
	}

	uid := c.GetCurrentUid()

	if err := a.bankSync.ConfirmJob(c, uid, req.Id, req.CategoryId); err != nil {
		log.Warnf(c, "[bank_sync.JobConfirmHandler] failed to confirm job \"id:%d\" for user \"uid:%d\", because %s", req.Id, uid, err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	return true, nil
}

// JobSkipHandler skips ("deletes") jobs, they never go to the ledger
func (a *BankSyncApi) JobSkipHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	jobIds, err := a.bindJobIds(c)

	if err != nil {
		return nil, err
	}

	uid := c.GetCurrentUid()
	skipped, requested, serr := a.bankSync.SkipJobs(c, uid, jobIds)

	if serr != nil {
		return nil, errs.Or(serr, errs.ErrOperationFailed)
	}

	log.Infof(c, "[bank_sync.JobSkipHandler] user \"uid:%d\" skipped %d of %d bank transactions", uid, skipped, requested)

	return &models.BankSyncSkipResponse{Skipped: skipped, Requested: requested}, nil
}

// JobRetryHandler moves failed jobs back to the queue
func (a *BankSyncApi) JobRetryHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	jobIds, err := a.bindJobIds(c)

	if err != nil {
		return nil, err
	}

	retried, rerr := a.bankSync.RetryJobs(c, c.GetCurrentUid(), jobIds)

	if rerr != nil {
		return nil, errs.Or(rerr, errs.ErrOperationFailed)
	}

	return &models.BankSyncQueuedResponse{Queued: retried}, nil
}

func (a *BankSyncApi) bindJobIds(c *core.WebContext) ([]int64, *errs.Error) {
	var req models.BankSyncJobIdsRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		return nil, errs.NewIncompleteOrIncorrectSubmissionError(err)
	}

	jobIds, err := services.ParseJobIds(req.Ids)

	if err != nil {
		return nil, errs.ErrBankSyncJobIdInvalid
	}

	return jobIds, nil
}

// MccRuleListHandler returns all mcc rules of current user
func (a *BankSyncApi) MccRuleListHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	rules, err := a.bankSync.GetMccRules(c, c.GetCurrentUid())

	if err != nil {
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	result := make([]*models.BankSyncMccRuleInfoResponse, len(rules))

	for i, rule := range rules {
		result[i] = mccRuleResponse(rule)
	}

	return result, nil
}

// MccRuleCreateHandler adds a mcc rule for current user
func (a *BankSyncApi) MccRuleCreateHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	var req models.BankSyncMccRuleCreateRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		return nil, errs.NewIncompleteOrIncorrectSubmissionError(err)
	}

	mccTo := req.MccFrom

	if req.MccTo != nil {
		mccTo = *req.MccTo
	}

	uid := c.GetCurrentUid()
	queued, err := a.bankSync.CreateMccRule(c, uid, &models.BankSyncMccRule{
		MccFrom:    req.MccFrom,
		MccTo:      mccTo,
		Direction:  req.Direction,
		Priority:   req.Priority,
		CategoryId: req.CategoryId,
		Note:       req.Note,
	})

	if err != nil {
		log.Warnf(c, "[bank_sync.MccRuleCreateHandler] failed to create mcc rule for user \"uid:%d\", because %s", uid, err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	return &models.BankSyncQueuedResponse{Queued: queued}, nil
}

// MccRuleModifyHandler changes category, enabled flag and note of a mcc rule
func (a *BankSyncApi) MccRuleModifyHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	var req models.BankSyncMccRuleModifyRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		return nil, errs.NewIncompleteOrIncorrectSubmissionError(err)
	}

	_, queued, err := a.bankSync.ModifyMccRule(c, c.GetCurrentUid(), req.Id, req.CategoryId, req.Enabled, req.Note)

	if err != nil {
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	return &models.BankSyncQueuedResponse{Queued: queued}, nil
}

// MerchantRuleListHandler returns all merchant rules of current user
func (a *BankSyncApi) MerchantRuleListHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	rules, err := a.bankSync.GetMerchantRules(c, c.GetCurrentUid())

	if err != nil {
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	result := make([]*models.BankSyncMerchantRuleInfoResponse, len(rules))

	for i, rule := range rules {
		result[i] = merchantRuleResponse(rule)
	}

	return result, nil
}

// MerchantRuleCreateHandler adds a merchant rule for current user
func (a *BankSyncApi) MerchantRuleCreateHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	var req models.BankSyncMerchantRuleCreateRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		return nil, errs.NewIncompleteOrIncorrectSubmissionError(err)
	}

	uid := c.GetCurrentUid()
	queued, err := a.bankSync.CreateMerchantRule(c, uid, &models.BankSyncMerchantRule{
		Mcc:         req.Mcc,
		Direction:   req.Direction,
		Description: req.Description,
		CategoryId:  req.CategoryId,
	}, req.ApplyToMcc)

	if err != nil {
		log.Warnf(c, "[bank_sync.MerchantRuleCreateHandler] failed to create merchant rule for user \"uid:%d\", because %s", uid, err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	return &models.BankSyncQueuedResponse{Queued: queued}, nil
}

// MerchantRuleModifyHandler changes category and enabled flag of a merchant rule
func (a *BankSyncApi) MerchantRuleModifyHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	var req models.BankSyncMerchantRuleModifyRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		return nil, errs.NewIncompleteOrIncorrectSubmissionError(err)
	}

	rule, err := a.bankSync.ModifyMerchantRule(c, c.GetCurrentUid(), req.Id, req.CategoryId, req.Enabled)

	if err != nil {
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	return merchantRuleResponse(rule), nil
}

// AccountMappingListHandler returns all account mappings of current user
func (a *BankSyncApi) AccountMappingListHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	mappings, err := a.bankSync.GetAccountMappings(c, c.GetCurrentUid())

	if err != nil {
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	result := make([]*models.BankSyncAccountMappingInfoResponse, len(mappings))

	for i, mapping := range mappings {
		result[i] = &models.BankSyncAccountMappingInfoResponse{
			Source:        mapping.Source,
			BankAccountId: mapping.BankAccountId,
			AccountId:     strconv.FormatInt(mapping.AccountId, 10),
			Name:          mapping.Name,
		}
	}

	return result, nil
}

// AccountMappingSaveHandler creates or changes the account of a bank account
func (a *BankSyncApi) AccountMappingSaveHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	var req models.BankSyncAccountMappingSaveRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		return nil, errs.NewIncompleteOrIncorrectSubmissionError(err)
	}

	uid := c.GetCurrentUid()
	queued, err := a.bankSync.SaveAccountMapping(c, uid, &models.BankSyncAccountMapping{
		Source:        req.Source,
		BankAccountId: req.BankAccountId,
		AccountId:     req.AccountId,
		Name:          req.Name,
	})

	if err != nil {
		log.Warnf(c, "[bank_sync.AccountMappingSaveHandler] failed to save account mapping for user \"uid:%d\", because %s", uid, err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	return &models.BankSyncQueuedResponse{Queued: queued}, nil
}

func mccRuleResponse(rule *models.BankSyncMccRule) *models.BankSyncMccRuleInfoResponse {
	return &models.BankSyncMccRuleInfoResponse{
		Id:         strconv.FormatInt(rule.RuleId, 10),
		MccFrom:    rule.MccFrom,
		MccTo:      rule.MccTo,
		Direction:  rule.Direction,
		Priority:   rule.Priority,
		CategoryId: strconv.FormatInt(rule.CategoryId, 10),
		Enabled:    rule.Enabled,
		Note:       rule.Note,
	}
}

func merchantRuleResponse(rule *models.BankSyncMerchantRule) *models.BankSyncMerchantRuleInfoResponse {
	return &models.BankSyncMerchantRuleInfoResponse{
		Id:          strconv.FormatInt(rule.RuleId, 10),
		Mcc:         rule.Mcc,
		Direction:   rule.Direction,
		Description: rule.Description,
		CategoryId:  strconv.FormatInt(rule.CategoryId, 10),
		Enabled:     rule.Enabled,
	}
}
