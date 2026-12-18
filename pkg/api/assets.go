package api

import (
	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/errs"
	"github.com/mayswind/ezbookkeeping/pkg/log"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/services"
	"github.com/mayswind/ezbookkeeping/pkg/settings"
)

// AssetsApi represents assets api (fork): catalogue of crypto and stocks usable as account currencies
type AssetsApi struct {
	ApiUsingConfig
	assets *services.AssetService
}

// Initialize an assets api singleton instance
var (
	Assets = &AssetsApi{
		ApiUsingConfig: ApiUsingConfig{
			container: settings.Container,
		},
		assets: services.Assets,
	}
)

func (a *AssetsApi) checkEnabled() *errs.Error {
	if !a.CurrentConfig().Assets.Enabled {
		return errs.ErrAssetsNotEnabled
	}

	return nil
}

// AssetListHandler returns all assets with prices and the asset settings. It works with the
// feature switched off too: the frontend needs decimals of assets to show asset accounts.
func (a *AssetsApi) AssetListHandler(c *core.WebContext) (any, *errs.Error) {
	return a.getAssetList(c)
}

func (a *AssetsApi) getAssetList(c *core.WebContext) (*models.AssetListResponse, *errs.Error) {
	allAssets, err := a.assets.GetAllAssets(c)

	if err != nil {
		log.Errorf(c, "[assets.getAssetList] failed to get assets, because %s", err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	symbols := make([]string, len(allAssets))

	for i, asset := range allAssets {
		symbols[i] = asset.Symbol
	}

	used, err := a.assets.GetUsedSymbols(c, symbols)

	if err != nil {
		log.Errorf(c, "[assets.getAssetList] failed to get used assets, because %s", err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	assetSettings, err := a.assets.GetSettings(c)

	if err != nil {
		log.Errorf(c, "[assets.getAssetList] failed to get asset settings, because %s", err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	response := &models.AssetListResponse{
		Assets:   make([]*models.AssetInfoResponse, len(allAssets)),
		Settings: a.toSettingsResponse(assetSettings),
	}

	for i, asset := range allAssets {
		response.Assets[i] = asset.ToAssetInfoResponse(used[asset.Symbol])
	}

	return response, nil
}

// AssetSearchHandler finds assets by name or symbol at the price provider
func (a *AssetsApi) AssetSearchHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	var req models.AssetSearchRequest

	if err := c.ShouldBindQuery(&req); err != nil {
		log.Warnf(c, "[assets.AssetSearchHandler] parse request failed, because %s", err.Error())
		return nil, errs.NewIncompleteOrIncorrectSubmissionError(err)
	}

	results, err := a.assets.SearchAssets(c, req.Type, req.Query)

	if err != nil {
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	return results, nil
}

// AssetCreateHandler adds an asset
func (a *AssetsApi) AssetCreateHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	var req models.AssetCreateRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		log.Warnf(c, "[assets.AssetCreateHandler] parse request failed, because %s", err.Error())
		return nil, errs.NewIncompleteOrIncorrectSubmissionError(err)
	}

	asset, err := a.assets.CreateAsset(c, &req)

	if err != nil {
		log.Warnf(c, "[assets.AssetCreateHandler] failed to create asset \"%s\" for user \"uid:%d\", because %s", req.Symbol, c.GetCurrentUid(), err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	log.Infof(c, "[assets.AssetCreateHandler] user \"uid:%d\" has created asset \"%s\"", c.GetCurrentUid(), asset.Symbol)

	return asset.ToAssetInfoResponse(false), nil
}

// AssetModifyHandler changes provider id, name or decimals of an asset
func (a *AssetsApi) AssetModifyHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	var req models.AssetModifyRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		log.Warnf(c, "[assets.AssetModifyHandler] parse request failed, because %s", err.Error())
		return nil, errs.NewIncompleteOrIncorrectSubmissionError(err)
	}

	asset, err := a.assets.ModifyAsset(c, &req)

	if err != nil {
		log.Warnf(c, "[assets.AssetModifyHandler] failed to modify asset \"%s\" for user \"uid:%d\", because %s", req.Symbol, c.GetCurrentUid(), err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	used, err := a.assets.GetUsedSymbols(c, []string{asset.Symbol})

	if err != nil {
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	log.Infof(c, "[assets.AssetModifyHandler] user \"uid:%d\" has modified asset \"%s\"", c.GetCurrentUid(), asset.Symbol)

	return asset.ToAssetInfoResponse(used[asset.Symbol]), nil
}

// AssetDeleteHandler deletes an asset no account uses
func (a *AssetsApi) AssetDeleteHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	var req models.AssetDeleteRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		log.Warnf(c, "[assets.AssetDeleteHandler] parse request failed, because %s", err.Error())
		return nil, errs.NewIncompleteOrIncorrectSubmissionError(err)
	}

	if err := a.assets.DeleteAsset(c, req.Symbol); err != nil {
		log.Warnf(c, "[assets.AssetDeleteHandler] failed to delete asset \"%s\" for user \"uid:%d\", because %s", req.Symbol, c.GetCurrentUid(), err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	log.Infof(c, "[assets.AssetDeleteHandler] user \"uid:%d\" has deleted asset \"%s\"", c.GetCurrentUid(), req.Symbol)

	return true, nil
}

// AssetSettingsUpdateHandler saves the price refresh interval
func (a *AssetsApi) AssetSettingsUpdateHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	var req models.AssetSettingsUpdateRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		log.Warnf(c, "[assets.AssetSettingsUpdateHandler] parse request failed, because %s", err.Error())
		return nil, errs.NewIncompleteOrIncorrectSubmissionError(err)
	}

	assetSettings, err := a.assets.UpdateRefreshInterval(c, req.RefreshIntervalMinutes)

	if err != nil {
		log.Warnf(c, "[assets.AssetSettingsUpdateHandler] failed to update asset settings for user \"uid:%d\", because %s", c.GetCurrentUid(), err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	return a.toSettingsResponse(assetSettings), nil
}

// AssetPricesRefreshHandler refreshes prices now and returns the asset list
func (a *AssetsApi) AssetPricesRefreshHandler(c *core.WebContext) (any, *errs.Error) {
	if err := a.checkEnabled(); err != nil {
		return nil, err
	}

	if _, err := a.assets.RefreshPrices(c, true); err != nil {
		log.Errorf(c, "[assets.AssetPricesRefreshHandler] failed to refresh asset prices, because %s", err.Error())
		return nil, errs.Or(err, errs.ErrOperationFailed)
	}

	return a.getAssetList(c)
}

func (a *AssetsApi) toSettingsResponse(assetSettings *models.AssetSettings) *models.AssetSettingsResponse {
	return &models.AssetSettingsResponse{
		RefreshIntervalMinutes: assetSettings.RefreshIntervalMinutes,
		LastRefreshTime:        assetSettings.LastRefreshUnixTime,
		StockPricesConfigured:  a.assets.StockPricesConfigured(),
	}
}
