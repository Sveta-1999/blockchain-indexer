package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/Sveta-1999/blockchain-indexer/internal/model"
	"github.com/Sveta-1999/blockchain-indexer/internal/service"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	db  Pinger
	svc Service
	log *slog.Logger
}

func NewHandler(db Pinger, svc Service, log *slog.Logger) *Handler {
	return &Handler{db: db, svc: svc, log: log}
}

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

// Routes builds the HTTP router.
func (h *Handler) Routes() *gin.Engine {
	r := gin.New()
	r.Use(RequestID(), Logger(h.log), Recovery(h.log), Timeout(5*time.Second))
	r.NoRoute(func(c *gin.Context) {
		writeError(c, http.StatusNotFound, "not_found", "route not found")
	})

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
	switch {
	case errors.Is(err, model.ErrInvalidArgument):
		writeError(c, http.StatusBadRequest, "invalid_argument", err.Error())
		return
	case errors.Is(err, model.ErrNotFound):
		writeError(c, http.StatusNotFound, "not_found", "transaction not found")
		return
	case err != nil:
		h.log.Error("get transaction", "err", err, "request_id", c.GetString(requestIDKey))
		writeError(c, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	c.JSON(http.StatusOK, toTxResponse(tx))
}

func (h *Handler) latestBlock(c *gin.Context) {
	block, err := h.svc.LatestBlock(c.Request.Context())
	switch {
	case errors.Is(err, model.ErrNotFound):
		writeError(c, http.StatusNotFound, "not_found", "block not found")
		return
	case err != nil:
		h.log.Error("latest block", "err", err, "request_id", c.GetString(requestIDKey))
		writeError(c, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	c.JSON(http.StatusOK, toBlockResponse(block))
}

func (h *Handler) addressTransactions(c *gin.Context) {
	limit := 0 // 0 = "not given" → the service will use DefaultLimit (20)
	if s := c.Query("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			writeError(c, http.StatusBadRequest, "invalid_argument", "limit must be a number")
			return
		}
		limit = n
	}

	page, err := h.svc.AddressHistory(c.Request.Context(), c.Param("addr"), c.Query("cursor"), limit)
	switch {
	case errors.Is(err, model.ErrInvalidArgument):
		writeError(c, http.StatusBadRequest, "invalid_argument", err.Error()) // the real reason: address or cursor
		return
	case err != nil:
		h.log.Error("address transactions", "err", err, "request_id", c.GetString(requestIDKey))
		writeError(c, http.StatusInternalServerError, "internal", "internal error")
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
