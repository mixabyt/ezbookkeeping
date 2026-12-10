package services

import (
	"database/sql"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mayswind/ezbookkeeping/pkg/banksync/toolimport"
	"github.com/mayswind/ezbookkeeping/pkg/datastore"
	"github.com/mayswind/ezbookkeeping/pkg/models"
)

// toolSchema is the part of ezbk-tool schema v9 the importer reads
const toolSchema = `
CREATE TABLE schema_migrations (version INTEGER, dirty INTEGER);
INSERT INTO schema_migrations VALUES (9, 0);
CREATE TABLE users (id INTEGER PRIMARY KEY, login TEXT, password_hash TEXT DEFAULT '', webhook_token TEXT, ezb_token TEXT DEFAULT '', mono_webhook_registered_at INTEGER DEFAULT 0);
CREATE TABLE settings (user_id INTEGER, key TEXT, value TEXT, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE jobs (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER, source TEXT, tx_id TEXT, account_id TEXT, tx_time INTEGER, amount INTEGER, mcc INTEGER, description TEXT DEFAULT '', hold INTEGER DEFAULT 0,
  status TEXT, attempts INTEGER DEFAULT 0, last_error TEXT DEFAULT '', ezb_category_id TEXT DEFAULT '', created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE account_mappings (user_id INTEGER, source TEXT, bank_account_id TEXT, ezb_account_id INTEGER, name TEXT DEFAULT '');
CREATE TABLE mcc_category_rules (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER, mcc_from INTEGER, mcc_to INTEGER, direction TEXT, priority INTEGER DEFAULT 100, ezb_category_id INTEGER, enabled INTEGER DEFAULT 1, note TEXT DEFAULT '');
CREATE TABLE merchant_category_rules (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER, mcc INTEGER, direction TEXT, description TEXT, ezb_category_id INTEGER, enabled INTEGER DEFAULT 1);
CREATE TABLE unmapped_keys (user_id INTEGER, source TEXT, key_type TEXT, "key" TEXT, direction TEXT, sample_desc TEXT DEFAULT '', hits INTEGER DEFAULT 1, first_seen DATETIME DEFAULT CURRENT_TIMESTAMP, last_seen DATETIME DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE bank_category_mcc (source TEXT, bank_category TEXT, mcc INTEGER);
`

func fakeEzbToken(uid string) string {
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"jti":"` + uid + `","type":4}`))
	return "eyJhbGciOiJIUzI1NiJ9." + payload + ".signature"
}

func createToolDatabase(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tool.db")
	db, err := sql.Open("sqlite3", path)
	require.NoError(t, err)

	_, err = db.Exec("PRAGMA journal_mode=WAL") // the tool database is in WAL mode
	require.NoError(t, err)
	_, err = db.Exec(toolSchema)
	require.NoError(t, err)

	_, err = db.Exec(`
INSERT INTO users (id, login, webhook_token, ezb_token, mono_webhook_registered_at) VALUES
  (1, 'owner', 'token-owner', ?, 1700000000),
  (2, 'friend', 'token-friend', '', 0);
INSERT INTO settings (user_id, key, value) VALUES (1, 'mapping_mode', 'manual');
INSERT INTO jobs (user_id, source, tx_id, account_id, tx_time, amount, mcc, description, status, ezb_category_id, created_at) VALUES
  (1, 'mono', 'mb_1', 'card-a', 1700000000, -1000, 5411, 'Silpo', 'done', '6001', '2026-10-22 13:44:32'),
  (1, 'mono', 'mb_2', 'card-a', 1700000100, -2000, 5411, 'Silpo', 'needs_review', '', '2026-10-22 13:45:00'),
  (1, 'mono', 'mb_3', 'card-a', 1700000200, 5000, 4829, 'Top up', 'skipped', '', '2026-10-22 13:46:00'),
  (2, 'mono', 'mb_9', 'card-z', 1700000300, -100, 5411, 'Other user', 'waiting_mapping', '', '2026-10-22 13:47:00');
