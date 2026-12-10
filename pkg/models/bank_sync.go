package models

import "strings"

// Bank sync: transactions pushed by a bank (Monobank webhook) are stored as jobs,
// mapped to an account and a category of the job owner and then written as
// ordinary transactions. Ported from the standalone ezbk-tool.

// BankSyncSource represents the bank a transaction came from
type BankSyncSource string

// Bank sync sources
const (
	BANK_SYNC_SOURCE_MONO   BankSyncSource = "mono"
	BANK_SYNC_SOURCE_PRIVAT BankSyncSource = "privat"
)

// BankSyncMonoTxIdPrefix is the prefix of monobank transaction ids in jobs
const BankSyncMonoTxIdPrefix = "mb_"

// BankSyncDirection represents the money flow direction of a bank transaction
type BankSyncDirection string

// Bank sync directions
const (
	BANK_SYNC_DIRECTION_EXPENSE BankSyncDirection = "expense"
	BANK_SYNC_DIRECTION_INCOME  BankSyncDirection = "income"
)

// IsValid returns whether the direction is expense or income
func (d BankSyncDirection) IsValid() bool {
	return d == BANK_SYNC_DIRECTION_EXPENSE || d == BANK_SYNC_DIRECTION_INCOME
}

// BankSyncDirectionOfAmount returns the direction by the sign of amount (negative is expense)
func BankSyncDirectionOfAmount(amount int64) BankSyncDirection {
	if amount < 0 {
		return BANK_SYNC_DIRECTION_EXPENSE
	}

	return BANK_SYNC_DIRECTION_INCOME
}

// BankSyncMappingMode represents how the category of a bank transaction is chosen
type BankSyncMappingMode string

// Bank sync mapping modes
const (
	BANK_SYNC_MAPPING_MODE_MCC      BankSyncMappingMode = "mcc"      // mcc rule only
	BANK_SYNC_MAPPING_MODE_MERCHANT BankSyncMappingMode = "merchant" // merchant rule, then mcc rule
	BANK_SYNC_MAPPING_MODE_MANUAL   BankSyncMappingMode = "manual"   // every transaction is confirmed by user
)

// IsValid returns whether the mapping mode is supported
func (m BankSyncMappingMode) IsValid() bool {
	return m == BANK_SYNC_MAPPING_MODE_MCC || m == BANK_SYNC_MAPPING_MODE_MERCHANT || m == BANK_SYNC_MAPPING_MODE_MANUAL
}

// BankSyncJobStatus represents the processing status of a bank sync job
type BankSyncJobStatus string

// Bank sync job statuses
const (
	BANK_SYNC_JOB_STATUS_PENDING         BankSyncJobStatus = "pending"
	BANK_SYNC_JOB_STATUS_WAITING_MAPPING BankSyncJobStatus = "waiting_mapping" // account or category is missing
	BANK_SYNC_JOB_STATUS_NEEDS_REVIEW    BankSyncJobStatus = "needs_review"    // manual mode, category is confirmed by user
	BANK_SYNC_JOB_STATUS_DONE            BankSyncJobStatus = "done"
	BANK_SYNC_JOB_STATUS_FAILED          BankSyncJobStatus = "failed"
	BANK_SYNC_JOB_STATUS_SKIPPED         BankSyncJobStatus = "skipped" // deleted by user, row is kept for idempotency
)

// BankSyncKeyType represents the categorization step on which no mapping was found
type BankSyncKeyType string

// Bank sync unmapped key types
const (
	BANK_SYNC_KEY_TYPE_BANK_CATEGORY BankSyncKeyType = "bank_category" // no mcc for bank category
	BANK_SYNC_KEY_TYPE_MCC           BankSyncKeyType = "mcc"           // no rule for mcc
)

// BankSyncSuggestionSource represents where a suggested category came from
type BankSyncSuggestionSource string

