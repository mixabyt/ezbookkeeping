package mcp

import (
	"math/big"
	"strings"

	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/exchangerates"
	"github.com/mayswind/ezbookkeeping/pkg/log"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/services"
	"github.com/mayswind/ezbookkeeping/pkg/settings"
	"github.com/mayswind/ezbookkeeping/pkg/utils"
)

// Fork: amounts of asset currencies (crypto, stocks) are stored in units of 10^-decimals of the asset,
// fiat amounts are always in hundredths (see ASSETS.md).

const fiatAmountDecimals = 2

// amountFormatter turns stored amounts into decimal text, knowing the decimals of every asset
type amountFormatter struct {
	assets map[string]*models.Asset
}

func newAmountFormatter(c core.Context) (*amountFormatter, error) {
	allAssets, err := services.Assets.GetAllAssets(c)

	if err != nil {
		return nil, err
	}

	assetMap := make(map[string]*models.Asset, len(allAssets))

	for _, asset := range allAssets {
		assetMap[asset.Symbol] = asset
	}

	return &amountFormatter{assets: assetMap}, nil
}

func (f *amountFormatter) decimals(currency string) int {
	if asset, exists := f.assets[currency]; exists {
		return asset.Decimals
	}

	return fiatAmountDecimals
}

func (f *amountFormatter) format(amount int64, currency string) string {
	return f.formatBigInt(big.NewInt(amount), currency)
}

func (f *amountFormatter) formatBigInt(amount *big.Int, currency string) string {
	decimals := f.decimals(currency)

	if decimals == fiatAmountDecimals {
		return utils.FormatBigIntAmount(amount)
	}

	digits := new(big.Int).Abs(amount).String()

	if len(digits) <= decimals {
		digits = strings.Repeat("0", decimals-len(digits)+1) + digits
	}

	text := digits[:len(digits)-decimals] + "." + digits[len(digits)-decimals:]

	if amount.Sign() < 0 {
		text = "-" + text
	}

	return text
}

// toRat returns the stored amount as an exact number of whole currency units
func (f *amountFormatter) toRat(amount *big.Int, currency string) *big.Rat {
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(f.decimals(currency))), nil)
	return new(big.Rat).SetFrac(amount, scale)
}

// amountConverter converts stored amounts to one currency by the latest exchange rates
type amountConverter struct {
	*amountFormatter
	currency   string
	rates      map[string]*big.Rat // units of currency per one unit of the base currency of the data source
	updateTime int64
}

// newAmountConverter loads the latest exchange rates. Without them only amounts which are already in the
// target currency are convertible, the others are reported as unconverted instead of failing the request.
func newAmountConverter(c core.Context, uid int64, currency string, currentConfig *settings.Config) (*amountConverter, error) {
	formatter, err := newAmountFormatter(c)

	if err != nil {
		return nil, err
	}

	converter := &amountConverter{
		amountFormatter: formatter,
		currency:        currency,
		rates:           make(map[string]*big.Rat),
	}

	response, err := exchangerates.Container.GetLatestExchangeRates(c, uid, currentConfig)

	if err != nil || response == nil {
		log.Warnf(c, "[amounts.newAmountConverter] exchange rates are not available for user \"uid:%d\", because %v", uid, err)
		return converter, nil
	}

	converter.updateTime = response.UpdateTime
	converter.rates[response.BaseCurrency] = big.NewRat(1, 1)

	for _, rate := range response.ExchangeRates {
		if value, ok := new(big.Rat).SetString(rate.Rate); ok && value.Sign() > 0 {
			converter.rates[rate.Currency] = value
		}
	}

	return converter, nil
}

// convert returns the stored amount in the target currency, false when a rate is unknown
func (v *amountConverter) convert(amount *big.Int, currency string) (*big.Rat, bool) {
	value := v.toRat(amount, currency)

	if currency == v.currency || amount.Sign() == 0 {
		return value, true
	}

	fromRate, fromExists := v.rates[currency]
	toRate, toExists := v.rates[v.currency]

	if !fromExists || !toExists {
		return nil, false
	}

	value.Mul(value, toRate)
	value.Quo(value, fromRate)

	return value, true
}

func formatRat(value *big.Rat) string {
	return value.FloatString(fiatAmountDecimals)
}

func getAccountCurrency(accountsMap map[int64]*models.Account, accountId int64) string {
	if account, exists := accountsMap[accountId]; exists && account != nil {
		return account.Currency
	}

	return ""
}
