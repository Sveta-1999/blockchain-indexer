package main

import (
	"context"
	"fmt"
	"log"
	"math/big"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/Sveta-1999/blockchain-indexer/internal/config"
	"github.com/Sveta-1999/blockchain-indexer/internal/eth"
	"github.com/Sveta-1999/blockchain-indexer/internal/model"
	"github.com/Sveta-1999/blockchain-indexer/internal/retry"
	"github.com/Sveta-1999/blockchain-indexer/internal/storage"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/joho/godotenv"
	"golang.org/x/time/rate"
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

	// ctx is cancelled on Ctrl+C (SIGINT) or `kill` (SIGTERM, used by Docker/Kubernetes)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	exiting := make(chan struct{})
	defer close(exiting)

	go func() {
		select {
		case <-ctx.Done():
			log.Println("shutdown requested: finishing in-flight blocks (Ctrl+C again to force quit)")
			stop()
		case <-exiting:
		}
	}()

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

	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	chainID, err := client.ChainID(callCtx)
	cancel()

	if err != nil {
		log.Fatal("cannot get chain id: ", err)
	}
	signer := types.LatestSignerForChainID(chainID)

	callCtx, cancel = context.WithTimeout(ctx, 10*time.Second)
	latest, err := client.BlockNumber(callCtx)
	cancel()

	if err != nil {
		log.Fatal("cannot get block number: ", err)
	}

	const checkpointName = "fetcher"

	last, ok, err := repo.GetCheckpoint(ctx, checkpointName)
	if err != nil {
		log.Fatal(err)
	}

	var from uint64
	if ok {
		from = last + 1 // continue after the checkpoint
	} else {
		from = latest - 100 // first run: start 100 blocks back
	}
	to := latest
	if to > from+999 {
		to = from + 999 // at most 1,000 blocks per run (Alchemy rate limit); next run continues
	}
	if from > to {
		log.Println("nothing new to index")
		return
	}
	log.Printf("indexing %d..%d", from, to)

	limiter := rate.NewLimiter(rate.Limit(cfg.RPCRPS), cfg.RPCRPS)
	log.Printf("rate limit: %d RPC calls/s, %d workers", cfg.RPCRPS, cfg.FetchWorkers)

	start := time.Now()
	if err := indexRange(ctx, client, repo, limiter, signer, from, to, cfg.FetchWorkers, checkpointName); err != nil {
		log.Fatal(err)
	}

	if ctx.Err() != nil {
		log.Println("stopped cleanly")
		return
	}
	log.Printf("indexed blocks %d..%d in %s", from, to, time.Since(start))
}

type result struct {
	n   uint64
	mb  model.Block
	err error
}

// indexRange fetches blocks from..to with N workers in parallel and saves them.
func indexRange(ctx context.Context, client *ethclient.Client, repo *storage.Repository,
	limiter *rate.Limiter, signer types.Signer, from, to uint64, workers int, checkpointName string) error {

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan uint64)
	results := make(chan result)

	// 1. producer: puts block numbers into jobs
	go func() {
		defer close(jobs)
		for n := from; n <= to; n++ {
			select {
			case jobs <- n:
			case <-ctx.Done():
				return
			}
		}
	}()

	// 2. workers: take a number, fetch the block, send the result
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range jobs {
				mb, err := fetchBlock(ctx, client, limiter, signer, n)
				if ctx.Err() != nil {
					return // shutting down: drop this block, it will be fetched again after restart
				}
				select {
				case results <- result{n: n, mb: mb, err: err}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}

	// 3. when ALL workers are done, close results → the saver's loop ends
	go func() {
		wg.Wait()
		close(results)
	}()

	// 4. saver: saves blocks and moves the checkpoint only over a gap-free prefix
	next := from                  // lowest block not yet saved
	done := make(map[uint64]bool) // saved blocks that are ahead of `next`

	for r := range results {
		if r.err != nil {
			return fmt.Errorf("block %d: %w", r.n, r.err)
		}

		saveCtx, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)

		err := repo.SaveBlock(saveCtx, r.mb)
		if err == nil {
			log.Printf("saved block %d (%d txs)", r.mb.Number, r.mb.TxCount)

			done[r.n] = true
			advanced := false
			for done[next] {
				delete(done, next)
				next++
				advanced = true
			}
			if advanced {
				err = repo.SetCheckpoint(saveCtx, checkpointName, next-1)
			}
		}
		cancelSave()

		if err != nil {
			return fmt.Errorf("block %d: save: %w", r.n, err)
		}
	}
	return nil

}

// fetchBlock downloads ONE block (rate-limited, with retries) and converts it.
func fetchBlock(ctx context.Context, client *ethclient.Client, limiter *rate.Limiter,
	signer types.Signer, n uint64) (model.Block, error) {

	var block *types.Block
	err := retry.Do(ctx, 5, 500*time.Millisecond, func() error {
		if err := limiter.Wait(ctx); err != nil {
			return err
		}
		callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()

		b, err := client.BlockByNumber(callCtx, new(big.Int).SetUint64(n))
		if err != nil {
			return fmt.Errorf("fetch block %d: %w", n, err)
		}
		block = b
		return nil
	})
	if err != nil {
		return model.Block{}, err
	}

	mb, err := eth.ToModelBlock(block, signer)
	if err != nil {
		return model.Block{}, fmt.Errorf("convert: %w", err)
	}
	return mb, nil
}
