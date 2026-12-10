// Package toolimport reads the SQLite database of the standalone ezbk-tool (schema version 9)
// so its data can be moved into bank sync tables. The file is opened read-only.
package toolimport

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3" // sqlite3 driver
)

// RequiredSchemaVersion is the tool schema this reader understands (multi-user)
const RequiredSchemaVersion = 9

// User is a tool user with the ezBookkeeping uid taken from its API token (never the token itself)
type User struct {
	Id                      int64
	Login                   string
	TokenUid                int64 // 0 when the user has no token
	WebhookToken            string
	MonoWebhookRegisteredAt int64
	MappingMode             string
}

// Job is a tool job
type Job struct {
	Id            int64
	Source        string
	TxId          string
	BankAccountId string
	TxTime        int64
	Amount        int64
	Mcc           int32
	Description   string
	Hold          bool
	Status        string
	Attempts      int32
	LastError     string
	CategoryId    int64
	CreatedAt     int64
	UpdatedAt     int64
}

// MccRule is a tool mcc rule
type MccRule struct {
	MccFrom, MccTo int32
	Direction      string
	Priority       int32
	CategoryId     int64
	Enabled        bool
	Note           string
}

// MerchantRule is a tool merchant rule
type MerchantRule struct {
	Mcc         int32
	Direction   string
	Description string
	CategoryId  int64
	Enabled     bool
}

// AccountMapping is a tool account mapping
type AccountMapping struct {
	Source        string
	BankAccountId string
	AccountId     int64
	Name          string
}

// UnmappedKey is a tool unmapped key
type UnmappedKey struct {
	Source, KeyType, Key, Direction, SampleDesc string
	Hits                                        int32
	FirstSeen, LastSeen                         int64
}

// BankCategoryMcc is a shared bank category to mcc mapping
type BankCategoryMcc struct {
	Source, BankCategory string
	Mcc                  int32
}

// UserData is everything of one tool user
type UserData struct {
	User            User
	Jobs            []Job
	MccRules        []MccRule
	MerchantRules   []MerchantRule
	AccountMappings []AccountMapping
	UnmappedKeys    []UnmappedKey
}

// Reader reads a tool database
type Reader struct {
	db *sql.DB
}

// Open opens a copy of the tool database read-only and checks its schema version.
// Never point it at the live database: it is opened as immutable.
func Open(path string) (*Reader, error) {
	// immutable: the file is a copy made with ".backup" that nothing writes to; without it sqlite
	// opening a WAL database tries to create -shm next to it and fails on a read-only mount
	dsn := "file:" + path + "?mode=ro&immutable=1&_query_only=true"
	db, err := sql.Open("sqlite3", dsn)

	if err != nil {
		return nil, err
	}

	var version int
	var dirty bool

	if err := db.QueryRow("SELECT version, dirty FROM schema_migrations LIMIT 1").Scan(&version, &dirty); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("read tool schema version: %w", err)
	}

	if dirty || version != RequiredSchemaVersion {
		_ = db.Close()
		return nil, fmt.Errorf("tool schema version is %d (dirty %v), required %d", version, dirty, RequiredSchemaVersion)
	}

	return &Reader{db: db}, nil
}

// Close closes the database
func (r *Reader) Close() error {
	return r.db.Close()
}

// Users returns all tool users
func (r *Reader) Users() ([]User, error) {
	rows, err := r.db.Query(`SELECT u.id, u.login, u.ezb_token, u.webhook_token, u.mono_webhook_registered_at,
		COALESCE((SELECT value FROM settings s WHERE s.user_id = u.id AND s.key = 'mapping_mode'), 'mcc')
		FROM users u ORDER BY u.id`)

	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var users []User

	for rows.Next() {
		var user User
		var ezbToken string

		if err := rows.Scan(&user.Id, &user.Login, &ezbToken, &user.WebhookToken, &user.MonoWebhookRegisteredAt, &user.MappingMode); err != nil {
			return nil, err
		}

		user.TokenUid = TokenUid(ezbToken)
		users = append(users, user)
	}

	return users, rows.Err()
}

// TokenUid returns the uid ("jti" claim) of an ezBookkeeping JWT without verifying it, 0 if unknown.
// Only the payload is decoded: no key is needed and the token is not kept.
func TokenUid(token string) int64 {
	parts := strings.Split(strings.TrimSpace(token), ".")

	if len(parts) != 3 {
		return 0
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])

	if err != nil {
		return 0
	}

	var claims struct {
		Jti string `json:"jti"`
	}

	if json.Unmarshal(payload, &claims) != nil {
		return 0
	}

	uid, err := strconv.ParseInt(claims.Jti, 10, 64)

	if err != nil {
		return 0
	}

	return uid
}

// UserData returns all data of tool user
func (r *Reader) UserData(user User) (*UserData, error) {
	data := &UserData{User: user}
	var err error

	if data.Jobs, err = r.jobs(user.Id); err != nil {
		return nil, fmt.Errorf("read jobs: %w", err)
	}

	if data.MccRules, err = r.mccRules(user.Id); err != nil {
		return nil, fmt.Errorf("read mcc rules: %w", err)
	}

	if data.MerchantRules, err = r.merchantRules(user.Id); err != nil {
		return nil, fmt.Errorf("read merchant rules: %w", err)
	}

	if data.AccountMappings, err = r.accountMappings(user.Id); err != nil {
		return nil, fmt.Errorf("read account mappings: %w", err)
	}

	if data.UnmappedKeys, err = r.unmappedKeys(user.Id); err != nil {
		return nil, fmt.Errorf("read unmapped keys: %w", err)
	}

	return data, nil
}

