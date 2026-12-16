package service

import (
	"context"
	"encoding/base64"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/Sveta-1999/blockchain-indexer/internal/model"
)

// fakeStore records what the service asked for and returns prepared data.
// No database needed: the service only depends on the Store interface.
type fakeStore struct {
	tx  model.Transaction
	txs []model.Transaction
	err error

	calls          int
	gotHash        string
	gotAddr        string
	gotBeforeBlock uint64
	gotBeforeIndex int
	gotLimit       int
}

var _ Store = (*fakeStore)(nil) // compile-time check: fakeStore implements Store

func (f *fakeStore) GetTransaction(_ context.Context, hash string) (model.Transaction, error) {
	f.calls++
	f.gotHash = hash
	return f.tx, f.err
}

func (f *fakeStore) LatestBlock(_ context.Context) (model.Block, error) {
	f.calls++
	return model.Block{}, f.err
}

func (f *fakeStore) AddressTransactions(_ context.Context, addr string, beforeBlock uint64, beforeIndex, limit int) ([]model.Transaction, error) {
	f.calls++
	f.gotAddr, f.gotBeforeBlock, f.gotBeforeIndex, f.gotLimit = addr, beforeBlock, beforeIndex, limit
	return f.txs, f.err
}

const (
	addrLower    = "0x6872b6630a3afcd3117191a8403c2002e13df7de"
	addrChecksum = "0x6872b6630a3AFcD3117191a8403C2002e13Df7dE"
)

// ---------- cursor ----------

func TestCursorRoundTrip(t *testing.T) {
	tests := []struct {
		name  string
		block uint64
		index int
	}{
		{"zero", 0, 0},
		{"normal", 26555791, 430},
		{"max block", math.MaxUint64, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			block, index, err := decodeCursor(encodeCursor(tt.block, tt.index))
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if block != tt.block || index != tt.index {
				t.Errorf("got (%d, %d), want (%d, %d)", block, index, tt.block, tt.index)
			}
		})
	}
}

func TestDecodeCursorInvalid(t *testing.T) {
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

	tests := []struct {
		name   string
		cursor string
	}{
		{"empty", ""},
		{"not base64", "!!!"},
		{"no colon", enc("123")},
		{"block not a number", enc("abc:1")},
		{"index not a number", enc("1:x")},
		{"negative block", enc("-1:0")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := decodeCursor(tt.cursor); err == nil {
				t.Errorf("expected error for %q", tt.cursor)
			}
		})
	}
}

// ---------- Transaction ----------

func TestTransaction(t *testing.T) {
	validUpper := "0x" + strings.Repeat("AB", 32)

	tests := []struct {
		name      string
		hash      string
		wantErr   error
		wantCalls int
		wantHash  string // what the store should receive
	}{
		{"valid, lowercased for the store", validUpper, nil, 1, strings.ToLower(validUpper)},
		{"too short", "0xabc", model.ErrInvalidArgument, 0, ""},
		{"missing 0x", strings.Repeat("ab", 32), model.ErrInvalidArgument, 0, ""},
		{"not hex", "0x" + strings.Repeat("zz", 32), model.ErrInvalidArgument, 0, ""},
		{"empty", "", model.ErrInvalidArgument, 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			_, err := New(store).Transaction(context.Background(), tt.hash)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if store.calls != tt.wantCalls {
				t.Errorf("store calls = %d, want %d", store.calls, tt.wantCalls)
			}
			if store.gotHash != tt.wantHash {
				t.Errorf("store got hash %q, want %q", store.gotHash, tt.wantHash)
			}
		})
	}
}

func TestTransactionNotFoundIsPassedThrough(t *testing.T) {
	store := &fakeStore{err: model.ErrNotFound}
	_, err := New(store).Transaction(context.Background(), "0x"+strings.Repeat("ab", 32))
	if !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

// ---------- AddressHistory ----------

func TestAddressHistoryInvalidInput(t *testing.T) {
	tests := []struct {
		name   string
		addr   string
		cursor string
	}{
		{"empty address", "", ""},
		{"short address", "0x123", ""},
		{"not an address", "hello", ""},
		{"bad cursor", addrLower, "!!!"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			_, err := New(store).AddressHistory(context.Background(), tt.addr, tt.cursor, 10)

			if !errors.Is(err, model.ErrInvalidArgument) {
				t.Fatalf("err = %v, want ErrInvalidArgument", err)
			}
			if store.calls != 0 {
				t.Errorf("store was called %d times; bad input must stop before the DB", store.calls)
			}
		})
	}
}

