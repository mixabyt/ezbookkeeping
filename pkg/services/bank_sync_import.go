package services

import (
	"errors"
	"time"

	"xorm.io/xorm"

	"github.com/mayswind/ezbookkeeping/pkg/banksync/toolimport"
	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/errs"
	"github.com/mayswind/ezbookkeeping/pkg/models"
)

// BankSyncImportStats counts what was imported (or would be, in dry run) and what already existed
type BankSyncImportStats struct {
	Jobs, JobsExisting                   int
	MccRules, MccRulesExisting           int
	MerchantRules, MerchantRulesExisting int
	AccountMappings                      int
	UnmappedKeys, UnmappedKeysExisting   int
	JobsByStatus                         map[string]int
}

// ImportToolUserData moves data of one ezbk-tool user to uid in one database transaction.
// Existing rows (same unique key) are kept, so the import can be repeated safely. The webhook
// token is taken over, so the url already registered in monobank keeps working.
// In dry run the transaction is rolled back after counting.
func (s *BankSyncService) ImportToolUserData(c core.Context, uid int64, data *toolimport.UserData, dryRun bool) (*BankSyncImportStats, error) {
	if uid <= 0 {
		return nil, errs.ErrUserIdInvalid
	}

	stats := &BankSyncImportStats{JobsByStatus: make(map[string]int)}
	now := time.Now().Unix()

	err := s.UserDataDB(uid).DoTransaction(c, func(sess *xorm.Session) error {
		if err := s.importUserSetting(sess, uid, data.User, now); err != nil {
			return err
		}

		for _, rule := range data.MccRules {
			exists, err := sess.Where("uid=? AND mcc_from=? AND mcc_to=? AND direction=?", uid, rule.MccFrom, rule.MccTo, rule.Direction).Exist(&models.BankSyncMccRule{})

			if err != nil {
				return err
			}

			if exists {
				stats.MccRulesExisting++
				continue
			}

			if _, err := sess.Insert(&models.BankSyncMccRule{
				Uid: uid, MccFrom: rule.MccFrom, MccTo: rule.MccTo, Direction: models.BankSyncDirection(rule.Direction),
				Priority: rule.Priority, CategoryId: rule.CategoryId, Enabled: rule.Enabled, Note: truncateText(rule.Note, 255),
				CreatedUnixTime: now, UpdatedUnixTime: now,
			}); err != nil {
				return err
			}

			stats.MccRules++
		}

		for _, rule := range data.MerchantRules {
			exists, err := sess.Where("uid=? AND mcc=? AND direction=? AND description=?", uid, rule.Mcc, rule.Direction, rule.Description).Exist(&models.BankSyncMerchantRule{})

			if err != nil {
				return err
			}

			if exists {
				stats.MerchantRulesExisting++
				continue
			}

			if _, err := sess.Insert(&models.BankSyncMerchantRule{
				Uid: uid, Mcc: rule.Mcc, Direction: models.BankSyncDirection(rule.Direction), Description: rule.Description,
				CategoryId: rule.CategoryId, Enabled: rule.Enabled, CreatedUnixTime: now, UpdatedUnixTime: now,
			}); err != nil {
				return err
			}

			stats.MerchantRules++
		}

		for _, mapping := range data.AccountMappings {
			model := &models.BankSyncAccountMapping{
				Uid: uid, Source: models.BankSyncSource(mapping.Source), BankAccountId: mapping.BankAccountId,
				AccountId: mapping.AccountId, Name: truncateText(mapping.Name, 64), CreatedUnixTime: now, UpdatedUnixTime: now,
			}
			updated, err := sess.Cols("account_id", "name", "updated_unix_time").
				Where("uid=? AND source=? AND bank_account_id=?", uid, mapping.Source, mapping.BankAccountId).Update(model)

			if err != nil {
				return err
			}

			if updated == 0 {
				if _, err := sess.Insert(model); err != nil {
					return err
				}
			}

			stats.AccountMappings++
		}

		for _, key := range data.UnmappedKeys {
			exists, err := sess.Where("uid=? AND source=? AND key_type=? AND key_value=? AND direction=?", uid, key.Source, key.KeyType, key.Key, key.Direction).Exist(&models.BankSyncUnmappedKey{})

			if err != nil {
				return err
			}

			if exists {
				stats.UnmappedKeysExisting++
				continue
			}

			if _, err := sess.Insert(&models.BankSyncUnmappedKey{
				Uid: uid, Source: models.BankSyncSource(key.Source), KeyType: models.BankSyncKeyType(key.KeyType),
				KeyValue: truncateText(key.Key, 255), Direction: models.BankSyncDirection(key.Direction),
				SampleDesc: truncateText(key.SampleDesc, 1024), Hits: key.Hits,
				FirstSeenUnixTime: key.FirstSeen, LastSeenUnixTime: key.LastSeen,
			}); err != nil {
				return err
			}

			stats.UnmappedKeys++
		}

		// jobs in original order, so the worker and lists keep the order of arrival
		for _, job := range data.Jobs {
			exists, err := sess.Where("uid=? AND source=? AND tx_id=?", uid, job.Source, job.TxId).Exist(&models.BankSyncJob{})

			if err != nil {
				return err
			}

			if exists {
				stats.JobsExisting++
				continue
			}

			if _, err := sess.Insert(&models.BankSyncJob{
				Uid: uid, Source: models.BankSyncSource(job.Source), TxId: job.TxId, BankAccountId: job.BankAccountId,
				TxUnixTime: job.TxTime, Amount: job.Amount, Mcc: job.Mcc, Description: truncateText(job.Description, 1024),
				Hold: job.Hold, Status: models.BankSyncJobStatus(job.Status), Attempts: job.Attempts,
				LastError: truncateText(job.LastError, 1024), CategoryId: job.CategoryId,
				CreatedUnixTime: job.CreatedAt, UpdatedUnixTime: job.UpdatedAt,
			}); err != nil {
				return err
			}

			stats.Jobs++
			stats.JobsByStatus[job.Status]++
		}

		if dryRun {
			return errBankSyncDryRun
		}

		return nil
	})

	if errors.Is(err, errBankSyncDryRun) {
		err = nil
	}

	if err != nil {
		return nil, err
	}

	return stats, nil
}

