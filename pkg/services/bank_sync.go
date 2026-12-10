package services

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"xorm.io/xorm"

	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/datastore"
	"github.com/mayswind/ezbookkeeping/pkg/errs"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/settings"
)

// BankSyncService represents bank sync service: queue of bank transactions,
// mapping rules and writing transactions to ledger (ported from ezbk-tool).
//
// Every method reached from user requests takes uid and filters by it,
// including updates by id, so another user's id changes nothing.
type BankSyncService struct {
	ServiceUsingDB
	ServiceUsingConfig
	transactions *TransactionService
	wakeUp       chan struct{}
}

// Initialize a bank sync service singleton instance
var (
	BankSync = &BankSyncService{
		ServiceUsingDB: ServiceUsingDB{
			container: datastore.Container,
		},
		ServiceUsingConfig: ServiceUsingConfig{
			container: settings.Container,
		},
		transactions: Transactions,
		wakeUp:       make(chan struct{}, 1),
	}
)

// Wake wakes the worker up. Several signals in a row merge into one:
// the worker walks all jobs in one pass anyway.
func (s *BankSyncService) Wake() {
	select {
	case s.wakeUp <- struct{}{}:
	default:
	}
}

// WakesUp returns the channel the worker waits on
func (s *BankSyncService) WakesUp() <-chan struct{} {
	return s.wakeUp
}

// GetUserSetting returns bank sync settings of user, creating them (with a new webhook token) on first use
func (s *BankSyncService) GetUserSetting(c core.Context, uid int64) (*models.BankSyncUserSetting, error) {
	if uid <= 0 {
		return nil, errs.ErrUserIdInvalid
	}

	setting := &models.BankSyncUserSetting{}
	has, err := s.UserDataDB(uid).NewSession(c).Where("uid=?", uid).Get(setting)

	if err != nil {
		return nil, err
	}

	if has {
		return setting, nil
	}

	token, err := newWebhookToken()

	if err != nil {
		return nil, err
	}

	now := time.Now().Unix()
	setting = &models.BankSyncUserSetting{
		Uid:             uid,
		WebhookToken:    token,
		MappingMode:     models.BANK_SYNC_MAPPING_MODE_MCC,
		CreatedUnixTime: now,
		UpdatedUnixTime: now,
	}

	_, err = s.UserDataDB(uid).NewSession(c).Insert(setting)

	if err != nil && isUniqueViolation(err) {
		// created by a concurrent request
		setting = &models.BankSyncUserSetting{}
		_, err = s.UserDataDB(uid).NewSession(c).Where("uid=?", uid).Get(setting)
	}

	if err != nil {
		return nil, err
	}

	return setting, nil
}

// GetUidByWebhookToken returns the owner of webhook token, 0 when the token is unknown
func (s *BankSyncService) GetUidByWebhookToken(c core.Context, token string) (int64, error) {
	if token == "" {
		return 0, nil
	}

	for i := 0; i < s.UserDataDBCount(); i++ {
		setting := &models.BankSyncUserSetting{}
		has, err := s.UserDataDBByIndex(i).NewSession(c).Where("webhook_token=?", token).Get(setting)

		if err != nil {
			return 0, err
		}

		if has {
			return setting.Uid, nil
		}
	}

	return 0, nil
}

// WebhookUrl returns the public webhook url of user, empty when public base url is not configured
func (s *BankSyncService) WebhookUrl(setting *models.BankSyncUserSetting) string {
	baseUrl := s.CurrentConfig().BankSync.MonoWebhookBaseUrl

	if baseUrl == "" {
		return ""
	}

	return baseUrl + "/" + setting.WebhookToken
}

// SetMappingMode switches mapping mode and wakes the worker: waiting jobs are checked by the new mode at once
func (s *BankSyncService) SetMappingMode(c core.Context, uid int64, mode models.BankSyncMappingMode) error {
	if !mode.IsValid() {
		return errs.ErrBankSyncMappingModeInvalid
	}

	if _, err := s.GetUserSetting(c, uid); err != nil {
		return err
	}

	_, err := s.UserDataDB(uid).NewSession(c).Cols("mapping_mode", "updated_unix_time").Where("uid=?", uid).Update(&models.BankSyncUserSetting{
		MappingMode:     mode,
		UpdatedUnixTime: time.Now().Unix(),
	})

	if err != nil {
		return err
	}

	s.Wake()

	return nil
}

// SetMonoWebhookRegistered stores the time of successful monobank webhook registration
func (s *BankSyncService) SetMonoWebhookRegistered(c core.Context, uid int64, unixTime int64) error {
	_, err := s.UserDataDB(uid).NewSession(c).Cols("mono_webhook_registered_unix_time", "updated_unix_time").Where("uid=?", uid).Update(&models.BankSyncUserSetting{
		MonoWebhookRegisteredUnixTime: unixTime,
		UpdatedUnixTime:               time.Now().Unix(),
	})

	return err
}

// mappingMode returns mapping mode of user without creating settings, mcc by default
func (s *BankSyncService) mappingMode(sess *xorm.Session, uid int64) (models.BankSyncMappingMode, error) {
	setting := &models.BankSyncUserSetting{}
	has, err := sess.Where("uid=?", uid).Get(setting)

	if err != nil {
		return "", err
	}

	if !has || !setting.MappingMode.IsValid() {
		return models.BANK_SYNC_MAPPING_MODE_MCC, nil
	}

	return setting.MappingMode, nil
}

// newWebhookToken returns a random secret for webhook path. Monobank signs webhooks of all
// clients with one key, so the signature proves "from bank" but not "for this user": the token does.
func newWebhookToken() (string, error) {
	raw := make([]byte, 32)

	if _, err := rand.Read(raw); err != nil {
		return "", err
	}

	return hex.EncodeToString(raw), nil
}

// isUniqueViolation returns whether err is a unique constraint violation (sqlite, mysql or postgres)
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}

	msg := strings.ToLower(err.Error())

	return strings.Contains(msg, "unique constraint") || strings.Contains(msg, "duplicate entry") || strings.Contains(msg, "duplicate key")
}

// errBankSyncJobChanged aborts a database transaction when a job changed between read and write
var errBankSyncJobChanged = errors.New("bank sync job changed concurrently")
