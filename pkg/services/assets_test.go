package services

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mayswind/ezbookkeeping/pkg/assets"
	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/datastore"
	"github.com/mayswind/ezbookkeeping/pkg/errs"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/settings"
	"github.com/mayswind/ezbookkeeping/pkg/validators"
)

type fakePriceSource struct {
	mutex  sync.Mutex
	prices map[string]float64
	err    error
	calls  int
}

func (f *fakePriceSource) FetchUsdPrices(c core.Context, providerIds []string) (map[string]float64, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.calls++

	if f.err != nil {
		return nil, f.err
	}

	result := make(map[string]float64)

	for _, id := range providerIds {
		if price, ok := f.prices[id]; ok {
			result[id] = price
		}
	}

	return result, nil
}

func setupAssetsTest(t *testing.T, finnhubKey string) (core.Context, *AssetService, *fakePriceSource, *fakePriceSource) {
	t.Helper()

	config := &settings.Config{
		DatabaseConfig: &settings.DatabaseConfig{
			DatabaseType:      settings.Sqlite3DbType,
			DatabasePath:      filepath.Join(t.TempDir(), "test.db"),
			MaxIdleConnection: 1,
			MaxOpenConnection: 1,
		},
		Assets: settings.AssetsConfig{Enabled: true, FinnhubApiKey: finnhubKey},
	}
	settings.SetCurrentConfig(config)
	require.NoError(t, datastore.InitializeDataStore(config))
	require.NoError(t, datastore.Container.UserDataStore.SyncStructs(new(models.Account)))
	require.NoError(t, datastore.Container.UserStore.SyncStructs(new(models.Asset), new(models.AssetSettings)))

	crypto := &fakePriceSource{prices: map[string]float64{"bitcoin": 100000, "ethereum": 4000}}
	stock := &fakePriceSource{prices: map[string]float64{"AAPL": 230.5}}
	service := &AssetService{
		ServiceUsingDB:     ServiceUsingDB{container: datastore.Container},
		ServiceUsingConfig: ServiceUsingConfig{container: settings.Container},
		wakeUp:             make(chan struct{}, 1),
	}
	service.SetPriceSources(crypto, stock)
	t.Cleanup(func() { validators.SetAssetCurrencies(nil) })

	return core.NewNullContext(), service, crypto, stock
}

func createTestAsset(t *testing.T, c core.Context, s *AssetService, symbol string, assetType models.AssetType, providerId string, decimals int) {
	t.Helper()

	_, err := s.CreateAsset(c, &models.AssetCreateRequest{Symbol: symbol, Type: assetType, ProviderId: providerId, Decimals: decimals})
	require.NoError(t, err)
}

func insertAccountInCurrency(t *testing.T, c core.Context, accountId int64, currency string, deleted bool) {
	t.Helper()

	_, err := datastore.Container.UserDataStore.Choose(0).NewSession(c).Insert(&models.Account{
		AccountId: accountId, Uid: 1001, Name: currency, Category: models.ACCOUNT_CATEGORY_INVESTMENT,
		Type: models.ACCOUNT_TYPE_SINGLE_ACCOUNT, Currency: currency, Deleted: deleted,
	})
	require.NoError(t, err)
}

func TestAssets_CreateValidatesAndRegisters(t *testing.T) {
	c, s, _, _ := setupAssetsTest(t, "key")

	_, err := s.CreateAsset(c, &models.AssetCreateRequest{Symbol: " btc ", Type: models.ASSET_TYPE_CRYPTO, ProviderId: " Bitcoin ", Name: " Bitcoin ", Decimals: 8})
	require.NoError(t, err)

	asset, err := s.GetAssetBySymbol(c, "BTC")
	require.NoError(t, err)
	assert.Equal(t, "bitcoin", asset.ProviderId)
	assert.Equal(t, "Bitcoin", asset.Name)
	assert.True(t, validators.IsAssetCurrency("BTC"))

	cases := []struct {
		req  models.AssetCreateRequest
		want *errs.Error
	}{
		{models.AssetCreateRequest{Symbol: "BTC", Type: models.ASSET_TYPE_CRYPTO, ProviderId: "bitcoin", Decimals: 8}, errs.ErrAssetAlreadyExists},
		{models.AssetCreateRequest{Symbol: "USD", Type: models.ASSET_TYPE_STOCK, ProviderId: "USD", Decimals: 4}, errs.ErrAssetSymbolIsCurrency},
		{models.AssetCreateRequest{Symbol: "B T", Type: models.ASSET_TYPE_CRYPTO, ProviderId: "x", Decimals: 8}, errs.ErrAssetSymbolInvalid},
		{models.AssetCreateRequest{Symbol: "XYZ1", Type: "bond", ProviderId: "x", Decimals: 8}, errs.ErrAssetTypeInvalid},
		{models.AssetCreateRequest{Symbol: "XYZ1", Type: models.ASSET_TYPE_CRYPTO, ProviderId: "x", Decimals: 9}, errs.ErrAssetDecimalsInvalid},
	}

	for _, tc := range cases {
		_, err := s.CreateAsset(c, &tc.req)
		assert.ErrorIs(t, err, tc.want, tc.req.Symbol)
	}
}

