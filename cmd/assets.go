package cmd

import (
	"github.com/gin-gonic/gin"

	"github.com/mayswind/ezbookkeeping/pkg/api"
	"github.com/mayswind/ezbookkeeping/pkg/assets"
	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/datastore"
	"github.com/mayswind/ezbookkeeping/pkg/exchangerates"
	"github.com/mayswind/ezbookkeeping/pkg/httpclient"
	"github.com/mayswind/ezbookkeeping/pkg/log"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/services"
	"github.com/mayswind/ezbookkeeping/pkg/settings"
)

// assetAccountCurrencyLength is the length of account.currency needed for asset codes
const assetAccountCurrencyLength = 10

func updateAssetsTablesStructure(c core.Context) error {
	if err := datastore.Container.UserStore.SyncStructs(new(models.Asset), new(models.AssetSettings)); err != nil {
		return err
	}

	if err := widenAccountCurrencyColumn(c); err != nil {
		return err
	}

	log.BootInfof(c, "[assets.updateAssetsTablesStructure] asset tables maintained successfully")

	return nil
}

// widenAccountCurrencyColumn makes account.currency VARCHAR(10) for asset codes. xorm Sync2 does not
// widen an existing varchar column on postgres, so it is done here; it only ever widens and is a no-op
// once done. Sqlite does not enforce varchar length.
func widenAccountCurrencyColumn(c core.Context) error {
	dbType := settings.Container.GetCurrentConfig().DatabaseConfig.DatabaseType

	if dbType != settings.PostgresDbType && dbType != settings.MySqlDbType {
		return nil
	}

	for i := 0; i < datastore.Container.UserDataStore.Count(); i++ {
		db := datastore.Container.UserDataStore.Get(i)
		query := "SELECT character_maximum_length FROM information_schema.columns WHERE table_name = 'account' AND column_name = 'currency'"

		if dbType == settings.PostgresDbType {
			query += " AND table_schema = current_schema()"
		} else {
			query += " AND table_schema = DATABASE()"
		}

		var lengths []int64

		if err := db.NewSession(c).SQL(query).Find(&lengths); err != nil {
			return err
		}

		if len(lengths) != 1 || lengths[0] >= assetAccountCurrencyLength {
			continue
		}

		alter := "ALTER TABLE account ALTER COLUMN currency TYPE VARCHAR(10)"

		if dbType == settings.MySqlDbType {
			alter = "ALTER TABLE account MODIFY currency VARCHAR(10) NOT NULL"
		}

		if _, err := db.NewSession(c).Exec(alter); err != nil {
			return err
		}

		log.BootInfof(c, "[assets.widenAccountCurrencyColumn] account.currency widened from varchar(%d) to varchar(%d)", lengths[0], assetAccountCurrencyLength)
	}

	return nil
}

// startAssets loads the registry of asset currency codes (always: accounts in an asset currency
// must stay editable even when the feature is switched off), and when enabled wraps the exchange
// rates data source with asset rates and starts the price worker.
func startAssets(c *core.CliContext, config *settings.Config) {
	if err := services.Assets.LoadRegistry(c); err != nil {
		log.BootWarnf(c, "[assets.startAssets] failed to load asset registry, because %s", err.Error())
	}

	if !config.Assets.Enabled {
		return
	}

	httpClient := httpclient.NewHttpClient(config.ExchangeRatesRequestTimeout, config.ExchangeRatesProxy, config.ExchangeRatesSkipTLSVerify, core.GetOutgoingUserAgent(), config.EnableDebugLog)
	cryptoSource := &assets.CoinGeckoSource{BaseUrl: assets.DefaultCoinGeckoBaseUrl, ApiKey: config.Assets.CoinGeckoApiKey, HttpClient: httpClient}
	var stockSource assets.PriceSource

	if config.Assets.FinnhubApiKey != "" {
		stockSource = &assets.FinnhubSource{BaseUrl: assets.DefaultFinnhubBaseUrl, ApiKey: config.Assets.FinnhubApiKey, HttpClient: httpClient}
	} else {
		log.BootWarnf(c, "[assets.startAssets] finnhub_api_key is not set, stock prices are disabled")
	}

	services.Assets.SetPriceSources(cryptoSource, stockSource)

	var stockSearcher assets.AssetSearcher

	if stockSource != nil {
		stockSearcher = stockSource.(*assets.FinnhubSource)
	}

	services.Assets.SetSearchers(cryptoSource, stockSearcher)
	exchangerates.WrapCurrentDataSourceWithAssets()

	go services.Assets.RunWorker(core.NewNullContext())
}

func bindAssetsApiRoutes(route *gin.RouterGroup, config *settings.Config) {
	route.GET("/assets/list.json", bindApi(api.Assets.AssetListHandler, config))
	route.GET("/assets/search.json", bindApi(api.Assets.AssetSearchHandler, config))
	route.POST("/assets/add.json", bindApi(api.Assets.AssetCreateHandler, config))
	route.POST("/assets/modify.json", bindApi(api.Assets.AssetModifyHandler, config))
	route.POST("/assets/delete.json", bindApi(api.Assets.AssetDeleteHandler, config))
	route.POST("/assets/settings/update.json", bindApi(api.Assets.AssetSettingsUpdateHandler, config))
	route.POST("/assets/prices/refresh.json", bindApi(api.Assets.AssetPricesRefreshHandler, config))
}
