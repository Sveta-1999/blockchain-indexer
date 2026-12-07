package service

import (
	"context"
	"strings"

	"github.com/Sveta-1999/blockchain-indexer/internal/model"
)

// Store is what the service needs from storage (defined here, where it's used).
type Store interface {
	GetTransaction(ctx context.Context, hash string) (model.Transaction, error)
	LatestBlock(ctx context.Context) (model.Block, error)
}

type Service struct {
	store Store
}

func New(store Store) *Service {
	return &Service{store: store}
}

// Transaction finds a transaction by hash. Hashes are stored lowercase, so we normalize the input.
func (s *Service) Transaction(ctx context.Context, hash string) (model.Transaction, error) {
	return s.store.GetTransaction(ctx, strings.ToLower(hash))
}

func (s *Service) LatestBlock(ctx context.Context) (model.Block, error) {
	return s.store.LatestBlock(ctx)
}