func TestAssets_StockNeedsKey(t *testing.T) {
	c, s, _, _ := setupAssetsTest(t, "")

	_, err := s.CreateAsset(c, &models.AssetCreateRequest{Symbol: "AAPL", Type: models.ASSET_TYPE_STOCK, ProviderId: "aapl", Decimals: 4})
	assert.ErrorIs(t, err, errs.ErrAssetStockPricesNotConfigured)
}

func TestAssets_DecimalsAndDeleteLockedWhenUsed(t *testing.T) {
	c, s, _, _ := setupAssetsTest(t, "key")
	createTestAsset(t, c, s, "BTC", models.ASSET_TYPE_CRYPTO, "bitcoin", 8)
	createTestAsset(t, c, s, "ETH", models.ASSET_TYPE_CRYPTO, "ethereum", 8)
	insertAccountInCurrency(t, c, 1, "BTC", false)
	insertAccountInCurrency(t, c, 2, "ETH", true) // deleted account does not lock

	used, err := s.GetUsedSymbols(c, []string{"BTC", "ETH"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"BTC": true}, used)

	_, err = s.ModifyAsset(c, &models.AssetModifyRequest{Symbol: "BTC", ProviderId: "bitcoin", Decimals: 6})
	assert.ErrorIs(t, err, errs.ErrAssetInUse)

	modified, err := s.ModifyAsset(c, &models.AssetModifyRequest{Symbol: "BTC", ProviderId: "bitcoin", Name: "Bitcoin", Decimals: 8})
	require.NoError(t, err)
	assert.Equal(t, "Bitcoin", modified.Name)

	assert.ErrorIs(t, s.DeleteAsset(c, "BTC"), errs.ErrAssetInUse)

	_, err = s.ModifyAsset(c, &models.AssetModifyRequest{Symbol: "ETH", ProviderId: "ethereum", Decimals: 6})
	require.NoError(t, err)
	require.NoError(t, s.DeleteAsset(c, "ETH"))
	assert.False(t, validators.IsAssetCurrency("ETH"))
	assert.True(t, validators.IsAssetCurrency("BTC"))
}

func TestAssets_RefreshKeepsOldPriceOnError(t *testing.T) {
	c, s, crypto, stock := setupAssetsTest(t, "key")
	createTestAsset(t, c, s, "BTC", models.ASSET_TYPE_CRYPTO, "bitcoin", 8)
	createTestAsset(t, c, s, "NOPE", models.ASSET_TYPE_CRYPTO, "no-such-coin", 8)
	createTestAsset(t, c, s, "AAPL", models.ASSET_TYPE_STOCK, "AAPL", 4)

	refreshed, err := s.RefreshPrices(c, false)
	require.NoError(t, err)
	assert.True(t, refreshed)

	btc, _ := s.GetAssetBySymbol(c, "BTC")
	assert.Equal(t, "100000", btc.PriceUsd)
	assert.Empty(t, btc.LastError)
	aapl, _ := s.GetAssetBySymbol(c, "AAPL")
	assert.Equal(t, "230.5", aapl.PriceUsd)
	nope, _ := s.GetAssetBySymbol(c, "NOPE")
	assert.Empty(t, nope.PriceUsd)
	assert.Contains(t, nope.LastError, "price not found")
	assert.Equal(t, 1, crypto.calls, "one request for all coins")
	assert.Equal(t, 1, stock.calls)

	crypto.err = errors.New("response code is 429")
	_, err = s.RefreshPrices(c, false)
	require.NoError(t, err)

	btc, _ = s.GetAssetBySymbol(c, "BTC")
	assert.Equal(t, "100000", btc.PriceUsd, "failed refresh keeps the last price")
	assert.Contains(t, btc.LastError, "429")
}

func TestAssets_ProviderChangeClearsPrice(t *testing.T) {
	c, s, _, _ := setupAssetsTest(t, "key")
	createTestAsset(t, c, s, "BTC", models.ASSET_TYPE_CRYPTO, "bitcoin", 8)
	_, err := s.RefreshPrices(c, false)
	require.NoError(t, err)

	_, err = s.ModifyAsset(c, &models.AssetModifyRequest{Symbol: "BTC", ProviderId: "ethereum", Decimals: 8})
	require.NoError(t, err)

	btc, _ := s.GetAssetBySymbol(c, "BTC")
	assert.Empty(t, btc.PriceUsd, "price of the old instrument must not stay")
	assert.True(t, s.forceRefresh.Load())
}

