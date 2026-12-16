package storage

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/Sveta-1999/blockchain-indexer/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository saves and reads data from PostgreSQL.
type Repository struct {
	pool *pgxpool.Pool
}

// New connects to Postgres and checks the connection.
func New(ctx context.Context, databaseURL string) (*Repository, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping db: %w", err)
	}
	return &Repository{pool: pool}, nil
}

// Close closes all connections.
func (r *Repository) Close() {
	r.pool.Close()
}

// SaveBlock saves the block and all its transactions in ONE DB transaction.
func (r *Repository) SaveBlock(ctx context.Context, b model.Block) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) // undo everything if we return before Commit

	_, err = tx.Exec(ctx, `
		INSERT INTO blocks (number, hash, parent_hash, timestamp, tx_count)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (number) DO NOTHING`,
		b.Number, b.Hash, b.ParentHash, b.Timestamp, b.TxCount)
	if err != nil {
		return fmt.Errorf("insert block %d: %w", b.Number, err)
	}

	batch := &pgx.Batch{}
	for _, t := range b.Transactions {
		batch.Queue(`
			INSERT INTO transactions (hash, block_number, tx_index, from_addr, to_addr, value_wei, gas)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (hash) DO NOTHING`,
			t.Hash, t.BlockNumber, t.TxIndex, t.From, t.To, t.ValueWei.String(), t.Gas)
	}
	// send all inserts in ONE round trip; Close() returns the first error, if any
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("insert txs of block %d: %w", b.Number, err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit block %d: %w", b.Number, err)
	}
	return nil

}

// GetCheckpoint returns the last fully indexed block. ok=false if there is no checkpoint yet.
func (r *Repository) GetCheckpoint(ctx context.Context, name string) (block uint64, ok bool, err error) {
	var last int64
	err = r.pool.QueryRow(ctx,
		`SELECT last_block FROM checkpoints WHERE name = $1`, name).Scan(&last)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil // first run: no checkpoint yet, not an error
	}
	if err != nil {
		return 0, false, fmt.Errorf("get checkpoint: %w", err)
	}
	return uint64(last), true, nil
}

// SetCheckpoint saves the last fully indexed block.
func (r *Repository) SetCheckpoint(ctx context.Context, name string, block uint64) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO checkpoints (name, last_block)
		VALUES ($1, $2)
		ON CONFLICT (name) DO UPDATE SET last_block = EXCLUDED.last_block`,
		name, block)
	if err != nil {
		return fmt.Errorf("set checkpoint: %w", err)
	}
	return nil
}

// Ping checks that the database is reachable.
func (r *Repository) Ping(ctx context.Context) error {
	return r.pool.Ping(ctx)
}

// GetTransaction returns one transaction by its hash.
func (r *Repository) GetTransaction(ctx context.Context, hash string) (model.Transaction, error) {
	var t model.Transaction
	var value string // NUMERIC comes back as text, then we turn it into *big.Int

	err := r.pool.QueryRow(ctx, `
		SELECT hash, block_number, tx_index, from_addr, to_addr, value_wei::text, gas
		FROM transactions
		WHERE hash = $1`, hash).
		Scan(&t.Hash, &t.BlockNumber, &t.TxIndex, &t.From, &t.To, &value, &t.Gas)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Transaction{}, model.ErrNotFound
	}
	if err != nil {
		return model.Transaction{}, fmt.Errorf("get transaction %s: %w", hash, err)
	}

	t.ValueWei, _ = new(big.Int).SetString(value, 10) // base 10
	return t, nil
}

// LatestBlock returns the block with the highest number.
func (r *Repository) LatestBlock(ctx context.Context) (model.Block, error) {
	var block model.Block

	err := r.pool.QueryRow(ctx, `SELECT number, hash, parent_hash, timestamp , tx_count
		FROM blocks
		ORDER BY number DESC LIMIT 1`).
		Scan(&block.Number, &block.Hash, &block.ParentHash, &block.Timestamp, &block.TxCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Block{}, model.ErrNotFound
	}
	if err != nil {
		return model.Block{}, fmt.Errorf("get latest block: %w", err)
	}
	return block, nil
}

// addressTxSQL returns an address's transactions, newest first, older than ($2, $3).
// UNION ALL instead of OR: each branch reads its composite index already sorted
// and stops after LIMIT rows (93 ms -> 0.9 ms, see NOTES.md).
// `from_addr <> $1` in the second branch stops self-transfers appearing twice.
const addressTxSQL = `
SELECT * FROM (
  (SELECT hash, block_number, tx_index, from_addr, to_addr, value_wei::text, gas
   FROM transactions
   WHERE from_addr = $1 AND (block_number, tx_index) < ($2, $3)
   ORDER BY block_number DESC, tx_index DESC
   LIMIT $4)
  UNION ALL
  (SELECT hash, block_number, tx_index, from_addr, to_addr, value_wei::text, gas
   FROM transactions
   WHERE to_addr = $1 AND from_addr <> $1 AND (block_number, tx_index) < ($2, $3)
   ORDER BY block_number DESC, tx_index DESC
   LIMIT $4)
) t
ORDER BY block_number DESC, tx_index DESC
LIMIT $4`

// AddressTransactions returns transactions sent from or to addr, newest first,
// strictly older than the (beforeBlock, beforeIndex) position.
func (r *Repository) AddressTransactions(ctx context.Context, addr string,
	beforeBlock uint64, beforeIndex int, limit int) ([]model.Transaction, error) {

	rows, err := r.pool.Query(ctx, addressTxSQL, addr, beforeBlock, beforeIndex, limit)
	if err != nil {
		return nil, fmt.Errorf("address transactions: %w", err)
	}
	defer rows.Close() // always close, or the connection stays busy

	txs := make([]model.Transaction, 0, limit)
	for rows.Next() { // one iteration per row
		var t model.Transaction
		var value string
		if err := rows.Scan(&t.Hash, &t.BlockNumber, &t.TxIndex, &t.From, &t.To, &value, &t.Gas); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		t.ValueWei, _ = new(big.Int).SetString(value, 10)
		txs = append(txs, t)
	}
	return txs, rows.Err() // an error that happened while reading rows
}
