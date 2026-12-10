package services

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"xorm.io/xorm"

	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/errs"
	"github.com/mayswind/ezbookkeeping/pkg/log"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/utils"
	"github.com/mayswind/ezbookkeeping/pkg/uuid"
)

// bankSyncFetchLimit is the batch size of the worker
const bankSyncFetchLimit = 50

// BankSyncWorkerInterval is how often the worker re-checks waiting jobs without a wake signal
const BankSyncWorkerInterval = 15 * time.Minute

// ProcessJob is called by the worker for pending, waiting_mapping and needs_review jobs.
//
// The transaction is written only when account and category are known. Both are checked
// in one pass, so the waiting reason lists everything missing at once. A category confirmed
// by user always wins; otherwise it depends on the mapping mode, which is read for every
// job, so switching the mode also applies to jobs already waiting. There is no default
// account or category on purpose: a wrong one has to be fixed by hand later.
func (s *BankSyncService) ProcessJob(c core.Context, job *models.BankSyncJob) error {
	sess := s.UserDataDB(job.Uid).NewSession(c)
	mode, err := s.mappingMode(sess, job.Uid)

	if err != nil {
		return err // job stays as is, next pass retries
	}

	var missing []string
	mapping, err := s.accountMappingFor(sess, job.Uid, job.Source, job.BankAccountId)

	if err != nil {
		return err
	}

	if mapping == nil {
		missing = append(missing, fmt.Sprintf("no account mapping for %s/%s", job.Source, job.BankAccountId))
	}

	categoryId := job.CategoryId
	needsReview := false
	noCategoryRule := false

	if categoryId == 0 {
		if mode == models.BANK_SYNC_MAPPING_MODE_MANUAL {
			needsReview = true
		} else {
			suggestion := bankSyncSuggestion{}

			if mode == models.BANK_SYNC_MAPPING_MODE_MCC {
				rule, err := s.mccRuleFor(sess, job.Uid, job.Mcc, job.Direction())

				if err != nil {
					return err
				}

				if rule != nil {
					suggestion.CategoryId = rule.CategoryId
				}
			} else {
				// merchant mode: merchant rule then mcc rule, no history: without user it is guessing
				suggestion, err = s.suggestCategory(sess, job.Uid, job.Mcc, job.Direction(), job.Description, false)

				if err != nil {
					return err
				}
			}

			categoryId = suggestion.CategoryId

			if categoryId == 0 {
				noCategoryRule = true

				if mode == models.BANK_SYNC_MAPPING_MODE_MERCHANT {
					missing = append(missing, fmt.Sprintf("no category rule for \"%s\" (mcc %d, %s)", models.BankSyncMerchantDescription(job.Description), job.Mcc, job.Direction()))
				} else {
					missing = append(missing, fmt.Sprintf("no category rule for mcc %d (%s)", job.Mcc, job.Direction()))
				}
			}
		}
	}

	if len(missing) > 0 {
		firstTime := job.Status == models.BANK_SYNC_JOB_STATUS_PENDING

		// hits count transactions, not attempts: waiting jobs are re-checked on every pass.
		// mcc key history is needed only in mcc mode, merchant mode lists merchants from jobs.
		if firstTime && noCategoryRule && mode == models.BANK_SYNC_MAPPING_MODE_MCC {
			s.trackUnmapped(c, job.Uid, &models.BankSyncUnmappedKey{
				Source:     job.Source,
				KeyType:    models.BANK_SYNC_KEY_TYPE_MCC,
				KeyValue:   fmt.Sprint(job.Mcc),
				Direction:  job.Direction(),
				SampleDesc: job.Description,
			})
		}

		reason := strings.Join(missing, "; ")

		if firstTime {
			log.Infof(c, "[bank_sync.ProcessJob] job \"id:%d\" of user \"uid:%d\" waits for mapping: %s", job.JobId, job.Uid, reason)
		}

		if job.Status == models.BANK_SYNC_JOB_STATUS_WAITING_MAPPING && job.LastError == reason {
			return nil
		}

		return s.markWaiting(c, job, reason)
	}

	if needsReview {
		if job.Status == models.BANK_SYNC_JOB_STATUS_NEEDS_REVIEW {
			return nil
		}

		return s.markNeedsReview(c, job)
	}

	err = s.createTransactionForJob(c, job, mapping.AccountId, categoryId)

	if errors.Is(err, errBankSyncJobChanged) {
		return nil // confirmed, skipped or processed concurrently, nothing was written
	}

	if err != nil {
		log.Warnf(c, "[bank_sync.ProcessJob] failed to write job \"id:%d\" of user \"uid:%d\", because %s", job.JobId, job.Uid, err.Error())
		return errors.Join(err, s.markFailed(c, job, err))
	}

	log.Infof(c, "[bank_sync.ProcessJob] job \"id:%d\" of user \"uid:%d\" written as transaction \"id:%d\"", job.JobId, job.Uid, job.TransactionId)

	return nil
}

