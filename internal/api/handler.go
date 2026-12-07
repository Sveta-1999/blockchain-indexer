package api

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// Pinger is the only thing the health check needs from storage.
// Defined HERE, where it's used (consumer side) — *storage.Repository satisfies it automatically.
type Pinger interface {
	Ping(ctx context.Context) error
}

type Handler struct {
	db Pinger
}

func NewHandler(db Pinger) *Handler {
	return &Handler{db: db}
}

// Routes builds the HTTP router.
func (h *Handler) Routes() *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery()) // log every request; turn a panic into a 500 instead of a crash

	r.GET("/healthz", h.healthz)
	r.GET("/readyz", h.readyz)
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
