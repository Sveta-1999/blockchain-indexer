// Package agent holds the tools an LLM can call, and the code that runs them
// against the indexer's REST API.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// Tool is how a tool is described to the model (Anthropic Messages API format).
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// Tools is the list we send to the model. The descriptions tell it WHEN to use each one.
var Tools = []Tool{
	{
		Name:        "get_latest_block",
		Description: "Returns the newest Ethereum block stored in the user's indexer: number, hash, parent hash, timestamp (UTC) and transaction count.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	},
	{
		Name:        "get_transaction",
		Description: "Returns one transaction by its hash: block number, index, from, to (null for contract creation), value in wei (as a string) and gas.",
		InputSchema: json.RawMessage(`{
			"type":"object",
			"properties":{"hash":{"type":"string","description":"Transaction hash: 0x followed by 64 hex characters"}},
			"required":["hash"]}`),
	},
	{
		Name:        "get_address_history",
		Description: "Returns an address's transactions (sent or received), newest first, plus next_cursor for the next page (null on the last page). Use it for questions about what a wallet or contract did.",
		InputSchema: json.RawMessage(`{
			"type":"object",
			"properties":{
				"address":{"type":"string","description":"Ethereum address: 0x followed by 40 hex characters"},
				"limit":{"type":"integer","description":"How many transactions, 1-100. Default 20."},
				"cursor":{"type":"string","description":"next_cursor from a previous call, to get the next page"}},
			"required":["address"]}`),
	},
}

// Executor runs tools by calling the indexer API.
type Executor struct {
	BaseURL string // e.g. http://localhost:8081
	HTTP    *http.Client
}

// Run executes one tool call. input is the JSON the model sent.
func (e *Executor) Run(ctx context.Context, name string, input json.RawMessage) (string, error) {
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}

	switch name {
	case "get_latest_block":
		return e.get(ctx, "/v1/blocks/latest", nil)

	case "get_transaction":
		var in struct {
			Hash string `json:"hash"`
		}
		if err := json.Unmarshal(input, &in); err != nil || in.Hash == "" {
			return "", errors.New(`get_transaction needs a "hash" string`)
		}
		return e.get(ctx, "/v1/transactions/"+url.PathEscape(in.Hash), nil)

	case "get_address_history":
		var in struct {
			Address string `json:"address"`
			Limit   int    `json:"limit"`
			Cursor  string `json:"cursor"`
		}
		if err := json.Unmarshal(input, &in); err != nil || in.Address == "" {
			return "", errors.New(`get_address_history needs an "address" string`)
		}
		q := url.Values{}
		if in.Limit > 0 {
			q.Set("limit", strconv.Itoa(in.Limit))
		}
		if in.Cursor != "" {
			q.Set("cursor", in.Cursor)
		}
		return e.get(ctx, "/v1/addresses/"+url.PathEscape(in.Address)+"/transactions", q)

	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
}

// get calls the API and returns the JSON body. Non-200 answers become errors that
// include the API's JSON error message, so the model can explain or retry.
func (e *Executor) get(ctx context.Context, path string, q url.Values) (string, error) {
	u := e.BaseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	resp, err := e.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("call indexer API: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("indexer API returned %d: %s", resp.StatusCode, body)
	}
	return string(body), nil
}
