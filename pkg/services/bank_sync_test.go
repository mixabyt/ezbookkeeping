package services

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/datastore"
	"github.com/mayswind/ezbookkeeping/pkg/errs"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/settings"
	"github.com/mayswind/ezbookkeeping/pkg/uuid"
)

const (
	bsUserA = int64(1001)
	bsUserB = int64(1002)

	bsAccountA       = int64(5001)
	bsAccountB       = int64(5002)
	bsExpenseParentA = int64(6000)
	bsExpenseA       = int64(6001)
	bsExpenseA2      = int64(6002)
	bsIncomeParentA  = int64(6100)
	bsIncomeA        = int64(6101)
	bsExpenseParentB = int64(6200)
	bsExpenseB       = int64(6201)
)

// setupBankSyncTest creates a fresh sqlite database with two users, an account and categories each
func setupBankSyncTest(t *testing.T) core.Context {
	t.Helper()

	kyiv, err := time.LoadLocation("Europe/Kyiv")
	require.NoError(t, err)

	config := &settings.Config{
		DatabaseConfig: &settings.DatabaseConfig{
			DatabaseType:      settings.Sqlite3DbType,
			DatabasePath:      filepath.Join(t.TempDir(), "test.db"),
			MaxIdleConnection: 1,
			MaxOpenConnection: 1,
		},
		UuidGeneratorType: settings.InternalUuidGeneratorType,
		BankSync: settings.BankSyncConfig{
			Enabled:            true,
			MonoWebhookBaseUrl: "https://example.test/mono-webhook",
			TimezoneName:       kyiv.String(),
		},
	}
	settings.SetCurrentConfig(config)
	require.NoError(t, datastore.InitializeDataStore(config))
	require.NoError(t, uuid.InitializeUuidGenerator(config))

	for _, table := range []any{
		new(models.Account), new(models.Transaction), new(models.TransactionCategory),
		new(models.TransactionTagIndex), new(models.TransactionPictureInfo),
		new(models.BankSyncUserSetting), new(models.BankSyncJob), new(models.BankSyncAccountMapping),
		new(models.BankSyncMccRule), new(models.BankSyncMerchantRule), new(models.BankSyncUnmappedKey),
	} {
		require.NoError(t, datastore.Container.UserDataStore.SyncStructs(table))
	}
	require.NoError(t, datastore.Container.UserStore.SyncStructs(new(models.BankSyncBankCategoryMcc)))

	c := core.NewNullContext()
	sess := datastore.Container.UserDataStore.Choose(0).NewSession(c)
	now := time.Now().Unix()

	for _, account := range []*models.Account{
		{AccountId: bsAccountA, Uid: bsUserA, Name: "Mono A", Category: models.ACCOUNT_CATEGORY_CHECKING_ACCOUNT, Type: models.ACCOUNT_TYPE_SINGLE_ACCOUNT, Currency: "UAH", CreatedUnixTime: now, UpdatedUnixTime: now},
		{AccountId: bsAccountB, Uid: bsUserB, Name: "Mono B", Category: models.ACCOUNT_CATEGORY_CHECKING_ACCOUNT, Type: models.ACCOUNT_TYPE_SINGLE_ACCOUNT, Currency: "UAH", CreatedUnixTime: now, UpdatedUnixTime: now},
	} {
		_, err := sess.Insert(account)
		require.NoError(t, err)
	}

	for _, category := range []*models.TransactionCategory{
		{CategoryId: bsExpenseParentA, Uid: bsUserA, Name: "Food", Type: models.CATEGORY_TYPE_EXPENSE},
		{CategoryId: bsExpenseA, Uid: bsUserA, Name: "Groceries", Type: models.CATEGORY_TYPE_EXPENSE, ParentCategoryId: bsExpenseParentA},
		{CategoryId: bsExpenseA2, Uid: bsUserA, Name: "Cafe", Type: models.CATEGORY_TYPE_EXPENSE, ParentCategoryId: bsExpenseParentA},
		{CategoryId: bsIncomeParentA, Uid: bsUserA, Name: "Income", Type: models.CATEGORY_TYPE_INCOME},
		{CategoryId: bsIncomeA, Uid: bsUserA, Name: "Salary", Type: models.CATEGORY_TYPE_INCOME, ParentCategoryId: bsIncomeParentA},
		{CategoryId: bsExpenseParentB, Uid: bsUserB, Name: "Food", Type: models.CATEGORY_TYPE_EXPENSE},
		{CategoryId: bsExpenseB, Uid: bsUserB, Name: "Groceries", Type: models.CATEGORY_TYPE_EXPENSE, ParentCategoryId: bsExpenseParentB},
	} {
		category.CreatedUnixTime = now
		category.UpdatedUnixTime = now
		_, err := sess.Insert(category)
		require.NoError(t, err)
	}

	// drain wake signals left by previous tests
	select {
	case <-BankSync.WakesUp():
	default:
	}

	return c
}

