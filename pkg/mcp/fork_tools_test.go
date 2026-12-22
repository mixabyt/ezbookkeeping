package mcp

import (
	"encoding/json"
	"math/big"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/datastore"
	"github.com/mayswind/ezbookkeeping/pkg/exchangerates"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/services"
	"github.com/mayswind/ezbookkeeping/pkg/settings"
)

const (
	testUid      = int64(1001)
	testOtherUid = int64(2002)

	testAccountCard       = int64(1)
	testAccountUsd        = int64(2)
	testAccountCrypto     = int64(3)
	testAccountBtc        = int64(4)
	testAccountCredit     = int64(5)
	testAccountGel        = int64(6)
	testAccountHidden     = int64(7)
	testAccountOtherUser  = int64(8)
	testCategoryFood      = int64(10)
	testCategoryGroceries = int64(11)
	testCategoryCafe      = int64(12)
	testCategoryJob       = int64(20)
	testCategorySalary    = int64(21)
	testCategoryOther     = int64(30)
)

type testServices struct{}

func (testServices) GetTransactionService() *services.TransactionService {
	return services.Transactions
}
func (testServices) GetTransactionCategoryService() *services.TransactionCategoryService {
	return services.TransactionCategories
}
func (testServices) GetTransactionTagService() *services.TransactionTagService {
	return services.TransactionTags
}
func (testServices) GetAccountService() *services.AccountService { return services.Accounts }
func (testServices) GetUserService() *services.UserService       { return services.Users }

type testEnv struct {
	t      *testing.T
	c      *core.WebContext
	config *settings.Config
	user   *models.User
	lastId int64
}

