package services

import (
	"sort"
	"strconv"
	"time"

	"xorm.io/xorm"

	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/errs"
	"github.com/mayswind/ezbookkeeping/pkg/models"
)

// bankSyncSuggestion is a suggested category, 0 means nothing to suggest
type bankSyncSuggestion struct {
	CategoryId int64
	Source     models.BankSyncSuggestionSource
}

// checkCategory verifies category can hold a transaction of the direction: it belongs to user,
// is a visible secondary category and its type matches (the same checks as creating a transaction).
func (s *BankSyncService) checkCategory(c core.Context, uid int64, categoryId int64, direction models.BankSyncDirection) error {
	category, err := TransactionCategories.GetCategoryByCategoryId(c, uid, categoryId)

	if err != nil {
		return err
	}

	if category.ParentCategoryId == models.LevelOneTransactionCategoryParentId {
		return errs.ErrCannotUsePrimaryCategoryForTransaction
	}

	if category.Hidden {
		return errs.ErrCannotUseHiddenTransactionCategory
	}

	if (direction == models.BANK_SYNC_DIRECTION_EXPENSE && category.Type != models.CATEGORY_TYPE_EXPENSE) ||
		(direction == models.BANK_SYNC_DIRECTION_INCOME && category.Type != models.CATEGORY_TYPE_INCOME) {
		return errs.ErrBankSyncCategoryTypeNotMatch
	}

	return nil
}

// checkAccount verifies account belongs to user and can hold transactions (not a parent of sub-accounts, not hidden)
func (s *BankSyncService) checkAccount(c core.Context, uid int64, accountId int64) error {
	account, err := Accounts.GetAccountByAccountId(c, uid, accountId)

	if err != nil {
		return err
	}

	if account.Type == models.ACCOUNT_TYPE_MULTI_SUB_ACCOUNTS {
		return errs.ErrCannotAddTransactionToParentAccount
	}

	if account.Hidden {
		return errs.ErrCannotUseHiddenAccount
	}

	return nil
}

// mccRuleFor returns the enabled mcc rule with the lowest priority covering mcc, nil if none
func (s *BankSyncService) mccRuleFor(sess *xorm.Session, uid int64, mcc int32, direction models.BankSyncDirection) (*models.BankSyncMccRule, error) {
	rule := &models.BankSyncMccRule{}
	has, err := sess.Where("uid=? AND enabled=? AND direction=? AND mcc_from<=? AND mcc_to>=?", uid, true, direction, mcc, mcc).
		OrderBy("priority asc, rule_id asc").Limit(1).Get(rule)

	if err != nil || !has {
		return nil, err
	}

	return rule, nil
}

// merchantRuleFor returns the enabled merchant rule, nil if none
func (s *BankSyncService) merchantRuleFor(sess *xorm.Session, uid int64, mcc int32, direction models.BankSyncDirection, description string) (*models.BankSyncMerchantRule, error) {
	rule := &models.BankSyncMerchantRule{}
	has, err := sess.Where("uid=? AND enabled=? AND mcc=? AND direction=? AND description=?", uid, true, mcc, direction, description).Get(rule)

	if err != nil || !has {
		return nil, err
	}

	return rule, nil
}

