package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeAPI records the last request and answers like our indexer API would.
func fakeAPI(t *testing.T) (*httptest.Server, *http.Request) {
	t.Helper()
	var last http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last = *r
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "notfound") {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":{"code":"not_found","message":"transaction not found"}}`))
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &last
}

func TestRun(t *testing.T) {
	tests := []struct {
		name      string
		tool      string
		input     string
		wantPath  string
		wantQuery string
		wantErr   string // part of the error message; "" = no error
	}{
		{"latest block", "get_latest_block", `{}`, "/v1/blocks/latest", "", ""},
		{"latest block, empty input", "get_latest_block", ``, "/v1/blocks/latest", "", ""},
		{"transaction", "get_transaction", `{"hash":"0xabc"}`, "/v1/transactions/0xabc", "", ""},
		{"transaction without hash", "get_transaction", `{}`, "", "", `needs a "hash"`},
		{"transaction bad JSON", "get_transaction", `{"hash":`, "", "", `needs a "hash"`},
		{"address with limit and cursor", "get_address_history", `{"address":"0x6872","limit":5,"cursor":"abc"}`,
			"/v1/addresses/0x6872/transactions", "cursor=abc&limit=5", ""},
		{"address, defaults", "get_address_history", `{"address":"0x6872"}`,
			"/v1/addresses/0x6872/transactions", "", ""},
		{"address missing", "get_address_history", `{"limit":5}`, "", "", `needs an "address"`},
		{"unknown tool", "delete_everything", `{}`, "", "", "unknown tool"},
		{"API error is passed to the model", "get_transaction", `{"hash":"notfound"}`,
			"/v1/transactions/notfound", "", "404"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, last := fakeAPI(t)
			e := &Executor{BaseURL: srv.URL, HTTP: srv.Client()}

			out, err := e.Run(context.Background(), tt.tool, json.RawMessage(tt.input))

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			} else if out != `{"ok":true}` {
				t.Errorf("output = %q, want the API body", out)
			}

			if tt.wantPath == "" {
				if last.URL != nil {
					t.Errorf("API was called (%s) but input was invalid", last.URL)
				}
				return
			}
			if last.URL == nil || last.URL.Path != tt.wantPath {
				t.Fatalf("path = %v, want %s", last.URL, tt.wantPath)
			}
			if last.URL.RawQuery != tt.wantQuery {
				t.Errorf("query = %q, want %q", last.URL.RawQuery, tt.wantQuery)
			}
		})
	}
}

func TestToolsHaveValidSchemas(t *testing.T) {
	for _, tool := range Tools {
		var schema map[string]any
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Errorf("%s: input_schema is not valid JSON: %v", tool.Name, err)
		}
		if schema["type"] != "object" {
			t.Errorf("%s: schema type = %v, want object", tool.Name, schema["type"])
		}
		if tool.Description == "" {
			t.Errorf("%s: missing description", tool.Name)
		}
	}
}
