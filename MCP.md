# MCP server (fork additions)

Upstream has a [Model Context Protocol](https://modelcontextprotocol.io) server at `/mcp`. The fork makes it
usable for financial analysis: Claude connects to it as a custom connector and answers questions about
spending, income and net worth. No LLM api key is involved (the `[llm_*]` sections are a different feature).

## Configuration

Section `[mcp]` in `conf/ezbookkeeping.ini`, or environment variables:

| Key | Env | Meaning |
|---|---|---|
| `enable_mcp` | `EBK_MCP_ENABLE_MCP` | upstream, enables `/mcp` and MCP tokens |
| `mcp_allowed_remote_ips` | `EBK_MCP_MCP_ALLOWED_REMOTE_IPS` | upstream, patterns with `*`, no CIDR |
| `read_only` | `EBK_MCP_READ_ONLY` | fork, only tools which never change data are registered |

Connecting Claude: create an **MCP token** in the user security settings, then add a custom connector with the url
`https://<domain>/mcp` and the request header `authorization: Bearer <token>`. The token works only for `/mcp`
and only for the data of its user. Connector requests come from the
[outbound addresses of Anthropic](https://platform.claude.com/docs/en/api/ip-addresses), not from the device.

## Tools added by the fork

- `query_statistics`: income and expense totals for a period, grouped by day / week / month / year, category,
  account, description. Transfers and balance corrections are not counted.
- `query_net_worth`: assets, debts and all balances in the default currency, quantities and prices of assets.

## Invariants

- **Read-only is an explicit list** (`readOnlyTools` in `tool_policy.go`). A tool missing there, e.g. a new upstream
  one, is unavailable in the read-only mode and is announced as destructive.
- **Nothing disappears silently**: amounts without an exchange rate go to `unconverted`, cut groups are counted in
  `omitted_groups`, hidden accounts and pending bank transactions are counted.
- A day is a day in the timezone of the transaction itself. Conversion uses the latest rates, like the statistics pages.
- Amounts are summed as integers by currency and converted as exact fractions, rounding happens once at the end.
- A failed tool call is a result with `isError`, not an http error, so the model can read the reason and retry.

## Code map

| Path | What |
|---|---|
| `pkg/mcp/query_statistics_tool_handler.go`, `pkg/mcp/query_net_worth_tool_handler.go` | tools |
| `pkg/mcp/amounts.go` | formatting with asset decimals, conversion |
| `pkg/mcp/tool_policy.go` | read-only list, annotations, tool errors |
| `pkg/settings/mcp.go` | `read_only` |
| `pkg/mcp/fork_tools_test.go` | tests (sqlite) |

Hooks in upstream files (marked `fork: mcp`): `pkg/settings/setting.go`, `conf/ezbookkeeping.ini`,
`pkg/mcp/mcp_container.go`, `pkg/mcp/model_context_protocol.go`, `pkg/api/model_context_protocols.go`,
`pkg/mcp/query_transactions_tool_handler.go` (asset amounts, a lost error), `pkg/mcp/query_all_accounts_balance_tool_handler.go`
(asset amounts), `pkg/mcp/query_latest_exchange_rates_tool_handler.go` (upstream describes the rate the wrong way round).

## Known limits

- `add_transaction` still reads amounts as hundredths, so it is wrong for accounts in an asset currency.
- No history of asset prices: net worth is only current.
