package main

import (
	"context"
	"fmt"
	"log"
	"math/big"
	"time"

	"github.com/Sveta-1999/blockchain-indexer/internal/config"
	"github.com/Sveta-1999/blockchain-indexer/internal/eth"
	"github.com/Sveta-1999/blockchain-indexer/internal/storage"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/joho/godotenv"
)

func main() {
	log.Println("fetcher starting")

	if err := godotenv.Load(); err != nil {
		log.Println("no .env file, using environment variables")
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := ethclient.DialContext(ctx, cfg.RPCURL)
	if err != nil {
		log.Fatal("cannot connect: ", err)
	}
	defer client.Close()

	num, err := client.BlockNumber(ctx)
	if err != nil {
		log.Fatal("cannot get block number: ", err)
	}

	block, err := client.BlockByNumber(ctx, new(big.Int).SetUint64(num))
	if err != nil {
		log.Fatal("cannot get block: ", err)
	}

	fmt.Printf("block %d  hash %s  txs %d\n",
		block.NumberU64(), block.Hash().Hex(), len(block.Transactions()))

	chainID, err := client.ChainID(ctx)
	if err != nil {
		log.Fatal("cannot get chain id: ", err)
	}
	signer := types.LatestSignerForChainID(chainID)

	for i, tx := range block.Transactions() {
		if i == 5 {
			break
		}

		from, err := types.Sender(signer, tx)
		if err != nil {
			log.Printf("tx %s: cannot get sender: %v", tx.Hash().Hex(), err)
			continue
		}

		to := "contract creation"
		if tx.To() != nil {
			to = tx.To().Hex()
		}

		fmt.Printf("tx %s\n  from:  %s\n  to:    %s\n  value: %s wei\n",
			tx.Hash().Hex(), from.Hex(), to, tx.Value().String())
	}

	mb, err := eth.ToModelBlock(block, signer)
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("block %d: %d txs\n", mb.Number, mb.TxCount)
	if len(mb.Transactions) > 0 {
		fmt.Println("first tx from:", mb.Transactions[0].From)
	}

	repo, err := storage.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer repo.Close()

	if err := repo.SaveBlock(ctx, mb); err != nil {
		log.Fatal(err)
	}
	log.Printf("saved block %d with %d txs", mb.Number, mb.TxCount)

}
