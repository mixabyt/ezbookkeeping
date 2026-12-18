package validators

import (
	"regexp"
	"sync/atomic"

	"github.com/go-playground/validator/v10"

	"github.com/mayswind/ezbookkeeping/pkg/core"
)

// Fork: assets (crypto, stocks) usable as account currencies. The registry is filled from the
// asset table on startup and after every change, so the validator needs no database access.

var assetCurrencies atomic.Pointer[map[string]bool]

var assetSymbolPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9.\-]{0,9}$`)

// SetAssetCurrencies replaces the registry of asset currency codes
func SetAssetCurrencies(symbols []string) {
	registry := make(map[string]bool, len(symbols))

	for _, symbol := range symbols {
		registry[symbol] = true
	}

	assetCurrencies.Store(&registry)
}

// IsAssetCurrency returns whether the code is a registered asset
func IsAssetCurrency(code string) bool {
	registry := assetCurrencies.Load()

	if registry == nil {
		return false
	}

	return (*registry)[code]
}

// IsValidAssetSymbol returns whether the symbol may name an asset: upper case letters, digits, dot
// and dash, at most 10 characters, not the "not set" value (iso codes are rejected by the service)
func IsValidAssetSymbol(symbol string) bool {
	if !assetSymbolPattern.MatchString(symbol) || symbol == core.AccountCurrencyNotSetValue {
		return false
	}

	return true
}

// ValidAccountCurrency returns whether the given account currency is an ISO 4217 currency or a registered asset
func ValidAccountCurrency(fl validator.FieldLevel) bool {
	if ValidCurrency(fl) {
		return true
	}

	if value, ok := fl.Field().Interface().(string); ok {
		return IsAssetCurrency(value)
	}

	return false
}
