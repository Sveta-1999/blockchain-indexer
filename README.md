# Blockchain Indexer

A Go service that reads blocks from **Ethereum Mainnet**, stores blocks and transactions in **PostgreSQL**, and serves them through a REST API, so you can ask questions like *"what did this wallet do recently?"* without scanning the chain. It's a small version of the backend behind a block explorer like Etherscan.

> 🚧 **Status: work in progress.** The project is built step by step. See the [roadmap](#roadmap) for what works today and what comes next.

## How it works

```
Ethereum node (RPC)
        │
        ▼
   ┌─────────┐   convert    ┌────────────┐
   │ Fetcher │ ───────────▶ │ PostgreSQL │ ◀── REST API ◀── AI agent / MCP
   └─────────┘  (model)     └────────────┘      (planned)     (planned)
```

1. **Fetcher** connects to an Ethereum node with `go-ethereum`, downloads blocks and recovers each transaction's sender (`types.Sender`, EIP-155 signer for the chain ID).
2. Blocks are converted into the project's own **model** types (`internal/model`), so the rest of the code doesn't depend on go-ethereum.
3. Blocks and transactions are stored in **PostgreSQL** (schema managed with `golang-migrate`).

## Tech stack

Go · go-ethereum · PostgreSQL 16 · golang-migrate · Docker Compose · Make

## Project layout

```
cmd/fetcher/        entry point of the fetcher
internal/config/    loads and validates configuration from env
internal/eth/       converts go-ethereum types to the model
internal/model/     Block and Transaction types
internal/storage/   PostgreSQL repository
migrations/         SQL schema migrations (up/down)
deploy/             docker-compose for local Postgres
```

## Database schema

- `blocks`: number (PK), hash, parent hash, timestamp, transaction count
- `transactions`: hash (PK), block number (FK), index, from, to (NULL for contract creation), value in wei as `NUMERIC(78,0)`, gas
- `checkpoints`: indexing progress, so a restart continues where it stopped
- Indexes on `(from_addr, block_number DESC, tx_index DESC)` and the same for `to_addr`, for fast wallet history queries

## Run locally

Requirements: Go 1.26+, Docker, [golang-migrate](https://github.com/golang-migrate/migrate), a free Ethereum RPC URL (e.g. Alchemy).

```bash
cp .env.example .env        # add your RPC_URL
make db-up                  # start PostgreSQL in Docker
make migrate-up             # create tables
make run-fetcher            # fetch the latest block
```

Configuration (`.env`):

| Variable | Description |
|---|---|
| `RPC_URL` | Ethereum Mainnet RPC endpoint |
| `DATABASE_URL` | PostgreSQL connection string |
| `FETCH_WORKERS` | number of concurrent fetch workers (default 4) |

## Roadmap

**v0.1: indexer and API**
- [x] Project skeleton, PostgreSQL in Docker
- [x] Fetch the latest block and decode transactions (sender, receiver, value)
- [x] Config loading with validation
- [x] Database schema and migrations
- [x] Model types and block conversion
- [x] Save blocks and transactions in one DB transaction (idempotent)
- [x] Checkpoints: restart continues without gaps
- [x] Concurrent fetcher with a worker pool, checkpoints, graceful shutdown, rate limiting and retries
- [x] Rate limiting and retries with exponential backoff
- [x] Follow the chain (stays 12 blocks behind the head).
- [x] REST API skeleton (Gin, /healthz, /readyz)
- [ ] REST API: transaction by hash, latest block, wallet history with keyset pagination
- [ ] Unit and handler tests (`go test -race`)

**v0.2: AI agent**
- [ ] AI agent that answers questions about wallets using the API as tools
- [ ] MCP server exposing the same tools

**v1.0: production setup**
- [ ] Dockerfiles, Kubernetes manifests, CI/CD (GitHub Actions / Jenkins)
- [ ] Redis cache, Kafka between fetcher and storage
- [ ] Prometheus metrics