INSERT INTO account_mappings (user_id, source, bank_account_id, ezb_account_id, name) VALUES (1, 'mono', 'card-a', 5001, 'Black');
INSERT INTO mcc_category_rules (user_id, mcc_from, mcc_to, direction, ezb_category_id, enabled, note) VALUES (1, 5411, 5411, 'expense', 6001, 1, 'groceries');
INSERT INTO merchant_category_rules (user_id, mcc, direction, description, ezb_category_id, enabled) VALUES (1, 5814, 'expense', 'Aroma Kava', 6002, 0);
INSERT INTO unmapped_keys (user_id, source, key_type, "key", direction, sample_desc, hits) VALUES (1, 'mono', 'mcc', '4829', 'income', 'Top up', 3);
INSERT INTO bank_category_mcc (source, bank_category, mcc) VALUES ('privat', 'Супермаркети', 5411);
`, fakeEzbToken("1001"))
	require.NoError(t, err)
	require.NoError(t, db.Close())

	// the copy is mounted read-only into the container: sqlite can't create -wal / -shm next to it
	require.NoError(t, os.Chmod(path, 0o444))
	require.NoError(t, os.Chmod(filepath.Dir(path), 0o555))
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(path), 0o755) })

	return path
}

func TestBankSyncImportToolDatabase(t *testing.T) {
	c := setupBankSyncTest(t)
	reader, err := toolimport.Open(createToolDatabase(t))
	require.NoError(t, err)
	defer reader.Close()

	users, err := reader.Users()
	require.NoError(t, err)
	require.Len(t, users, 2)
	assert.Equal(t, int64(1001), users[0].TokenUid)
	assert.Equal(t, "manual", users[0].MappingMode)
	assert.Zero(t, users[1].TokenUid)
	assert.Equal(t, "mcc", users[1].MappingMode)

	data, err := reader.UserData(users[0])
	require.NoError(t, err)
	require.Len(t, data.Jobs, 3, "jobs of another tool user are not read")
	assert.Equal(t, int64(6001), data.Jobs[0].CategoryId)
	assert.NotZero(t, data.Jobs[0].CreatedAt)

	// dry run changes nothing
	stats, err := BankSync.ImportToolUserData(c, bsUserA, data, true)
	require.NoError(t, err)
	assert.Equal(t, 3, stats.Jobs)
	assert.Empty(t, bsJobs(t, c, bsUserA))

	stats, err = BankSync.ImportToolUserData(c, bsUserA, data, false)
	require.NoError(t, err)
	assert.Equal(t, 3, stats.Jobs)
	assert.Equal(t, map[string]int{"done": 1, "needs_review": 1, "skipped": 1}, stats.JobsByStatus)
	assert.Equal(t, 1, stats.MccRules)
	assert.Equal(t, 1, stats.MerchantRules)
	assert.Equal(t, 1, stats.AccountMappings)
	assert.Equal(t, 1, stats.UnmappedKeys)

	// repeating is safe
	stats, err = BankSync.ImportToolUserData(c, bsUserA, data, false)
	require.NoError(t, err)
	assert.Equal(t, 0, stats.Jobs)
	assert.Equal(t, 3, stats.JobsExisting)
	assert.Equal(t, 1, stats.MccRulesExisting)

	setting, err := BankSync.GetUserSetting(c, bsUserA)
	require.NoError(t, err)
	assert.Equal(t, "token-owner", setting.WebhookToken, "registered monobank url must keep working")
	assert.Equal(t, models.BANK_SYNC_MAPPING_MODE_MANUAL, setting.MappingMode)
	assert.Equal(t, int64(1700000000), setting.MonoWebhookRegisteredUnixTime)

	uid, err := BankSync.GetUidByWebhookToken(c, "token-owner")
	require.NoError(t, err)
	assert.Equal(t, bsUserA, uid)

	// a repeated webhook of an imported transaction is ignored
	created, err := BankSync.Enqueue(c, bsUserA, &models.BankSyncTransaction{Source: models.BANK_SYNC_SOURCE_MONO, TxId: "mb_3", BankAccountId: "card-a", Amount: 5000, Mcc: 4829})
	require.NoError(t, err)
	assert.False(t, created)

	merchantRules, err := BankSync.GetMerchantRules(c, bsUserA)
	require.NoError(t, err)
	require.Len(t, merchantRules, 1)
	assert.False(t, merchantRules[0].Enabled)

	// the imported needs_review job is confirmed and written like any other
	pending, err := BankSync.GetPending(c, bsUserA)
	require.NoError(t, err)
	require.Len(t, pending.Review, 1)
	assert.Equal(t, "6001", pending.Review[0].SuggestedCategory)
	assert.Equal(t, "5001", pending.Review[0].AccountId)

	imported, err := BankSync.ImportBankCategoryMccs(c, mustBankCategories(t, reader), false)
	require.NoError(t, err)
	assert.Equal(t, 1, imported)
	imported, err = BankSync.ImportBankCategoryMccs(c, mustBankCategories(t, reader), false)
	require.NoError(t, err)
	assert.Equal(t, 0, imported)

	count, err := datastore.Container.UserStore.Choose(0).NewSession(c).Count(&models.BankSyncBankCategoryMcc{})
	require.NoError(t, err)
	assert.Equal(t, int64(1), count)
}

func mustBankCategories(t *testing.T, reader *toolimport.Reader) []toolimport.BankCategoryMcc {
	t.Helper()
	items, err := reader.BankCategoryMccs()
	require.NoError(t, err)
	return items
}

func TestToolImportRefusesOtherSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite3", path)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE schema_migrations (version INTEGER, dirty INTEGER); INSERT INTO schema_migrations VALUES (8, 0);`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	_, err = toolimport.Open(path)
	assert.ErrorContains(t, err, "required 9")
}

func TestToolImportTokenUid(t *testing.T) {
	assert.Equal(t, int64(3848061135643213824), toolimport.TokenUid(fakeEzbToken("3848061135643213824")))
	assert.Zero(t, toolimport.TokenUid(""))
	assert.Zero(t, toolimport.TokenUid("not.a.jwt"))
}