// setupToolsTest prepares a ledger in UAH with 1 USD = 40 UAH and 1 BTC = 100000 USD, GEL has no rate
func setupToolsTest(t *testing.T, readOnly bool) *testEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)

	config := &settings.Config{
		DatabaseConfig: &settings.DatabaseConfig{
			DatabaseType:      settings.Sqlite3DbType,
			DatabasePath:      filepath.Join(t.TempDir(), "test.db"),
			MaxIdleConnection: 1,
			MaxOpenConnection: 1,
		},
		ExchangeRatesDataSource: settings.UserCustomExchangeRatesDataSource,
		BankSync:                settings.BankSyncConfig{Enabled: true, TimezoneName: "Europe/Kyiv"},
		MCPReadOnly:             readOnly,
	}
	settings.SetCurrentConfig(config)
	require.NoError(t, datastore.InitializeDataStore(config))
	require.NoError(t, datastore.Container.UserStore.SyncStructs(new(models.User), new(models.Asset)))
	require.NoError(t, datastore.Container.UserDataStore.SyncStructs(new(models.Account), new(models.Transaction), new(models.TransactionCategory),
		new(models.TransactionTagIndex), new(models.UserCustomExchangeRate), new(models.BankSyncJob)))
	require.NoError(t, exchangerates.InitializeExchangeRatesDataSource(config))
	exchangerates.WrapCurrentDataSourceWithAssets()
	require.NoError(t, InitializeMCPHandlers(config))

	ginCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ginCtx.Request = httptest.NewRequest("POST", "/mcp", nil)
	ginCtx.Request.Header.Set(MCPProtocolVersionHeaderName, string(LatestSupportedMCPVersion))

	env := &testEnv{
		t: t, c: core.WrapWebContext(ginCtx, nil), config: config,
		user: &models.User{Uid: testUid, Username: "first", Email: "first@example.com", DefaultCurrency: "UAH", FirstDayOfWeek: core.WEEKDAY_MONDAY},
	}

	env.insertUserStore(env.user, &models.User{Uid: testOtherUid, Username: "second", Email: "second@example.com", DefaultCurrency: "UAH"},
		&models.Asset{Symbol: "BTC", Type: models.ASSET_TYPE_CRYPTO, ProviderId: "bitcoin", Name: "Bitcoin", Decimals: 8, PriceUsd: "100000", PriceUpdatedUnixTime: 1790000000})
	env.insert(
		&models.UserCustomExchangeRate{Uid: testUid, Currency: "UAH", Rate: models.UserCustomExchangeRateFactorInDatabase},
		&models.UserCustomExchangeRate{Uid: testUid, Currency: "USD", Rate: models.UserCustomExchangeRateFactorInDatabase / 40},

		newTestAccount(testAccountCard, "Card", "UAH", models.ACCOUNT_CATEGORY_CHECKING_ACCOUNT, 1000050),
		newTestAccount(testAccountUsd, "Dollars", "USD", models.ACCOUNT_CATEGORY_CASH, 10000),
		&models.Account{AccountId: testAccountCrypto, Uid: testUid, Name: "Crypto", Category: models.ACCOUNT_CATEGORY_INVESTMENT, Type: models.ACCOUNT_TYPE_MULTI_SUB_ACCOUNTS, Currency: "---"},
		&models.Account{AccountId: testAccountBtc, Uid: testUid, Name: "Bitcoin", Category: models.ACCOUNT_CATEGORY_INVESTMENT, Type: models.ACCOUNT_TYPE_SINGLE_ACCOUNT, ParentAccountId: testAccountCrypto, Currency: "BTC", Balance: 1234567},
		newTestAccount(testAccountCredit, "Credit", "UAH", models.ACCOUNT_CATEGORY_CREDIT_CARD, -200000),
		newTestAccount(testAccountGel, "Lari", "GEL", models.ACCOUNT_CATEGORY_CASH, 5000),
		&models.Account{AccountId: testAccountHidden, Uid: testUid, Name: "Old", Category: models.ACCOUNT_CATEGORY_CASH, Type: models.ACCOUNT_TYPE_SINGLE_ACCOUNT, Currency: "UAH", Balance: 99900, Hidden: true},
		&models.Account{AccountId: testAccountOtherUser, Uid: testOtherUid, Name: "Card", Category: models.ACCOUNT_CATEGORY_CASH, Type: models.ACCOUNT_TYPE_SINGLE_ACCOUNT, Currency: "UAH", Balance: 77700},

		newTestCategory(testCategoryFood, 0, "Food", models.CATEGORY_TYPE_EXPENSE),
		newTestCategory(testCategoryGroceries, testCategoryFood, "Groceries", models.CATEGORY_TYPE_EXPENSE),
		newTestCategory(testCategoryCafe, testCategoryFood, "Cafe", models.CATEGORY_TYPE_EXPENSE),
		newTestCategory(testCategoryJob, 0, "Job", models.CATEGORY_TYPE_INCOME),
		newTestCategory(testCategorySalary, testCategoryJob, "Salary", models.CATEGORY_TYPE_INCOME),
	)

	return env
}

func newTestAccount(id int64, name string, currency string, category models.AccountCategory, balance int64) *models.Account {
	return &models.Account{AccountId: id, Uid: testUid, Name: name, Category: category, Type: models.ACCOUNT_TYPE_SINGLE_ACCOUNT, Currency: currency, Balance: balance}
}

func newTestCategory(id int64, parentId int64, name string, categoryType models.TransactionCategoryType) *models.TransactionCategory {
	return &models.TransactionCategory{CategoryId: id, Uid: testUid, ParentCategoryId: parentId, Name: name, Type: categoryType}
}

func (e *testEnv) insert(rows ...any) {
	e.t.Helper()

	for _, row := range rows {
		_, err := datastore.Container.UserDataStore.Choose(0).NewSession(e.c).Insert(row)
		require.NoError(e.t, err)
	}
}

func (e *testEnv) insertUserStore(rows ...any) {
	e.t.Helper()

	for _, row := range rows {
		_, err := datastore.Container.UserStore.Choose(0).NewSession(e.c).Insert(row)
		require.NoError(e.t, err)
	}
}