// suggestCategory returns category by priority: merchant rule, then mcc rule, then (withHistory)
// the category this merchant went with last time
func (s *BankSyncService) suggestCategory(sess *xorm.Session, uid int64, mcc int32, direction models.BankSyncDirection, rawDescription string, withHistory bool) (bankSyncSuggestion, error) {
	description := models.BankSyncMerchantDescription(rawDescription)

	if description != "" {
		rule, err := s.merchantRuleFor(sess, uid, mcc, direction, description)

		if err != nil {
			return bankSyncSuggestion{}, err
		}

		if rule != nil {
			return bankSyncSuggestion{CategoryId: rule.CategoryId, Source: models.BANK_SYNC_SUGGESTION_MERCHANT_RULE}, nil
		}
	}

	rule, err := s.mccRuleFor(sess, uid, mcc, direction)

	if err != nil {
		return bankSyncSuggestion{}, err
	}

	if rule != nil {
		return bankSyncSuggestion{CategoryId: rule.CategoryId, Source: models.BANK_SYNC_SUGGESTION_MCC_RULE}, nil
	}

	if withHistory && description != "" {
		last, err := s.lastCategoryFor(sess, uid, mcc, direction, description)

		if err != nil {
			return bankSyncSuggestion{}, err
		}

		if last != 0 {
			return bankSyncSuggestion{CategoryId: last, Source: models.BANK_SYNC_SUGGESTION_HISTORY}, nil
		}
	}

	return bankSyncSuggestion{}, nil
}

// GetMccRules returns all mcc rules of user, disabled ones included
func (s *BankSyncService) GetMccRules(c core.Context, uid int64) ([]*models.BankSyncMccRule, error) {
	if uid <= 0 {
		return nil, errs.ErrUserIdInvalid
	}

	var rules []*models.BankSyncMccRule
	err := s.UserDataDB(uid).NewSession(c).Where("uid=?", uid).OrderBy("mcc_from asc, mcc_to asc, direction asc").Find(&rules)

	return rules, err
}

// CreateMccRule adds mcc rule and wakes the worker. Returns how many waiting jobs the rule covers.
func (s *BankSyncService) CreateMccRule(c core.Context, uid int64, rule *models.BankSyncMccRule) (int64, error) {
	if rule.MccFrom < 0 || rule.MccTo > models.BankSyncMaxMcc || rule.MccFrom > rule.MccTo {
		return 0, errs.ErrBankSyncMccRangeInvalid
	}

	if !rule.Direction.IsValid() {
		return 0, errs.ErrBankSyncDirectionInvalid
	}

	if err := s.checkCategory(c, uid, rule.CategoryId, rule.Direction); err != nil {
		return 0, err
	}

	if rule.Priority <= 0 {
		rule.Priority = models.BankSyncDefaultRulePriority
	}

	now := time.Now().Unix()
	rule.RuleId = 0
	rule.Uid = uid
	rule.Enabled = true
	rule.Note = truncateText(rule.Note, 255)
	rule.CreatedUnixTime = now
	rule.UpdatedUnixTime = now

	sess := s.UserDataDB(uid).NewSession(c)
	exists, err := sess.Where("uid=? AND mcc_from=? AND mcc_to=? AND direction=?", uid, rule.MccFrom, rule.MccTo, rule.Direction).Exist(&models.BankSyncMccRule{})

	if err != nil {
		return 0, err
	}

	if exists {
		return 0, errs.ErrBankSyncRuleAlreadyExists
	}

	if _, err := s.UserDataDB(uid).NewSession(c).Insert(rule); err != nil {
		if isUniqueViolation(err) {
			return 0, errs.ErrBankSyncRuleAlreadyExists
		}

		return 0, err
	}

	queued := s.queuedForMccRule(c, uid, rule)
	s.Wake()

	return queued, nil
}

// ModifyMccRule changes category, enabled flag and note; range and direction make another rule.
// Transactions already written to the ledger are not rewritten.
func (s *BankSyncService) ModifyMccRule(c core.Context, uid int64, ruleId int64, categoryId int64, enabled bool, note string) (*models.BankSyncMccRule, int64, error) {
	rule := &models.BankSyncMccRule{}
	has, err := s.UserDataDB(uid).NewSession(c).Where("rule_id=? AND uid=?", ruleId, uid).Get(rule)

	if err != nil {
		return nil, 0, err
	}

	if !has {
		return nil, 0, errs.ErrBankSyncRuleNotFound
	}

	if err := s.checkCategory(c, uid, categoryId, rule.Direction); err != nil {
		return nil, 0, err
	}

	rule.CategoryId = categoryId
	rule.Enabled = enabled
	rule.Note = truncateText(note, 255)
	rule.UpdatedUnixTime = time.Now().Unix()

	_, err = s.UserDataDB(uid).NewSession(c).Cols("category_id", "enabled", "note", "updated_unix_time").Where("rule_id=? AND uid=?", ruleId, uid).Update(rule)

	if err != nil {
		return nil, 0, err
	}

	queued := int64(0)

	if rule.Enabled {
		queued = s.queuedForMccRule(c, uid, rule)
	}

	s.Wake()

	return rule, queued, nil
}

