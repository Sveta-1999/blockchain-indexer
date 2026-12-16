package eth

import (
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/trie"
)

func TestToModelBlock(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	signer := types.LatestSignerForChainID(big.NewInt(1))
	from := crypto.PubkeyToAddress(key.PublicKey)
	to := common.HexToAddress("0x000000000000000000000000000000000000dEaD")

	transfer := types.MustSignNewTx(key, signer, &types.LegacyTx{
		Nonce: 0, To: &to, Value: big.NewInt(1_000_000), Gas: 21_000, GasPrice: big.NewInt(1),
	})
	create := types.MustSignNewTx(key, signer, &types.LegacyTx{
		Nonce: 1, To: nil, Value: big.NewInt(0), Gas: 100_000, GasPrice: big.NewInt(1), Data: []byte{0x60},
	})

	header := &types.Header{
		Number:     big.NewInt(123),
		Time:       1_700_000_000,
		ParentHash: common.HexToHash("0x01"),
	}
	block := types.NewBlock(header, &types.Body{Transactions: types.Transactions{transfer, create}}, nil, trie.NewStackTrie(nil))

	got, err := ToModelBlock(block, signer)
	if err != nil {
		t.Fatalf("ToModelBlock: %v", err)
	}

	// block fields
	if got.Number != 123 {
		t.Errorf("Number = %d, want 123", got.Number)
	}
	if got.Hash != block.Hash().Hex() {
		t.Errorf("Hash = %s, want %s", got.Hash, block.Hash().Hex())
	}
	if got.ParentHash != header.ParentHash.Hex() {
		t.Errorf("ParentHash = %s, want %s", got.ParentHash, header.ParentHash.Hex())
	}
	if !got.Timestamp.Equal(time.Unix(1_700_000_000, 0)) || got.Timestamp.Location() != time.UTC {
		t.Errorf("Timestamp = %v, want 2023-11-14 22:13:20 UTC", got.Timestamp)
	}
	if got.TxCount != 2 || len(got.Transactions) != 2 {
		t.Fatalf("TxCount = %d, len = %d, want 2", got.TxCount, len(got.Transactions))
	}

	// transaction fields (table-driven)
	tests := []struct {
		name   string
		tx     *types.Transaction
		wantTo *string
		value  int64
		gas    uint64
	}{
		{"transfer", transfer, strPtr(to.Hex()), 1_000_000, 21_000},
		{"contract creation", create, nil, 0, 100_000},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := got.Transactions[i]
			if g.Hash != tt.tx.Hash().Hex() {
				t.Errorf("Hash = %s, want %s", g.Hash, tt.tx.Hash().Hex())
			}
			if g.BlockNumber != 123 || g.TxIndex != i {
				t.Errorf("position = (%d, %d), want (123, %d)", g.BlockNumber, g.TxIndex, i)
			}
			if g.From != from.Hex() {
				t.Errorf("From = %s, want %s (recovered from signature)", g.From, from.Hex())
			}
			if (g.To == nil) != (tt.wantTo == nil) || (g.To != nil && *g.To != *tt.wantTo) {
				t.Errorf("To = %v, want %v", deref(g.To), deref(tt.wantTo))
			}
			if g.ValueWei.Cmp(big.NewInt(tt.value)) != 0 {
				t.Errorf("ValueWei = %s, want %d", g.ValueWei, tt.value)
			}
			if g.Gas != tt.gas {
				t.Errorf("Gas = %d, want %d", g.Gas, tt.gas)
			}
		})
	}
}

func strPtr(s string) *string { return &s }

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