func (e *testEnv) addTransaction(localTime string, transactionType models.TransactionDbType, accountId int64, categoryId int64, amount int64, comment string) *models.Transaction {
	e.t.Helper()

	parsed, err := time.Parse(time.RFC3339, localTime)
	require.NoError(e.t, err)
	_, offset := parsed.Zone()
	e.lastId++

	transaction := &models.Transaction{
		TransactionId: e.lastId, Uid: testUid, Type: transactionType, AccountId: accountId, CategoryId: categoryId,
		TransactionTime: parsed.Unix()*1000 + e.lastId, TimezoneUtcOffset: int16(offset / 60), Amount: amount, Comment: comment,
	}

	if accountId == testAccountOtherUser {
		transaction.Uid = testOtherUid
	}

	e.insert(transaction)

	return transaction
}

func (e *testEnv) call(name string, arguments string) (*MCPCallToolResponse[MCPTextContent], error) {
	e.t.Helper()

	request := &MCPCallToolRequest{Name: name}

	if arguments != "" {
		request.Arguments = json.RawMessage(arguments)
	}

	result, err := Container.HandleTool(e.c, request, e.user, e.config, testServices{})

	if err != nil {
		return nil, err
	}

	switch response := result.(type) {
	case MCPCallToolResponse[MCPTextContent]:
		return &response, nil
	case *MCPCallToolResponse[MCPTextContent]:
		return response, nil
	}

	e.t.Fatalf("unexpected result %T", result)
	return nil, nil
}

func callOk[T any](e *testEnv, name string, arguments string) *T {
	e.t.Helper()

	response, err := e.call(name, arguments)
	require.NoError(e.t, err)
	require.False(e.t, response.IsError, response.Content[0].Text)

	result := new(T)
	require.NoError(e.t, json.Unmarshal([]byte(response.Content[0].Text), result))

	return result
}

func TestQueryStatistics_TotalsAndGroups(t *testing.T) {
	env := setupToolsTest(t, true)
	env.addTransaction("2026-01-10T12:00:00+02:00", models.TRANSACTION_DB_TYPE_EXPENSE, testAccountCard, testCategoryGroceries, 10010, "Silpo")
	env.addTransaction("2026-01-11T12:00:00+02:00", models.TRANSACTION_DB_TYPE_EXPENSE, testAccountCard, testCategoryGroceries, 20020, " Silpo ")
	env.addTransaction("2026-01-12T12:00:00+02:00", models.TRANSACTION_DB_TYPE_EXPENSE, testAccountUsd, testCategoryCafe, 1000, "Cafe") // 10 USD = 400 UAH
	env.addTransaction("2026-01-15T12:00:00+02:00", models.TRANSACTION_DB_TYPE_INCOME, testAccountCard, testCategorySalary, 5000000, "Salary")
	env.addTransaction("2026-02-05T12:00:00+02:00", models.TRANSACTION_DB_TYPE_EXPENSE, testAccountCard, testCategoryCafe, 5000, "Coffee")

	// neither income nor expense
	env.addTransaction("2026-01-16T12:00:00+02:00", models.TRANSACTION_DB_TYPE_TRANSFER_OUT, testAccountCard, testCategoryOther, 777700, "Transfer")
	env.addTransaction("2026-01-16T12:00:00+02:00", models.TRANSACTION_DB_TYPE_TRANSFER_IN, testAccountUsd, testCategoryOther, 19400, "Transfer")
	env.addTransaction("2026-01-17T12:00:00+02:00", models.TRANSACTION_DB_TYPE_MODIFY_BALANCE, testAccountCard, 0, 888800, "Correction")
	// another user and a deleted transaction
	env.addTransaction("2026-01-18T12:00:00+02:00", models.TRANSACTION_DB_TYPE_EXPENSE, testAccountOtherUser, 0, 999900, "Foreign")
	env.lastId++
	env.insert(&models.Transaction{TransactionId: env.lastId, Uid: testUid, Deleted: true, Type: models.TRANSACTION_DB_TYPE_EXPENSE, AccountId: testAccountCard, TransactionTime: 1768500000000, Amount: 666600})

	total := callOk[MCPQueryStatisticsResponse](env, "query_statistics", `{"start_date":"2026-01-01","end_date":"2026-02-28"}`)
	assert.Equal(t, "UAH", total.Currency)
	assert.Equal(t, "50000.00", total.Income)
	assert.Equal(t, "750.30", total.Expense) // 100.10 + 200.20 + 400 + 50
	assert.Equal(t, "49249.70", total.Net)
	assert.Equal(t, 5, total.Count)
	assert.Empty(t, total.Groups)
	assert.Empty(t, total.Unconverted)
	assert.Len(t, total.Notes, 1)

	byMonth := callOk[MCPQueryStatisticsResponse](env, "query_statistics", `{"start_date":"2026-01-01","end_date":"2026-02-28","group_by":"month, primary_category"}`)
	require.Len(t, byMonth.Groups, 3)
	assert.Equal(t, MCPStatisticsGroup{Period: "2026-01", PrimaryCategory: "Food", Income: "0.00", Expense: "700.30", Count: 3, OriginalAmounts: []*MCPStatisticsOriginalAmount{
		{Currency: "UAH", Income: "0.00", Expense: "300.30"}, {Currency: "USD", Income: "0.00", Expense: "10.00"},
	}}, *byMonth.Groups[0])
	assert.Equal(t, MCPStatisticsGroup{Period: "2026-01", PrimaryCategory: "Job", Income: "50000.00", Expense: "0.00", Count: 1}, *byMonth.Groups[1])
	assert.Equal(t, MCPStatisticsGroup{Period: "2026-02", PrimaryCategory: "Food", Income: "0.00", Expense: "50.00", Count: 1}, *byMonth.Groups[2])

	merchants := callOk[MCPQueryStatisticsResponse](env, "query_statistics", `{"start_date":"2026-01-01","end_date":"2026-01-31","group_by":"category,description","type":"expense","limit":1}`)
	assert.Equal(t, "700.30", merchants.Expense)
	assert.Equal(t, "0.00", merchants.Income)
	assert.Equal(t, 1, merchants.OmittedGroups)
	require.Len(t, merchants.Groups, 1)
	assert.Equal(t, "Cafe", merchants.Groups[0].Category)
	assert.Equal(t, "Food", merchants.Groups[0].PrimaryCategory)

	filtered := callOk[MCPQueryStatisticsResponse](env, "query_statistics", `{"start_date":"2026-01-01","end_date":"2026-01-31","category_name":"Food","account_name":"Card","keyword":"SILPO","group_by":"description"}`)
	assert.Equal(t, "300.30", filtered.Expense)
	require.Len(t, filtered.Groups, 1)
	assert.Equal(t, 2, filtered.Groups[0].Count)
}