// queuedForMccRule counts waiting jobs covered by rule; only for UI, so errors give 0
func (s *BankSyncService) queuedForMccRule(c core.Context, uid int64, rule *models.BankSyncMccRule) int64 {
	counts, err := s.waitingCounts(s.UserDataDB(uid).NewSession(c), uid)

	if err != nil {
		return 0
	}

	queued := int64(0)

	for key, count := range counts {
		if key.Direction == rule.Direction && key.Mcc >= rule.MccFrom && key.Mcc <= rule.MccTo {
			queued += count
		}
	}

	return queued
}

// GetMerchantRules returns all merchant rules of user
func (s *BankSyncService) GetMerchantRules(c core.Context, uid int64) ([]*models.BankSyncMerchantRule, error) {
	if uid <= 0 {
		return nil, errs.ErrUserIdInvalid
	}

	var rules []*models.BankSyncMerchantRule
	err := s.UserDataDB(uid).NewSession(c).Where("uid=?", uid).OrderBy("description asc, mcc asc, direction asc").Find(&rules)

	return rules, err
}

// CreateMerchantRule adds merchant rule. applyToMcc also adds a rule for the whole mcc, so other
// merchants of this mcc follow it. Returns how many waiting jobs it covers.
func (s *BankSyncService) CreateMerchantRule(c core.Context, uid int64, rule *models.BankSyncMerchantRule, applyToMcc bool) (int64, error) {
	rule.Description = truncateText(models.BankSyncMerchantDescription(rule.Description), 255)

	if rule.Description == "" {
		return 0, errs.ErrBankSyncDescriptionEmpty
	}

	if rule.Mcc < 0 || rule.Mcc > models.BankSyncMaxMcc {
		return 0, errs.ErrBankSyncMccRangeInvalid
	}

	if !rule.Direction.IsValid() {
		return 0, errs.ErrBankSyncDirectionInvalid
	}

	if err := s.checkCategory(c, uid, rule.CategoryId, rule.Direction); err != nil {
		return 0, err
	}

	sess := s.UserDataDB(uid).NewSession(c)
	exists, err := sess.Where("uid=? AND mcc=? AND direction=? AND description=?", uid, rule.Mcc, rule.Direction, rule.Description).Exist(&models.BankSyncMerchantRule{})

	if err != nil {
		return 0, err
	}

	if exists {
		return 0, errs.ErrBankSyncRuleAlreadyExists
	}

	now := time.Now().Unix()
	rule.RuleId = 0
	rule.Uid = uid
	rule.Enabled = true
	rule.CreatedUnixTime = now
	rule.UpdatedUnixTime = now

	if _, err := s.UserDataDB(uid).NewSession(c).Insert(rule); err != nil {
		if isUniqueViolation(err) {
			return 0, errs.ErrBankSyncRuleAlreadyExists
		}

		return 0, err
	}

	if applyToMcc {
		// CreateMccRule counts queued jobs of the whole mcc and wakes the worker
		return s.CreateMccRule(c, uid, &models.BankSyncMccRule{
			MccFrom:    rule.Mcc,
			MccTo:      rule.Mcc,
			Direction:  rule.Direction,
			CategoryId: rule.CategoryId,
			Note:       rule.Description,
		})
	}

	queued := int64(0)

	if merchants, err := s.waitingMerchants(s.UserDataDB(uid).NewSession(c), uid); err == nil {
		for _, m := range merchants {
			if m.Mcc == rule.Mcc && m.Direction == rule.Direction && m.Description == rule.Description {
				queued = m.WaitingJobs
			}
		}
	}

	s.Wake()

	return queued, nil
}