func bsTx(txId string, amount int64, mcc int32, description string) *models.BankSyncTransaction {
	return &models.BankSyncTransaction{
		Source:        models.BANK_SYNC_SOURCE_MONO,
		TxId:          models.BankSyncMonoTxIdPrefix + txId,
		BankAccountId: "card-a",
		UnixTime:      time.Date(2026, 7, 1, 9, 30, 0, 0, time.UTC).Unix(),
		Amount:        amount,
		Mcc:           mcc,
		Description:   description,
	}
}

func bsJobs(t *testing.T, c core.Context, uid int64) []*models.BankSyncJob {
	t.Helper()
	var jobs []*models.BankSyncJob
	require.NoError(t, datastore.Container.UserDataStore.Choose(uid).NewSession(c).Where("uid=?", uid).OrderBy("job_id asc").Find(&jobs))
	return jobs
}

func bsTransactions(t *testing.T, c core.Context, uid int64) []*models.Transaction {
	t.Helper()
	var transactions []*models.Transaction
	require.NoError(t, datastore.Container.UserDataStore.Choose(uid).NewSession(c).Where("uid=? AND deleted=?", uid, false).Find(&transactions))
	return transactions
}

func bsProcessAll(t *testing.T, c core.Context) {
	t.Helper()
	BankSync.drainPending(c)
	BankSync.drainWaiting(c)
}

func TestBankSyncEnqueueIgnoresRepeatedTransaction(t *testing.T) {
	c := setupBankSyncTest(t)

	created, err := BankSync.Enqueue(c, bsUserA, bsTx("1", -1000, 5411, "Silpo"))
	require.NoError(t, err)
	assert.True(t, created)

	created, err = BankSync.Enqueue(c, bsUserA, bsTx("1", -1000, 5411, "Silpo"))
	require.NoError(t, err)
	assert.False(t, created)

	// the same bank transaction of another user is another job
	created, err = BankSync.Enqueue(c, bsUserB, bsTx("1", -1000, 5411, "Silpo"))
	require.NoError(t, err)
	assert.True(t, created)

	assert.Len(t, bsJobs(t, c, bsUserA), 1)
	assert.Len(t, bsJobs(t, c, bsUserB), 1)
}

