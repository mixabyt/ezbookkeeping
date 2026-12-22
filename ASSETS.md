# Assets (fork)

Crypto currencies and stocks used as **account currencies**. An account (usually a sub-account of an
account with sub-accounts, e.g. "Crypto" → BTC, ETH, BNB) in an asset currency stores the **quantity**.
Its value in other currencies comes from the exchange rate built from the asset price, so a price change
never creates a transaction and never touches income/expense statistics. Buying is a transfer from a
card to the asset sub-account (card amount on one side, quantity on the other).

The same fork also adds a **display currency** switch on the overview and account list (display only, per
device in localStorage).

## Configuration

Section `[assets]` in `conf/ezbookkeeping.ini`, or `EBK_ASSETS_*`:

| Key | Env | Meaning |
|---|---|---|
| `enable` | `EBK_ASSETS_ENABLE` | `true` enables the assets page, the price worker and asset exchange rates |
| `finnhub_api_key` | `EBK_ASSETS_FINNHUB_API_KEY` | stock prices (US tickers, free plan); empty disables stocks |
| `coingecko_api_key` | `EBK_ASSETS_COINGECKO_API_KEY` | optional demo key, crypto works without it |

Keys never reach the boot log (`json:"-"`; gob cloning of the config ignores json tags). Request timeout
and proxy are those of `[exchange_rates]`. The refresh interval (5 min – 24 h, default 15 min) is set on
the assets page and stored in `asset_settings`.

## Invariants

- **Prices only feed exchange rates.** Nothing in the asset code writes a transaction or a balance.
- **Stored amounts of an asset are integers in units of 10^-decimals** (fiat amounts are always hundredths).
  `decimals` (2–8) is per asset; it cannot change, and the asset cannot be deleted, while any not deleted
  account uses it. Backend limits stay the same: ±999 999 999 999 999 units = ±9.99 million BTC at 8 decimals.
- The catalogue (`asset`) is **shared by the instance**: prices are public data and a currency code is
  global. Symbols: `A–Z 0–9 . -`, up to 10 characters, never an ISO 4217 code.
- Rate of an asset = `rate(USD) / price_usd` (units per one base currency unit). No USD rate in the base
  data source, or no price yet: no rate, the account stays unconverted (shown with `+`), never wrong.
- A failed price request keeps the last price and stores the error on the asset.
- The default currency of a user and user custom exchange rates stay ISO-only (`validCurrency`); only
  account currencies accept assets (`validAccountCurrency`).

## Code map

| Path | What |
|---|---|
| `pkg/models/assets.go` | tables `asset`, `asset_settings`, requests, responses |
| `pkg/assets` | coingecko and finnhub price clients |
| `pkg/services/assets.go` | catalogue, settings, refresh, worker |
| `pkg/exchangerates/assets_data_provider.go` | wraps the configured data source, appends asset rates |
| `pkg/validators/asset_currency.go` | in-memory registry of asset codes, `validAccountCurrency` |
| `pkg/api/assets.go`, `cmd/assets.go` | api `/api/v1/assets/*`, tables, startup |
| `pkg/errs/assets.go`, `pkg/settings/assets.go` | errors (subcategory 91), `[assets]` |
| `src/lib/assets.ts` | registry of asset decimals (localStorage-backed), scale helpers, rate staleness |
| `src/lib/numeral_assets.ts` | parse/format of amounts with more than 2 decimals |
| `src/stores/assets.ts`, `src/models/assets.ts` | store (also keeps asset rates fresh), api types |
| `src/stores/displayCurrency.ts`, `src/components/{desktop,mobile}/DisplayCurrencySwitch.vue` | display currency |
| `src/views/base/assets`, `src/views/desktop/assets`, `src/views/mobile/assets` | pages |

Hooks in upstream files (each marked `fork: assets` or `fork: display currency`):

- backend: `pkg/models/account.go` (currency `VARCHAR(10)`, `validAccountCurrency`), `cmd/webserver.go`
  (validator, `startAssets`, routes), `cmd/database.go` (tables), `pkg/settings/setting.go`,
  `pkg/api/server_settings.go` (`as` flag). `account.currency` is widened by `cmd/assets.go widenAccountCurrencyColumn`
  (xorm `Sync2` does not widen an existing varchar on PostgreSQL).
- amounts: `src/core/numeral.ts` (`amountDecimals`), `src/lib/numeral.ts` (parse/format delegate),
  `src/locales/helpers.ts` (options, names, currency list, parse with currency), `src/lib/currency.ts`,
  `src/lib/evaluator.ts`, `src/components/base/CommonNumberInputBase.ts`, `src/components/desktop/AmountInput.vue`,
  `src/components/mobile/NumberPadSheet.vue`, `src/components/desktop/CurrencySelect.vue`,
  `src/views/mobile/accounts/EditPage.vue`, `src/views/desktop/accounts/list/dialogs/EditDialog.vue`,
  `src/views/mobile/transactions/EditPage.vue`, `src/views/base/transactions/TransactionEditPageBase.ts`,
  `src/stores/exchangeRates.ts` (scale in `getExchangedAmount`, cache staleness, store init).
- display currency: `src/stores/account.ts` (totals), `src/stores/overview.ts`, `src/views/base/overview/*WidgetBase.ts`,
  `src/views/base/accounts/AccountListPageBase.ts`, `src/views/desktop/overview/widgets/{NetAssetsTrend,TransactionCalendarHeatmap}Widget.vue`,
  `src/components/desktop/MonthlyIncomeAndExpenseChart.vue`, home and account list pages (switch button).
- navigation: `src/router/*.ts`, `src/components/desktop/MainPageLayout.vue`, `src/views/mobile/SettingsPage.vue`,
  `src/lib/services.ts`, `src/lib/server_settings.ts`, `src/locales/{en,uk}.json` (`assets.*`, `error.*`).

## UI details

- **Search when adding an asset**: `GET /api/v1/assets/search.json?type=crypto|stock&query=…` asks CoinGecko
  `/search` (coins) or Finnhub `/search?exchange=US` (stocks) on the server (the Finnhub key never leaves it),
  normalizes symbols like asset codes, drops ISO codes and caches answers for 10 minutes (200 entries).
  The pages search as you type (debounce 400 ms) and fill code, price id and name from the chosen result.
- **Display currency** offers only UAH, USD and EUR (plus the default currency of the user); an older choice
  outside the list falls back to the default currency.
- **Mobile account list**: sub-accounts are collapsed by default and expanded with the chevron next to the
  balance (`views/base/accounts/SubAccountCollapseBase.ts`, per device). "More" on an account with sub-accounts
  first asks which sub-account, then shows the usual actions for it.

## Known limits

- Server-side exports (CSV/XLSX), the MCP tool `add_transaction` and AI features read every amount as hundredths:
  asset amounts appear there in raw units (×10^(decimals−2)). The other MCP tools are right (`MCP.md`).
- The calculator on the exchange rates page parses with 2 decimals.
- Statistics pages convert with the same rates (correct), but keep the default currency; the display
  currency switch covers the overview and the account list.
