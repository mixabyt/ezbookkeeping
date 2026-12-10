package services

import (
	"strconv"
	"time"
	"unicode/utf8"

	"xorm.io/xorm"

	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/errs"
	"github.com/mayswind/ezbookkeeping/pkg/log"
	"github.com/mayswind/ezbookkeeping/pkg/models"
)

// bankSyncWaitingKey groups jobs waiting for a category rule; direction is derived from amount sign
type bankSyncWaitingKey struct {
	Mcc       int32
	Direction models.BankSyncDirection
}

// Enqueue stores a bank transaction as pending job and wakes the worker. A repeated
// transaction (same uid, source and tx id) is ignored, so repeated webhooks and spool
// replays are no-ops. Returns whether a new job was created.
func (s *BankSyncService) Enqueue(c core.Context, uid int64, tx *models.BankSyncTransaction) (bool, error) {
	if uid <= 0 {
		return false, errs.ErrUserIdInvalid
	}

	sess := s.UserDataDB(uid).NewSession(c)

	if tx.Mcc == 0 || tx.BankCategory != "" {
		mcc, err := s.normalizeBankCategory(c, uid, tx)

		if err != nil {
			return false, err
		}

		tx.Mcc = mcc
	}

	exists, err := sess.Where("uid=? AND source=? AND tx_id=?", uid, tx.Source, tx.TxId).Exist(&models.BankSyncJob{})

	if err != nil {
		return false, err
	}

	if exists {
		return false, nil
	}

	now := time.Now().Unix()
	job := &models.BankSyncJob{
		Uid:             uid,
		Source:          tx.Source,
		TxId:            tx.TxId,
		BankAccountId:   tx.BankAccountId,
		TxUnixTime:      tx.UnixTime,
		Amount:          tx.Amount,
		Mcc:             tx.Mcc,
		Description:     truncateText(tx.Description, 1024),
		Hold:            tx.Hold,
		Status:          models.BANK_SYNC_JOB_STATUS_PENDING,
		CreatedUnixTime: now,
		UpdatedUnixTime: now,
	}

	_, err = s.UserDataDB(uid).NewSession(c).Insert(job)

	if isUniqueViolation(err) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	s.Wake()

	return true, nil
}

// normalizeBankCategory maps bank category to mcc for banks without mcc (step 1 of categorization).
// 0 means unknown; a miss is remembered in unmapped keys.
func (s *BankSyncService) normalizeBankCategory(c core.Context, uid int64, tx *models.BankSyncTransaction) (int32, error) {
	mapping := &models.BankSyncBankCategoryMcc{}
	has, err := s.UserDB().NewSession(c).Where("source=? AND bank_category=?", tx.Source, tx.BankCategory).Get(mapping)

	if err != nil {
		return 0, err
	}

	if has {
		return mapping.Mcc, nil
	}

	s.trackUnmapped(c, uid, &models.BankSyncUnmappedKey{
		Source:     tx.Source,
		KeyType:    models.BANK_SYNC_KEY_TYPE_BANK_CATEGORY,
		KeyValue:   tx.BankCategory,
		Direction:  models.BankSyncDirectionOfAmount(tx.Amount),
		SampleDesc: tx.Description,
	})

	return 0, nil
}

// fetchJobs returns jobs of all users (uid 0) or one user with given statuses, ordered by
// id after afterId. The worker walks waiting jobs with this cursor because their set does
// not shrink when nothing was mapped.
func (s *BankSyncService) fetchJobs(c core.Context, uid int64, afterId int64, limit int, statuses ...models.BankSyncJobStatus) ([]*models.BankSyncJob, error) {
	var result []*models.BankSyncJob

	for i := 0; i < s.UserDataDBCount(); i++ {
		if uid > 0 && s.UserDataDB(uid) != s.UserDataDBByIndex(i) {
			continue
		}

		var jobs []*models.BankSyncJob
		sess := s.UserDataDBByIndex(i).NewSession(c).Where("job_id>?", afterId).In("status", statuses)

		if uid > 0 {
			sess = sess.And("uid=?", uid)
		}

		if limit > 0 {
			sess = sess.Limit(limit)
		}

		if err := sess.OrderBy("job_id asc").Find(&jobs); err != nil {
			return nil, err
		}

		result = append(result, jobs...)
	}

	return result, nil
}