func TestBankSyncJobWaitsThenIsWrittenOnce(t *testing.T) {
	c := setupBankSyncTest(t)

	_, err := BankSync.Enqueue(c, bsUserA, bsTx("1", -12345, 5411, " Silpo "))
	require.NoError(t, err)
	bsProcessAll(t, c)
	bsProcessAll(t, c) // re-check must not count the unmapped key twice

	jobs := bsJobs(t, c, bsUserA)
	require.Len(t, jobs, 1)
	assert.Equal(t, models.BANK_SYNC_JOB_STATUS_WAITING_MAPPING, jobs[0].Status)
	assert.Contains(t, jobs[0].LastError, "no account mapping")
	assert.Contains(t, jobs[0].LastError, "no category rule for mcc 5411")

	pending, err := BankSync.GetPending(c, bsUserA)
	require.NoError(t, err)
	require.Len(t, pending.Accounts, 1)
	assert.Equal(t, "card-a", pending.Accounts[0].BankAccountId)
	require.Len(t, pending.MccKeys, 1)
	assert.Equal(t, "5411", pending.MccKeys[0].Key)
	assert.Equal(t, int32(1), pending.MccKeys[0].Hits)
	assert.Equal(t, int64(1), pending.MccKeys[0].WaitingJobs)

	queued, err := BankSync.SaveAccountMapping(c, bsUserA, &models.BankSyncAccountMapping{Source: models.BANK_SYNC_SOURCE_MONO, BankAccountId: "card-a", AccountId: bsAccountA, Name: "Black"})
	require.NoError(t, err)
	assert.Equal(t, int64(1), queued)

	queued, err = BankSync.CreateMccRule(c, bsUserA, &models.BankSyncMccRule{MccFrom: 5400, MccTo: 5499, Direction: models.BANK_SYNC_DIRECTION_EXPENSE, CategoryId: bsExpenseA})
	require.NoError(t, err)
	assert.Equal(t, int64(1), queued)

	bsProcessAll(t, c)
	bsProcessAll(t, c)

	jobs = bsJobs(t, c, bsUserA)
	assert.Equal(t, models.BANK_SYNC_JOB_STATUS_DONE, jobs[0].Status)
	assert.Equal(t, bsExpenseA, jobs[0].CategoryId)

	transactions := bsTransactions(t, c, bsUserA)
	require.Len(t, transactions, 1)
	tx := transactions[0]
	assert.Equal(t, jobs[0].TransactionId, tx.TransactionId)
	assert.Equal(t, models.TRANSACTION_DB_TYPE_EXPENSE, tx.Type)
	assert.Equal(t, int64(12345), tx.Amount)
	assert.Equal(t, bsAccountA, tx.AccountId)
	assert.Equal(t, bsExpenseA, tx.CategoryId)
	assert.Equal(t, " Silpo ", tx.Comment)
	assert.Equal(t, int16(180), tx.TimezoneUtcOffset) // Kyiv summer time on the transaction date

	pending, err = BankSync.GetPending(c, bsUserA)
	require.NoError(t, err)
	assert.Empty(t, pending.Accounts)
	require.Len(t, pending.MccKeys, 1)
	assert.True(t, pending.MccKeys[0].Resolved)
}

func TestBankSyncManualModeConfirm(t *testing.T) {
	c := setupBankSyncTest(t)
	require.NoError(t, BankSync.SetMappingMode(c, bsUserA, models.BANK_SYNC_MAPPING_MODE_MANUAL))
	_, err := BankSync.SaveAccountMapping(c, bsUserA, &models.BankSyncAccountMapping{Source: models.BANK_SYNC_SOURCE_MONO, BankAccountId: "card-a", AccountId: bsAccountA})
	require.NoError(t, err)
	_, err = BankSync.CreateMccRule(c, bsUserA, &models.BankSyncMccRule{MccFrom: 5411, MccTo: 5411, Direction: models.BANK_SYNC_DIRECTION_EXPENSE, CategoryId: bsExpenseA})
	require.NoError(t, err)

	_, err = BankSync.Enqueue(c, bsUserA, bsTx("1", -500, 5411, "Silpo"))
	require.NoError(t, err)
	bsProcessAll(t, c)

	pending, err := BankSync.GetPending(c, bsUserA)
	require.NoError(t, err)
	require.Len(t, pending.Review, 1)
	assert.Equal(t, "6001", pending.Review[0].SuggestedCategory)
	assert.Equal(t, models.BANK_SYNC_SUGGESTION_MCC_RULE, pending.Review[0].SuggestionSource)
	assert.Empty(t, bsTransactions(t, c, bsUserA))

	jobId := bsJobs(t, c, bsUserA)[0].JobId

	// wrong direction category
	assert.Equal(t, errs.ErrBankSyncCategoryTypeNotMatch, BankSync.ConfirmJob(c, bsUserA, jobId, bsIncomeA))
	// another user's job
	assert.Equal(t, errs.ErrBankSyncJobIdInvalid, BankSync.ConfirmJob(c, bsUserB, jobId, bsExpenseB))

	require.NoError(t, BankSync.ConfirmJob(c, bsUserA, jobId, bsExpenseA2))
	assert.Equal(t, errs.ErrBankSyncJobNotReviewable, BankSync.ConfirmJob(c, bsUserA, jobId, bsExpenseA2)) // double tap

	bsProcessAll(t, c)
	transactions := bsTransactions(t, c, bsUserA)
	require.Len(t, transactions, 1)
	assert.Equal(t, bsExpenseA2, transactions[0].CategoryId)

	// the next transaction of the merchant suggests the last category
	_, err = BankSync.Enqueue(c, bsUserA, bsTx("2", -700, 5999, "Silpo"))
	require.NoError(t, err)
	_, err = BankSync.Enqueue(c, bsUserA, bsTx("3", -700, 5411, "Silpo"))
	require.NoError(t, err)
	bsProcessAll(t, c)
	pending, err = BankSync.GetPending(c, bsUserA)
	require.NoError(t, err)
	require.Len(t, pending.Review, 2)
	assert.Equal(t, "0", pending.Review[0].SuggestedCategory)    // other mcc, no rule, no history
	assert.Equal(t, "6001", pending.Review[1].SuggestedCategory) // mcc rule beats history
}

