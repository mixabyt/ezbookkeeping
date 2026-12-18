package exchangerates

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mayswind/ezbookkeeping/pkg/models"
)

func findRate(t *testing.T, response *models.LatestExchangeRateResponse, currency string) float64 {
	t.Helper()

	for _, rate := range response.ExchangeRates {
		if rate.Currency == currency {
			value, err := strconv.ParseFloat(rate.Rate, 64)
			require.NoError(t, err)
			assert.NotContains(t, rate.Rate, "e", "rate must be a plain decimal")
			return value
		}
	}

	t.Fatalf("rate of %s not found", currency)
	return 0
}

func TestAppendAssetExchangeRates_UahBase(t *testing.T) {
	// national bank of ukraine: units of currency per 1 UAH; 1 USD = 41.5 UAH
	response := &models.LatestExchangeRateResponse{
		BaseCurrency: "UAH",
		ExchangeRates: models.LatestExchangeRateSlice{
			{Currency: "EUR", Rate: "0.0222"},
			{Currency: "UAH", Rate: "1"},
			{Currency: "USD", Rate: "0.024096385542168676"},
		},
	}

	AppendAssetExchangeRates(response, []*models.Asset{
		{Symbol: "BTC", PriceUsd: "100000"},
		{Symbol: "AAPL", PriceUsd: "200"},
		{Symbol: "ETH", PriceUsd: ""},   // no price yet: skipped
		{Symbol: "BNB", PriceUsd: "-1"}, // broken: skipped
	})

	// 1 BTC = 100000 USD = 4 150 000 UAH, so per 1 UAH: 1/4150000 BTC
	assert.InEpsilon(t, 1.0/4150000, findRate(t, response, "BTC"), 1e-12)
	assert.InEpsilon(t, 1.0/8300, findRate(t, response, "AAPL"), 1e-12)
	assert.Len(t, response.ExchangeRates, 5)

	for i := 1; i < len(response.ExchangeRates); i++ {
		assert.Less(t, response.ExchangeRates[i-1].Currency, response.ExchangeRates[i].Currency)
	}
}

func TestAppendAssetExchangeRates_UsdBase(t *testing.T) {
	response := &models.LatestExchangeRateResponse{
		BaseCurrency:  "USD",
		ExchangeRates: models.LatestExchangeRateSlice{{Currency: "EUR", Rate: "0.92"}},
	}

	AppendAssetExchangeRates(response, []*models.Asset{{Symbol: "ETH", PriceUsd: "4000"}})

	assert.InEpsilon(t, 0.00025, findRate(t, response, "ETH"), 1e-12)
}

func TestAppendAssetExchangeRates_NoUsdRate(t *testing.T) {
	response := &models.LatestExchangeRateResponse{
		BaseCurrency:  "CZK",
		ExchangeRates: models.LatestExchangeRateSlice{{Currency: "EUR", Rate: "0.04"}},
	}

	AppendAssetExchangeRates(response, []*models.Asset{{Symbol: "BTC", PriceUsd: "100000"}})

	assert.Len(t, response.ExchangeRates, 1, "without a USD rate assets stay unconverted")
}

func TestAppendAssetExchangeRates_KeepsExistingCurrency(t *testing.T) {
	response := &models.LatestExchangeRateResponse{
		BaseCurrency:  "USD",
		ExchangeRates: models.LatestExchangeRateSlice{{Currency: "BTC", Rate: "0.5"}},
	}

	AppendAssetExchangeRates(response, []*models.Asset{{Symbol: "BTC", PriceUsd: "100000"}})

	assert.Len(t, response.ExchangeRates, 1)
	assert.Equal(t, "0.5", response.ExchangeRates[0].Rate)
}
