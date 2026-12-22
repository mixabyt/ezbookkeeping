package mcp

import (
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/errs"
	"github.com/mayswind/ezbookkeeping/pkg/log"
	"github.com/mayswind/ezbookkeeping/pkg/models"
	"github.com/mayswind/ezbookkeeping/pkg/services"
	"github.com/mayswind/ezbookkeeping/pkg/settings"
	"github.com/mayswind/ezbookkeeping/pkg/utils"
)

const (
	statisticsDateFormat   = "2006-01-02"
	statisticsDefaultLimit = 200
	statisticsMaxLimit     = 500

	// the widest offsets of local time from UTC, a day of a transaction is a day in its own timezone
	statisticsMaxAheadOfUTC  = 14 * time.Hour
	statisticsMaxBehindOfUTC = 12 * time.Hour
)

const (
	statisticsGroupByDay             = "day"
	statisticsGroupByWeek            = "week"
	statisticsGroupByMonth           = "month"
	statisticsGroupByYear            = "year"
	statisticsGroupByPrimaryCategory = "primary_category"
	statisticsGroupByCategory        = "category"
	statisticsGroupByAccount         = "account"
	statisticsGroupByDescription     = "description"
)

// MCPQueryStatisticsRequest represents all parameters of the query statistics request
type MCPQueryStatisticsRequest struct {
	StartDate    string `json:"start_date" jsonschema:"format=date" jsonschema_description:"First day of the period, inclusive (e.g. 2026-01-01)"`
	EndDate      string `json:"end_date" jsonschema:"format=date" jsonschema_description:"Last day of the period, inclusive (e.g. 2026-01-31)"`
	GroupBy      string `json:"group_by,omitempty" jsonschema_description:"Comma-separated list of dimensions to group by (optional, leave empty for totals only). At most one of: day, week, month, year. At most one of: primary_category, category (category also returns its primary category). Also: account, description (the merchant for transactions synchronized from the bank). Example: month,primary_category"`
	Type         string `json:"type,omitempty" jsonschema:"enum=income,enum=expense" jsonschema_description:"Count only income or only expense (optional)"`
	CategoryName string `json:"category_name,omitempty" jsonschema_description:"Exact primary or secondary category name to filter by (optional)"`
	AccountName  string `json:"account_name,omitempty" jsonschema_description:"Exact account name to filter by (optional)"`
	Keyword      string `json:"keyword,omitempty" jsonschema_description:"Text to search in transaction description, case-insensitive (optional)"`
	Limit        int32  `json:"limit,omitempty" jsonschema:"default=200" jsonschema_description:"Maximum number of groups to return (default: 200, maximum: 500). Totals always cover all groups"`
}

// MCPQueryStatisticsResponse represents the response structure for querying statistics
type MCPQueryStatisticsResponse struct {
	Currency                string                      `json:"currency" jsonschema_description:"Currency of all converted amounts, the default currency of the user"`
	StartDate               string                      `json:"start_date" jsonschema_description:"First day of the period"`
	EndDate                 string                      `json:"end_date" jsonschema_description:"Last day of the period"`
	Income                  string                      `json:"income" jsonschema_description:"Total income"`
	Expense                 string                      `json:"expense" jsonschema_description:"Total expense"`
	Net                     string                      `json:"net" jsonschema_description:"Total income minus total expense"`
	Count                   int                         `json:"count" jsonschema_description:"Number of income and expense transactions"`
	Groups                  []*MCPStatisticsGroup       `json:"groups" jsonschema_description:"Groups ordered by period, then by expense and income from the largest"`
	OmittedGroups           int                         `json:"omitted_groups,omitempty" jsonschema_description:"Number of groups left out because of the limit"`
	Unconverted             []*MCPStatisticsUnconverted `json:"unconverted,omitempty" jsonschema_description:"Amounts which are NOT included in any income or expense above, because the exchange rate is unknown"`
	ExchangeRatesUpdated    string                      `json:"exchange_rates_updated,omitempty" jsonschema_description:"Update time of the exchange rates in RFC 3339 format"`
	PendingBankTransactions int64                       `json:"pending_bank_transactions,omitempty" jsonschema_description:"Number of bank transactions of any date waiting for the user, they are NOT included in the statistics"`
	Notes                   []string                    `json:"notes" jsonschema_description:"What to keep in mind when interpreting the amounts"`
}

