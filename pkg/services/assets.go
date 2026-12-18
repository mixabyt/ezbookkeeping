package services

import (
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mayswind/ezbookkeeping/pkg/assets"
	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/datastore"
	"github.com/mayswind/ezbookkeeping/pkg/errs"
	"github.com/mayswind/ezbookkeeping/pkg/log"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/settings"
	"github.com/mayswind/ezbookkeeping/pkg/validators"
)

// AssetWorkerTick is how often the price worker checks whether a refresh is due
const AssetWorkerTick = time.Minute

// assetMinSecondsBetweenRefreshes protects the free price apis from repeated manual refreshes
const assetMinSecondsBetweenRefreshes = 30

// search results are cached: typing sends a request per pause and the free apis are rate limited
const (
	assetSearchCacheTtl        = 10 * time.Minute
	assetSearchCacheMaxEntries = 200
)

type assetSearchCacheEntry struct {
	results []*models.AssetSearchResultItem
	expires time.Time
}

const assetLastErrorMaxLength = 255

// AssetService represents the asset service (fork): catalogue of assets usable as account
// currencies, their USD prices and the worker refreshing them. Prices only feed exchange rates:
// nothing here ever writes a transaction or an account balance.
type AssetService struct {
	ServiceUsingDB
	ServiceUsingConfig
	wakeUp       chan struct{}
	forceRefresh atomic.Bool
	refreshMutex sync.Mutex
	sourcesMutex sync.RWMutex
	cryptoSource assets.PriceSource
	stockSource  assets.PriceSource

	searchMutex    sync.Mutex
	cryptoSearcher assets.AssetSearcher
	stockSearcher  assets.AssetSearcher
	searchCache    map[string]*assetSearchCacheEntry
}

// Initialize an asset service singleton instance
var (
	Assets = &AssetService{
		ServiceUsingDB: ServiceUsingDB{
			container: datastore.Container,
		},
		ServiceUsingConfig: ServiceUsingConfig{
			container: settings.Container,
		},
		wakeUp: make(chan struct{}, 1),
	}
)

// SetPriceSources sets the price providers of crypto and stocks (nil disables the type)
func (s *AssetService) SetPriceSources(cryptoSource assets.PriceSource, stockSource assets.PriceSource) {
	s.sourcesMutex.Lock()
	defer s.sourcesMutex.Unlock()

	s.cryptoSource = cryptoSource
	s.stockSource = stockSource
}

func (s *AssetService) priceSource(assetType models.AssetType) assets.PriceSource {
	s.sourcesMutex.RLock()
	defer s.sourcesMutex.RUnlock()

	if assetType == models.ASSET_TYPE_CRYPTO {
		return s.cryptoSource
	} else if assetType == models.ASSET_TYPE_STOCK {
		return s.stockSource
	}

	return nil
}

// SetSearchers sets the providers searching crypto and stocks by text (nil disables the type)
func (s *AssetService) SetSearchers(cryptoSearcher assets.AssetSearcher, stockSearcher assets.AssetSearcher) {
	s.searchMutex.Lock()
	defer s.searchMutex.Unlock()

	s.cryptoSearcher = cryptoSearcher
	s.stockSearcher = stockSearcher
	s.searchCache = make(map[string]*assetSearchCacheEntry)
}