// Bank sync suggestion sources
const (
	BANK_SYNC_SUGGESTION_MERCHANT_RULE BankSyncSuggestionSource = "merchant_rule"
	BANK_SYNC_SUGGESTION_MCC_RULE      BankSyncSuggestionSource = "mcc_rule"
	BANK_SYNC_SUGGESTION_HISTORY       BankSyncSuggestionSource = "history"
)

// BankSyncMaxMcc is the max value of merchant category code
const BankSyncMaxMcc = 9999

// BankSyncDefaultRulePriority is the default priority of mcc rule, lower wins
const BankSyncDefaultRulePriority = 100

// BankSyncMaxSkipJobCount is the max count of jobs skipped by one request
const BankSyncMaxSkipJobCount = 500

// BankSyncMerchantDescription returns the description used as the merchant key
func BankSyncMerchantDescription(description string) string {
	return strings.TrimSpace(description)
}

// BankSyncUserSetting represents bank sync settings of one user stored in database
type BankSyncUserSetting struct {
	Uid                           int64               `xorm:"PK"`
	WebhookToken                  string              `xorm:"VARCHAR(64) UNIQUE(UQE_bank_sync_user_setting_webhook_token) NOT NULL"`
	MappingMode                   BankSyncMappingMode `xorm:"VARCHAR(16) NOT NULL"`
	MonoWebhookRegisteredUnixTime int64
	CreatedUnixTime               int64
	UpdatedUnixTime               int64
}

// BankSyncJob represents a bank transaction waiting to be (or already) written to ledger
type BankSyncJob struct {
	JobId           int64             `xorm:"PK AUTOINCR"`
	Uid             int64             `xorm:"UNIQUE(UQE_bank_sync_job_uid_source_tx_id) INDEX(IDX_bank_sync_job_uid_status) NOT NULL"`
	Source          BankSyncSource    `xorm:"VARCHAR(16) UNIQUE(UQE_bank_sync_job_uid_source_tx_id) NOT NULL"`
	TxId            string            `xorm:"VARCHAR(128) UNIQUE(UQE_bank_sync_job_uid_source_tx_id) NOT NULL"`
	BankAccountId   string            `xorm:"VARCHAR(128) NOT NULL"`
	TxUnixTime      int64             `xorm:"NOT NULL"`
	Amount          int64             `xorm:"NOT NULL"` // minor units, negative is expense
	Mcc             int32             `xorm:"NOT NULL"`
	Description     string            `xorm:"VARCHAR(1024) NOT NULL"`
	Hold            bool              `xorm:"NOT NULL"`
	Status          BankSyncJobStatus `xorm:"VARCHAR(32) INDEX(IDX_bank_sync_job_uid_status) INDEX(IDX_bank_sync_job_status) NOT NULL"`
	Attempts        int32             `xorm:"NOT NULL"`
	LastError       string            `xorm:"VARCHAR(1024) NOT NULL"`
	CategoryId      int64             `xorm:"NOT NULL"` // confirmed by user or used when writing, 0 means none
	TransactionId   int64             `xorm:"NOT NULL"` // created transaction, 0 means none
	CreatedUnixTime int64
	UpdatedUnixTime int64
}

// Direction returns the money flow direction of the job
func (j *BankSyncJob) Direction() BankSyncDirection {
	return BankSyncDirectionOfAmount(j.Amount)
}

// BankSyncAccountMapping represents the mapping from bank account to ledger account
type BankSyncAccountMapping struct {
	MappingId       int64          `xorm:"PK AUTOINCR"`
	Uid             int64          `xorm:"UNIQUE(UQE_bank_sync_account_mapping_uid_source_bank_account_id) NOT NULL"`
	Source          BankSyncSource `xorm:"VARCHAR(16) UNIQUE(UQE_bank_sync_account_mapping_uid_source_bank_account_id) NOT NULL"`
	BankAccountId   string         `xorm:"VARCHAR(128) UNIQUE(UQE_bank_sync_account_mapping_uid_source_bank_account_id) NOT NULL"`
	AccountId       int64          `xorm:"NOT NULL"`
	Name            string         `xorm:"VARCHAR(64) NOT NULL"`
	CreatedUnixTime int64
	UpdatedUnixTime int64
}