// MCPStatisticsGroup defines the structure of one group of the statistics
type MCPStatisticsGroup struct {
	Period          string                         `json:"period,omitempty" jsonschema_description:"Day or first day of the week (2026-01-31), month (2026-01) or year (2026)"`
	PrimaryCategory string                         `json:"primary_category,omitempty" jsonschema_description:"Primary category name"`
	Category        string                         `json:"category,omitempty" jsonschema_description:"Secondary category name"`
	Account         string                         `json:"account,omitempty" jsonschema_description:"Account name"`
	Description     string                         `json:"description,omitempty" jsonschema_description:"Transaction description"`
	Income          string                         `json:"income" jsonschema_description:"Income of the group"`
	Expense         string                         `json:"expense" jsonschema_description:"Expense of the group"`
	Count           int                            `json:"count" jsonschema_description:"Number of transactions in the group"`
	OriginalAmounts []*MCPStatisticsOriginalAmount `json:"original_amounts,omitempty" jsonschema_description:"Amounts before conversion, only for groups with other currencies than the default one"`
}

// MCPStatisticsOriginalAmount defines the structure of amounts in the original currency
type MCPStatisticsOriginalAmount struct {
	Currency string `json:"currency" jsonschema_description:"Currency code"`
	Income   string `json:"income" jsonschema_description:"Income in this currency"`
	Expense  string `json:"expense" jsonschema_description:"Expense in this currency"`
}

// MCPStatisticsUnconverted defines the structure of amounts without a known exchange rate
type MCPStatisticsUnconverted struct {
	Currency string `json:"currency" jsonschema_description:"Currency code"`
	Income   string `json:"income" jsonschema_description:"Income in this currency"`
	Expense  string `json:"expense" jsonschema_description:"Expense in this currency"`
	Count    int    `json:"count" jsonschema_description:"Number of transactions"`
}

type mcpQueryStatisticsToolHandler struct{}

var MCPQueryStatisticsToolHandler = &mcpQueryStatisticsToolHandler{}

// Name returns the name of the MCP tool
func (h *mcpQueryStatisticsToolHandler) Name() string {
	return "query_statistics"
}

// Description returns the description of the MCP tool
func (h *mcpQueryStatisticsToolHandler) Description() string {
	return "Get exact income and expense totals for a period, optionally grouped by day, week, month or year, category, account or description. " +
		"Use it for any question about how much was spent or earned, on what, how it changes over time and what the largest expenses are. " +
		"All amounts are converted to the default currency of the user. Transfers between own accounts and balance corrections are not counted."
}

// InputType returns the input type for the MCP tool request
func (h *mcpQueryStatisticsToolHandler) InputType() reflect.Type {
	return reflect.TypeOf(&MCPQueryStatisticsRequest{})
}

// OutputType returns the output type for the MCP tool response
func (h *mcpQueryStatisticsToolHandler) OutputType() reflect.Type {
	return reflect.TypeOf(&MCPQueryStatisticsResponse{})
}