// ModifyMerchantRule changes category and enabled flag and wakes the worker
func (s *BankSyncService) ModifyMerchantRule(c core.Context, uid int64, ruleId int64, categoryId int64, enabled bool) (*models.BankSyncMerchantRule, error) {
	rule := &models.BankSyncMerchantRule{}
	has, err := s.UserDataDB(uid).NewSession(c).Where("rule_id=? AND uid=?", ruleId, uid).Get(rule)

	if err != nil {
		return nil, err
	}

	if !has {
		return nil, errs.ErrBankSyncRuleNotFound
	}

	if err := s.checkCategory(c, uid, categoryId, rule.Direction); err != nil {
		return nil, err
	}

	rule.CategoryId = categoryId
	rule.Enabled = enabled
	rule.UpdatedUnixTime = time.Now().Unix()

	_, err = s.UserDataDB(uid).NewSession(c).Cols("category_id", "enabled", "updated_unix_time").Where("rule_id=? AND uid=?", ruleId, uid).Update(rule)

	if err != nil {
		return nil, err
	}

	s.Wake()

	return rule, nil
}

// GetAccountMappings returns all account mappings of user
func (s *BankSyncService) GetAccountMappings(c core.Context, uid int64) ([]*models.BankSyncAccountMapping, error) {
	if uid <= 0 {
		return nil, errs.ErrUserIdInvalid
	}

	var mappings []*models.BankSyncAccountMapping
	err := s.UserDataDB(uid).NewSession(c).Where("uid=?", uid).OrderBy("source asc, bank_account_id asc").Find(&mappings)

	return mappings, err
}

// SaveAccountMapping creates or changes the account for a bank account and wakes the worker.
// There is no default account on purpose: a transaction on a wrong account breaks the balance.
// Returns how many jobs of this bank account were waiting.
func (s *BankSyncService) SaveAccountMapping(c core.Context, uid int64, mapping *models.BankSyncAccountMapping) (int64, error) {
	if mapping.Source != models.BANK_SYNC_SOURCE_MONO && mapping.Source != models.BANK_SYNC_SOURCE_PRIVAT {
		return 0, errs.ErrBankSyncSourceInvalid
	}

	if err := s.checkAccount(c, uid, mapping.AccountId); err != nil {
		return 0, err
	}

	now := time.Now().Unix()
	mapping.Uid = uid
	mapping.Name = truncateText(mapping.Name, 64)
	mapping.UpdatedUnixTime = now

	err := s.UserDataDB(uid).DoTransaction(c, func(sess *xorm.Session) error {
		updated, err := sess.Cols("account_id", "name", "updated_unix_time").
			Where("uid=? AND source=? AND bank_account_id=?", uid, mapping.Source, mapping.BankAccountId).Update(mapping)

		if err != nil || updated > 0 {
			return err
		}

		mapping.MappingId = 0
		mapping.CreatedUnixTime = now
		_, err = sess.Insert(mapping)

		return err
	})

	if err != nil {
		return 0, err
	}

	queued := int64(0)

	if waiting, err := s.waitingAccounts(s.UserDataDB(uid).NewSession(c), uid); err == nil {
		for _, w := range waiting {
			if w.Source == mapping.Source && w.BankAccountId == mapping.BankAccountId {
				queued = w.WaitingJobs
			}
		}
	}

	s.Wake()

	return queued, nil
}