// BankSyncMccRule represents the rule mapping a range of mcc and direction to category
type BankSyncMccRule struct {
	RuleId          int64             `xorm:"PK AUTOINCR"`
	Uid             int64             `xorm:"UNIQUE(UQE_bank_sync_mcc_rule_uid_range_direction) NOT NULL"`
	MccFrom         int32             `xorm:"UNIQUE(UQE_bank_sync_mcc_rule_uid_range_direction) NOT NULL"`
	MccTo           int32             `xorm:"UNIQUE(UQE_bank_sync_mcc_rule_uid_range_direction) NOT NULL"`
	Direction       BankSyncDirection `xorm:"VARCHAR(16) UNIQUE(UQE_bank_sync_mcc_rule_uid_range_direction) NOT NULL"`
	Priority        int32             `xorm:"NOT NULL"`
	CategoryId      int64             `xorm:"NOT NULL"`
	Enabled         bool              `xorm:"NOT NULL"`
	Note            string            `xorm:"VARCHAR(255) NOT NULL"`
	CreatedUnixTime int64
	UpdatedUnixTime int64
}

// BankSyncMerchantRule represents the rule mapping mcc, direction and merchant description to category
type BankSyncMerchantRule struct {
	RuleId          int64             `xorm:"PK AUTOINCR"`
	Uid             int64             `xorm:"UNIQUE(UQE_bank_sync_merchant_rule_uid_mcc_direction_description) NOT NULL"`
	Mcc             int32             `xorm:"UNIQUE(UQE_bank_sync_merchant_rule_uid_mcc_direction_description) NOT NULL"`
	Direction       BankSyncDirection `xorm:"VARCHAR(16) UNIQUE(UQE_bank_sync_merchant_rule_uid_mcc_direction_description) NOT NULL"`
	Description     string            `xorm:"VARCHAR(255) UNIQUE(UQE_bank_sync_merchant_rule_uid_mcc_direction_description) NOT NULL"`
	CategoryId      int64             `xorm:"NOT NULL"`
	Enabled         bool              `xorm:"NOT NULL"`
	CreatedUnixTime int64
	UpdatedUnixTime int64
}

// BankSyncUnmappedKey represents a key for which no mapping was found, as a hint which rule to add
type BankSyncUnmappedKey struct {
	Uid               int64             `xorm:"PK"`
	Source            BankSyncSource    `xorm:"PK VARCHAR(16)"`
	KeyType           BankSyncKeyType   `xorm:"PK VARCHAR(16)"`
	KeyValue          string            `xorm:"PK VARCHAR(255)"`
	Direction         BankSyncDirection `xorm:"PK VARCHAR(16)"`
	SampleDesc        string            `xorm:"VARCHAR(1024) NOT NULL"`
	Hits              int32             `xorm:"NOT NULL"`
	FirstSeenUnixTime int64
	LastSeenUnixTime  int64
}

// BankSyncBankCategoryMcc represents the mapping from bank category to mcc for banks without mcc (shared by all users)
type BankSyncBankCategoryMcc struct {
	Source          BankSyncSource `xorm:"PK VARCHAR(16)"`
	BankCategory    string         `xorm:"PK VARCHAR(255)"`
	Mcc             int32          `xorm:"NOT NULL"`
	CreatedUnixTime int64
	UpdatedUnixTime int64
}

// BankSyncTransaction represents a transaction received from bank before it is queued
type BankSyncTransaction struct {
	Source        BankSyncSource
	TxId          string
	BankAccountId string
	UnixTime      int64
	Amount        int64
	Mcc           int32
	Description   string
	Hold          bool
	BankCategory  string // only for banks without mcc, not stored
}

// BankSyncSettingsUpdateRequest represents all parameters of bank sync settings update request
type BankSyncSettingsUpdateRequest struct {
	MappingMode BankSyncMappingMode `json:"mappingMode" binding:"required"`
}

// BankSyncMonoWebhookRegisterRequest represents all parameters of monobank webhook registration request
type BankSyncMonoWebhookRegisterRequest struct {
	Token string `json:"token" binding:"required,notBlank"` // monobank personal token, used once and never stored
}

