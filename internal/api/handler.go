package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/Sveta-1999/blockchain-indexer/internal/model"
	"github.com/Sveta-1999/blockchain-indexer/internal/service"
	"github.com/gin-gonic/gin"
)

type pageResponse struct {
	Items      []txResponse `json:"items"`
	NextCursor *string      `json:"next_cursor"` // null when there are no more pages
}

// Pinger is the only thing the health check needs from storage.
// Defined HERE, where it's used (consumer side) — *storage.Repository satisfies it automatically.
type Pinger interface {
	Ping(ctx context.Context) error
}

type Service interface {
	Transaction(ctx context.Context, hash string) (model.Transaction, error)
	LatestBlock(ctx context.Context) (model.Block, error)
	AddressHistory(ctx context.Context, addr, cursor string, limit int) (service.Page, error)
}

type Handler struct {
	db  Pinger
	svc Service
}

func NewHandler(db Pinger, svc Service) *Handler {
	return &Handler{db: db, svc: svc}
}

// Routes builds the HTTP router.
func (h *Handler) Routes() *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery()) // log every request; turn a panic into a 500 instead of a crash

	r.GET("/healthz", h.healthz)
	r.GET("/readyz", h.readyz)

	v1 := r.Group("/v1") // all API routes start with /v1 (versioning)
	v1.GET("/transactions/:hash", h.getTransaction)
	v1.GET("/blocks/latest", h.latestBlock)
	v1.GET("/addresses/:addr/transactions", h.addressTransactions)
	return r
}

// healthz: "is the process alive?" — never touches dependencies.
func (h *Handler) healthz(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// readyz: "can it serve traffic?" — checks the database, with a short timeout.
func (h *Handler) readyz(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	if err := h.db.Ping(ctx); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not ready", "error": "database unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ready"})
}

func (h *Handler) getTransaction(c *gin.Context) {
	tx, err := h.svc.Transaction(c.Request.Context(), c.Param("hash"))
	if errors.Is(err, model.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "transaction not found"})
		return
	}
	if err != nil {
		log.Printf("get transaction: %v", err)                                   // full details in the log…
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"}) // …never to the client
		return
	}
	c.JSON(http.StatusOK, toTxResponse(tx))
}

func (h *Handler) latestBlock(c *gin.Context) {
	block, err := h.svc.LatestBlock(c.Request.Context())
	if errors.Is(err, model.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "block not found"})
		return
	}
	if err != nil {
		log.Printf("get latest block: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	c.JSON(http.StatusOK, toBlockResponse(block))

}
func (h *Handler) addressTransactions(c *gin.Context) {
	limit := 0 // 0 = "not given" → the service will use DefaultLimit (20)
	if s := c.Query("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "limit must be a number"})
			return
		}
		limit = n
	}

	page, err := h.svc.AddressHistory(c.Request.Context(), c.Param("addr"), c.Query("cursor"), limit)
	if errors.Is(err, model.ErrInvalidArgument) {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		log.Printf("address transactions: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}

	resp := pageResponse{Items: make([]txResponse, 0, len(page.Items))}
	for _, t := range page.Items {
		resp.Items = append(resp.Items, toTxResponse(t))
	}
	if page.NextCursor != "" {
		resp.NextCursor = &page.NextCursor
	}
	c.JSON(http.StatusOK, resp)
}
