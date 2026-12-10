package service

import (
	"context"
	"encoding/base64"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/Sveta-1999/blockchain-indexer/internal/model"
	"github.com/ethereum/go-ethereum/common"
)

var hashRe = regexp.MustCompile(`^0x[0-9a-fA-F]{64}$`)

// Store is what the service needs from storage (defined here, where it's used).
type Store interface {
	GetTransaction(ctx context.Context, hash string) (model.Transaction, error)
	LatestBlock(ctx context.Context) (model.Block, error)
	AddressTransactions(ctx context.Context, addr string, beforeBlock uint64, beforeIndex int, limit int) ([]model.Transaction, error)
}

type Service struct {
	store Store
}

func New(store Store) *Service {
	return &Service{store: store}
}

func (s *Service) Transaction(ctx context.Context, hash string) (model.Transaction, error) {
	if !hashRe.MatchString(hash) {
		return model.Transaction{}, fmt.Errorf("%w: hash must be 0x + 64 hex characters", model.ErrInvalidArgument)
	}
	return s.store.GetTransaction(ctx, strings.ToLower(hash))
}

func (s *Service) LatestBlock(ctx context.Context) (model.Block, error) {
	return s.store.LatestBlock(ctx)
}

const (
	DefaultLimit = 20
	MaxLimit     = 100
)

// Page is one page of results plus the cursor for the next page ("" = no more pages).
type Page struct {
	Items      []model.Transaction
	NextCursor string
}

// AddressHistory returns one page of an address's transactions, newest first.
func (s *Service) AddressHistory(ctx context.Context, addr, cursor string, limit int) (Page, error) {
	if !common.IsHexAddress(addr) {
		return Page{}, fmt.Errorf("%w: address must be 0x + 40 hex characters", model.ErrInvalidArgument)
	}
	addr = common.HexToAddress(addr).Hex() // any case → checksum format, like in the DB

	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)

	// no cursor = first page: start "before" the biggest possible block
	beforeBlock, beforeIndex := uint64(math.MaxInt64), 0
	if cursor != "" {
		var err error
		beforeBlock, beforeIndex, err = decodeCursor(cursor)
		if err != nil {
			return Page{}, fmt.Errorf("%w: bad cursor", model.ErrInvalidArgument)
		}
	}

	// ask for ONE extra row: if it comes back, there is a next page
	txs, err := s.store.AddressTransactions(ctx, addr, beforeBlock, beforeIndex, limit+1)
	if err != nil {
		return Page{}, err
	}

	page := Page{Items: txs}
	if len(txs) > limit {
		page.Items = txs[:limit]
		last := page.Items[limit-1]
		page.NextCursor = encodeCursor(last.BlockNumber, last.TxIndex)
	}
	return page, nil
}

func encodeCursor(block uint64, index int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d:%d", block, index)))
}

func decodeCursor(c string) (uint64, int, error) {
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return 0, 0, err
	}
	blockStr, indexStr, ok := strings.Cut(string(raw), ":")
	if !ok {
		return 0, 0, fmt.Errorf("missing ':'")
	}
	block, err := strconv.ParseUint(blockStr, 10, 64)
	if err != nil {
		return 0, 0, err
	}
	index, err := strconv.Atoi(indexStr)
	if err != nil {
		return 0, 0, err
	}
	return block, index, nil
}