// createTransactionForJob creates the transaction and marks the job done in one database
// transaction. The job update is guarded by the status read before, so a job confirmed,
// skipped or processed meanwhile rolls back the created transaction: exactly once.
func (s *BankSyncService) createTransactionForJob(c core.Context, job *models.BankSyncJob, accountId int64, categoryId int64) error {
	transactionType := models.TRANSACTION_DB_TYPE_INCOME
	amount := job.Amount

	if amount < 0 {
		transactionType = models.TRANSACTION_DB_TYPE_EXPENSE
		amount = -amount
	}

	transactionIds := s.transactions.GenerateUuids(uuid.UUID_TYPE_TRANSACTION, 1)

	if len(transactionIds) < 1 {
		return errs.ErrSystemIsBusy
	}

	now := time.Now().Unix()
	_, utcOffsetSeconds := time.Unix(job.TxUnixTime, 0).In(s.CurrentConfig().BankSync.Location()).Zone()

	transaction := &models.Transaction{
		TransactionId:     transactionIds[0],
		Uid:               job.Uid,
		Type:              transactionType,
		CategoryId:        categoryId,
		TransactionTime:   utils.GetMinTransactionTimeFromUnixTime(job.TxUnixTime),
		TimezoneUtcOffset: int16(utcOffsetSeconds / 60),
		AccountId:         accountId,
		Amount:            amount,
		Comment:           truncateText(job.Description, 255),
		CreatedIp:         "127.0.0.1",
		CreatedUnixTime:   now,
		UpdatedUnixTime:   now,
	}

	pictureUpdateModel := &models.TransactionPictureInfo{
		TransactionId:   transaction.TransactionId,
		UpdatedUnixTime: now,
	}

	userDataDb := s.UserDataDB(job.Uid)

	return userDataDb.DoTransaction(c, func(sess *xorm.Session) error {
		err := s.transactions.doCreateTransaction(c, userDataDb, sess, transaction, nil, nil, nil, pictureUpdateModel)

		if err != nil {
			return err
		}

		updated, err := sess.Cols("status", "category_id", "transaction_id", "last_error", "updated_unix_time").
			Where("job_id=? AND uid=? AND status=?", job.JobId, job.Uid, job.Status).
			Update(&models.BankSyncJob{
				Status:          models.BANK_SYNC_JOB_STATUS_DONE,
				CategoryId:      categoryId,
				TransactionId:   transaction.TransactionId,
				LastError:       "",
				UpdatedUnixTime: now,
			})

		if err != nil {
			return err
		}

		if updated < 1 {
			return errBankSyncJobChanged
		}

		job.TransactionId = transaction.TransactionId

		return nil
	})
}

// RunWorker processes jobs until c is done: pending jobs in batches, then waiting ones with an
// id cursor, then sleeps until a wake signal or BankSyncWorkerInterval.
func (s *BankSyncService) RunWorker(c core.Context) {
	ticker := time.NewTicker(BankSyncWorkerInterval)
	defer ticker.Stop()

	log.Infof(c, "[bank_sync.RunWorker] bank sync worker started")

	for {
		s.drainPending(c)
		s.drainWaiting(c)

		select {
		case <-c.Done():
			return
		case <-s.WakesUp():
		case <-ticker.C:
		}
	}
}

func (s *BankSyncService) drainPending(c core.Context) {
	for c.Err() == nil {
		jobs, err := s.fetchJobs(c, 0, 0, bankSyncFetchLimit, models.BANK_SYNC_JOB_STATUS_PENDING)

		if err != nil {
			log.Errorf(c, "[bank_sync.drainPending] failed to fetch pending jobs, because %s", err.Error())
			return
		}

		processed := 0

		for _, job := range jobs {
			if c.Err() != nil {
				return
			}

			if err := s.ProcessJob(c, job); err != nil {
				log.Errorf(c, "[bank_sync.drainPending] failed to process job \"id:%d\", because %s", job.JobId, err.Error())
				continue
			}

			processed++
		}

		// a job failing before its status changes (e.g. database error) stays pending: stop instead of spinning
		if len(jobs) < bankSyncFetchLimit || processed == 0 {
			return
		}
	}
}

// drainWaiting walks waiting jobs with an id cursor: their set does not shrink when nothing was
// mapped, so without the cursor the pass would loop on the same batch or never reach the rest.
func (s *BankSyncService) drainWaiting(c core.Context) {
	afterId := int64(0)

	for c.Err() == nil {
		jobs, err := s.fetchJobs(c, 0, afterId, bankSyncFetchLimit, models.BANK_SYNC_JOB_STATUS_WAITING_MAPPING, models.BANK_SYNC_JOB_STATUS_NEEDS_REVIEW)

		if err != nil {
			log.Errorf(c, "[bank_sync.drainWaiting] failed to fetch waiting jobs, because %s", err.Error())
			return
		}

		for _, job := range jobs {
			if c.Err() != nil {
				return
			}

			if err := s.ProcessJob(c, job); err != nil {
				log.Errorf(c, "[bank_sync.drainWaiting] failed to process job \"id:%d\", because %s", job.JobId, err.Error())
			}

			afterId = job.JobId
		}

		if len(jobs) < bankSyncFetchLimit {
			return
		}
	}
}
