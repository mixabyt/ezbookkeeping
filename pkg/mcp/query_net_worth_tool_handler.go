package mcp

import (
	"encoding/json"
	"math/big"
	"reflect"
	"sort"
	"time"

	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/log"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/settings"
	"github.com/mayswind/ezbookkeeping/pkg/utils"
)

// MCPQueryNetWorthResponse represents the response structure for querying net worth
type MCPQueryNetWorthResponse struct {
	Currency             string                 `json:"currency" jsonschema_description:"Currency of all values, the default currency of the user"`
	TotalAssets          string                 `json:"total_assets" jsonschema_description:"Value of all asset accounts"`
	TotalLiabilities     string                 `json:"total_liabilities" jsonschema_description:"Amount owed on all liability accounts"`
	NetWorth             string                 `json:"net_worth" jsonschema_description:"Total assets minus total liabilities"`
	Accounts             []*MCPNetWorthAccount  `json:"accounts" jsonschema_description:"Accounts in the order of the user"`
	Currencies           []*MCPNetWorthCurrency `json:"currencies" jsonschema_description:"Net amounts by currency, including crypto currencies and stocks"`
	HiddenAccounts       int                    `json:"hidden_accounts,omitempty" jsonschema_description:"Number of accounts hidden by the user, they are NOT included"`
	ExchangeRatesUpdated string                 `json:"exchange_rates_updated,omitempty" jsonschema_description:"Update time of the exchange rates in RFC 3339 format"`
}

// MCPNetWorthAccount defines the structure of an account in net worth
type MCPNetWorthAccount struct {
	Name          string `json:"name" jsonschema_description:"Account name"`
	ParentAccount string `json:"parent_account,omitempty" jsonschema_description:"Name of the parent account for sub-accounts"`
	Category      string `json:"category" jsonschema_description:"Account category"`
	Type          string `json:"type" jsonschema:"enum=asset,enum=liability" jsonschema_description:"Account type (asset or liability)"`
	Currency      string `json:"currency" jsonschema_description:"Currency code, or code of the crypto currency or stock"`
	Amount        string `json:"amount" jsonschema_description:"Balance in the account currency, or quantity of the crypto currency or stock. For liability accounts it is the amount owed"`
	Value         string `json:"value,omitempty" jsonschema_description:"Amount in the default currency. Missing when the rate is unknown, then the account is NOT included in the totals"`
}

// MCPNetWorthCurrency defines the structure of net amount in one currency
type MCPNetWorthCurrency struct {
	Currency     string `json:"currency" jsonschema_description:"Currency code, or code of the crypto currency or stock"`
	Name         string `json:"name,omitempty" jsonschema_description:"Name of the crypto currency or stock"`
	Amount       string `json:"amount" jsonschema_description:"Assets minus liabilities in this currency"`
	Value        string `json:"value,omitempty" jsonschema_description:"Amount in the default currency. Missing when the rate is unknown, then it is NOT included in the totals"`
	PriceUSD     string `json:"price_usd,omitempty" jsonschema_description:"Price of one unit of the crypto currency or stock in USD"`
	PriceUpdated string `json:"price_updated,omitempty" jsonschema_description:"Update time of the price in RFC 3339 format"`
}

var accountCategoryNames = map[models.AccountCategory]string{
	models.ACCOUNT_CATEGORY_CASH:                   "cash",
	models.ACCOUNT_CATEGORY_CHECKING_ACCOUNT:       "checking",
	models.ACCOUNT_CATEGORY_CREDIT_CARD:            "credit_card",
	models.ACCOUNT_CATEGORY_VIRTUAL:                "virtual",
	models.ACCOUNT_CATEGORY_DEBT:                   "debt",
	models.ACCOUNT_CATEGORY_RECEIVABLES:            "receivables",
	models.ACCOUNT_CATEGORY_INVESTMENT:             "investment",
	models.ACCOUNT_CATEGORY_SAVINGS_ACCOUNT:        "savings",
	models.ACCOUNT_CATEGORY_CERTIFICATE_OF_DEPOSIT: "certificate_of_deposit",
}

type mcpQueryNetWorthToolHandler struct{}

var MCPQueryNetWorthToolHandler = &mcpQueryNetWorthToolHandler{}

// Name returns the name of the MCP tool
func (h *mcpQueryNetWorthToolHandler) Name() string {
	return "query_net_worth"
}

// Description returns the description of the MCP tool
func (h *mcpQueryNetWorthToolHandler) Description() string {
	return "Get current net worth of the user: total assets, debts and all account balances converted to the default currency, " +
		"including quantities and prices of crypto currencies and stocks. Use it for questions about how much money the user has, " +
		"where it is kept and whether something is affordable."
}