func TestBankSyncMerchantRuleBeatsMccRule(t *testing.T) {
	c := setupBankSyncTest(t)
	require.NoError(t, BankSync.SetMappingMode(c, bsUserA, models.BANK_SYNC_MAPPING_MODE_MERCHANT))
	_, err := BankSync.SaveAccountMapping(c, bsUserA, &models.BankSyncAccountMapping{Source: models.BANK_SYNC_SOURCE_MONO, BankAccountId: "card-a", AccountId: bsAccountA})
	require.NoError(t, err)

	_, err = BankSync.Enqueue(c, bsUserA, bsTx("1", -100, 5818, "Steam"))
	require.NoError(t, err)
	_, err = BankSync.Enqueue(c, bsUserA, bsTx("2", -100, 5818, "Preply"))
	require.NoError(t, err)
	bsProcessAll(t, c)

	pending, err := BankSync.GetPending(c, bsUserA)
	require.NoError(t, err)
	assert.Len(t, pending.Merchants, 2)

	queued, err := BankSync.CreateMerchantRule(c, bsUserA, &models.BankSyncMerchantRule{Mcc: 5818, Direction: models.BANK_SYNC_DIRECTION_EXPENSE, Description: " Steam ", CategoryId: bsExpenseA2}, false)
	require.NoError(t, err)
	assert.Equal(t, int64(1), queued)

	_, err = BankSync.CreateMerchantRule(c, bsUserA, &models.BankSyncMerchantRule{Mcc: 5818, Direction: models.BANK_SYNC_DIRECTION_EXPENSE, Description: "Steam", CategoryId: bsExpenseA}, false)
	assert.Equal(t, errs.ErrBankSyncRuleAlreadyExists, err)

	queued, err = BankSync.CreateMerchantRule(c, bsUserA, &models.BankSyncMerchantRule{Mcc: 5818, Direction: models.BANK_SYNC_DIRECTION_EXPENSE, Description: "Preply", CategoryId: bsExpenseA}, true)
	require.NoError(t, err)
	assert.Equal(t, int64(2), queued) // the whole mcc

	bsProcessAll(t, c)
	byComment := map[string]int64{}
	for _, tx := range bsTransactions(t, c, bsUserA) {
		byComment[tx.Comment] = tx.CategoryId
	}
	assert.Equal(t, map[string]int64{"Steam": bsExpenseA2, "Preply": bsExpenseA}, byComment)
}

func TestBankSyncSkipKeepsRowForIdempotency(t *testing.T) {
	c := setupBankSyncTest(t)
	_, err := BankSync.Enqueue(c, bsUserA, bsTx("1", -100, 5411, "Own card top up"))
	require.NoError(t, err)
	bsProcessAll(t, c)
	jobId := bsJobs(t, c, bsUserA)[0].JobId

	_, _, err = BankSync.SkipJobs(c, bsUserB, []int64{jobId})
	assert.Equal(t, errs.ErrBankSyncJobNotReviewable, err) // another user's job does not match

	skipped, requested, err := BankSync.SkipJobs(c, bsUserA, []int64{jobId, jobId, 999999})
	require.NoError(t, err)
	assert.Equal(t, int64(1), skipped)
	assert.Equal(t, int64(2), requested)

	created, err := BankSync.Enqueue(c, bsUserA, bsTx("1", -100, 5411, "Own card top up"))
	require.NoError(t, err)
	assert.False(t, created)

	// mapping appears later: the skipped job must not be revived or written
	_, err = BankSync.SaveAccountMapping(c, bsUserA, &models.BankSyncAccountMapping{Source: models.BANK_SYNC_SOURCE_MONO, BankAccountId: "card-a", AccountId: bsAccountA})
	require.NoError(t, err)
	_, err = BankSync.CreateMccRule(c, bsUserA, &models.BankSyncMccRule{MccFrom: 5411, MccTo: 5411, Direction: models.BANK_SYNC_DIRECTION_EXPENSE, CategoryId: bsExpenseA})
	require.NoError(t, err)
	bsProcessAll(t, c)

	assert.Equal(t, models.BANK_SYNC_JOB_STATUS_SKIPPED, bsJobs(t, c, bsUserA)[0].Status)
	assert.Empty(t, bsTransactions(t, c, bsUserA))
}