// Handle processes the MCP call tool request and returns the response
func (h *mcpQueryStatisticsToolHandler) Handle(c *core.WebContext, callToolReq *MCPCallToolRequest, user *models.User, currentConfig *settings.Config, mcpServices MCPAvailableServices) (any, []*MCPTextContent, error) {
	var request MCPQueryStatisticsRequest

	if callToolReq.Arguments == nil {
		return nil, nil, errs.ErrIncompleteOrIncorrectSubmission
	}

	if err := json.Unmarshal(callToolReq.Arguments, &request); err != nil {
		return nil, nil, toolInputError("arguments are invalid: " + err.Error())
	}

	query, err := h.parseRequest(&request, user)

	if err != nil {
		return nil, nil, err
	}

	uid := user.Uid
	allAccounts, err := mcpServices.GetAccountService().GetAllAccountsByUid(c, uid)

	if err != nil {
		log.Errorf(c, "[query_statistics_tool_handler.Handle] failed to get accounts for user \"uid:%d\", because %s", uid, err.Error())
		return nil, nil, err
	}

	allCategories, err := mcpServices.GetTransactionCategoryService().GetAllCategoriesByUid(c, uid, 0, -1)

	if err != nil {
		log.Errorf(c, "[query_statistics_tool_handler.Handle] failed to get categories for user \"uid:%d\", because %s", uid, err.Error())
		return nil, nil, err
	}

	var accountIds, categoryIds []int64

	if request.AccountName != "" {
		accountIds = mcpServices.GetAccountService().GetAccountOrSubAccountIdsByAccountName(allAccounts, request.AccountName)

		if len(accountIds) < 1 {
			return nil, nil, toolInputError(fmt.Sprintf("account \"%s\" is not found, get exact names with query_all_accounts", request.AccountName))
		}
	}

	if request.CategoryName != "" {
		categoryIds = mcpServices.GetTransactionCategoryService().GetCategoryOrSubCategoryIdsByCategoryName(allCategories, request.CategoryName)

		if len(categoryIds) < 1 {
			return nil, nil, toolInputError(fmt.Sprintf("category \"%s\" is not found, get exact names with query_all_transaction_categories", request.CategoryName))
		}
	}

	minTransactionTime := utils.GetMinTransactionTimeFromUnixTime(query.startDate.Add(-statisticsMaxAheadOfUTC).Unix())
	maxTransactionTime := utils.GetMaxTransactionTimeFromUnixTime(query.endDate.AddDate(0, 0, 1).Add(statisticsMaxBehindOfUTC).Unix())
	transactions, err := mcpServices.GetTransactionService().GetAllSpecifiedTransactions(c, uid, maxTransactionTime, minTransactionTime, query.transactionType, categoryIds, accountIds, nil, false, "", request.Keyword, core.MATCH_MODE_IGNORE_CASE, false, pageCountForLoadTransactions, true)

	if err != nil {
		log.Errorf(c, "[query_statistics_tool_handler.Handle] failed to get transactions for user \"uid:%d\", because %s", uid, err.Error())
		return nil, nil, err
	}

	converter, err := newAmountConverter(c, uid, user.DefaultCurrency, currentConfig)

	if err != nil {
		log.Errorf(c, "[query_statistics_tool_handler.Handle] failed to get assets, because %s", err.Error())
		return nil, nil, err
	}

	response := query.aggregate(transactions, converter, mcpServices.GetAccountService().GetAccountMapByList(allAccounts), mcpServices.GetTransactionCategoryService().GetCategoryMapByList(allCategories))

	if currentConfig.BankSync.Enabled {
		pending, err := services.BankSync.GetPendingCount(c, uid)

		if err != nil {
			log.Warnf(c, "[query_statistics_tool_handler.Handle] failed to get pending bank transactions for user \"uid:%d\", because %s", uid, err.Error())
			response.Notes = append(response.Notes, "The number of bank transactions waiting for the user is unknown.")
		} else {
			response.PendingBankTransactions = pending.WaitingMapping + pending.NeedsReview + pending.Failed
		}
	}

	content, err := json.Marshal(response)

	if err != nil {
		return nil, nil, err
	}

	return response, []*MCPTextContent{
		NewMCPTextContent(string(content)),
	}, nil
}

