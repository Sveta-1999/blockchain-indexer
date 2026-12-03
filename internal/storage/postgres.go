package storage

import (
	"context"
	"fmt"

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
	return nil
}
