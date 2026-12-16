# Blockchain Indexer

A Go service that indexes **Ethereum Mainnet** into **PostgreSQL** and serves it through a REST API, so you can ask *"what did this wallet do recently?"* without scanning the chain. A small version of the backend behind a block explorer like Etherscan.

**v0.1:** concurrent indexer + REST API + tests. Next: an AI agent and MCP server (v0.2), then Docker/Kubernetes, Redis, Kafka and metrics (v1.0). See the [roadmap](#roadmap).

## Highlights

- **Concurrent fetcher**: worker pool with a shared rate limiter (20 req/s), retries with exponential backoff and jitter, timeouts on every RPC call.
- **Safe storage**: each block and its transactions are saved in **one DB transaction**; batched inserts (`pgx.Batch`); idempotent (`ON CONFLICT DO NOTHING`).
- **Gap-free checkpoints**: progress only moves forward over a contiguous prefix of saved blocks, so a crash or restart never leaves holes.
- **Follows the chain**: stays **12 blocks behind the head** to avoid most reorgs; graceful shutdown on Ctrl+C.
- **REST API** (Gin): keyset (cursor) pagination, input validation, one JSON error format with request IDs, structured logs (`slog`), panic recovery, request timeouts, `/healthz` and `/readyz`.
- **Tested**: table-driven unit tests and `httptest` handler tests, all run with `-race`.

## Performance (measured)

| What | Before | After |
|---|---|---|
| Index 101 blocks | 22.8 s sequential | **4.4 s** worker pool + batched inserts |
| Wallet history query (address with ~24k txs, table ~1.15M rows) | 4,420 ms no index · 93 ms with `OR` | **0.93 ms** with `UNION ALL` of two ordered index scans |

Details and query plans: [NOTES.md](NOTES.md).

## How it works

```
Ethereum node (RPC)
        │  rate limit + retries
        ▼
 ┌──────────────┐  jobs  ┌──────────┐ results ┌───────┐   1 tx/block   ┌────────────┐
 │ range planner│ ─────▶ │ N workers│ ──────▶ │ saver │ ─────────────▶ │ PostgreSQL │
 └──────────────┘        └──────────┘         └───────┘  + checkpoint  └────────────┘
                                                                              ▲
                                       REST API (Gin): handler → service → repository
```

1. **Fetcher** asks the node for the head, plans a range up to `head − 12`, and sends block numbers to a jobs channel.
2. **Workers** download blocks in parallel (`go-ethereum`), recover each sender (`types.Sender`) and convert to the project's own model types.
3. A single **saver** writes each block with its transactions in one DB transaction and advances the checkpoint only when all earlier blocks are saved.
4. The **API** reads from PostgreSQL through a service layer; layers depend on small interfaces, which keeps them easy to test.

## API

Base URL: `http://localhost:8080` (set with `HTTP_ADDR`).

| Method | Path | Description |
|---|---|---|
| GET | `/healthz` | process is alive |
| GET | `/readyz` | database reachable (503 if not) |
| GET | `/v1/transactions/{hash}` | one transaction |
| GET | `/v1/blocks/latest` | newest indexed block |
| GET | `/v1/addresses/{addr}/transactions?limit=&cursor=` | wallet history, newest first |

**Wallet history** (`limit` default 20, max 100):

```bash
curl "localhost:8080/v1/addresses/0x6872b6630a3AFcD3117191a8403C2002e13Df7dE/transactions?limit=2"
```
```json
{
  "items": [
    {
      "hash": "0x8e6cfa0a771e46e2fd52442e8369bb8d8012fc796ea83084ea3219a0552a417d",
      "block_number": 26555792,
      "tx_index": 166,
      "from": "0x6872b6630a3AFcD3117191a8403C2002e13Df7dE",
      "to": "0xdAC17F958D2ee523a2206206994597C13D831ec7",
      "value_wei": "0",
      "gas": 1050000
    }
  ],
  "next_cursor": "MjY1NTU3OTE6NDMw"
}
```
Pass `next_cursor` back as `?cursor=` for the next page; it is `null` on the last page. `value_wei` is a string because values can exceed what JSON numbers hold safely; `to` is `null` for contract creation.

**Errors** always look like this:

```json
{ "error": { "code": "invalid_argument", "message": "invalid argument: hash must be 0x + 64 hex characters", "request_id": "835cf237f8d94c96" } }
```
`400` invalid input · `404` not found · `500` internal (details only in logs) · every response has an `X-Request-ID` header.

## Run locally

Requirements: Go 1.26+, Docker, [golang-migrate](https://github.com/golang-migrate/migrate), a free Ethereum RPC URL (e.g. Alchemy).

```bash
cp .env.example .env        # add your RPC_URL
make db-up                  # PostgreSQL in Docker
make migrate-up             # create tables
make run-fetcher            # index and follow the chain (Ctrl+C to stop)
make run-api                # in another terminal
make test                   # go test -race ./...
```

| Variable | Description | Default |
|---|---|---|
| `RPC_URL` | Ethereum Mainnet RPC endpoint | required |
| `DATABASE_URL` | PostgreSQL connection string | required |
| `FETCH_WORKERS` | concurrent fetch workers | 4 |
| `RPC_RPS` | max RPC requests per second | 20 |
| `HTTP_ADDR` | API listen address | `:8080` |

## Project layout

```
cmd/fetcher/        indexer entry point
cmd/api/            REST API entry point
internal/api/       HTTP handlers, middleware, JSON responses
internal/service/   validation, pagination cursor, business rules
internal/storage/   PostgreSQL repository (pgx)
internal/eth/       go-ethereum → model conversion
internal/model/     Block, Transaction and shared errors
internal/retry/     retries with exponential backoff
internal/config/    configuration from env
migrations/         SQL schema (golang-migrate)
deploy/             docker-compose for local Postgres
```

## Tests

```bash
go test -race ./...
go test -cover ./internal/...
```
Coverage: `api` 100% · `service` 97.5% · `eth` 91.7%. Storage and services are tested through interfaces with fakes, so tests need no database or network.

## Roadmap

**v0.1: indexer and API** ✅
- [x] Project skeleton, PostgreSQL in Docker, migrations
- [x] Config with validation, model types, block conversion
- [x] Blocks and transactions saved in one DB transaction (idempotent)
- [x] Concurrent fetcher: worker pool, batched inserts, rate limiting, retries, graceful shutdown
- [x] Gap-free checkpoints; follows the chain 12 blocks behind the head
- [x] REST API: health checks, transaction by hash, latest block, wallet history with keyset pagination
- [x] Middleware: validation, JSON errors, request IDs, slog, recovery, timeouts
- [x] Query optimization proven with EXPLAIN ANALYZE
- [x] Unit and handler tests with `-race`

**v0.2: AI agent**
- [ ] AI agent that answers questions about wallets using the API as tools
- [ ] MCP server exposing the same tools

**v1.0: production setup**
- [ ] Dockerfiles, Kubernetes, CI/CD (GitHub Actions / Jenkins)
- [ ] Redis cache, Kafka between fetcher and storage
- [ ] Prometheus metrics