# Bank sync (fork)

This fork of [ezBookkeeping](https://github.com/mayswind/ezbookkeeping) (branch `bank-sync`, based on tag `v2.0.1`)
has the former standalone **ezbk-tool** built in: Monobank sends a webhook for every card transaction,
the transaction waits as a *job* until its account and category are known, and then it is written as an
ordinary ezBookkeeping transaction of the job owner.

## Configuration

Section `[bank_sync]` in `conf/ezbookkeeping.ini`, or environment variables `EBK_BANK_SYNC_*`:

| Key | Env | Meaning |
|---|---|---|
| `enable` | `EBK_BANK_SYNC_ENABLE` | `true` enables pages, api, worker and the webhook |
| `mono_webhook_base_url` | `EBK_BANK_SYNC_MONO_WEBHOOK_BASE_URL` | public url without token, e.g. `https://wallet.example.com/mono-webhook`; needed to register the webhook from the ui |
| `mono_spool_url` | `EBK_BANK_SYNC_MONO_SPOOL_URL` | queue of webhooks saved by the reverse proxy while the server was down (optional) |
| `legacy_webhook_uid` | `EBK_BANK_SYNC_LEGACY_WEBHOOK_UID` | user owning the old path `/mono-webhook` without token (optional) |
| `timezone` | `EBK_BANK_SYNC_TIMEZONE` | timezone of created transactions, default `Europe/Kyiv` |

Tables `bank_sync_*` are created by the usual `auto_update_database` (xorm `Sync2` only adds tables and columns).

## How it works

- **Webhook** `GET|POST /mono-webhook/:token` (not under `/api`, no JWT). The random token in the path says
  whose transaction it is: Monobank signs webhooks of all clients with one key. The ECDSA secp256k1
  signature (`X-Sign`, `X-Key-Id`) is checked over the raw body before parsing. A known user always gets
  `200`, so Monobank never retries or disables the webhook; unknown token `404`, forged signature `403`.
- **Jobs** (`bank_sync_job`): `UNIQUE(uid, source, tx_id)` makes repeated webhooks and spool replays no-ops.
  Statuses: `pending → done | failed | waiting_mapping | needs_review`, `needs_review|waiting_mapping|failed → skipped`.
  *Deleting is a status, never a `DELETE`*, so the unique key keeps ignoring the same transaction.
- **Worker** (one goroutine, `services.BankSync.RunWorker`): drains `pending`, then walks `waiting_mapping` and
  `needs_review` with an id cursor; wakes on every change made in the ui and every 15 minutes.
- **Mapping**: account from `bank_sync_account_mapping` (no default account on purpose). Category: a category
  confirmed by the user always wins; otherwise by mode — `mcc` (mcc range rule, lowest priority wins),
  `merchant` (exact trimmed description + mcc + direction, then mcc rule), `manual` (every job waits for
  confirmation, a category is suggested from rules or from the last time). No default category either.
- **Exactly once**: the ledger transaction is created and the job is marked `done` in one database
  transaction, guarded by the job status read before. A job confirmed/skipped meanwhile rolls everything back.
- **Isolation**: every query reached from the ui filters by `uid`, including updates by id.
- **Spool**: on startup the spool is drained once, then every 5 minutes. A file is deleted on success or when
  it can never succeed (forged signature, unknown token, broken json) and kept on any other error.

## Code map

All fork code is in new files; upstream files only get small hooks, which keeps rebasing simple.

| Path | What |
|---|---|
| `pkg/models/bank_sync.go` | tables, requests, responses |
| `pkg/services/bank_sync*.go` | settings, jobs, rules, processing + worker, import |
| `pkg/api/bank_sync*.go` | ui api and the webhook / spool handler |
| `pkg/banksync/monobank` | signature check, webhook parsing, webhook registration |
| `pkg/banksync/spool` | spool client and drain |
| `pkg/banksync/toolimport` | read-only reader of the ezbk-tool SQLite database |
| `pkg/errs/bank_sync.go` | errors, subcategory 90 |
| `pkg/settings/bank_sync.go` | `[bank_sync]` section |
| `cmd/bank_sync.go` | routes, worker start, `bank-sync` cli |
| `src/models/bank_sync.ts`, `src/stores/bankSync.ts`, `src/views/base/banksync` | frontend api, store, shared page logic |
| `src/views/desktop/banksync`, `src/views/mobile/banksync` | pages |

Hooks in upstream files: `cmd/webserver.go` (routes, `startBankSync`), `cmd/database.go` (tables),
`ezbookkeeping.go` (cli), `pkg/settings/setting.go` (config field + loader), `pkg/api/server_settings.go`
(`bs` flag), `src/lib/services.ts`, `src/lib/server_settings.ts`, `src/router/*.ts`,
`src/components/desktop/MainPageLayout.vue` (nav button), `src/views/mobile/SettingsPage.vue` (entry),
`src/views/desktop/HomePage.vue`, `src/views/mobile/HomePage.vue` (block shown while transactions wait),
`src/locales/en.json`, `src/locales/uk.json` (`bankSync.*`, `error.*`), `conf/ezbookkeeping.ini`, `.dockerignore`.

`BankSyncConfig` keeps the timezone as a name: `settings.Config` must stay gob-cloneable, otherwise the boot
log prints the config without masking secrets (`cmd/initializer.go getConfigWithoutSensitiveData`).

## Importing data of ezbk-tool

```sh
# who is who: tool users and the ezBookkeeping uid their API token belongs to (tokens are not printed)
ezbookkeeping bank-sync inspect --sqlite /path/ezBookKeepingTool
# dry run, then for real; repeating is safe (existing rows are kept)
ezbookkeeping bank-sync import --sqlite /path/ezBookKeepingTool --user-map 1:<uid>,3:<uid> --dry-run
ezbookkeeping bank-sync import --sqlite /path/ezBookKeepingTool --user-map 1:<uid>,3:<uid>
```

The webhook token of each user is taken over, so webhooks already registered in Monobank keep working.
Use a copy made with `sqlite3 <db> ".backup <file>"`, not `cp` (the tool uses WAL).

## Development

```sh
go test ./...                 # includes sqlite-backed tests of pkg/services and pkg/api
npm run lint && npm run test  # vue-tsc + eslint, vitest
docker build --build-arg BUILD_NODE_OPTIONS=--max-old-space-size=4096 -t ezbookkeeping-banksync .  # default 2 GB node heap runs out in lint
```

Rebasing on a new upstream version: `git fetch upstream --tags && git rebase <new tag>`; conflicts can only
appear in the hook files listed above and in `ASSETS.md` (assets and display currency).
