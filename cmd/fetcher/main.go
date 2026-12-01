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

	ctx := context.Background()

	client, err := ethclient.DialContext(ctx, cfg.RPCURL)
	if err != nil {
		log.Fatal("cannot connect: ", err)
	}
	defer client.Close()

	repo, err := storage.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer repo.Close()

	chainID, err := client.ChainID(ctx)
	if err != nil {
		log.Fatal("cannot get chain id: ", err)
	}
	signer := types.LatestSignerForChainID(chainID)

	latest, err := client.BlockNumber(ctx)
	if err != nil {
		log.Fatal("cannot get block number: ", err)
	}
	from, to := latest-100, latest

	start := time.Now()
	if err := indexRange(ctx, client, repo, signer, from, to); err != nil {
		log.Fatal(err)
	}
	log.Printf("indexed blocks %d..%d in %s", from, to, time.Since(start))
}

// indexRange indexes blocks from..to (both included), one by one.
func indexRange(ctx context.Context, client *ethclient.Client, repo *storage.Repository,
	signer types.Signer, from, to uint64) error {
	for n := from; n <= to; n++ {
		if err := indexBlock(ctx, client, repo, signer, n); err != nil {
			return fmt.Errorf("block %d: %w", n, err)
		}
	}
	return nil
}

// indexBlock fetches ONE block, converts it and saves it.
func indexBlock(ctx context.Context, client *ethclient.Client, repo *storage.Repository,
	signer types.Signer, n uint64) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	block, err := client.BlockByNumber(ctx, new(big.Int).SetUint64(n))
	if err != nil {
		return fmt.Errorf("fetch: %w", err)
	}

	mb, err := eth.ToModelBlock(block, signer)
	if err != nil {
		return fmt.Errorf("convert: %w", err)
	}

	if err := repo.SaveBlock(ctx, mb); err != nil {
		return fmt.Errorf("save: %w", err)
	}
	log.Printf("saved block %d (%d txs)", mb.Number, mb.TxCount)

	return nil
}