func TestQueryStatistics_UsesLocalDateOfTransaction(t *testing.T) {
	env := setupToolsTest(t, true)
	env.addTransaction("2026-01-01T00:30:00+02:00", models.TRANSACTION_DB_TYPE_EXPENSE, testAccountCard, testCategoryCafe, 100, "first minutes") // still December in UTC
	env.addTransaction("2026-01-31T23:59:59+02:00", models.TRANSACTION_DB_TYPE_EXPENSE, testAccountCard, testCategoryCafe, 200, "last second")
	env.addTransaction("2026-02-01T00:00:00+02:00", models.TRANSACTION_DB_TYPE_EXPENSE, testAccountCard, testCategoryCafe, 400, "next month")
	env.addTransaction("2025-12-31T23:59:59+02:00", models.TRANSACTION_DB_TYPE_EXPENSE, testAccountCard, testCategoryCafe, 800, "previous month")
	env.addTransaction("2026-01-31T23:00:00-10:00", models.TRANSACTION_DB_TYPE_EXPENSE, testAccountCard, testCategoryCafe, 1600, "Hawaii") // already February in UTC

	january := callOk[MCPQueryStatisticsResponse](env, "query_statistics", `{"start_date":"2026-01-01","end_date":"2026-01-31"}`)
	assert.Equal(t, "19.00", january.Expense)
	assert.Equal(t, 3, january.Count)

	weeks := callOk[MCPQueryStatisticsResponse](env, "query_statistics", `{"start_date":"2025-12-01","end_date":"2026-02-28","group_by":"week"}`)
	require.Len(t, weeks.Groups, 2)
	assert.Equal(t, "2025-12-29", weeks.Groups[0].Period) // Monday
	assert.Equal(t, "9.00", weeks.Groups[0].Expense)
	assert.Equal(t, "2026-01-26", weeks.Groups[1].Period)
	assert.Equal(t, "22.00", weeks.Groups[1].Expense)
}