func (s *BankSyncService) markFailed(c core.Context, job *models.BankSyncJob, cause error) error {
	_, err := s.UserDataDB(job.Uid).NewSession(c).Cols("status", "attempts", "last_error", "updated_unix_time").
		Where("job_id=? AND uid=? AND status=?", job.JobId, job.Uid, job.Status).
		Update(&models.BankSyncJob{
			Status:          models.BANK_SYNC_JOB_STATUS_FAILED,
			Attempts:        job.Attempts + 1,
			LastError:       truncateText(cause.Error(), 1024),
			UpdatedUnixTime: time.Now().Unix(),
		})

	return err
}

// markWaiting / markNeedsReview never touch skipped jobs, so the worker can't revive a job deleted mid-pass
func (s *BankSyncService) markWaiting(c core.Context, job *models.BankSyncJob, reason string) error {
	_, err := s.UserDataDB(job.Uid).NewSession(c).Cols("status", "last_error", "updated_unix_time").
		Where("job_id=? AND uid=? AND status<>?", job.JobId, job.Uid, models.BANK_SYNC_JOB_STATUS_SKIPPED).
		Update(&models.BankSyncJob{
			Status:          models.BANK_SYNC_JOB_STATUS_WAITING_MAPPING,
			LastError:       truncateText(reason, 1024),
			UpdatedUnixTime: time.Now().Unix(),
		})

	return err
}

func (s *BankSyncService) markNeedsReview(c core.Context, job *models.BankSyncJob) error {
	_, err := s.UserDataDB(job.Uid).NewSession(c).Cols("status", "last_error", "updated_unix_time").
		Where("job_id=? AND uid=? AND status<>?", job.JobId, job.Uid, models.BANK_SYNC_JOB_STATUS_SKIPPED).
		Update(&models.BankSyncJob{
			Status:          models.BANK_SYNC_JOB_STATUS_NEEDS_REVIEW,
			LastError:       "",
			UpdatedUnixTime: time.Now().Unix(),
		})

	return err
}

// ConfirmJob moves a job waiting for confirmation back to pending with the chosen category.
// The update is guarded by status, so a double tap can't send the transaction twice.
func (s *BankSyncService) ConfirmJob(c core.Context, uid int64, jobId int64, categoryId int64) error {
	job, err := s.getJob(c, uid, jobId)

	if err != nil {
		return err
	}

	if job.Status != models.BANK_SYNC_JOB_STATUS_NEEDS_REVIEW {
		return errs.ErrBankSyncJobNotReviewable
	}

	if err := s.checkCategory(c, uid, categoryId, job.Direction()); err != nil {
		return err
	}

	updated, err := s.UserDataDB(uid).NewSession(c).Cols("status", "category_id", "updated_unix_time").
		Where("job_id=? AND uid=? AND status=?", jobId, uid, models.BANK_SYNC_JOB_STATUS_NEEDS_REVIEW).
		Update(&models.BankSyncJob{
			Status:          models.BANK_SYNC_JOB_STATUS_PENDING,
			CategoryId:      categoryId,
			UpdatedUnixTime: time.Now().Unix(),
		})

	if err != nil {
		return err
	}

	if updated < 1 {
		return errs.ErrBankSyncJobNotReviewable
	}

	s.Wake()

	return nil
}