// statisticsQuery is a validated request
type statisticsQuery struct {
	startDate       time.Time
	endDate         time.Time
	transactionType models.TransactionType
	periodUnit      string
	categoryLevel   string
	byAccount       bool
	byDescription   bool
	firstDayOfWeek  time.Weekday
	limit           int
}

func (h *mcpQueryStatisticsToolHandler) parseRequest(request *MCPQueryStatisticsRequest, user *models.User) (*statisticsQuery, error) {
	query := &statisticsQuery{limit: statisticsDefaultLimit}
	var err error

	if query.startDate, err = time.Parse(statisticsDateFormat, request.StartDate); err != nil {
		return nil, toolInputError("start_date must be a date like 2026-01-31")
	}

	if query.endDate, err = time.Parse(statisticsDateFormat, request.EndDate); err != nil {
		return nil, toolInputError("end_date must be a date like 2026-01-31")
	}

	if query.endDate.Before(query.startDate) {
		return nil, toolInputError("end_date must not be before start_date")
	}

	switch request.Type {
	case "":
	case transactionTypeIncome:
		query.transactionType = models.TRANSACTION_TYPE_INCOME
	case transactionTypeExpense:
		query.transactionType = models.TRANSACTION_TYPE_EXPENSE
	default:
		return nil, toolInputError("type must be income or expense")
	}

	for _, dimension := range strings.Split(request.GroupBy, ",") {
		dimension = strings.TrimSpace(dimension)

		switch dimension {
		case "":
		case statisticsGroupByDay, statisticsGroupByWeek, statisticsGroupByMonth, statisticsGroupByYear:
			if query.periodUnit != "" && query.periodUnit != dimension {
				return nil, toolInputError("group_by accepts only one of day, week, month, year")
			}

			query.periodUnit = dimension
		case statisticsGroupByPrimaryCategory, statisticsGroupByCategory:
			if query.categoryLevel != statisticsGroupByCategory { // the secondary category includes the primary one
				query.categoryLevel = dimension
			}
		case statisticsGroupByAccount:
			query.byAccount = true
		case statisticsGroupByDescription:
			query.byDescription = true
		default:
			return nil, toolInputError(fmt.Sprintf("unknown group_by \"%s\", use day, week, month, year, primary_category, category, account, description", dimension))
		}
	}

	if user.FirstDayOfWeek <= core.WEEKDAY_SATURDAY {
		query.firstDayOfWeek = time.Weekday(user.FirstDayOfWeek)
	}

	if request.Limit > statisticsMaxLimit {
		query.limit = statisticsMaxLimit
	} else if request.Limit > 0 {
		query.limit = int(request.Limit)
	}

	return query, nil
}

// statisticsAmounts are stored amounts of one currency
type statisticsAmounts struct {
	income  *big.Int
	expense *big.Int
	count   int
}

// statisticsBucket collects amounts by currency, conversion and rounding happen once at the end
type statisticsBucket struct {
	info       *MCPStatisticsGroup
	currencies map[string]*statisticsAmounts
}

func newStatisticsBucket(info *MCPStatisticsGroup) *statisticsBucket {
	return &statisticsBucket{info: info, currencies: make(map[string]*statisticsAmounts)}
}

func (b *statisticsBucket) add(transaction *models.Transaction, currency string) {
	amounts, exists := b.currencies[currency]

	if !exists {
		amounts = &statisticsAmounts{income: big.NewInt(0), expense: big.NewInt(0)}
		b.currencies[currency] = amounts
	}

	if transaction.Type == models.TRANSACTION_DB_TYPE_INCOME {
		amounts.income.Add(amounts.income, big.NewInt(transaction.Amount))
	} else {
		amounts.expense.Add(amounts.expense, big.NewInt(transaction.Amount))
	}

	amounts.count++
}

func (b *statisticsBucket) sortedCurrencies() []string {
	currencies := make([]string, 0, len(b.currencies))

	for currency := range b.currencies {
		currencies = append(currencies, currency)
	}

	sort.Strings(currencies)

	return currencies
}