// accountMappingFor returns the mapped account, nil if none
func (s *BankSyncService) accountMappingFor(sess *xorm.Session, uid int64, source models.BankSyncSource, bankAccountId string) (*models.BankSyncAccountMapping, error) {
	mapping := &models.BankSyncAccountMapping{}
	has, err := sess.Where("uid=? AND source=? AND bank_account_id=?", uid, source, bankAccountId).Get(mapping)

	if err != nil || !has {
		return nil, err
	}

	return mapping, nil
}

// GetPending returns everything that waits for user: unmapped bank accounts, merchants or mcc
// without category (depending on mode), jobs to confirm with a suggested category, failed jobs.
// Suggestions are computed on every call, so a new rule changes them for waiting jobs at once.
func (s *BankSyncService) GetPending(c core.Context, uid int64) (*models.BankSyncPendingResponse, error) {
	if uid <= 0 {
		return nil, errs.ErrUserIdInvalid
	}

	sess := s.UserDataDB(uid).NewSession(c)
	mode, err := s.mappingMode(sess, uid)

	if err != nil {
		return nil, err
	}

	result := &models.BankSyncPendingResponse{MappingMode: mode}

	if result.Accounts, err = s.pendingAccounts(sess, uid); err != nil {
		return nil, err
	}

	merchants, err := s.waitingMerchants(sess, uid)

	if err != nil {
		return nil, err
	}

	// a merchant whose category is already found waits only for the account, which is listed above
	result.Merchants = make([]*models.BankSyncWaitingMerchantResponse, 0, len(merchants))

	for _, m := range merchants {
		suggestion, err := s.suggestCategory(sess, uid, m.Mcc, m.Direction, m.Description, false)

		if err != nil {
			return nil, err
		}

		if suggestion.CategoryId == 0 {
			result.Merchants = append(result.Merchants, m)
		}
	}

	if result.MccKeys, err = s.pendingMccKeys(sess, uid, merchants); err != nil {
		return nil, err
	}

	reviewJobs, err := s.fetchJobs(c, uid, 0, 0, models.BANK_SYNC_JOB_STATUS_NEEDS_REVIEW)

	if err != nil {
		return nil, err
	}

	result.Review = make([]*models.BankSyncJobInfoResponse, 0, len(reviewJobs))

	for _, job := range reviewJobs {
		suggestion, err := s.suggestCategory(sess, uid, job.Mcc, job.Direction(), job.Description, true)

		if err != nil {
			return nil, err
		}

		info, err := s.jobInfo(sess, job)

		if err != nil {
			return nil, err
		}

		info.SuggestedCategory = strconv.FormatInt(suggestion.CategoryId, 10)
		info.SuggestionSource = suggestion.Source
		result.Review = append(result.Review, info)
	}

	failedJobs, err := s.fetchJobs(c, uid, 0, 200, models.BANK_SYNC_JOB_STATUS_FAILED)

	if err != nil {
		return nil, err
	}

	result.Failed = make([]*models.BankSyncJobInfoResponse, 0, len(failedJobs))

	for _, job := range failedJobs {
		info, err := s.jobInfo(sess, job)

		if err != nil {
			return nil, err
		}

		result.Failed = append(result.Failed, info)
	}

	return result, nil
}

// pendingAccounts returns bank accounts of waiting jobs that still have no mapping
func (s *BankSyncService) pendingAccounts(sess *xorm.Session, uid int64) ([]*models.BankSyncWaitingAccountResponse, error) {
	waiting, err := s.waitingAccounts(sess, uid)

	if err != nil {
		return nil, err
	}

	result := make([]*models.BankSyncWaitingAccountResponse, 0, len(waiting))

	for _, w := range waiting {
		mapping, err := s.accountMappingFor(sess, uid, w.Source, w.BankAccountId)

		if err != nil {
			return nil, err
		}

		if mapping == nil {
			result = append(result, w)
		}
	}

	return result, nil
}