// BankSyncMccRuleCreateRequest represents all parameters of mcc rule creation request
type BankSyncMccRuleCreateRequest struct {
	MccFrom    int32             `json:"mccFrom" binding:"min=0,max=9999"`
	MccTo      *int32            `json:"mccTo" binding:"omitempty,min=0,max=9999"`
	Direction  BankSyncDirection `json:"direction" binding:"required"`
	CategoryId int64             `json:"categoryId,string" binding:"required,min=1"`
	Priority   int32             `json:"priority" binding:"min=0"`
	Note       string            `json:"note" binding:"max=255"`
}

// BankSyncMccRuleModifyRequest represents all parameters of mcc rule modification request
type BankSyncMccRuleModifyRequest struct {
	Id         int64  `json:"id,string" binding:"required,min=1"`
	CategoryId int64  `json:"categoryId,string" binding:"required,min=1"`
	Enabled    bool   `json:"enabled"`
	Note       string `json:"note" binding:"max=255"`
}

// BankSyncMerchantRuleCreateRequest represents all parameters of merchant rule creation request
type BankSyncMerchantRuleCreateRequest struct {
	Mcc         int32             `json:"mcc" binding:"min=0,max=9999"`
	Direction   BankSyncDirection `json:"direction" binding:"required"`
	Description string            `json:"description" binding:"required,notBlank,max=255"`
	CategoryId  int64             `json:"categoryId,string" binding:"required,min=1"`
	ApplyToMcc  bool              `json:"applyToMcc"` // also add mcc rule for the whole mcc
}

// BankSyncMerchantRuleModifyRequest represents all parameters of merchant rule modification request
type BankSyncMerchantRuleModifyRequest struct {
	Id         int64 `json:"id,string" binding:"required,min=1"`
	CategoryId int64 `json:"categoryId,string" binding:"required,min=1"`
	Enabled    bool  `json:"enabled"`
}

// BankSyncAccountMappingSaveRequest represents all parameters of account mapping creation or modification request
type BankSyncAccountMappingSaveRequest struct {
	Source        BankSyncSource `json:"source" binding:"required"`
	BankAccountId string         `json:"bankAccountId" binding:"required,notBlank,max=128"`
	AccountId     int64          `json:"accountId,string" binding:"required,min=1"`
	Name          string         `json:"name" binding:"max=64"`
}

// BankSyncJobConfirmRequest represents all parameters of job confirmation request
type BankSyncJobConfirmRequest struct {
	Id         int64 `json:"id,string" binding:"required,min=1"`
	CategoryId int64 `json:"categoryId,string" binding:"required,min=1"`
}

// BankSyncJobIdsRequest represents all parameters of a request acting on several jobs
type BankSyncJobIdsRequest struct {
	Ids []string `json:"ids" binding:"required,min=1"`
}

// BankSyncSettingsResponse represents bank sync settings of current user
type BankSyncSettingsResponse struct {
	Enabled                   bool                `json:"enabled"`
	MappingMode               BankSyncMappingMode `json:"mappingMode"`
	WebhookUrl                string              `json:"webhookUrl"` // empty when public webhook base url is not configured
	MonoWebhookRegisteredTime int64               `json:"monoWebhookRegisteredTime"`
}

// BankSyncJobInfoResponse represents a view-object of bank sync job
type BankSyncJobInfoResponse struct {
	Id                string                   `json:"id"`
	Source            BankSyncSource           `json:"source"`
	BankAccountId     string                   `json:"bankAccountId"`
	Time              int64                    `json:"time"`
	Amount            int64                    `json:"amount"`
	Mcc               int32                    `json:"mcc"`
	Description       string                   `json:"description"`
	Hold              bool                     `json:"hold"`
	Direction         BankSyncDirection        `json:"direction"`
	Status            BankSyncJobStatus        `json:"status"`
	LastError         string                   `json:"lastError"`
	AccountId         string                   `json:"accountId"`           // mapped account, "0" when not mapped
	SuggestedCategory string                   `json:"suggestedCategoryId"` // "0" when nothing to suggest
	SuggestionSource  BankSyncSuggestionSource `json:"suggestionSource,omitempty"`
}