// SkipJobs marks jobs as skipped ("deleted" by user): they never go to the ledger. The row
// stays, so a repeated webhook of the same transaction is ignored. Only jobs waiting for user
// (review, mapping or failed) can be skipped. Returns how many were skipped and how many distinct ids were asked.
func (s *BankSyncService) SkipJobs(c core.Context, uid int64, jobIds []int64) (int64, int64, error) {
	unique := uniqueJobIds(jobIds)

	if len(unique) < 1 {
		return 0, 0, errs.ErrBankSyncJobIdInvalid
	}

	if len(unique) > models.BankSyncMaxSkipJobCount {
		return 0, 0, errs.ErrBankSyncTooManyJobs
	}

	skipped, err := s.UserDataDB(uid).NewSession(c).Cols("status", "updated_unix_time").
		Where("uid=?", uid).
		In("status", models.BANK_SYNC_JOB_STATUS_NEEDS_REVIEW, models.BANK_SYNC_JOB_STATUS_WAITING_MAPPING, models.BANK_SYNC_JOB_STATUS_FAILED).
		In("job_id", unique).
		Update(&models.BankSyncJob{
			Status:          models.BANK_SYNC_JOB_STATUS_SKIPPED,
			UpdatedUnixTime: time.Now().Unix(),
		})

	if err != nil {
		return 0, 0, err
	}

	if skipped < 1 {
		return 0, 0, errs.ErrBankSyncJobNotReviewable
	}

	return skipped, int64(len(unique)), nil
}

// RetryJobs moves failed jobs back to pending and wakes the worker
func (s *BankSyncService) RetryJobs(c core.Context, uid int64, jobIds []int64) (int64, error) {
	unique := uniqueJobIds(jobIds)

	if len(unique) < 1 {
		return 0, errs.ErrBankSyncJobIdInvalid
	}

	if len(unique) > models.BankSyncMaxSkipJobCount {
		return 0, errs.ErrBankSyncTooManyJobs
	}

	retried, err := s.UserDataDB(uid).NewSession(c).Cols("status", "last_error", "updated_unix_time").
		Where("uid=? AND status=?", uid, models.BANK_SYNC_JOB_STATUS_FAILED).
		In("job_id", unique).
		Update(&models.BankSyncJob{
			Status:          models.BANK_SYNC_JOB_STATUS_PENDING,
			LastError:       "",
			UpdatedUnixTime: time.Now().Unix(),
		})

	if err != nil {
		return 0, err
	}

	if retried < 1 {
		return 0, errs.ErrBankSyncJobNotRetryable
	}

	s.Wake()

	return retried, nil
}

// GetPendingCount returns how many jobs wait for user
func (s *BankSyncService) GetPendingCount(c core.Context, uid int64) (*models.BankSyncPendingCountResponse, error) {
	if uid <= 0 {
		return nil, errs.ErrUserIdInvalid
	}

	var rows []struct {
		Status string `xorm:"'status'"`
		Cnt    int64  `xorm:"'cnt'"`
	}

	err := s.UserDataDB(uid).NewSession(c).SQL("SELECT status, count(*) AS cnt FROM bank_sync_job WHERE uid=? AND status IN (?, ?, ?) GROUP BY status",
		uid, models.BANK_SYNC_JOB_STATUS_WAITING_MAPPING, models.BANK_SYNC_JOB_STATUS_NEEDS_REVIEW, models.BANK_SYNC_JOB_STATUS_FAILED).Find(&rows)

	if err != nil {
		return nil, err
	}

	result := &models.BankSyncPendingCountResponse{}

	for _, row := range rows {
		switch models.BankSyncJobStatus(row.Status) {
		case models.BANK_SYNC_JOB_STATUS_WAITING_MAPPING:
			result.WaitingMapping = row.Cnt
		case models.BANK_SYNC_JOB_STATUS_NEEDS_REVIEW:
			result.NeedsReview = row.Cnt
		case models.BANK_SYNC_JOB_STATUS_FAILED:
			result.Failed = row.Cnt
		}
	}

	return result, nil
}

func (s *BankSyncService) getJob(c core.Context, uid int64, jobId int64) (*models.BankSyncJob, error) {
	if uid <= 0 {
		return nil, errs.ErrUserIdInvalid
	}

	job := &models.BankSyncJob{}
	has, err := s.UserDataDB(uid).NewSession(c).Where("job_id=? AND uid=?", jobId, uid).Get(job)

	if err != nil {
		return nil, err
	}

	if !has {
		return nil, errs.ErrBankSyncJobIdInvalid
	}

	return job, nil
}

