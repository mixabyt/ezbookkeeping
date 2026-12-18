package validators

import (
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"
)

func TestValidAccountCurrency(t *testing.T) {
	validate := validator.New()
	assert.Nil(t, validate.RegisterValidation("validAccountCurrency", ValidAccountCurrency))

	SetAssetCurrencies([]string{"BTC", "AAPL", "BRK.B"})
	defer SetAssetCurrencies(nil)

	for _, code := range []string{"UAH", "USD", "---", "BTC", "AAPL", "BRK.B"} {
		assert.Nil(t, validate.Var(code, "validAccountCurrency"), code)
	}

	for _, code := range []string{"", "ETH", "aapl", "XXX"} {
		assert.NotNil(t, validate.Var(code, "validAccountCurrency"), code)
	}

	SetAssetCurrencies([]string{"ETH"})
	assert.NotNil(t, validate.Var("BTC", "validAccountCurrency"), "registry is replaced, not merged")
	assert.Nil(t, validate.Var("ETH", "validAccountCurrency"))
}

func TestValidCurrencyStaysIsoOnly(t *testing.T) {
	validate := validator.New()
	assert.Nil(t, validate.RegisterValidation("validCurrency", ValidCurrency))

	SetAssetCurrencies([]string{"BTC"})
	defer SetAssetCurrencies(nil)

	// default currency of user and custom exchange rates keep using validCurrency
	assert.NotNil(t, validate.Var("BTC", "validCurrency"))
}

func TestIsValidAssetSymbol(t *testing.T) {
	for _, symbol := range []string{"BTC", "AAPL", "BRK.B", "T", "BTC-2", "A1234567890"[:10]} {
		assert.True(t, IsValidAssetSymbol(symbol), symbol)
	}

	for _, symbol := range []string{"", "btc", "---", ".BTC", "AAAAAAAAAAA", "BT C", "БТК"} {
		assert.False(t, IsValidAssetSymbol(symbol), symbol)
	}
}
