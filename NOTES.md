# Performance notes

Test: index Ethereum Mainnet blocks (~250 transactions per block) into local PostgreSQL.
Machine: MacBook Air, Alchemy free-tier RPC, Postgres 16 in Docker.

## 101 blocks

| Version | Time | Speed-up | What changed |
|---|---|---|---|
| Sequential (T8) | 22.8 s | 1× | fetch → convert → save, one block at a time |
| Worker pool, 4 workers | 11.8 s | ~2× | goroutines fetch blocks in parallel, one saver |
| Worker pool, 8 workers | 12.1 s | ~2× | no gain → bottleneck moved to the saver |
| + batched inserts, 4 workers | 4.6 s | ~5× | all transactions of a block sent in one `pgx.Batch` |
| + batched inserts, 8 workers | 3.0 s | ~7.5× | |

## 1,000 blocks

| Version | Time | Speed-up | Notes |
|---|---|---|---|
| Sequential (estimated from T8) | ~226 s | 1× | 22.8 s / 101 blocks × 1,000 |
| Batched inserts, 4 workers | 39.0 s | ~5.8× | |
| Batched inserts, 8 workers | failed | – | Alchemy returned 429 (rate limit) |

## What I learned
- Most of the sequential time was waiting for the network, so parallel fetching helped.
- After that, more workers didn't help: the single saver made ~300 DB round trips per block.
  Measure first, then fix the real bottleneck.
- `pgx.Batch` sends all inserts in one round trip; still one DB transaction per block, still idempotent (`ON CONFLICT DO NOTHING`).
- `go run -race` found no data races. It runs 5–10× slower, so it's for checking correctness, not timing.
- With 8 workers on 1,000 blocks Alchemy returned 429 (compute units per second exceeded) → needs rate limiting + retries (T12).
- When one block failed, the saver returned the error and `cancel()` stopped all goroutines cleanly; already-saved blocks stayed complete.

## Next ideas
- Checkpoints so a restart continues without gaps (T10).
- Rate limiting and retries with backoff for the RPC (T12), then re-test 8 workers.
- Try `CopyFrom` (Postgres COPY) instead of batched inserts and compare.