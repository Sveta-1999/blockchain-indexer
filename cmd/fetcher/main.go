package main

import (
	"context"
	"fmt"
	"log"
	"math/big"
	"os"
	"time"

	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/joho/godotenv"
)

func main() {
	fmt.Println("fetcher starting")

	if err := godotenv.Load(); err != nil {
		log.Fatal("cannot load .env: ", err)
	}
	rpcURL := os.Getenv("RPC_URL")
	if rpcURL == "" {
		log.Fatal("RPC_URL is empty")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := ethclient.DialContext(ctx, rpcURL)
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

	signer := types.LatestSignerForChainID(block.Transactions()[0].ChainId())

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

}