// SearchAssets finds assets of the type by name or symbol at the price provider, cached for a while
func (s *AssetService) SearchAssets(c core.Context, assetType models.AssetType, query string) ([]*models.AssetSearchResultItem, error) {
	if !assetType.IsValid() {
		return nil, errs.ErrAssetTypeInvalid
	}

	query = strings.ToLower(strings.TrimSpace(query))
	cacheKey := string(assetType) + "|" + query

	s.searchMutex.Lock()
	searcher := s.cryptoSearcher

	if assetType == models.ASSET_TYPE_STOCK {
		searcher = s.stockSearcher
	}

	if entry, ok := s.searchCache[cacheKey]; ok && time.Now().Before(entry.expires) {
		s.searchMutex.Unlock()
		return entry.results, nil
	}

	s.searchMutex.Unlock()

	if searcher == nil {
		if assetType == models.ASSET_TYPE_STOCK {
			return nil, errs.ErrAssetStockPricesNotConfigured
		}

		return nil, errs.ErrAssetsNotEnabled
	}

	found, err := searcher.Search(c, query)

	if err != nil {
		log.Warnf(c, "[assets.SearchAssets] failed to search %s assets by \"%s\", because %s", assetType, query, err.Error())
		return nil, errs.ErrAssetSearchFailed
	}

	results := make([]*models.AssetSearchResultItem, 0, len(found))

	for _, item := range found {
		if _, isCurrency := validators.AllCurrencyNames[item.Symbol]; isCurrency || !validators.IsValidAssetSymbol(item.Symbol) {
			continue
		}

		results = append(results, &models.AssetSearchResultItem{
			Symbol:     item.Symbol,
			Type:       assetType,
			ProviderId: normalizeAssetProviderId(assetType, item.ProviderId),
			Name:       truncateAssetName(item.Name),
			Rank:       item.Rank,
			Kind:       item.Kind,
		})
	}

	s.searchMutex.Lock()
	defer s.searchMutex.Unlock()

	if s.searchCache == nil {
		s.searchCache = make(map[string]*assetSearchCacheEntry)
	}

	if len(s.searchCache) >= assetSearchCacheMaxEntries {
		now := time.Now()

		for key, entry := range s.searchCache {
			if now.After(entry.expires) || len(s.searchCache) >= assetSearchCacheMaxEntries {
				delete(s.searchCache, key)
			}
		}
	}

	s.searchCache[cacheKey] = &assetSearchCacheEntry{results: results, expires: time.Now().Add(assetSearchCacheTtl)}

	return results, nil
}

// StockPricesConfigured returns whether the stock price provider has an api key
func (s *AssetService) StockPricesConfigured() bool {
	return s.CurrentConfig().Assets.FinnhubApiKey != ""
}

// RequestRefresh asks the worker to refresh prices now (asset added or its provider id changed)
func (s *AssetService) RequestRefresh() {
	s.forceRefresh.Store(true)
	s.Wake()
}

// Wake makes the worker check the schedule now (interval changed). Several signals in a row merge into one.
func (s *AssetService) Wake() {
	select {
	case s.wakeUp <- struct{}{}:
	default:
	}
}

// GetAllAssets returns all assets ordered by type and symbol
func (s *AssetService) GetAllAssets(c core.Context) ([]*models.Asset, error) {
	var allAssets []*models.Asset
	err := s.UserDB().NewSession(c).OrderBy("type asc, symbol asc").Find(&allAssets)

	return allAssets, err
}

// GetAssetBySymbol returns the asset, ErrAssetNotFound when it does not exist
func (s *AssetService) GetAssetBySymbol(c core.Context, symbol string) (*models.Asset, error) {
	asset := &models.Asset{}
	has, err := s.UserDB().NewSession(c).Where("symbol=?", symbol).Get(asset)

	if err != nil {
		return nil, err
	}

	if !has {
		return nil, errs.ErrAssetNotFound
	}

	return asset, nil
}

// GetUsedSymbols returns the asset symbols used by any not deleted account of any user
func (s *AssetService) GetUsedSymbols(c core.Context, symbols []string) (map[string]bool, error) {
	used := make(map[string]bool)

	if len(symbols) < 1 {
		return used, nil
	}

	for i := 0; i < s.UserDataDBCount(); i++ {
		var accounts []*models.Account
		err := s.UserDataDBByIndex(i).NewSession(c).Distinct("currency").Where("deleted=?", false).In("currency", symbols).Find(&accounts)

		if err != nil {
			return nil, err
		}

		for _, account := range accounts {
			used[account.Currency] = true
		}
	}

	return used, nil
}