func TestBankSyncStaleJobDoesNotWriteTransaction(t *testing.T) {
	c := setupBankSyncTest(t)
	_, err := BankSync.SaveAccountMapping(c, bsUserA, &models.BankSyncAccountMapping{Source: models.BANK_SYNC_SOURCE_MONO, BankAccountId: "card-a", AccountId: bsAccountA})
	require.NoError(t, err)
	_, err = BankSync.Enqueue(c, bsUserA, bsTx("1", -100, 5411, "Silpo"))
	require.NoError(t, err)

	stale := bsJobs(t, c, bsUserA)[0] // read by the worker as pending
	_, _, err = BankSync.SkipJobs(c, bsUserA, []int64{stale.JobId})
	assert.Equal(t, errs.ErrBankSyncJobNotReviewable, err) // pending can't be skipped

	// someone else processed it meanwhile
	_, err = datastore.Container.UserDataStore.Choose(bsUserA).NewSession(c).Cols("status").Where("job_id=?", stale.JobId).
		Update(&models.BankSyncJob{Status: models.BANK_SYNC_JOB_STATUS_NEEDS_REVIEW})
	require.NoError(t, err)

	err = BankSync.createTransactionForJob(c, stale, bsAccountA, bsExpenseA)
	assert.True(t, errors.Is(err, errBankSyncJobChanged))
	assert.Empty(t, bsTransactions(t, c, bsUserA), "transaction must be rolled back with the job update")
}

func TestBankSyncFailedJobCanBeRetried(t *testing.T) {
	c := setupBankSyncTest(t)
	// mapping to an account of another user: creating the transaction fails
	_, err := datastore.Container.UserDataStore.Choose(bsUserA).NewSession(c).Insert(&models.BankSyncAccountMapping{Uid: bsUserA, Source: models.BANK_SYNC_SOURCE_MONO, BankAccountId: "card-a", AccountId: bsAccountB})
	require.NoError(t, err)
	_, err = BankSync.CreateMccRule(c, bsUserA, &models.BankSyncMccRule{MccFrom: 5411, MccTo: 5411, Direction: models.BANK_SYNC_DIRECTION_EXPENSE, CategoryId: bsExpenseA})
	require.NoError(t, err)
	_, err = BankSync.Enqueue(c, bsUserA, bsTx("1", -100, 5411, "Silpo"))
	require.NoError(t, err)
	bsProcessAll(t, c)

	job := bsJobs(t, c, bsUserA)[0]
	assert.Equal(t, models.BANK_SYNC_JOB_STATUS_FAILED, job.Status)
	assert.Equal(t, int32(1), job.Attempts)
	assert.NotEmpty(t, job.LastError)
	assert.Empty(t, bsTransactions(t, c, bsUserB))

	count, err := BankSync.GetPendingCount(c, bsUserA)
	require.NoError(t, err)
	assert.Equal(t, int64(1), count.Failed)

	_, err = BankSync.SaveAccountMapping(c, bsUserA, &models.BankSyncAccountMapping{Source: models.BANK_SYNC_SOURCE_MONO, BankAccountId: "card-a", AccountId: bsAccountB})
	assert.Error(t, err, "mapping to another user's account is refused")
	_, err = BankSync.SaveAccountMapping(c, bsUserA, &models.BankSyncAccountMapping{Source: models.BANK_SYNC_SOURCE_MONO, BankAccountId: "card-a", AccountId: bsAccountA})
	require.NoError(t, err)

	_, err = BankSync.RetryJobs(c, bsUserB, []int64{job.JobId})
	assert.Equal(t, errs.ErrBankSyncJobNotRetryable, err)
	retried, err := BankSync.RetryJobs(c, bsUserA, []int64{job.JobId})
	require.NoError(t, err)
	assert.Equal(t, int64(1), retried)

	bsProcessAll(t, c)
	assert.Equal(t, models.BANK_SYNC_JOB_STATUS_DONE, bsJobs(t, c, bsUserA)[0].Status)
	assert.Len(t, bsTransactions(t, c, bsUserA), 1)
}