func TestQueryStatistics_UnknownRateAndPendingAreReported(t *testing.T) {
	env := setupToolsTest(t, true)
	env.addTransaction("2026-01-10T12:00:00+02:00", models.TRANSACTION_DB_TYPE_EXPENSE, testAccountGel, testCategoryCafe, 1500, "Tbilisi")
	env.addTransaction("2026-01-10T12:00:00+02:00", models.TRANSACTION_DB_TYPE_EXPENSE, testAccountCard, testCategoryCafe, 100, "Kyiv")
	env.insert(
		&models.BankSyncJob{Uid: testUid, Source: "mono", TxId: "a", Status: models.BANK_SYNC_JOB_STATUS_NEEDS_REVIEW},
		&models.BankSyncJob{Uid: testUid, Source: "mono", TxId: "b", Status: models.BANK_SYNC_JOB_STATUS_DONE},
		&models.BankSyncJob{Uid: testOtherUid, Source: "mono", TxId: "c", Status: models.BANK_SYNC_JOB_STATUS_NEEDS_REVIEW},
	)

	result := callOk[MCPQueryStatisticsResponse](env, "query_statistics", `{"start_date":"2026-01-01","end_date":"2026-01-31"}`)
	assert.Equal(t, "1.00", result.Expense)
	require.Len(t, result.Unconverted, 1)
	assert.Equal(t, MCPStatisticsUnconverted{Currency: "GEL", Income: "0.00", Expense: "15.00", Count: 1}, *result.Unconverted[0])
	assert.Equal(t, int64(1), result.PendingBankTransactions)
}

func TestQueryStatistics_InvalidArgumentsAreExplained(t *testing.T) {
	env := setupToolsTest(t, true)

	for arguments, message := range map[string]string{
		`{"start_date":"01.01.2026","end_date":"2026-01-31"}`:                                "start_date must be",
		`{"start_date":"2026-02-01","end_date":"2026-01-31"}`:                                "must not be before",
		`{"start_date":"2026-01-01","end_date":"2026-01-31","group_by":"month,week"}`:        "only one of",
		`{"start_date":"2026-01-01","end_date":"2026-01-31","group_by":"shop"}`:              "unknown group_by",
		`{"start_date":"2026-01-01","end_date":"2026-01-31","type":"transfer"}`:              "type must be",
		`{"start_date":"2026-01-01","end_date":"2026-01-31","category_name":"Nothing"}`:      "\"Nothing\" is not found",
		`{"start_date":"2026-01-01","end_date":"2026-01-31","account_name":"Somebody else"}`: "query_all_accounts",
		`{"start_date":1}`: "arguments are invalid",
	} {
		response, err := env.call("query_statistics", arguments)
		require.NoError(t, err)
		assert.True(t, response.IsError, arguments)
		assert.Contains(t, response.Content[0].Text, message)
	}
}

func TestQueryNetWorth(t *testing.T) {
	env := setupToolsTest(t, true)
	result := callOk[MCPQueryNetWorthResponse](env, "query_net_worth", "")

	// 10000.50 UAH + 100 USD * 40 + 0.01234567 BTC * 100000 * 40, GEL has no rate
	assert.Equal(t, "63383.18", result.TotalAssets)
	assert.Equal(t, "2000.00", result.TotalLiabilities)
	assert.Equal(t, "61383.18", result.NetWorth)
	assert.Equal(t, 1, result.HiddenAccounts)
	require.Len(t, result.Accounts, 5)

	accounts := make(map[string]*MCPNetWorthAccount)

	for _, account := range result.Accounts {
		accounts[account.Name] = account
	}

	assert.Equal(t, MCPNetWorthAccount{Name: "Bitcoin", ParentAccount: "Crypto", Category: "investment", Type: "asset", Currency: "BTC", Amount: "0.01234567", Value: "49382.68"}, *accounts["Bitcoin"])
	assert.Equal(t, MCPNetWorthAccount{Name: "Credit", Category: "credit_card", Type: "liability", Currency: "UAH", Amount: "2000.00", Value: "2000.00"}, *accounts["Credit"])
	assert.Equal(t, "", accounts["Lari"].Value)

	currencies := make(map[string]*MCPNetWorthCurrency)

	for _, currency := range result.Currencies {
		currencies[currency.Currency] = currency
	}

	assert.Equal(t, "8000.50", currencies["UAH"].Value)
	assert.Equal(t, "100000", currencies["BTC"].PriceUSD)
	assert.NotEmpty(t, currencies["BTC"].PriceUpdated)
}