// pendingMccKeys returns mcc keys without rule: from unmapped key history (resolved ones as history,
// after the debt) plus mcc of waiting jobs that never got into history (e.g. jobs that waited in another mode)
func (s *BankSyncService) pendingMccKeys(sess *xorm.Session, uid int64, merchants []*models.BankSyncWaitingMerchantResponse) ([]*models.BankSyncUnmappedKeyResponse, error) {
	counts, err := s.waitingCounts(sess, uid)

	if err != nil {
		return nil, err
	}

	var history []*models.BankSyncUnmappedKey

	if err := sess.Where("uid=? AND key_type=?", uid, models.BANK_SYNC_KEY_TYPE_MCC).Limit(500).Find(&history); err != nil {
		return nil, err
	}

	result := make([]*models.BankSyncUnmappedKeyResponse, 0, len(history))
	seen := make(map[bankSyncWaitingKey]bool, len(history))

	for _, key := range history {
		mcc, err := strconv.ParseInt(key.KeyValue, 10, 32)

		if err != nil {
			continue
		}

		waitingKey := bankSyncWaitingKey{Mcc: int32(mcc), Direction: key.Direction}
		seen[waitingKey] = true
		rule, err := s.mccRuleFor(sess, uid, int32(mcc), key.Direction)

		if err != nil {
			return nil, err
		}

		result = append(result, &models.BankSyncUnmappedKeyResponse{
			Source:       key.Source,
			KeyType:      key.KeyType,
			Key:          key.KeyValue,
			Direction:    key.Direction,
			SampleDesc:   key.SampleDesc,
			Hits:         key.Hits,
			WaitingJobs:  counts[waitingKey],
			LastSeenTime: key.LastSeenUnixTime,
			Resolved:     rule != nil,
		})
	}

	for _, m := range merchants {
		waitingKey := bankSyncWaitingKey{Mcc: m.Mcc, Direction: m.Direction}

		if seen[waitingKey] {
			continue
		}

		seen[waitingKey] = true
		rule, err := s.mccRuleFor(sess, uid, m.Mcc, m.Direction)

		if err != nil {
			return nil, err
		}

		if rule != nil {
			continue // jobs of this mcc wait only for the account
		}

		result = append(result, &models.BankSyncUnmappedKeyResponse{
			Source:      models.BANK_SYNC_SOURCE_MONO,
			KeyType:     models.BANK_SYNC_KEY_TYPE_MCC,
			Key:         strconv.Itoa(int(m.Mcc)),
			Direction:   m.Direction,
			SampleDesc:  m.Description,
			Hits:        int32(counts[waitingKey]),
			WaitingJobs: counts[waitingKey],
		})
	}

	// debt first: unresolved, most blocking, most frequent
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Resolved != result[j].Resolved {
			return !result[i].Resolved
		}

		if result[i].WaitingJobs != result[j].WaitingJobs {
			return result[i].WaitingJobs > result[j].WaitingJobs
		}

		return result[i].Hits > result[j].Hits
	})

	return result, nil
}

func (s *BankSyncService) jobInfo(sess *xorm.Session, job *models.BankSyncJob) (*models.BankSyncJobInfoResponse, error) {
	accountId := int64(0)
	mapping, err := s.accountMappingFor(sess, job.Uid, job.Source, job.BankAccountId)

	if err != nil {
		return nil, err
	}

	if mapping != nil {
		accountId = mapping.AccountId
	}

	return &models.BankSyncJobInfoResponse{
		Id:                strconv.FormatInt(job.JobId, 10),
		Source:            job.Source,
		BankAccountId:     job.BankAccountId,
		Time:              job.TxUnixTime,
		Amount:            job.Amount,
		Mcc:               job.Mcc,
		Description:       job.Description,
		Hold:              job.Hold,
		Direction:         job.Direction(),
		Status:            job.Status,
		LastError:         job.LastError,
		AccountId:         strconv.FormatInt(accountId, 10),
		SuggestedCategory: "0",
	}, nil
}
