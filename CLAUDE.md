# CLAUDE.md

Fork of ezBookkeeping with built-in bank sync (Monobank webhook → transactions), ported from the
standalone ezbk-tool. Read `BANK_SYNC.md` first: it has the design, invariants and the code map.
Assets (crypto/stocks as account currencies) and the display currency switch: `ASSETS.md`.

- The user communicates in Ukrainian. Upstream code, comments and English locale stay in English.
- Keep fork code in new `bank_sync` / `banksync` files; touch upstream files only with small hooks
  (listed in `BANK_SYNC.md`), so rebasing on new upstream tags stays easy.
- Base is tag `v2.0.1` (the version running in production). Do not merge upstream master: its schema may differ.
- Production database is PostgreSQL. Before any change that touches it, back it up
  (`pg_dump -Fc`) and verify the dump restores.
- Node is not installed on the host: run npm inside `node:26.8.1-alpine3.24` with the repo mounted.

```sh
go vet ./... && go test ./...
docker run --rm --user "$(id -u):$(id -g)" -e HOME=/tmp -v "$PWD":/app -w /app node:26.8.1-alpine3.24 sh -c 'npx vue-tsc --noEmit && npx eslint . && npx vitest run'
docker build --build-arg BUILD_NODE_OPTIONS=--max-old-space-size=4096 -t ezbookkeeping-banksync:<tag> .
```