// CreateAsset adds an asset to the catalogue
func (s *AssetService) CreateAsset(c core.Context, req *models.AssetCreateRequest) (*models.Asset, error) {
	symbol := normalizeAssetSymbol(req.Symbol)

	if !validators.IsValidAssetSymbol(symbol) {
		return nil, errs.ErrAssetSymbolInvalid
	}

	if _, isCurrency := validators.AllCurrencyNames[symbol]; isCurrency {
		return nil, errs.ErrAssetSymbolIsCurrency
	}

	if !req.Type.IsValid() {
		return nil, errs.ErrAssetTypeInvalid
	}

	if req.Decimals < models.AssetMinDecimals || req.Decimals > models.AssetMaxDecimals {
		return nil, errs.ErrAssetDecimalsInvalid
	}

	if req.Type == models.ASSET_TYPE_STOCK && !s.StockPricesConfigured() {
		return nil, errs.ErrAssetStockPricesNotConfigured
	}

	now := time.Now().Unix()
	asset := &models.Asset{
		Symbol:          symbol,
		Type:            req.Type,
		ProviderId:      normalizeAssetProviderId(req.Type, req.ProviderId),
		Name:            strings.TrimSpace(req.Name),
		Decimals:        req.Decimals,
		CreatedUnixTime: now,
		UpdatedUnixTime: now,
	}

	exists, err := s.UserDB().NewSession(c).Where("symbol=?", symbol).Exist(&models.Asset{})

	if err != nil {
		return nil, err
	}

	if exists {
		return nil, errs.ErrAssetAlreadyExists
	}

	if _, err := s.UserDB().NewSession(c).Insert(asset); err != nil {
		if isUniqueViolation(err) {
			return nil, errs.ErrAssetAlreadyExists
		}

		return nil, err
	}

	if err := s.LoadRegistry(c); err != nil {
		return nil, err
	}

	s.RequestRefresh()

	return asset, nil
}

// ModifyAsset changes provider id, name and decimals. Decimals define how the stored amounts of
// accounts are read, so they cannot change once an account uses the asset.
func (s *AssetService) ModifyAsset(c core.Context, req *models.AssetModifyRequest) (*models.Asset, error) {
	asset, err := s.GetAssetBySymbol(c, normalizeAssetSymbol(req.Symbol))

	if err != nil {
		return nil, err
	}

	if req.Decimals < models.AssetMinDecimals || req.Decimals > models.AssetMaxDecimals {
		return nil, errs.ErrAssetDecimalsInvalid
	}

	if req.Decimals != asset.Decimals {
		used, err := s.GetUsedSymbols(c, []string{asset.Symbol})

		if err != nil {
			return nil, err
		}

		if used[asset.Symbol] {
			return nil, errs.ErrAssetInUse
		}
	}

	providerId := normalizeAssetProviderId(asset.Type, req.ProviderId)
	providerChanged := providerId != asset.ProviderId

	asset.ProviderId = providerId
	asset.Name = strings.TrimSpace(req.Name)
	asset.Decimals = req.Decimals
	asset.UpdatedUnixTime = time.Now().Unix()
	cols := []string{"provider_id", "name", "decimals", "updated_unix_time"}

	if providerChanged {
		// the old price belongs to another instrument
		asset.PriceUsd = ""
		asset.PriceUpdatedUnixTime = 0
		asset.LastError = ""
		cols = append(cols, "price_usd", "price_updated_unix_time", "last_error")
	}

	if _, err := s.UserDB().NewSession(c).Cols(cols...).Where("symbol=?", asset.Symbol).Update(asset); err != nil {
		return nil, err
	}

	if providerChanged {
		s.RequestRefresh()
	}

	return asset, nil
}

// DeleteAsset removes an asset that no account uses
func (s *AssetService) DeleteAsset(c core.Context, symbol string) error {
	asset, err := s.GetAssetBySymbol(c, normalizeAssetSymbol(symbol))

	if err != nil {
		return err
	}

	used, err := s.GetUsedSymbols(c, []string{asset.Symbol})

	if err != nil {
		return err
	}

	if used[asset.Symbol] {
		return errs.ErrAssetInUse
	}

	if _, err := s.UserDB().NewSession(c).Where("symbol=?", asset.Symbol).Delete(&models.Asset{}); err != nil {
		return err
	}

	return s.LoadRegistry(c)
}

