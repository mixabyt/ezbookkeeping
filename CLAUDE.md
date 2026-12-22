# CLAUDE.md

Fork of ezBookkeeping with built-in bank sync (Monobank webhook → transactions), ported from the
standalone ezbk-tool. Read `BANK_SYNC.md` first: it has the design, invariants and the code map.
Assets (crypto/stocks as account currencies) and the display currency switch: `ASSETS.md`.
MCP server for Claude (statistics and net worth tools, read-only mode): `MCP.md`.

- The user communicates in Ukrainian. Upstream code, comments and English locale stay in English.
- Keep fork code in new `bank_sync` / `banksync` files; touch upstream files only with small hooks
  (listed in `BANK_SYNC.md`), so rebasing on new upstream tags stays easy.
- Base is tag `v2.0.1` (the version running in production). Do not merge upstream master: its schema may differ.
- Production database is PostgreSQL. Before any change that touches it, back it up
  (`pg_dump -Fc`) and verify the dump restores.
- **Never run `docker build` or the frontend checks (vue-tsc, eslint, vite) on the home server**: they exhaust its 8 GB
  of RAM and hang every service on it. Push a tag `<version>-bs<N>`: `.github/workflows/fork-image.yml` builds the image
  and attaches it to the GitHub release, on the server only `docker load` it. The npm command below is for other machines.
- Node is not installed on the host: run npm inside `node:26.8.1-alpine3.24` with the repo mounted.

```sh
go vet ./... && go test ./...
docker run --rm --user "$(id -u):$(id -g)" -e HOME=/tmp -v "$PWD":/app -w /app node:26.8.1-alpine3.24 sh -c 'npx vue-tsc --noEmit && npx eslint . && npx vitest run'
```