// ImportBankCategoryMccs adds shared bank category mappings that do not exist yet
func (s *BankSyncService) ImportBankCategoryMccs(c core.Context, items []toolimport.BankCategoryMcc, dryRun bool) (int, error) {
	imported := 0
	now := time.Now().Unix()

	err := s.UserDB().DoTransaction(c, func(sess *xorm.Session) error {
		for _, item := range items {
			exists, err := sess.Where("source=? AND bank_category=?", item.Source, item.BankCategory).Exist(&models.BankSyncBankCategoryMcc{})

			if err != nil {
				return err
			}

			if exists {
				continue
			}

			if _, err := sess.Insert(&models.BankSyncBankCategoryMcc{
				Source: models.BankSyncSource(item.Source), BankCategory: truncateText(item.BankCategory, 255),
				Mcc: item.Mcc, CreatedUnixTime: now, UpdatedUnixTime: now,
			}); err != nil {
				return err
			}

			imported++
		}

		if dryRun {
			return errBankSyncDryRun
		}

		return nil
	})

	if errors.Is(err, errBankSyncDryRun) {
		err = nil
	}

	return imported, err
}

func (s *BankSyncService) importUserSetting(sess *xorm.Session, uid int64, user toolimport.User, now int64) error {
	mode := models.BankSyncMappingMode(user.MappingMode)

	if !mode.IsValid() {
		mode = models.BANK_SYNC_MAPPING_MODE_MCC
	}

	setting := &models.BankSyncUserSetting{
		Uid:                           uid,
		WebhookToken:                  user.WebhookToken,
		MappingMode:                   mode,
		MonoWebhookRegisteredUnixTime: user.MonoWebhookRegisteredAt,
		CreatedUnixTime:               now,
		UpdatedUnixTime:               now,
	}

	updated, err := sess.Cols("webhook_token", "mapping_mode", "mono_webhook_registered_unix_time", "updated_unix_time").Where("uid=?", uid).Update(setting)

	if err != nil || updated > 0 {
		return err
	}

	_, err = sess.Insert(setting)

	return err
}

// errBankSyncDryRun rolls back a dry run import
var errBankSyncDryRun = errors.New("bank sync import dry run")
