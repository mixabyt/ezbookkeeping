package errs

import "net/http"

// NormalSubcategoryAssets is the error subcategory of assets (fork-only, far from upstream values)
const NormalSubcategoryAssets = 91

// Error codes related to assets
var (
	ErrAssetsNotEnabled              = NewNormalError(NormalSubcategoryAssets, 0, http.StatusBadRequest, "assets are not enabled")
	ErrAssetSymbolInvalid            = NewNormalError(NormalSubcategoryAssets, 1, http.StatusBadRequest, "asset symbol is invalid")
	ErrAssetSymbolIsCurrency         = NewNormalError(NormalSubcategoryAssets, 2, http.StatusBadRequest, "asset symbol is already a currency code")
	ErrAssetAlreadyExists            = NewNormalError(NormalSubcategoryAssets, 3, http.StatusBadRequest, "asset already exists")
	ErrAssetNotFound                 = NewNormalError(NormalSubcategoryAssets, 4, http.StatusBadRequest, "asset not found")
	ErrAssetTypeInvalid              = NewNormalError(NormalSubcategoryAssets, 5, http.StatusBadRequest, "asset type is invalid")
	ErrAssetDecimalsInvalid          = NewNormalError(NormalSubcategoryAssets, 6, http.StatusBadRequest, "asset decimals are invalid")
	ErrAssetInUse                    = NewNormalError(NormalSubcategoryAssets, 7, http.StatusBadRequest, "asset is used by an account")
	ErrAssetRefreshIntervalInvalid   = NewNormalError(NormalSubcategoryAssets, 8, http.StatusBadRequest, "price refresh interval is invalid")
	ErrAssetStockPricesNotConfigured = NewNormalError(NormalSubcategoryAssets, 9, http.StatusBadRequest, "stock price provider key is not configured on server")
	ErrAssetSearchFailed             = NewNormalError(NormalSubcategoryAssets, 10, http.StatusBadGateway, "asset search is unavailable, try again in a minute")
)