func TestAssets_ManualRefreshThrottledAndSchedule(t *testing.T) {
	c, s, crypto, _ := setupAssetsTest(t, "key")
	createTestAsset(t, c, s, "BTC", models.ASSET_TYPE_CRYPTO, "bitcoin", 8)

	refreshed, err := s.RefreshPrices(c, true)
	require.NoError(t, err)
	assert.True(t, refreshed)

	refreshed, err = s.RefreshPrices(c, true)
	require.NoError(t, err)
	assert.False(t, refreshed, "second manual refresh within 30 seconds is skipped")
	assert.Equal(t, 1, crypto.calls)

	s.refreshIfDue(c, false)
	assert.Equal(t, 1, crypto.calls, "not due within the interval")

	s.refreshIfDue(c, true)
	assert.Equal(t, 2, crypto.calls, "forced refresh ignores the schedule")

	_, err = s.UserDB().NewSession(c).Cols("last_refresh_unix_time").Where("id=?", models.AssetSettingsId).Update(&models.AssetSettings{
		LastRefreshUnixTime: time.Now().Unix() - 16*60,
	})
	require.NoError(t, err)
	s.refreshIfDue(c, false)
	assert.Equal(t, 3, crypto.calls, "due after the default 15 minutes")
}

func TestAssets_RefreshInterval(t *testing.T) {
	c, s, _, _ := setupAssetsTest(t, "key")

	assetSettings, err := s.GetSettings(c)
	require.NoError(t, err)
	assert.Equal(t, models.AssetDefaultRefreshIntervalMins, assetSettings.RefreshIntervalMinutes)

	_, err = s.UpdateRefreshInterval(c, 4)
	assert.ErrorIs(t, err, errs.ErrAssetRefreshIntervalInvalid)

	_, err = s.UpdateRefreshInterval(c, 60)
	require.NoError(t, err)
	_, err = s.UpdateRefreshInterval(c, 30)
	require.NoError(t, err)

	assetSettings, err = s.GetSettings(c)
	require.NoError(t, err)
	assert.Equal(t, 30, assetSettings.RefreshIntervalMinutes)
}

func TestAssets_WorkerRefreshesOnRequest(t *testing.T) {
	c, s, crypto, _ := setupAssetsTest(t, "key")
	createTestAsset(t, c, s, "BTC", models.ASSET_TYPE_CRYPTO, "bitcoin", 8)

	cancelable, stop := context.WithCancel(context.Background())
	workerContext := &core.NullContext{Context: cancelable}
	done := make(chan struct{})

	go func() {
		s.RunWorker(workerContext)
		close(done)
	}()

	assert.Eventually(t, func() bool {
		crypto.mutex.Lock()
		defer crypto.mutex.Unlock()
		return crypto.calls >= 1
	}, 5*time.Second, 20*time.Millisecond, "first pass refreshes: never refreshed before")

	stop()
	<-done
}

type fakeSearcher struct {
	results []assets.SearchResult
	err     error
	calls   int
}

func (f *fakeSearcher) Search(c core.Context, query string) ([]assets.SearchResult, error) {
	f.calls++
	return f.results, f.err
}

func TestAssets_SearchCachesAndFilters(t *testing.T) {
	c, s, _, _ := setupAssetsTest(t, "key")
	crypto := &fakeSearcher{results: []assets.SearchResult{
		{Symbol: "SOL", ProviderId: "Solana", Name: "Solana", Rank: 7},
		{Symbol: "USD", ProviderId: "usd-coin-fake", Name: "Fake"}, // an iso code is never offered
		{Symbol: "", ProviderId: "empty", Name: "Empty"},
	}}
	s.SetSearchers(crypto, nil)

	results, err := s.SearchAssets(c, models.ASSET_TYPE_CRYPTO, " SOL ")
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, &models.AssetSearchResultItem{Symbol: "SOL", Type: models.ASSET_TYPE_CRYPTO, ProviderId: "solana", Name: "Solana", Rank: 7}, results[0])

	_, err = s.SearchAssets(c, models.ASSET_TYPE_CRYPTO, "sol")
	require.NoError(t, err)
	assert.Equal(t, 1, crypto.calls, "same query (case and spaces ignored) comes from the cache")

	_, err = s.SearchAssets(c, models.ASSET_TYPE_STOCK, "apple")
	assert.ErrorIs(t, err, errs.ErrAssetStockPricesNotConfigured)

	crypto.err = errors.New("response code is 429")
	_, err = s.SearchAssets(c, models.ASSET_TYPE_CRYPTO, "eth")
	assert.ErrorIs(t, err, errs.ErrAssetSearchFailed)
}
