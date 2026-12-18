package models

// Assets (fork): crypto currencies and stocks kept as account currencies. An account in an asset
// currency stores the quantity of the asset; its value in other currencies comes from the exchange
// rate built from the asset price, so a price change never creates a transaction.
//
// Ledger amounts of an asset account are integers in units of 10^-Decimals of the asset
// (fiat amounts are always in hundredths). The frontend scales them by Decimals.

// AssetType represents the kind of asset, which also selects the price provider
type AssetType string

// Asset types
const (
	ASSET_TYPE_CRYPTO AssetType = "crypto" // price from coingecko, provider id is the coingecko coin id
	ASSET_TYPE_STOCK  AssetType = "stock"  // price from finnhub, provider id is the ticker
)

// IsValid returns whether the asset type is known
func (t AssetType) IsValid() bool {
	return t == ASSET_TYPE_CRYPTO || t == ASSET_TYPE_STOCK
}

// Asset limits
const (
	AssetSymbolMaxLength            = 10
	AssetMinDecimals                = 2
	AssetMaxDecimals                = 8
	AssetSettingsId                 = int64(1)
	AssetDefaultRefreshIntervalMins = 15
	AssetMinRefreshIntervalMins     = 5
	AssetMaxRefreshIntervalMins     = 24 * 60
)

// Asset represents an asset usable as account currency. The catalogue is shared by all users of
// the instance: prices are public data and the currency code of an account is global.
type Asset struct {
	Symbol               string    `xorm:"PK VARCHAR(10) NOT NULL"`
	Type                 AssetType `xorm:"VARCHAR(10) NOT NULL"`
	ProviderId           string    `xorm:"VARCHAR(64) NOT NULL"`
	Name                 string    `xorm:"VARCHAR(64) NOT NULL"`
	Decimals             int       `xorm:"NOT NULL"`
	PriceUsd             string    `xorm:"VARCHAR(40) NOT NULL"`
	PriceUpdatedUnixTime int64     `xorm:"NOT NULL"`
	LastError            string    `xorm:"VARCHAR(255) NOT NULL"`
	CreatedUnixTime      int64
	UpdatedUnixTime      int64
}

// TableName returns the table name of asset
func (Asset) TableName() string {
	return "asset"
}

// AssetSettings represents the instance-wide asset settings (one row, id 1)
type AssetSettings struct {
	Id                     int64 `xorm:"PK NOT NULL"`
	RefreshIntervalMinutes int   `xorm:"NOT NULL"`
	LastRefreshUnixTime    int64 `xorm:"NOT NULL"`
	UpdatedUnixTime        int64
}

// TableName returns the table name of asset settings
func (AssetSettings) TableName() string {
	return "asset_settings"
}

// AssetCreateRequest represents all parameters of asset creation request
type AssetCreateRequest struct {
	Symbol     string    `json:"symbol" binding:"required,min=1,max=10"`
	Type       AssetType `json:"type" binding:"required"`
	ProviderId string    `json:"providerId" binding:"required,notBlank,max=64"`
	Name       string    `json:"name" binding:"max=64"`
	Decimals   int       `json:"decimals" binding:"min=2,max=8"`
}

// AssetModifyRequest represents all parameters of asset modification request
type AssetModifyRequest struct {
	Symbol     string `json:"symbol" binding:"required,min=1,max=10"`
	ProviderId string `json:"providerId" binding:"required,notBlank,max=64"`
	Name       string `json:"name" binding:"max=64"`
	Decimals   int    `json:"decimals" binding:"min=2,max=8"`
}

// AssetDeleteRequest represents all parameters of asset deletion request
type AssetDeleteRequest struct {
	Symbol string `json:"symbol" binding:"required,min=1,max=10"`
}

// AssetSettingsUpdateRequest represents all parameters of asset settings update request
type AssetSettingsUpdateRequest struct {
	RefreshIntervalMinutes int `json:"refreshIntervalMinutes" binding:"min=5,max=1440"`
}

// AssetSearchRequest represents all parameters of asset search request
type AssetSearchRequest struct {
	Type  AssetType `form:"type" binding:"required"`
	Query string    `form:"query" binding:"required,min=2,max=64"`
}

// AssetSearchResultItem represents an asset found by the price provider, ready to be added
type AssetSearchResultItem struct {
	Symbol     string    `json:"symbol"`
	Type       AssetType `json:"type"`
	ProviderId string    `json:"providerId"`
	Name       string    `json:"name"`
	Rank       int       `json:"rank,omitempty"`
	Kind       string    `json:"kind,omitempty"`
}

// AssetInfoResponse represents a view-object of asset
type AssetInfoResponse struct {
	Symbol           string    `json:"symbol"`
	Type             AssetType `json:"type"`
	ProviderId       string    `json:"providerId"`
	Name             string    `json:"name"`
	Decimals         int       `json:"decimals"`
	PriceUsd         string    `json:"priceUsd"`
	PriceUpdatedTime int64     `json:"priceUpdatedTime"`
	LastError        string    `json:"lastError"`
	InUse            bool      `json:"inUse"`
}

// AssetSettingsResponse represents a view-object of asset settings
type AssetSettingsResponse struct {
	RefreshIntervalMinutes int   `json:"refreshIntervalMinutes"`
	LastRefreshTime        int64 `json:"lastRefreshTime"`
	StockPricesConfigured  bool  `json:"stockPricesConfigured"`
}

// AssetListResponse represents a view-object of all assets and settings
type AssetListResponse struct {
	Assets   []*AssetInfoResponse   `json:"assets"`
	Settings *AssetSettingsResponse `json:"settings"`
}

// ToAssetInfoResponse returns a view-object according to database model
func (a *Asset) ToAssetInfoResponse(inUse bool) *AssetInfoResponse {
	return &AssetInfoResponse{
		Symbol:           a.Symbol,
		Type:             a.Type,
		ProviderId:       a.ProviderId,
		Name:             a.Name,
		Decimals:         a.Decimals,
		PriceUsd:         a.PriceUsd,
		PriceUpdatedTime: a.PriceUpdatedUnixTime,
		LastError:        a.LastError,
		InUse:            inUse,
	}
}