// convert returns converted income and expense, the number of transactions and the currencies without a rate
func (b *statisticsBucket) convert(converter *amountConverter) (*big.Rat, *big.Rat, int, []string) {
	income, expense := new(big.Rat), new(big.Rat)
	count := 0
	var unconverted []string

	for _, currency := range b.sortedCurrencies() {
		amounts := b.currencies[currency]
		count += amounts.count
		convertedIncome, incomeConverted := converter.convert(amounts.income, currency)
		convertedExpense, expenseConverted := converter.convert(amounts.expense, currency)

		if !incomeConverted || !expenseConverted {
			unconverted = append(unconverted, currency)
			continue
		}

		income.Add(income, convertedIncome)
		expense.Add(expense, convertedExpense)
	}

	return income, expense, count, unconverted
}

func (q *statisticsQuery) aggregate(transactions []*models.Transaction, converter *amountConverter, accountsMap map[int64]*models.Account, categoriesMap map[int64]*models.TransactionCategory) *MCPQueryStatisticsResponse {
	total := newStatisticsBucket(nil)
	buckets := make(map[statisticsGroupKey]*statisticsBucket)
	grouped := q.periodUnit != "" || q.categoryLevel != "" || q.byAccount || q.byDescription

	for _, transaction := range transactions {
		if transaction.Type != models.TRANSACTION_DB_TYPE_INCOME && transaction.Type != models.TRANSACTION_DB_TYPE_EXPENSE {
			continue
		}

		date := getTransactionLocalDate(transaction)

		if date.Before(q.startDate) || date.After(q.endDate) {
			continue
		}

		currency := getAccountCurrency(accountsMap, transaction.AccountId)
		total.add(transaction, currency)

		if !grouped {
			continue
		}

		key := statisticsGroupKey{period: q.getPeriod(date)}

		if q.categoryLevel != "" {
			if category, exists := categoriesMap[transaction.CategoryId]; exists {
				primaryCategory := category

				if parent, exists := categoriesMap[category.ParentCategoryId]; exists {
					primaryCategory = parent
				}

				key.primaryCategory = primaryCategory.Name

				if q.categoryLevel == statisticsGroupByCategory {
					key.category = category.Name
				}
			}
		}

		if q.byAccount {
			if account, exists := accountsMap[transaction.AccountId]; exists {
				key.account = account.Name
			}
		}

		if q.byDescription {
			key.description = strings.TrimSpace(transaction.Comment)
		}

		bucket, exists := buckets[key]

		if !exists {
			bucket = newStatisticsBucket(&MCPStatisticsGroup{
				Period:          key.period,
				PrimaryCategory: key.primaryCategory,
				Category:        key.category,
				Account:         key.account,
				Description:     key.description,
			})
			buckets[key] = bucket
		}

		bucket.add(transaction, currency)
	}

	income, expense, count, unconverted := total.convert(converter)
	response := &MCPQueryStatisticsResponse{
		Currency:  converter.currency,
		StartDate: q.startDate.Format(statisticsDateFormat),
		EndDate:   q.endDate.Format(statisticsDateFormat),
		Income:    formatRat(income),
		Expense:   formatRat(expense),
		Net:       formatRat(new(big.Rat).Sub(income, expense)),
		Count:     count,
		Groups:    make([]*MCPStatisticsGroup, 0, len(buckets)),
		Notes:     make([]string, 0),
	}

	for _, currency := range unconverted {
		amounts := total.currencies[currency]
		response.Unconverted = append(response.Unconverted, &MCPStatisticsUnconverted{
			Currency: currency,
			Income:   converter.formatBigInt(amounts.income, currency),
			Expense:  converter.formatBigInt(amounts.expense, currency),
			Count:    amounts.count,
		})
	}

	if _, onlyDefaultCurrency := total.currencies[converter.currency]; len(total.currencies) > 1 || (len(total.currencies) == 1 && !onlyDefaultCurrency) {
		response.Notes = append(response.Notes, "Other currencies are converted by the latest exchange rates, not by the rates on the transaction dates.")

		if converter.updateTime > 0 {
			response.ExchangeRatesUpdated = utils.FormatUnixTimeToLongDateTimeWithTimezoneRFC3339Format(converter.updateTime, time.UTC)
		}
	}

	response.Groups = sortStatisticsBuckets(buckets, converter)

	if len(response.Groups) > q.limit {
		response.OmittedGroups = len(response.Groups) - q.limit
		response.Groups = response.Groups[:q.limit]
	}

	return response
}

