package errs

import "net/http"

// NormalSubcategoryBankSync is the error subcategory of bank sync (fork-only, far from upstream values)
const NormalSubcategoryBankSync = 90

// Error codes related to bank sync
var (
	ErrBankSyncNotEnabled           = NewNormalError(NormalSubcategoryBankSync, 0, http.StatusBadRequest, "bank sync is not enabled")
	ErrBankSyncMappingModeInvalid   = NewNormalError(NormalSubcategoryBankSync, 1, http.StatusBadRequest, "bank sync mapping mode is invalid")
	ErrBankSyncDirectionInvalid     = NewNormalError(NormalSubcategoryBankSync, 2, http.StatusBadRequest, "bank sync direction is invalid")
	ErrBankSyncMccRangeInvalid      = NewNormalError(NormalSubcategoryBankSync, 3, http.StatusBadRequest, "mcc range is invalid")
	ErrBankSyncRuleAlreadyExists    = NewNormalError(NormalSubcategoryBankSync, 4, http.StatusBadRequest, "bank sync rule already exists")
	ErrBankSyncRuleNotFound         = NewNormalError(NormalSubcategoryBankSync, 5, http.StatusBadRequest, "bank sync rule not found")
	ErrBankSyncSourceInvalid        = NewNormalError(NormalSubcategoryBankSync, 6, http.StatusBadRequest, "bank sync source is invalid")
	ErrBankSyncJobIdInvalid         = NewNormalError(NormalSubcategoryBankSync, 7, http.StatusBadRequest, "bank sync job id is invalid")
	ErrBankSyncJobNotReviewable     = NewNormalError(NormalSubcategoryBankSync, 8, http.StatusBadRequest, "bank transaction is no longer waiting for confirmation")
	ErrBankSyncTooManyJobs          = NewNormalError(NormalSubcategoryBankSync, 9, http.StatusBadRequest, "too many bank transactions at once")
	ErrBankSyncJobNotRetryable      = NewNormalError(NormalSubcategoryBankSync, 10, http.StatusBadRequest, "bank transaction is not failed")
	ErrBankSyncWebhookNotConfigured = NewNormalError(NormalSubcategoryBankSync, 11, http.StatusBadRequest, "public webhook url is not configured on server")
	ErrBankSyncMonoTokenInvalid     = NewNormalError(NormalSubcategoryBankSync, 12, http.StatusBadRequest, "monobank token is invalid")
	ErrBankSyncMonoRateLimited      = NewNormalError(NormalSubcategoryBankSync, 13, http.StatusBadRequest, "monobank rate limit exceeded, try again in a minute")
	ErrBankSyncMonoRejected         = NewNormalError(NormalSubcategoryBankSync, 14, http.StatusBadRequest, "monobank rejected the webhook url")
	ErrBankSyncMonoUnavailable      = NewNormalError(NormalSubcategoryBankSync, 15, http.StatusBadGateway, "monobank is unavailable")
	ErrBankSyncCategoryTypeNotMatch = NewNormalError(NormalSubcategoryBankSync, 16, http.StatusBadRequest, "category type does not match transaction direction")
	ErrBankSyncDescriptionEmpty     = NewNormalError(NormalSubcategoryBankSync, 17, http.StatusBadRequest, "merchant description is empty")
)
