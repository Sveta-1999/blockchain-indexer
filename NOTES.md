# Performance notes

Test: index Ethereum Mainnet blocks (~250 transactions per block) into local PostgreSQL.
Machine: MacBook Air, Alchemy free-tier RPC, Postgres 16 in Docker.

## 101 blocks

| Version | Time | Speed-up | What changed |
|---|---|---|---|
| Sequential (T8) | 22.8 s | 1× | fetch → convert → save, one block at a time |
| Worker pool, 4 workers | 11.8 s | ~2× | goroutines fetch blocks in parallel, one saver |
| Worker pool, 8 workers | 12.1 s | ~2× | no gain → bottleneck moved to the saver |
| + batched inserts, 4 workers | 4.4 s | ~5× | all transactions of a block sent in one `pgx.Batch` |

## 1,000 blocks

| Version | Time | Speed-up | Notes |
|---|---|---|---|
| Sequential (estimated from T8) | ~226 s | 1× | 22.8 s / 101 blocks × 1,000 |
| Batched inserts, 4 workers | 44.0 s | ~5× | |
| Batched inserts, 8 workers | failed | – | Alchemy returned 429 (rate limit) |

Note: the first batched measurements (3.0 s / 4.6 s / 39.0 s) were taken while `SaveBlock` was missing `tx.Commit`, so nothing was really saved. They were discarded and re-measured after the fix.

## What I learned
- Most of the sequential time was waiting for the network, so parallel fetching helped.
- After that, more workers didn't help: the single saver made ~300 DB round trips per block.
  Measure first, then fix the real bottleneck.
- `pgx.Batch` sends all inserts in one round trip; still one DB transaction per block, still idempotent (`ON CONFLICT DO NOTHING`).
- `go run -race` found no data races. It runs 5–10× slower, so it's for checking correctness, not timing.
- With 8 workers on 1,000 blocks Alchemy returned 429 (compute units per second exceeded) → needs rate limiting + retries (T12).
- When one block failed, the saver returned the error and `cancel()` stopped all goroutines cleanly; already-saved blocks stayed complete.
- Bug found by the gap check: after the T9 change `SaveBlock` had no `tx.Commit`, so the deferred `Rollback` silently undid every save while the logs said "saved". Lesson: verify in the DB, not in the logs.
- Checkpoint (T10): it moves only when all earlier blocks are saved, because workers finish out of order. Crash (Ctrl+C) + restart test showed 0 missing blocks over 2,000+ blocks.
- Two fetchers running at once could move the checkpoint backward → the upsert only updates when the new value is higher (monotonic checkpoint).
- Ctrl+C stops a program; Ctrl+Z only pauses it (it stays alive in the background: `fg` + Ctrl+C to stop it).

## Next ideas
- Graceful shutdown with `signal.NotifyContext` (T11).
- Rate limiting and retries with backoff for the RPC (T12), then re-test 8 workers.
- Try `CopyFrom` (Postgres COPY) instead of batched inserts and compare.