func TestAddressHistoryLimit(t *testing.T) {
	tests := []struct {
		name      string
		limit     int
		wantLimit int // what the store receives: limit+1 to detect a next page
	}{
		{"zero → default", 0, DefaultLimit + 1},
		{"negative → default", -5, DefaultLimit + 1},
		{"normal", 10, 11},
		{"exactly max", MaxLimit, MaxLimit + 1},
		{"above max → clamped", 500, MaxLimit + 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			if _, err := New(store).AddressHistory(context.Background(), addrLower, "", tt.limit); err != nil {
				t.Fatal(err)
			}
			if store.gotLimit != tt.wantLimit {
				t.Errorf("store limit = %d, want %d", store.gotLimit, tt.wantLimit)
			}
		})
	}
}

func TestAddressHistoryQueryArgs(t *testing.T) {
	t.Run("first page starts from the newest", func(t *testing.T) {
		store := &fakeStore{}
		if _, err := New(store).AddressHistory(context.Background(), addrLower, "", 5); err != nil {
			t.Fatal(err)
		}
		if store.gotAddr != addrChecksum {
			t.Errorf("addr = %q, want checksum %q", store.gotAddr, addrChecksum)
		}
		if store.gotBeforeBlock != math.MaxInt64 || store.gotBeforeIndex != 0 {
			t.Errorf("before = (%d, %d), want (MaxInt64, 0)", store.gotBeforeBlock, store.gotBeforeIndex)
		}
	})

	t.Run("cursor is decoded and passed to the store", func(t *testing.T) {
		store := &fakeStore{}
		if _, err := New(store).AddressHistory(context.Background(), addrLower, encodeCursor(500, 7), 5); err != nil {
			t.Fatal(err)
		}
		if store.gotBeforeBlock != 500 || store.gotBeforeIndex != 7 {
			t.Errorf("before = (%d, %d), want (500, 7)", store.gotBeforeBlock, store.gotBeforeIndex)
		}
	})
}

// makeTxs builds n transactions, newest first.
func makeTxs(n int) []model.Transaction {
	txs := make([]model.Transaction, n)
	for i := range txs {
		txs[i] = model.Transaction{BlockNumber: uint64(100 - i), TxIndex: i}
	}
	return txs
}

func TestAddressHistoryNextCursor(t *testing.T) {
	tests := []struct {
		name       string
		storeRows  int
		limit      int
		wantItems  int
		wantCursor bool
	}{
		{"more rows than limit → next page", 3, 2, 2, true},
		{"exactly limit → last page", 2, 2, 2, false},
		{"fewer than limit → last page", 1, 2, 1, false},
		{"no rows", 0, 2, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{txs: makeTxs(tt.storeRows)}
			page, err := New(store).AddressHistory(context.Background(), addrLower, "", tt.limit)
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Items) != tt.wantItems {
				t.Fatalf("items = %d, want %d", len(page.Items), tt.wantItems)
			}
			if !tt.wantCursor {
				if page.NextCursor != "" {
					t.Errorf("next cursor = %q, want empty", page.NextCursor)
				}
				return
			}
			last := page.Items[len(page.Items)-1]
			if want := encodeCursor(last.BlockNumber, last.TxIndex); page.NextCursor != want {
				t.Errorf("next cursor = %q, want %q (position of the last item)", page.NextCursor, want)
			}
		})
	}
}

func TestAddressHistoryStoreErrorIsPassedThrough(t *testing.T) {
	boom := errors.New("db down")
	store := &fakeStore{err: boom}
	_, err := New(store).AddressHistory(context.Background(), addrLower, "", 5)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
}