func (r *Reader) jobs(userId int64) ([]Job, error) {
	rows, err := r.db.Query(`SELECT id, source, tx_id, account_id, tx_time, amount, mcc, description, hold,
		status, attempts, last_error, ezb_category_id, created_at, updated_at
		FROM jobs WHERE user_id = ? ORDER BY id`, userId)

	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var jobs []Job

	for rows.Next() {
		var job Job
		var categoryId, createdAt, updatedAt string

		if err := rows.Scan(&job.Id, &job.Source, &job.TxId, &job.BankAccountId, &job.TxTime, &job.Amount, &job.Mcc,
			&job.Description, &job.Hold, &job.Status, &job.Attempts, &job.LastError, &categoryId, &createdAt, &updatedAt); err != nil {
			return nil, err
		}

		if categoryId != "" {
			if job.CategoryId, err = strconv.ParseInt(categoryId, 10, 64); err != nil {
				return nil, fmt.Errorf("job %d: category id %q: %w", job.Id, categoryId, err)
			}
		}

		job.CreatedAt = parseTimestamp(createdAt, job.TxTime)
		job.UpdatedAt = parseTimestamp(updatedAt, job.CreatedAt)
		jobs = append(jobs, job)
	}

	return jobs, rows.Err()
}

func (r *Reader) mccRules(userId int64) ([]MccRule, error) {
	rows, err := r.db.Query(`SELECT mcc_from, mcc_to, direction, priority, ezb_category_id, enabled, note
		FROM mcc_category_rules WHERE user_id = ? ORDER BY id`, userId)

	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var rules []MccRule

	for rows.Next() {
		var rule MccRule

		if err := rows.Scan(&rule.MccFrom, &rule.MccTo, &rule.Direction, &rule.Priority, &rule.CategoryId, &rule.Enabled, &rule.Note); err != nil {
			return nil, err
		}

		rules = append(rules, rule)
	}

	return rules, rows.Err()
}

func (r *Reader) merchantRules(userId int64) ([]MerchantRule, error) {
	rows, err := r.db.Query(`SELECT mcc, direction, description, ezb_category_id, enabled
		FROM merchant_category_rules WHERE user_id = ? ORDER BY id`, userId)

	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var rules []MerchantRule

	for rows.Next() {
		var rule MerchantRule

		if err := rows.Scan(&rule.Mcc, &rule.Direction, &rule.Description, &rule.CategoryId, &rule.Enabled); err != nil {
			return nil, err
		}

		rules = append(rules, rule)
	}

	return rules, rows.Err()
}

func (r *Reader) accountMappings(userId int64) ([]AccountMapping, error) {
	rows, err := r.db.Query(`SELECT source, bank_account_id, ezb_account_id, name
		FROM account_mappings WHERE user_id = ? ORDER BY source, bank_account_id`, userId)

	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var mappings []AccountMapping

	for rows.Next() {
		var mapping AccountMapping

		if err := rows.Scan(&mapping.Source, &mapping.BankAccountId, &mapping.AccountId, &mapping.Name); err != nil {
			return nil, err
		}

		mappings = append(mappings, mapping)
	}

	return mappings, rows.Err()
}

func (r *Reader) unmappedKeys(userId int64) ([]UnmappedKey, error) {
	rows, err := r.db.Query(`SELECT source, key_type, "key", direction, sample_desc, hits, first_seen, last_seen
		FROM unmapped_keys WHERE user_id = ?`, userId)

	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var keys []UnmappedKey

	for rows.Next() {
		var key UnmappedKey
		var firstSeen, lastSeen string

		if err := rows.Scan(&key.Source, &key.KeyType, &key.Key, &key.Direction, &key.SampleDesc, &key.Hits, &firstSeen, &lastSeen); err != nil {
			return nil, err
		}

		key.FirstSeen = parseTimestamp(firstSeen, 0)
		key.LastSeen = parseTimestamp(lastSeen, key.FirstSeen)
		keys = append(keys, key)
	}

	return keys, rows.Err()
}

// BankCategoryMccs returns the shared bank category mapping
func (r *Reader) BankCategoryMccs() ([]BankCategoryMcc, error) {
	rows, err := r.db.Query(`SELECT source, bank_category, mcc FROM bank_category_mcc ORDER BY source, bank_category`)

	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var result []BankCategoryMcc

	for rows.Next() {
		var item BankCategoryMcc

		if err := rows.Scan(&item.Source, &item.BankCategory, &item.Mcc); err != nil {
			return nil, err
		}

		result = append(result, item)
	}

	return result, rows.Err()
}

// parseTimestamp parses SQLite CURRENT_TIMESTAMP (UTC) or RFC 3339 returned by the driver
func parseTimestamp(value string, fallback int64) int64 {
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339, time.RFC3339Nano} {
		if t, err := time.ParseInLocation(layout, value, time.UTC); err == nil {
			return t.Unix()
		}
	}

	return fallback
}