// waitingCounts returns how many waiting_mapping jobs each mcc and direction has
func (s *BankSyncService) waitingCounts(sess *xorm.Session, uid int64) (map[bankSyncWaitingKey]int64, error) {
	var rows []struct {
		Mcc       int32 `xorm:"'mcc'"`
		IsExpense int   `xorm:"'is_expense'"`
		Cnt       int64 `xorm:"'cnt'"`
	}

	err := sess.SQL("SELECT mcc, CASE WHEN amount < 0 THEN 1 ELSE 0 END AS is_expense, count(*) AS cnt FROM bank_sync_job"+
		" WHERE uid=? AND status=? GROUP BY mcc, CASE WHEN amount < 0 THEN 1 ELSE 0 END",
		uid, models.BANK_SYNC_JOB_STATUS_WAITING_MAPPING).Find(&rows)

	if err != nil {
		return nil, err
	}

	counts := make(map[bankSyncWaitingKey]int64, len(rows))

	for _, row := range rows {
		counts[bankSyncWaitingKey{Mcc: row.Mcc, Direction: directionOfFlag(row.IsExpense)}] = row.Cnt
	}

	return counts, nil
}

// waitingAccounts returns bank accounts of waiting_mapping jobs, with a sample description to recognize the card
func (s *BankSyncService) waitingAccounts(sess *xorm.Session, uid int64) ([]*models.BankSyncWaitingAccountResponse, error) {
	var rows []struct {
		Source        string `xorm:"'source'"`
		BankAccountId string `xorm:"'bank_account_id'"`
		Cnt           int64  `xorm:"'cnt'"`
		SampleDesc    string `xorm:"'sample_desc'"`
	}

	err := sess.SQL("SELECT source, bank_account_id, count(*) AS cnt, max(description) AS sample_desc FROM bank_sync_job"+
		" WHERE uid=? AND status=? GROUP BY source, bank_account_id ORDER BY count(*) DESC",
		uid, models.BANK_SYNC_JOB_STATUS_WAITING_MAPPING).Find(&rows)

	if err != nil {
		return nil, err
	}

	result := make([]*models.BankSyncWaitingAccountResponse, len(rows))

	for i, row := range rows {
		result[i] = &models.BankSyncWaitingAccountResponse{
			Source:        models.BankSyncSource(row.Source),
			BankAccountId: row.BankAccountId,
			WaitingJobs:   row.Cnt,
			SampleDesc:    row.SampleDesc,
		}
	}

	return result, nil
}

// waitingMerchants returns merchants (mcc + direction + trimmed description) of waiting_mapping jobs, most frequent first
func (s *BankSyncService) waitingMerchants(sess *xorm.Session, uid int64) ([]*models.BankSyncWaitingMerchantResponse, error) {
	var rows []struct {
		Mcc       int32  `xorm:"'mcc'"`
		IsExpense int    `xorm:"'is_expense'"`
		Merchant  string `xorm:"'merchant'"`
		Cnt       int64  `xorm:"'cnt'"`
	}

	err := sess.SQL("SELECT mcc, CASE WHEN amount < 0 THEN 1 ELSE 0 END AS is_expense, trim(description) AS merchant, count(*) AS cnt FROM bank_sync_job"+
		" WHERE uid=? AND status=? GROUP BY mcc, CASE WHEN amount < 0 THEN 1 ELSE 0 END, trim(description) ORDER BY count(*) DESC, max(job_id) DESC",
		uid, models.BANK_SYNC_JOB_STATUS_WAITING_MAPPING).Find(&rows)

	if err != nil {
		return nil, err
	}

	result := make([]*models.BankSyncWaitingMerchantResponse, len(rows))

	for i, row := range rows {
		result[i] = &models.BankSyncWaitingMerchantResponse{
			Mcc:         row.Mcc,
			Direction:   directionOfFlag(row.IsExpense),
			Description: row.Merchant,
			WaitingJobs: row.Cnt,
		}
	}

	return result, nil
}

