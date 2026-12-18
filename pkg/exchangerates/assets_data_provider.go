package exchangerates

import (
	"sort"
	"strconv"

	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/log"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/services"
	"github.com/mayswind/ezbookkeeping/pkg/settings"
)

// assetsUsdCurrency is the currency asset prices are quoted in
const assetsUsdCurrency = "USD"

// AssetsExchangeRatesDataProvider (fork) adds the rates of assets (crypto, stocks) to the rates of
// the configured data source. A rate is units of currency per one base currency unit, so for an
// asset priced in USD: rate(asset) = rate(USD) / price.
type AssetsExchangeRatesDataProvider struct {
	ExchangeRatesDataProvider
	base   ExchangeRatesDataProvider
	assets *services.AssetService
}

// GetLatestExchangeRates returns the rates of the base data source plus the priced assets
func (e *AssetsExchangeRatesDataProvider) GetLatestExchangeRates(c core.Context, uid int64, currentConfig *settings.Config) (*models.LatestExchangeRateResponse, error) {
	response, err := e.base.GetLatestExchangeRates(c, uid, currentConfig)

	if err != nil || response == nil {
		return response, err
	}

	allAssets, err := e.assets.GetAllAssets(c)

	if err != nil {
		// fiat rates are still right without assets
		log.Errorf(c, "[assets_data_provider.GetLatestExchangeRates] failed to get assets, because %s", err.Error())
		return response, nil
	}

	AppendAssetExchangeRates(response, allAssets)

	return response, nil
}

// AppendAssetExchangeRates appends the rates of priced assets to the response. Assets without a
// price, or without a USD rate in the response, are skipped: their accounts stay unconverted
// instead of being converted with a wrong rate.
func AppendAssetExchangeRates(response *models.LatestExchangeRateResponse, allAssets []*models.Asset) {
	usdRate := findUsdRate(response)

	if usdRate <= 0 {
		return
	}

	existing := make(map[string]bool, len(response.ExchangeRates))

	for _, rate := range response.ExchangeRates {
		existing[rate.Currency] = true
	}

	for _, asset := range allAssets {
		if existing[asset.Symbol] || asset.PriceUsd == "" {
			continue
		}

		price, err := strconv.ParseFloat(asset.PriceUsd, 64)

		if err != nil || price <= 0 {
			continue
		}

		// 'f' with -1: shortest exact text without exponent, the frontend parses plain decimals
		response.ExchangeRates = append(response.ExchangeRates, &models.LatestExchangeRate{
			Currency: asset.Symbol,
			Rate:     strconv.FormatFloat(usdRate/price, 'f', -1, 64),
		})
	}

	sort.Sort(response.ExchangeRates)
}

// findUsdRate returns units of USD per one base currency unit, 0 when unknown
func findUsdRate(response *models.LatestExchangeRateResponse) float64 {
	if response.BaseCurrency == assetsUsdCurrency {
		return 1
	}

	for _, rate := range response.ExchangeRates {
		if rate.Currency == assetsUsdCurrency {
			value, err := strconv.ParseFloat(rate.Rate, 64)

			if err != nil || value <= 0 {
				return 0
			}

			return value
		}
	}

	return 0
}

// WrapCurrentDataSourceWithAssets makes the current data source also return asset rates
func WrapCurrentDataSourceWithAssets() {
	if Container.current == nil {
		return
	}

	if _, wrapped := Container.current.(*AssetsExchangeRatesDataProvider); wrapped {
		return
	}

	Container.current = &AssetsExchangeRatesDataProvider{
		base:   Container.current,
		assets: services.Assets,
	}
}
