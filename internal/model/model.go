package model

import (
	"errors"
	"math/big"
	"time"
)

// ErrNotFound is returned when the requested item doesn't exist.
var ErrNotFound = errors.New("not found")

// ErrInvalidArgument is returned when the client sent bad input (→ HTTP 400).
var ErrInvalidArgument = errors.New("invalid argument")

// Block matches the "blocks" table.
type Block struct {
	Number       uint64
	Hash         string
	ParentHash   string
	Timestamp    time.Time
	TxCount      int
	Transactions []Transaction
}

// Transaction matches the "transactions" table.
type Transaction struct {
	Hash        string
	BlockNumber uint64
	TxIndex     int
	From        string
	To          *string  // nil = contract creation (to_addr is NULL)
	ValueWei    *big.Int // can be bigger than int64, like NUMERIC(78,0)
	Gas         uint64
}