// statisticsGroupKey identifies a group by the values of its dimensions
type statisticsGroupKey struct {
	period          string
	primaryCategory string
	category        string
	account         string
	description     string
}

// sortStatisticsBuckets returns the groups by period, then by expense and income descending
func sortStatisticsBuckets(buckets map[statisticsGroupKey]*statisticsBucket, converter *amountConverter) []*MCPStatisticsGroup {
	type convertedBucket struct {
		info            *MCPStatisticsGroup
		income, expense *big.Rat
	}

	converted := make([]*convertedBucket, 0, len(buckets))

	for _, bucket := range buckets {
		income, expense, count, _ := bucket.convert(converter)
		bucket.info.Income = formatRat(income)
		bucket.info.Expense = formatRat(expense)
		bucket.info.Count = count

		if _, exists := bucket.currencies[converter.currency]; len(bucket.currencies) > 1 || !exists {
			for _, currency := range bucket.sortedCurrencies() {
				amounts := bucket.currencies[currency]
				bucket.info.OriginalAmounts = append(bucket.info.OriginalAmounts, &MCPStatisticsOriginalAmount{
					Currency: currency,
					Income:   converter.formatBigInt(amounts.income, currency),
					Expense:  converter.formatBigInt(amounts.expense, currency),
				})
			}
		}

		converted = append(converted, &convertedBucket{info: bucket.info, income: income, expense: expense})
	}

	sort.Slice(converted, func(i, j int) bool {
		a, b := converted[i], converted[j]

		if a.info.Period != b.info.Period {
			return a.info.Period < b.info.Period
		}

		if order := a.expense.Cmp(b.expense); order != 0 {
			return order > 0
		}

		if order := a.income.Cmp(b.income); order != 0 {
			return order > 0
		}

		return a.info.sortName() < b.info.sortName()
	})

	groups := make([]*MCPStatisticsGroup, len(converted))

	for i, bucket := range converted {
		groups[i] = bucket.info
	}

	return groups
}

func (g *MCPStatisticsGroup) sortName() string {
	return strings.Join([]string{g.PrimaryCategory, g.Category, g.Account, g.Description}, "\x00")
}

// getPeriod returns the name of the period containing the date
func (q *statisticsQuery) getPeriod(date time.Time) string {
	switch q.periodUnit {
	case statisticsGroupByDay:
		return date.Format(statisticsDateFormat)
	case statisticsGroupByWeek:
		daysFromWeekStart := (int(date.Weekday()) - int(q.firstDayOfWeek) + 7) % 7
		return date.AddDate(0, 0, -daysFromWeekStart).Format(statisticsDateFormat)
	case statisticsGroupByMonth:
		return date.Format("2006-01")
	case statisticsGroupByYear:
		return date.Format("2006")
	}

	return ""
}

// getTransactionLocalDate returns the day of the transaction in its own timezone as midnight UTC
func getTransactionLocalDate(transaction *models.Transaction) time.Time {
	unixTime := utils.GetUnixTimeFromTransactionTime(transaction.TransactionTime)
	local := time.Unix(unixTime, 0).UTC().Add(time.Duration(transaction.TimezoneUtcOffset) * time.Minute)

	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}
