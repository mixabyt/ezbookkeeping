package api

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mayswind/ezbookkeeping/pkg/banksync/monobank"
	"github.com/mayswind/ezbookkeeping/pkg/banksync/spool"
	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/datastore"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/services"
	"github.com/mayswind/ezbookkeeping/pkg/settings"
)

const webhookTestUid = int64(1001)

type webhookTestEnv struct {
	router *gin.Engine
	key    *secp256k1.PrivateKey
	token  string
	c      core.Context
}

func setupWebhookTest(t *testing.T, legacyUid int64) *webhookTestEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)

	config := &settings.Config{
		DatabaseConfig: &settings.DatabaseConfig{
			DatabaseType:      settings.Sqlite3DbType,
			DatabasePath:      filepath.Join(t.TempDir(), "test.db"),
			MaxIdleConnection: 1,
			MaxOpenConnection: 1,
		},
		BankSync: settings.BankSyncConfig{Enabled: true, LegacyWebhookUid: legacyUid, TimezoneName: "UTC"},
	}
	settings.SetCurrentConfig(config)
	require.NoError(t, datastore.InitializeDataStore(config))
	require.NoError(t, datastore.Container.UserDataStore.SyncStructs(new(models.BankSyncUserSetting), new(models.BankSyncJob), new(models.BankSyncUnmappedKey)))
	require.NoError(t, datastore.Container.UserStore.SyncStructs(new(models.BankSyncBankCategoryMcc)))

	key, err := secp256k1.GeneratePrivateKey()
	require.NoError(t, err)
	verifier := monobank.NewVerifier("http://127.0.0.1:1") // never called: the key is cached
	verifier.SetKey("k1", key.PubKey())
	BankSync.verifier = verifier

	c := core.NewNullContext()
	setting, err := services.BankSync.GetUserSetting(c, webhookTestUid)
	require.NoError(t, err)

	router := gin.New()
	handler := BindMonoWebhook(func(ginCtx *gin.Context) *core.WebContext { return core.WrapWebContext(ginCtx, nil) })
	router.GET(MonoWebhookPath, handler)
	router.POST(MonoWebhookPath, handler)
	router.GET(MonoWebhookPath+"/:token", handler)
	router.POST(MonoWebhookPath+"/:token", handler)

	return &webhookTestEnv{router: router, key: key, token: setting.WebhookToken, c: c}
}

func (e *webhookTestEnv) sign(body string) http.Header {
	hash := sha256.Sum256([]byte(body))
	compact := ecdsa.SignCompact(e.key, hash[:], false)
	header := http.Header{}
	header.Set("X-Key-Id", "k1")
	header.Set("X-Sign", base64.StdEncoding.EncodeToString(compact[1:]))
	return header
}

func (e *webhookTestEnv) do(method, path, body string, header http.Header) int {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for name, values := range header {
		req.Header[name] = values
	}
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code
}

func (e *webhookTestEnv) jobs(t *testing.T) []*models.BankSyncJob {
	t.Helper()
	var jobs []*models.BankSyncJob
	require.NoError(t, datastore.Container.UserDataStore.Choose(webhookTestUid).NewSession(e.c).Find(&jobs))
	return jobs
}

const statementBody = `{"type":"StatementItem","data":{"account":"card-a","statementItem":{"id":"tx1","time":1700000000,"description":"Silpo","mcc":5411,"amount":-12345,"hold":false}}}`

func TestMonoWebhook(t *testing.T) {
	env := setupWebhookTest(t, 0)
	path := MonoWebhookPath + "/" + env.token

	assert.Equal(t, http.StatusOK, env.do(http.MethodGet, path, "", nil), "monobank checks the url with GET")
	assert.Equal(t, http.StatusNotFound, env.do(http.MethodGet, MonoWebhookPath+"/unknown", "", nil))
	assert.Equal(t, http.StatusNotFound, env.do(http.MethodPost, MonoWebhookPath, statementBody, env.sign(statementBody)), "legacy path is disabled")

	assert.Equal(t, http.StatusForbidden, env.do(http.MethodPost, path, statementBody, nil), "no signature")
	forged := strings.Replace(statementBody, "-12345", "-1", 1)
	assert.Equal(t, http.StatusForbidden, env.do(http.MethodPost, path, forged, env.sign(statementBody)), "body changed after signing")
	assert.Empty(t, env.jobs(t))

	assert.Equal(t, http.StatusOK, env.do(http.MethodPost, path, statementBody, env.sign(statementBody)))
	assert.Equal(t, http.StatusOK, env.do(http.MethodPost, path, statementBody, env.sign(statementBody)), "repeated webhook")

	jobs := env.jobs(t)
	require.Len(t, jobs, 1)
	assert.Equal(t, webhookTestUid, jobs[0].Uid)
	assert.Equal(t, "mb_tx1", jobs[0].TxId)
	assert.Equal(t, "card-a", jobs[0].BankAccountId)
	assert.Equal(t, int64(-12345), jobs[0].Amount)
	assert.Equal(t, int32(5411), jobs[0].Mcc)
	assert.Equal(t, models.BANK_SYNC_JOB_STATUS_PENDING, jobs[0].Status)

	other := `{"type":"Other","data":{}}`
	assert.Equal(t, http.StatusOK, env.do(http.MethodPost, path, other, env.sign(other)), "a signed body of another type is answered 200")
}

func TestMonoWebhookLegacyPath(t *testing.T) {
	env := setupWebhookTest(t, webhookTestUid)
	assert.Equal(t, http.StatusOK, env.do(http.MethodPost, MonoWebhookPath, statementBody, env.sign(statementBody)))
	require.Len(t, env.jobs(t), 1)
}

func TestReplaySpoolRequest(t *testing.T) {
	env := setupWebhookTest(t, 0)
	headers := func(h http.Header) [][2]string {
		var pairs [][2]string
		for name, values := range h {
			for _, v := range values {
				pairs = append(pairs, [2]string{name, v})
			}
		}
		return pairs
	}

	valid := spool.Request{Method: http.MethodPost, URI: MonoWebhookPath + "/" + env.token, Headers: headers(env.sign(statementBody)), Body: statementBody}
	require.NoError(t, BankSync.ReplaySpoolRequest(env.c, valid))
	require.NoError(t, BankSync.ReplaySpoolRequest(env.c, valid), "replayed twice")
	assert.Len(t, env.jobs(t), 1)

	cases := map[string]spool.Request{
		"forged":        {Method: http.MethodPost, URI: valid.URI, Headers: valid.Headers, Body: strings.Replace(statementBody, "tx1", "tx2", 1)},
		"unknown token": {Method: http.MethodPost, URI: MonoWebhookPath + "/unknown", Headers: valid.Headers, Body: statementBody},
		"legacy off":    {Method: http.MethodPost, URI: MonoWebhookPath, Headers: valid.Headers, Body: statementBody},
		"other route":   {Method: http.MethodPost, URI: "/api/v1/x", Headers: valid.Headers, Body: statementBody},
		"get":           {Method: http.MethodGet, URI: valid.URI},
	}
	for name, req := range cases {
		err := BankSync.ReplaySpoolRequest(env.c, req)
		assert.True(t, errors.Is(err, spool.ErrDiscard), "%s: %v", name, err)
	}
	assert.Len(t, env.jobs(t), 1)
}