// LoadRegistry fills the validator registry of asset currency codes from the catalogue
func (s *AssetService) LoadRegistry(c core.Context) error {
	allAssets, err := s.GetAllAssets(c)

	if err != nil {
		return err
	}

	symbols := make([]string, len(allAssets))

	for i, asset := range allAssets {
		symbols[i] = asset.Symbol
	}

	validators.SetAssetCurrencies(symbols)

	return nil
}

// GetSettings returns asset settings, defaults when they were never saved
func (s *AssetService) GetSettings(c core.Context) (*models.AssetSettings, error) {
	assetSettings := &models.AssetSettings{}
	has, err := s.UserDB().NewSession(c).Where("id=?", models.AssetSettingsId).Get(assetSettings)

	if err != nil {
		return nil, err
	}

	if !has {
		return &models.AssetSettings{
			Id:                     models.AssetSettingsId,
			RefreshIntervalMinutes: models.AssetDefaultRefreshIntervalMins,
		}, nil
	}

	if assetSettings.RefreshIntervalMinutes < models.AssetMinRefreshIntervalMins {
		assetSettings.RefreshIntervalMinutes = models.AssetMinRefreshIntervalMins
	}

	return assetSettings, nil
}

// UpdateRefreshInterval saves the price refresh interval
func (s *AssetService) UpdateRefreshInterval(c core.Context, minutes int) (*models.AssetSettings, error) {
	if minutes < models.AssetMinRefreshIntervalMins || minutes > models.AssetMaxRefreshIntervalMins {
		return nil, errs.ErrAssetRefreshIntervalInvalid
	}

	assetSettings, err := s.GetSettings(c)

	if err != nil {
		return nil, err
	}

	assetSettings.RefreshIntervalMinutes = minutes
	assetSettings.UpdatedUnixTime = time.Now().Unix()

	if err := s.saveSettings(c, assetSettings, "refresh_interval_minutes", "updated_unix_time"); err != nil {
		return nil, err
	}

	s.Wake()

	return assetSettings, nil
}

func (s *AssetService) saveSettings(c core.Context, assetSettings *models.AssetSettings, cols ...string) error {
	sess := s.UserDB().NewSession(c)
	exists, err := sess.Where("id=?", models.AssetSettingsId).Exist(&models.AssetSettings{})

	if err != nil {
		return err
	}

	if !exists {
		_, err = s.UserDB().NewSession(c).Insert(assetSettings)

		if err == nil || !isUniqueViolation(err) {
			return err
		}
	}

	_, err = s.UserDB().NewSession(c).Cols(cols...).Where("id=?", models.AssetSettingsId).Update(assetSettings)

	return err
}

// RefreshPrices fetches prices of all assets now. A provider failure keeps the old price and
// stores the error on the asset. A manual refresh returns false when the last one was moments ago.
func (s *AssetService) RefreshPrices(c core.Context, manual bool) (bool, error) {
	s.refreshMutex.Lock()
	defer s.refreshMutex.Unlock()

	assetSettings, err := s.GetSettings(c)

	if err != nil {
		return false, err
	}

	now := time.Now().Unix()

	if manual && now-assetSettings.LastRefreshUnixTime < assetMinSecondsBetweenRefreshes {
		return false, nil
	}

	allAssets, err := s.GetAllAssets(c)

	if err != nil {
		return false, err
	}

	byType := make(map[models.AssetType][]*models.Asset)

	for _, asset := range allAssets {
		byType[asset.Type] = append(byType[asset.Type], asset)
	}

	for assetType, typeAssets := range byType {
		s.refreshPricesOfType(c, assetType, typeAssets)
	}

	assetSettings.LastRefreshUnixTime = time.Now().Unix()

	if err := s.saveSettings(c, assetSettings, "last_refresh_unix_time"); err != nil {
		return true, err
	}

	return true, nil
}