func TestBankSyncRulesAreIsolatedBetweenUsers(t *testing.T) {
	c := setupBankSyncTest(t)

	// a category of another user can't be used
	_, err := BankSync.CreateMccRule(c, bsUserA, &models.BankSyncMccRule{MccFrom: 5411, MccTo: 5411, Direction: models.BANK_SYNC_DIRECTION_EXPENSE, CategoryId: bsExpenseB})
	assert.Error(t, err)
	// a primary category can't hold transactions
	_, err = BankSync.CreateMccRule(c, bsUserA, &models.BankSyncMccRule{MccFrom: 5411, MccTo: 5411, Direction: models.BANK_SYNC_DIRECTION_EXPENSE, CategoryId: bsExpenseParentA})
	assert.Equal(t, errs.ErrCannotUsePrimaryCategoryForTransaction, err)
	_, err = BankSync.CreateMccRule(c, bsUserA, &models.BankSyncMccRule{MccFrom: 5500, MccTo: 5400, Direction: models.BANK_SYNC_DIRECTION_EXPENSE, CategoryId: bsExpenseA})
	assert.Equal(t, errs.ErrBankSyncMccRangeInvalid, err)

	_, err = BankSync.CreateMccRule(c, bsUserA, &models.BankSyncMccRule{MccFrom: 5411, MccTo: 5411, Direction: models.BANK_SYNC_DIRECTION_EXPENSE, CategoryId: bsExpenseA})
	require.NoError(t, err)
	_, err = BankSync.CreateMccRule(c, bsUserA, &models.BankSyncMccRule{MccFrom: 5411, MccTo: 5411, Direction: models.BANK_SYNC_DIRECTION_EXPENSE, CategoryId: bsExpenseA2})
	assert.Equal(t, errs.ErrBankSyncRuleAlreadyExists, err)

	rules, err := BankSync.GetMccRules(c, bsUserA)
	require.NoError(t, err)
	require.Len(t, rules, 1)

	_, _, err = BankSync.ModifyMccRule(c, bsUserB, rules[0].RuleId, bsExpenseB, false, "")
	assert.Equal(t, errs.ErrBankSyncRuleNotFound, err)

	rulesB, err := BankSync.GetMccRules(c, bsUserB)
	require.NoError(t, err)
	assert.Empty(t, rulesB)

	rule, _, err := BankSync.ModifyMccRule(c, bsUserA, rules[0].RuleId, bsExpenseA2, false, "disabled")
	require.NoError(t, err)
	assert.False(t, rule.Enabled)

	// disabled rule no longer matches
	match, err := BankSync.mccRuleFor(datastore.Container.UserDataStore.Choose(bsUserA).NewSession(c), bsUserA, 5411, models.BANK_SYNC_DIRECTION_EXPENSE)
	require.NoError(t, err)
	assert.Nil(t, match)
}

func TestBankSyncWebhookToken(t *testing.T) {
	c := setupBankSyncTest(t)

	settingA, err := BankSync.GetUserSetting(c, bsUserA)
	require.NoError(t, err)
	assert.Len(t, settingA.WebhookToken, 64)
	assert.Equal(t, models.BANK_SYNC_MAPPING_MODE_MCC, settingA.MappingMode)
	assert.Equal(t, "https://example.test/mono-webhook/"+settingA.WebhookToken, BankSync.WebhookUrl(settingA))

	again, err := BankSync.GetUserSetting(c, bsUserA)
	require.NoError(t, err)
	assert.Equal(t, settingA.WebhookToken, again.WebhookToken)

	settingB, err := BankSync.GetUserSetting(c, bsUserB)
	require.NoError(t, err)
	assert.NotEqual(t, settingA.WebhookToken, settingB.WebhookToken)

	uid, err := BankSync.GetUidByWebhookToken(c, settingB.WebhookToken)
	require.NoError(t, err)
	assert.Equal(t, bsUserB, uid)

	uid, err = BankSync.GetUidByWebhookToken(c, "unknown")
	require.NoError(t, err)
	assert.Zero(t, uid)

	assert.Equal(t, errs.ErrBankSyncMappingModeInvalid, BankSync.SetMappingMode(c, bsUserA, "auto"))
}