// InputType returns the input type for the MCP tool request
func (h *mcpQueryNetWorthToolHandler) InputType() reflect.Type {
	return nil
}

// OutputType returns the output type for the MCP tool response
func (h *mcpQueryNetWorthToolHandler) OutputType() reflect.Type {
	return reflect.TypeOf(&MCPQueryNetWorthResponse{})
}

// Handle processes the MCP call tool request and returns the response
func (h *mcpQueryNetWorthToolHandler) Handle(c *core.WebContext, callToolReq *MCPCallToolRequest, user *models.User, currentConfig *settings.Config, services MCPAvailableServices) (any, []*MCPTextContent, error) {
	accounts, err := services.GetAccountService().GetAllAccountsByUid(c, user.Uid)

	if err != nil {
		log.Errorf(c, "[query_net_worth_tool_handler.Handle] failed to get accounts for user \"uid:%d\", because %s", user.Uid, err.Error())
		return nil, nil, err
	}

	converter, err := newAmountConverter(c, user.Uid, user.DefaultCurrency, currentConfig)

	if err != nil {
		log.Errorf(c, "[query_net_worth_tool_handler.Handle] failed to get assets, because %s", err.Error())
		return nil, nil, err
	}

	response := h.createResponse(accounts, converter)
	content, err := json.Marshal(response)

	if err != nil {
		return nil, nil, err
	}

	return response, []*MCPTextContent{
		NewMCPTextContent(string(content)),
	}, nil
}

func (h *mcpQueryNetWorthToolHandler) createResponse(accounts []*models.Account, converter *amountConverter) *MCPQueryNetWorthResponse {
	response := &MCPQueryNetWorthResponse{
		Currency:   converter.currency,
		Accounts:   make([]*MCPNetWorthAccount, 0, len(accounts)),
		Currencies: make([]*MCPNetWorthCurrency, 0),
	}

	accountsMap := make(map[int64]*models.Account, len(accounts))

	for _, account := range accounts {
		accountsMap[account.AccountId] = account
	}

	totalAssets, totalLiabilities := new(big.Rat), new(big.Rat)
	currencyAmounts := make(map[string]*big.Int)

	for _, account := range accounts {
		if account.Type == models.ACCOUNT_TYPE_MULTI_SUB_ACCOUNTS && account.ParentAccountId == models.LevelOneAccountParentId {
			continue // its money is in the sub-accounts
		}

		parent := accountsMap[account.ParentAccountId]

		if account.Hidden || (parent != nil && parent.Hidden) {
			response.HiddenAccounts++
			continue
		}

		amount := big.NewInt(account.Balance)

		if _, exists := currencyAmounts[account.Currency]; !exists {
			currencyAmounts[account.Currency] = big.NewInt(0)
		}

		currencyAmounts[account.Currency].Add(currencyAmounts[account.Currency], amount)

		info := &MCPNetWorthAccount{
			Name:     account.Name,
			Category: accountCategoryNames[account.Category],
			Type:     "asset",
			Currency: account.Currency,
		}

		if parent != nil {
			info.ParentAccount = parent.Name
		}

		total := totalAssets

		if account.Category.IsLiability() {
			info.Type = "liability"
			total = totalLiabilities
			amount = new(big.Int).Neg(amount)
		}

		info.Amount = converter.formatBigInt(amount, account.Currency)

		if value, ok := converter.convert(amount, account.Currency); ok {
			info.Value = formatRat(value)
			total.Add(total, value)
		}

		response.Accounts = append(response.Accounts, info)
	}

	response.TotalAssets = formatRat(totalAssets)
	response.TotalLiabilities = formatRat(totalLiabilities)
	response.NetWorth = formatRat(new(big.Rat).Sub(totalAssets, totalLiabilities))

	for currency, amount := range currencyAmounts {
		info := &MCPNetWorthCurrency{
			Currency: currency,
			Amount:   converter.formatBigInt(amount, currency),
		}

		if value, ok := converter.convert(amount, currency); ok {
			info.Value = formatRat(value)
		}

		if asset, exists := converter.assets[currency]; exists {
			info.Name = asset.Name
			info.PriceUSD = asset.PriceUsd

			if asset.PriceUpdatedUnixTime > 0 {
				info.PriceUpdated = utils.FormatUnixTimeToLongDateTimeWithTimezoneRFC3339Format(asset.PriceUpdatedUnixTime, time.UTC)
			}
		}

		response.Currencies = append(response.Currencies, info)
	}

	sort.Slice(response.Currencies, func(i, j int) bool {
		return response.Currencies[i].Currency < response.Currencies[j].Currency
	})

	if converter.updateTime > 0 {
		response.ExchangeRatesUpdated = utils.FormatUnixTimeToLongDateTimeWithTimezoneRFC3339Format(converter.updateTime, time.UTC)
	}

	return response
}
