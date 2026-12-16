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
| Batched inserts, 8 workers + rate limit 20/s | 51.9 s | ~4.4× | no 429 (limiter), retries ready |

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
- Ctrl+C stops a program; Ctrl+Z only pauses it (it stays alive in the background: `fg` + Ctrl+C to stop it).
- Graceful shutdown (T11): `signal.NotifyContext` cancels the pipeline on Ctrl+C/SIGTERM; the saver uses `context.WithoutCancel` + a 5 s timeout to finish in-flight blocks. Stops in under 1 s, 0 gaps after restart. Every RPC call has its own timeout.
- Rate limiter (`golang.org/x/time/rate`) shared by all workers prevents 429; retry with exponential backoff + jitter handles the rest (T12). A little slower than unlimited, but reliable.
- First unit tests: `retry.Do` is tested with fake errors (`go test ./internal/retry -v`): retries then succeeds, and gives up after N attempts while keeping the original error (`errors.Is`).
- Follow the chain (T13): endless loop, stays 12 blocks behind the head (reorg safety), catches up in 1,000-block rounds without sleeping, then picks up each new block in ~0.3 s. Errors are logged and retried next round instead of crashing.

## Next ideas
- Follow the chain: keep running and stay ~12 blocks behind the newest block (T13).
- Make the checkpoint monotonic (`WHERE checkpoints.last_block < EXCLUDED.last_block`) so two fetchers can never move it backward.
- Retry only temporary errors (429, timeouts, 5xx), not permanent ones.
- Try `CopyFrom` (Postgres COPY) instead of batched inserts and compare.
## Address history query (T18)

Address with ~24k transactions, table ~1.15M rows, LIMIT 21. Warm cache numbers.

| Version | Plan | Time |
|---|---|---|
| No indexes | Parallel Seq Scan | 4,420 ms |
| Indexes + OR | BitmapOr → 24,321 rows → top-N sort | 93 ms (1,027 ms cold) |
| Indexes + UNION ALL | 2 × ordered Index Scan → Merge Append | 0.93 ms |

Why: with OR, Postgres combines both indexes in a bitmap, loses the index order,
and must fetch and sort every matching row. Split into UNION ALL, each branch reads
its composite index (addr, block_number DESC, tx_index DESC) already in order and
stops after LIMIT rows. `from_addr <> $1` in the second branch avoids duplicating
self-transfers.

Lesson: run EXPLAIN ANALYZE twice — the first run is cold (disk), the second is warm (cache).