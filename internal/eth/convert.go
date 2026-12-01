package eth

import (
	"fmt"
	"time"

	"github.com/Sveta-1999/blockchain-indexer/internal/model"
	"github.com/ethereum/go-ethereum/core/types"
)

// ToModelBlock converts a go-ethereum block into our model.
func ToModelBlock(b *types.Block, signer types.Signer) (model.Block, error) {
	block := model.Block{
		Number:     b.NumberU64(),
		Hash:       b.Hash().Hex(),
		ParentHash: b.ParentHash().Hex(),
		Timestamp:  time.Unix(int64(b.Time()), 0).UTC(),
		TxCount:    len(b.Transactions()),
	}

	block.Transactions = make([]model.Transaction, 0, len(b.Transactions()))
	for i, tx := range b.Transactions() {
		from, err := types.Sender(signer, tx)
		if err != nil {
			return model.Block{}, fmt.Errorf("tx %s: sender: %w", tx.Hash().Hex(), err)
		}

		var to *string
		if tx.To() != nil {
			s := tx.To().Hex()
			to = &s
		}

		block.Transactions = append(block.Transactions, model.Transaction{
			Hash:        tx.Hash().Hex(),
			BlockNumber: block.Number,
			TxIndex:     i,
			From:        from.Hex(),
			To:          to,
			ValueWei:    tx.Value(),
			Gas:         tx.Gas(),
		})
	}
	return block, nil
}