// BankSyncWaitingAccountResponse represents a bank account without mapping which blocks jobs
type BankSyncWaitingAccountResponse struct {
	Source        BankSyncSource `json:"source"`
	BankAccountId string         `json:"bankAccountId"`
	WaitingJobs   int64          `json:"waitingJobs"`
	SampleDesc    string         `json:"sampleDesc"`
}

// BankSyncWaitingMerchantResponse represents a merchant without category rule which blocks jobs
type BankSyncWaitingMerchantResponse struct {
	Mcc         int32             `json:"mcc"`
	Direction   BankSyncDirection `json:"direction"`
	Description string            `json:"description"`
	WaitingJobs int64             `json:"waitingJobs"`
}

// BankSyncUnmappedKeyResponse represents a key without mapping
type BankSyncUnmappedKeyResponse struct {
	Source       BankSyncSource    `json:"source"`
	KeyType      BankSyncKeyType   `json:"keyType"`
	Key          string            `json:"key"`
	Direction    BankSyncDirection `json:"direction"`
	SampleDesc   string            `json:"sampleDesc"`
	Hits         int32             `json:"hits"`
	WaitingJobs  int64             `json:"waitingJobs"`
	LastSeenTime int64             `json:"lastSeenTime"`
	Resolved     bool              `json:"resolved"`
}

// BankSyncPendingResponse represents everything that waits for user
type BankSyncPendingResponse struct {
	MappingMode BankSyncMappingMode                `json:"mappingMode"`
	Accounts    []*BankSyncWaitingAccountResponse  `json:"accounts"`
	Merchants   []*BankSyncWaitingMerchantResponse `json:"merchants"`
	MccKeys     []*BankSyncUnmappedKeyResponse     `json:"mccKeys"`
	Review      []*BankSyncJobInfoResponse         `json:"review"`
	Failed      []*BankSyncJobInfoResponse         `json:"failed"`
}

// BankSyncPendingCountResponse represents how many jobs wait for user
type BankSyncPendingCountResponse struct {
	WaitingMapping int64 `json:"waitingMapping"`
	NeedsReview    int64 `json:"needsReview"`
	Failed         int64 `json:"failed"`
}

// BankSyncMccRuleInfoResponse represents a view-object of mcc rule
type BankSyncMccRuleInfoResponse struct {
	Id         string            `json:"id"`
	MccFrom    int32             `json:"mccFrom"`
	MccTo      int32             `json:"mccTo"`
	Direction  BankSyncDirection `json:"direction"`
	Priority   int32             `json:"priority"`
	CategoryId string            `json:"categoryId"`
	Enabled    bool              `json:"enabled"`
	Note       string            `json:"note"`
}

// BankSyncMerchantRuleInfoResponse represents a view-object of merchant rule
type BankSyncMerchantRuleInfoResponse struct {
	Id          string            `json:"id"`
	Mcc         int32             `json:"mcc"`
	Direction   BankSyncDirection `json:"direction"`
	Description string            `json:"description"`
	CategoryId  string            `json:"categoryId"`
	Enabled     bool              `json:"enabled"`
}

// BankSyncAccountMappingInfoResponse represents a view-object of account mapping
type BankSyncAccountMappingInfoResponse struct {
	Source        BankSyncSource `json:"source"`
	BankAccountId string         `json:"bankAccountId"`
	AccountId     string         `json:"accountId"`
	Name          string         `json:"name"`
}

// BankSyncQueuedResponse represents how many waiting jobs a new mapping may unblock
type BankSyncQueuedResponse struct {
	Queued int64 `json:"queued"`
}

// BankSyncSkipResponse represents the result of skipping jobs
type BankSyncSkipResponse struct {
	Skipped   int64 `json:"skipped"`
	Requested int64 `json:"requested"`
}
