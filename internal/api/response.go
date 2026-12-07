package api

import (
	"time"

	"github.com/Sveta-1999/blockchain-indexer/internal/model"
)

type txResponse struct {
	Hash        string  `json:"hash"`
	BlockNumber uint64  `json:"block_number"`
	TxIndex     int     `json:"tx_index"`
	From        string  `json:"from"`
	To          *string `json:"to"`        // null = contract creation
	ValueWei    string  `json:"value_wei"` // string: JavaScript can't hold numbers this big
	Gas         uint64  `json:"gas"`
}

type blockResponse struct {
	Number     uint64    `json:"number"`
	Hash       string    `json:"hash"`
	ParentHash string    `json:"parent_hash"`
	Timestamp  time.Time `json:"timestamp"` // becomes "2026-12-07T06:35:11Z"
	TxCount    int       `json:"tx_count"`
}

func toTxResponse(t model.Transaction) txResponse {
	return txResponse{
		Hash: t.Hash, BlockNumber: t.BlockNumber, TxIndex: t.TxIndex,
		From: t.From, To: t.To, ValueWei: t.ValueWei.String(), Gas: t.Gas,
	}
}

func toBlockResponse(b model.Block) blockResponse {
	return blockResponse{
		Number: b.Number, Hash: b.Hash, ParentHash: b.ParentHash,
		Timestamp: b.Timestamp.UTC(), TxCount: b.TxCount,
	}
}