func (s *AssetService) refreshPricesOfType(c core.Context, assetType models.AssetType, typeAssets []*models.Asset) {
	source := s.priceSource(assetType)
	providerIds := make([]string, 0, len(typeAssets))
	seen := make(map[string]bool)

	for _, asset := range typeAssets {
		if !seen[asset.ProviderId] {
			seen[asset.ProviderId] = true
			providerIds = append(providerIds, asset.ProviderId)
		}
	}

	var prices map[string]float64
	var fetchErr error

	if source == nil {
		fetchErr = errs.ErrAssetStockPricesNotConfigured
	} else {
		prices, fetchErr = source.FetchUsdPrices(c, providerIds)
	}

	now := time.Now().Unix()

	for _, asset := range typeAssets {
		update := &models.Asset{}
		cols := []string{"last_error"}

		if fetchErr != nil {
			update.LastError = truncateAssetError(fetchErr.Error())
		} else if price, ok := prices[asset.ProviderId]; ok && price > 0 {
			update.PriceUsd = strconv.FormatFloat(price, 'f', -1, 64)
			update.PriceUpdatedUnixTime = now
			update.LastError = ""
			cols = append(cols, "price_usd", "price_updated_unix_time")
		} else {
			update.LastError = "price not found for \"" + asset.ProviderId + "\""
		}

		if update.LastError != "" {
			log.Warnf(c, "[assets.refreshPricesOfType] failed to refresh price of asset \"%s\", because %s", asset.Symbol, update.LastError)
		}

		if _, err := s.UserDB().NewSession(c).Cols(cols...).Where("symbol=?", asset.Symbol).Update(update); err != nil {
			log.Errorf(c, "[assets.refreshPricesOfType] failed to save price of asset \"%s\", because %s", asset.Symbol, err.Error())
		}
	}
}

// refreshIfDue refreshes prices when the interval since the last refresh has passed
func (s *AssetService) refreshIfDue(c core.Context, force bool) {
	assetSettings, err := s.GetSettings(c)

	if err != nil {
		log.Errorf(c, "[assets.refreshIfDue] failed to get asset settings, because %s", err.Error())
		return
	}

	due := time.Now().Unix()-assetSettings.LastRefreshUnixTime >= int64(assetSettings.RefreshIntervalMinutes)*60

	if !force && !due {
		return
	}

	if _, err := s.RefreshPrices(c, false); err != nil {
		log.Errorf(c, "[assets.refreshIfDue] failed to refresh asset prices, because %s", err.Error())
	}
}

// RunWorker refreshes prices on schedule and whenever woken (asset added, interval changed)
func (s *AssetService) RunWorker(c core.Context) {
	ticker := time.NewTicker(AssetWorkerTick)
	defer ticker.Stop()

	log.Infof(c, "[assets.RunWorker] asset price worker started")

	for {
		s.refreshIfDue(c, s.forceRefresh.Swap(false))

		select {
		case <-c.Done():
			return
		case <-s.wakeUp:
		case <-ticker.C:
		}
	}
}

func normalizeAssetSymbol(symbol string) string {
	return strings.ToUpper(strings.TrimSpace(symbol))
}

func normalizeAssetProviderId(assetType models.AssetType, providerId string) string {
	providerId = strings.TrimSpace(providerId)

	if assetType == models.ASSET_TYPE_STOCK {
		return strings.ToUpper(providerId)
	}

	return strings.ToLower(providerId)
}

// truncateAssetName keeps a provider name within the 64 characters of the name column
func truncateAssetName(name string) string {
	runes := []rune(strings.TrimSpace(name))

	if len(runes) <= 64 {
		return string(runes)
	}

	return string(runes[:64])
}

func truncateAssetError(message string) string {
	if len(message) <= assetLastErrorMaxLength {
		return message
	}

	return message[:assetLastErrorMaxLength]
}