// lastCategoryFor returns the category this merchant went to the ledger with last time, 0 if never
func (s *BankSyncService) lastCategoryFor(sess *xorm.Session, uid int64, mcc int32, direction models.BankSyncDirection, description string) (int64, error) {
	amountCondition := "amount >= 0"

	if direction == models.BANK_SYNC_DIRECTION_EXPENSE {
		amountCondition = "amount < 0"
	}

	job := &models.BankSyncJob{}
	has, err := sess.Where("uid=? AND status=? AND category_id<>0 AND mcc=? AND "+amountCondition+" AND trim(description)=?",
		uid, models.BANK_SYNC_JOB_STATUS_DONE, mcc, description).OrderBy("job_id desc").Limit(1).Get(job)

	if err != nil || !has {
		return 0, err
	}

	return job.CategoryId, nil
}

// trackUnmapped remembers a key without mapping as a hint which rule to add. It is not part
// of processing a transaction, so the error is only logged.
func (s *BankSyncService) trackUnmapped(c core.Context, uid int64, key *models.BankSyncUnmappedKey) {
	err := s.UserDataDB(uid).DoTransaction(c, func(sess *xorm.Session) error {
		now := time.Now().Unix()
		existing := &models.BankSyncUnmappedKey{}
		has, err := sess.Where("uid=? AND source=? AND key_type=? AND key_value=? AND direction=?",
			uid, key.Source, key.KeyType, key.KeyValue, key.Direction).Get(existing)

		if err != nil {
			return err
		}

		if has {
			cols := []string{"hits", "last_seen_unix_time"}
			existing.Hits++
			existing.LastSeenUnixTime = now

			if existing.SampleDesc == "" && key.SampleDesc != "" {
				existing.SampleDesc = truncateText(key.SampleDesc, 1024)
				cols = append(cols, "sample_desc")
			}

			_, err = sess.Cols(cols...).Where("uid=? AND source=? AND key_type=? AND key_value=? AND direction=?",
				uid, key.Source, key.KeyType, key.KeyValue, key.Direction).Update(existing)

			return err
		}

		key.Uid = uid
		key.SampleDesc = truncateText(key.SampleDesc, 1024)
		key.KeyValue = truncateText(key.KeyValue, 255)
		key.Hits = 1
		key.FirstSeenUnixTime = now
		key.LastSeenUnixTime = now

		_, err = sess.Insert(key)

		return err
	})

	if err != nil {
		log.Errorf(c, "[bank_sync.trackUnmapped] failed to track unmapped key \"%s:%s\" for user \"uid:%d\", because %s", key.KeyType, key.KeyValue, uid, err.Error())
	}
}

// ParseJobIds converts job ids from request
func ParseJobIds(ids []string) ([]int64, error) {
	result := make([]int64, 0, len(ids))

	for _, id := range ids {
		jobId, err := strconv.ParseInt(id, 10, 64)

		if err != nil || jobId <= 0 {
			return nil, errs.ErrBankSyncJobIdInvalid
		}

		result = append(result, jobId)
	}

	return result, nil
}

func uniqueJobIds(ids []int64) []int64 {
	seen := make(map[int64]bool, len(ids))
	unique := make([]int64, 0, len(ids))

	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}

	return unique
}

func directionOfFlag(isExpense int) models.BankSyncDirection {
	if isExpense == 1 {
		return models.BANK_SYNC_DIRECTION_EXPENSE
	}

	return models.BANK_SYNC_DIRECTION_INCOME
}

// truncateText cuts text to max runes, so a long bank description never fails an insert
func truncateText(text string, max int) string {
	if utf8.RuneCountInString(text) <= max {
		return text
	}

	runes := []rune(text)

	return string(runes[:max])
}
