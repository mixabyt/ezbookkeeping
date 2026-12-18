package settings

import (
	"gopkg.in/ini.v1"
)

// AssetsConfig represents configuration of assets (crypto and stocks kept as account currencies, fork)
type AssetsConfig struct {
	Enabled bool

	// FinnhubApiKey is the api key of finnhub.io (stock prices). The json tag keeps it out of the boot log,
	// gob (used to clone the config) ignores json tags.
	FinnhubApiKey string `json:"-"`

	// CoinGeckoApiKey is the optional demo api key of coingecko (crypto prices work without it)
	CoinGeckoApiKey string `json:"-"`
}

func loadAssetsConfiguration(config *Config, configFile *ini.File, sectionName string) error {
	config.Assets.Enabled = getConfigItemBoolValue(configFile, sectionName, "enable", false)
	config.Assets.FinnhubApiKey = getConfigItemStringValue(configFile, sectionName, "finnhub_api_key")
	config.Assets.CoinGeckoApiKey = getConfigItemStringValue(configFile, sectionName, "coingecko_api_key")

	return nil
}
