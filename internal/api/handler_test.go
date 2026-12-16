package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Sveta-1999/blockchain-indexer/internal/model"
	"github.com/Sveta-1999/blockchain-indexer/internal/service"
	"github.com/gin-gonic/gin"
)

func init() { gin.SetMode(gin.TestMode) } // quieter gin output in tests

// ---------- fakes ----------

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

type fakeService struct {
	tx     model.Transaction
	block  model.Block
	page   service.Page
	err    error
	panics bool

	calls     int
	gotHash   string
	gotAddr   string
	gotCursor string
	gotLimit  int
}

var (
	_ Service = (*fakeService)(nil) // compile-time checks
	_ Pinger  = fakePinger{}
)

func (f *fakeService) Transaction(_ context.Context, hash string) (model.Transaction, error) {
	f.calls++
	f.gotHash = hash
	if f.panics {
		panic("boom")
	}
	return f.tx, f.err
}

func (f *fakeService) LatestBlock(context.Context) (model.Block, error) {
	f.calls++
	return f.block, f.err
}

func (f *fakeService) AddressHistory(_ context.Context, addr, cursor string, limit int) (service.Page, error) {
	f.calls++
	f.gotAddr, f.gotCursor, f.gotLimit = addr, cursor, limit
	return f.page, f.err
}

// ---------- helpers ----------

// serve runs one request through the real router (all middleware included), no network.
func serve(t *testing.T, svc Service, db Pinger, path string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := NewHandler(db, svc, logger).Routes()

	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func get(t *testing.T, svc Service, path string) *httptest.ResponseRecorder {
	t.Helper()
	return serve(t, svc, fakePinger{}, path, nil)
}

func decode(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("invalid JSON %q: %v", rec.Body.String(), err)
	}
}

// checkError verifies status + the shared JSON error format + request ID.
func checkError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) errorBody {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, wantStatus, rec.Body)
	}
	var resp errorResponse
	decode(t, rec, &resp)
	if resp.Error.Code != wantCode {
		t.Errorf("error code = %q, want %q (body %s)", resp.Error.Code, wantCode, rec.Body)
	}
	if resp.Error.RequestID == "" || resp.Error.RequestID != rec.Header().Get("X-Request-ID") {
		t.Errorf("request_id %q must match X-Request-ID header %q", resp.Error.RequestID, rec.Header().Get("X-Request-ID"))
	}
	return resp.Error
}

var (
	testHash = "0x" + strings.Repeat("ab", 32)
	testTo   = "0x000000000000000000000000000000000000dEaD"
	bigValue = "123456789012345678901234567890" // bigger than int64
)

func sampleTx() model.Transaction {
	v, _ := new(big.Int).SetString(bigValue, 10)
	return model.Transaction{Hash: testHash, BlockNumber: 100, TxIndex: 3, From: "0xFrom", To: &testTo, ValueWei: v, Gas: 21000}
}

// ---------- health ----------

func TestHealth(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		dbErr      error
		wantStatus int
	}{
		{"healthz never checks the DB", "/healthz", errors.New("db down"), http.StatusOK},
		{"readyz ok", "/readyz", nil, http.StatusOK},
		{"readyz db down", "/readyz", errors.New("connection refused"), http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(t, &fakeService{}, fakePinger{err: tt.dbErr}, tt.path, nil)
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

// ---------- GET /v1/transactions/:hash ----------

func TestGetTransactionOK(t *testing.T) {
	svc := &fakeService{tx: sampleTx()}
	rec := get(t, svc, "/v1/transactions/"+testHash)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var body map[string]any
	decode(t, rec, &body)

	if body["hash"] != testHash {
		t.Errorf("hash = %v", body["hash"])
	}
	if body["value_wei"] != bigValue { // must be a STRING, not a number
		t.Errorf("value_wei = %#v, want string %q", body["value_wei"], bigValue)
	}
	if body["to"] != testTo {
		t.Errorf("to = %v, want %s", body["to"], testTo)
	}
	if svc.gotHash != testHash {
		t.Errorf("service got hash %q", svc.gotHash)
	}
}

func TestGetTransactionContractCreationHasNullTo(t *testing.T) {
	tx := sampleTx()
	tx.To = nil
	rec := get(t, &fakeService{tx: tx}, "/v1/transactions/"+testHash)

	var body map[string]any
	decode(t, rec, &body)
	if v, ok := body["to"]; !ok || v != nil {
		t.Errorf(`"to" = %#v (present=%v), want JSON null`, v, ok)
	}
}

func TestGetTransactionErrors(t *testing.T) {
	tests := []struct {
		name        string
		svcErr      error
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{"invalid hash", fmt.Errorf("%w: hash must be 0x + 64 hex characters", model.ErrInvalidArgument),
			http.StatusBadRequest, "invalid_argument", "hash must be"},
		{"not found", fmt.Errorf("get: %w", model.ErrNotFound),
			http.StatusNotFound, "not_found", "transaction not found"},
		{"internal error hides details", errors.New("pgx: password=secret host=db"),
			http.StatusInternalServerError, "internal", "internal error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := get(t, &fakeService{err: tt.svcErr}, "/v1/transactions/"+testHash)
			e := checkError(t, rec, tt.wantStatus, tt.wantCode)

			if !strings.Contains(e.Message, tt.wantMessage) {
				t.Errorf("message = %q, want it to contain %q", e.Message, tt.wantMessage)
			}
			if strings.Contains(rec.Body.String(), "secret") {
				t.Errorf("internal details leaked to client: %s", rec.Body)
			}
		})
	}
}

// ---------- GET /v1/blocks/latest ----------

func TestLatestBlock(t *testing.T) {
	armenia := time.FixedZone("AMT", 4*3600)
	block := model.Block{Number: 7, Hash: "0xb", ParentHash: "0xa", TxCount: 2,
		Timestamp: time.Date(2026, 12, 7, 6, 35, 11, 0, armenia)}

	t.Run("ok, timestamp in UTC", func(t *testing.T) {
		rec := get(t, &fakeService{block: block}, "/v1/blocks/latest")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		var body map[string]any
		decode(t, rec, &body)
		if body["timestamp"] != "2026-12-07T02:35:11Z" {
			t.Errorf("timestamp = %v, want 2026-12-07T02:35:11Z", body["timestamp"])
		}
		if body["tx_count"] != float64(2) { // JSON numbers decode as float64
			t.Errorf("tx_count = %v", body["tx_count"])
		}
	})

	t.Run("empty DB → 404", func(t *testing.T) {
		rec := get(t, &fakeService{err: model.ErrNotFound}, "/v1/blocks/latest")
		checkError(t, rec, http.StatusNotFound, "not_found")
	})

	t.Run("db error → 500", func(t *testing.T) {
		rec := get(t, &fakeService{err: errors.New("boom")}, "/v1/blocks/latest")
		checkError(t, rec, http.StatusInternalServerError, "internal")
	})
}

// ---------- GET /v1/addresses/:addr/transactions ----------

const addrPath = "/v1/addresses/0xabc/transactions"

func TestAddressTransactionsErrors(t *testing.T) {
	tests := []struct {
		name        string
		query       string
		svcErr      error
		wantStatus  int
		wantCode    string
		wantMessage string
		wantCalls   int
	}{
		{"limit not a number", "?limit=abc", nil,
			http.StatusBadRequest, "invalid_argument", "limit must be a number", 0},
		{"invalid address from service", "", fmt.Errorf("%w: address must be 0x + 40 hex characters", model.ErrInvalidArgument),
			http.StatusBadRequest, "invalid_argument", "address must be", 1},
		{"bad cursor from service", "?cursor=zzz", fmt.Errorf("%w: bad cursor", model.ErrInvalidArgument),
			http.StatusBadRequest, "invalid_argument", "bad cursor", 1},
		{"service error", "", errors.New("db down"),
			http.StatusInternalServerError, "internal", "internal error", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &fakeService{err: tt.svcErr}
			rec := get(t, svc, addrPath+tt.query)
			e := checkError(t, rec, tt.wantStatus, tt.wantCode)

			if !strings.Contains(e.Message, tt.wantMessage) {
				t.Errorf("message = %q, want it to contain %q", e.Message, tt.wantMessage)
			}
			if svc.calls != tt.wantCalls {
				t.Errorf("service calls = %d, want %d", svc.calls, tt.wantCalls)
			}
		})
	}
}