func TestExistingToolsFormatAssetAmounts(t *testing.T) {
	env := setupToolsTest(t, true)
	transaction := env.addTransaction("2026-01-10T12:00:00+02:00", models.TRANSACTION_DB_TYPE_EXPENSE, testAccountBtc, testCategoryCafe, 50000, "fee")
	env.lastId++
	env.insert(&models.Transaction{
		TransactionId: env.lastId, Uid: testUid, Type: models.TRANSACTION_DB_TYPE_TRANSFER_OUT, AccountId: testAccountCard, Amount: 400000,
		RelatedAccountId: testAccountBtc, RelatedAccountAmount: 100000, TransactionTime: transaction.TransactionTime + 1000, TimezoneUtcOffset: 120,
	})

	transactions := callOk[MCPQueryTransactionsResponse](env, "query_transactions", `{"start_time":"2026-01-01T00:00:00Z","end_time":"2026-01-31T00:00:00Z"}`)
	require.Len(t, transactions.Transactions, 2)
	assert.Equal(t, "4000.00", transactions.Transactions[0].Amount)
	assert.Equal(t, "0.00100000", transactions.Transactions[0].DestinationAmount)
	assert.Equal(t, "0.00050000", transactions.Transactions[1].Amount)

	balances := callOk[MCPQueryAllAccountsBalanceResponse](env, "query_all_accounts_balance", "")
	require.Len(t, balances.InvestmentAccounts, 1)
	assert.Equal(t, "0.01234567", balances.InvestmentAccounts[0].Balance)
	require.Len(t, balances.CreditCardAccounts, 1)
	assert.Equal(t, "2000.00", balances.CreditCardAccounts[0].OutstandingBalance)
}

func TestReadOnlyMode(t *testing.T) {
	env := setupToolsTest(t, true)

	for _, tool := range Container.GetMCPTools() {
		assert.NotEqual(t, "add_transaction", tool.Name)
		assert.True(t, tool.Annotations.ReadOnlyHint, tool.Name)
		assert.False(t, tool.Annotations.DestructiveHint, tool.Name)
	}

	assert.Len(t, Container.GetMCPTools(), len(readOnlyTools))

	_, err := env.call("add_transaction", `{"type":"expense","amount":"1"}`)
	assert.Error(t, err)

	setupToolsTest(t, false)
	assert.Len(t, Container.GetMCPTools(), len(readOnlyTools)+1)

	for _, tool := range Container.GetMCPTools() {
		assert.Equal(t, tool.Name != "add_transaction", tool.Annotations.ReadOnlyHint, tool.Name)
	}
}

func TestAmountFormatter(t *testing.T) {
	formatter := &amountFormatter{assets: map[string]*models.Asset{"BTC": {Symbol: "BTC", Decimals: 8}, "AAPL": {Symbol: "AAPL", Decimals: 4}}}

	assert.Equal(t, "0.00", formatter.format(0, "UAH"))
	assert.Equal(t, "-0.05", formatter.format(-5, "UAH"))
	assert.Equal(t, "0.00000001", formatter.format(1, "BTC"))
	assert.Equal(t, "-1.00000000", formatter.format(-100000000, "BTC"))
	assert.Equal(t, "12.3456", formatter.format(123456, "AAPL"))
	assert.Equal(t, big.NewRat(1, 4), formatter.toRat(big.NewInt(2500), "AAPL"))
}