func TestAddressTransactionsPages(t *testing.T) {
	t.Run("next page: cursor returned, params passed through", func(t *testing.T) {
		svc := &fakeService{page: service.Page{
			Items:      []model.Transaction{sampleTx(), sampleTx()},
			NextCursor: "next123",
		}}
		rec := get(t, svc, addrPath+"?limit=5&cursor=xyz")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
		}

		var body struct {
			Items      []map[string]any `json:"items"`
			NextCursor *string          `json:"next_cursor"`
		}
		decode(t, rec, &body)

		if len(body.Items) != 2 {
			t.Errorf("items = %d, want 2", len(body.Items))
		}
		if body.NextCursor == nil || *body.NextCursor != "next123" {
			t.Errorf("next_cursor = %v, want next123", body.NextCursor)
		}
		if svc.gotAddr != "0xabc" || svc.gotCursor != "xyz" || svc.gotLimit != 5 {
			t.Errorf("service got (%q, %q, %d), want (0xabc, xyz, 5)", svc.gotAddr, svc.gotCursor, svc.gotLimit)
		}
	})

	t.Run("last page: items is [] and next_cursor is null", func(t *testing.T) {
		rec := get(t, &fakeService{page: service.Page{}}, addrPath)

		var body map[string]any
		decode(t, rec, &body)

		items, ok := body["items"].([]any)
		if !ok || len(items) != 0 {
			t.Errorf(`items = %#v, want [] (not null)`, body["items"])
		}
		if v, ok := body["next_cursor"]; !ok || v != nil {
			t.Errorf(`next_cursor = %#v, want null`, v)
		}
	})

	t.Run("no limit given → 0 passed (service uses its default)", func(t *testing.T) {
		svc := &fakeService{}
		get(t, svc, addrPath)
		if svc.gotLimit != 0 {
			t.Errorf("limit = %d, want 0", svc.gotLimit)
		}
	})
}

// ---------- middleware ----------

func TestMiddleware(t *testing.T) {
	t.Run("unknown route → JSON 404", func(t *testing.T) {
		rec := get(t, &fakeService{}, "/nope")
		checkError(t, rec, http.StatusNotFound, "not_found")
	})

	t.Run("request ID is generated", func(t *testing.T) {
		rec := get(t, &fakeService{}, "/healthz")
		if rec.Header().Get("X-Request-ID") == "" {
			t.Error("X-Request-ID header missing")
		}
	})

	t.Run("incoming request ID is kept", func(t *testing.T) {
		rec := serve(t, &fakeService{}, fakePinger{}, "/healthz", map[string]string{"X-Request-ID": "my-id-123"})
		if got := rec.Header().Get("X-Request-ID"); got != "my-id-123" {
			t.Errorf("X-Request-ID = %q, want my-id-123", got)
		}
	})

	t.Run("panic → JSON 500, server keeps running", func(t *testing.T) {
		rec := get(t, &fakeService{panics: true}, "/v1/transactions/"+testHash)
		checkError(t, rec, http.StatusInternalServerError, "internal")
	})
}
