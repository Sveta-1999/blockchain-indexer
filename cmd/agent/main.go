// Command agent asks Claude a question and lets it call one tool that reads
// from our own indexer API. This is the basic "tool use" loop behind every AI agent.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

const anthropicURL = "https://api.anthropic.com/v1/messages"

// ---------- Messages API types (only the fields we use) ----------

type message struct {
	Role    string         `json:"role"` // "user" or "assistant"
	Content []contentBlock `json:"content"`
}

// contentBlock is one piece of a message: text, a tool request, or a tool result.
type contentBlock struct {
	Type string `json:"type"` // "text", "tool_use", "tool_result"

	Text string `json:"text,omitempty"` // type=text

	ID    string          `json:"id,omitempty"`    // type=tool_use: id we must answer to
	Name  string          `json:"name,omitempty"`  // type=tool_use: which tool
	Input json.RawMessage `json:"input,omitempty"` // type=tool_use: arguments as JSON

	ToolUseID string `json:"tool_use_id,omitempty"` // type=tool_result: which request this answers
	Content   string `json:"content,omitempty"`     // type=tool_result: the result
	IsError   bool   `json:"is_error,omitempty"`    // type=tool_result: true if the tool failed
}

type tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"` // the model decides WHEN to call a tool from this
	InputSchema json.RawMessage `json:"input_schema"`
}

type request struct {
	Model     string    `json:"model"`
	MaxTokens int       `json:"max_tokens"`
	System    string    `json:"system,omitempty"`
	Tools     []tool    `json:"tools,omitempty"`
	Messages  []message `json:"messages"`
}

type response struct {
	Content    []contentBlock `json:"content"`
	StopReason string         `json:"stop_reason"` // "tool_use" = it wants a tool; "end_turn" = final answer
	Usage      struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

// ---------- our one tool ----------

var tools = []tool{{
	Name:        "get_latest_block",
	Description: "Returns the newest Ethereum block stored in the user's indexer database: number, hash, parent hash, timestamp (UTC) and transaction count. Use it for any question about the latest or most recent block.",
	InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
}}

// runTool executes the tool the model asked for, by calling our own REST API.
func runTool(ctx context.Context, httpc *http.Client, apiBase, name string) (string, error) {
	switch name {
	case "get_latest_block":
		return httpGet(ctx, httpc, apiBase+"/v1/blocks/latest")
	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
}

func httpGet(ctx context.Context, httpc *http.Client, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := httpc.Do(req)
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

// ---------- calling Claude ----------

func callModel(ctx context.Context, httpc *http.Client, apiKey string, r request) (response, error) {
	payload, err := json.Marshal(r)
	if err != nil {
		return response{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, anthropicURL, bytes.NewReader(payload))
	if err != nil {
		return response{}, err
	}
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("content-type", "application/json")

	resp, err := httpc.Do(req)
	if err != nil {
		return response{}, fmt.Errorf("call model: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return response{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return response{}, fmt.Errorf("model API returned %d: %s", resp.StatusCode, body)
	}
	var out response
	if err := json.Unmarshal(body, &out); err != nil {
		return response{}, fmt.Errorf("decode model response: %w", err)
	}
	return out, nil
}

func main() {
	_ = godotenv.Load() // read .env if present

	apiKey := os.Getenv("ANTHROPIC_API_KEY")
	if apiKey == "" {
		log.Fatal("ANTHROPIC_API_KEY is not set (put it in .env)")
	}
	model := envOr("AGENT_MODEL", "claude-haiku-5-5")
	apiBase := envOr("API_BASE_URL", "http://localhost:8081")

	question := "What is the latest block in my indexer? How many transactions does it have, and when was it mined?"
	if len(os.Args) > 1 {
		question = strings.Join(os.Args[1:], " ")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	httpc := &http.Client{Timeout: 30 * time.Second}

	msgs := []message{{Role: "user", Content: []contentBlock{{Type: "text", Text: question}}}}
	fmt.Println("you:", question)

	// The agent loop: ask → (maybe) run tools → send results → ask again.
	for step := 1; step <= 5; step++ {
		resp, err := callModel(ctx, httpc, apiKey, request{
			Model:     model,
			MaxTokens: 1024,
			System:    "You answer questions about Ethereum data stored in the user's own indexer. Use the tools to get real data; never invent numbers.",
			Tools:     tools,
			Messages:  msgs,
		})
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("  [step %d: stop_reason=%s, tokens in=%d out=%d]\n",
			step, resp.StopReason, resp.Usage.InputTokens, resp.Usage.OutputTokens)

		// Keep the model's reply in the history — the next request must include it.
		msgs = append(msgs, message{Role: "assistant", Content: resp.Content})

		if resp.StopReason != "tool_use" {
			for _, b := range resp.Content {
				if b.Type == "text" {
					fmt.Println("\nclaude:", b.Text)
				}
			}
			return
		}

		// The model asked for one or more tools: run each and answer with tool_result.
		var results []contentBlock
		for _, b := range resp.Content {
			if b.Type != "tool_use" {
				continue
			}
			fmt.Printf("  → model calls %s %s\n", b.Name, string(b.Input))
			out, err := runTool(ctx, httpc, apiBase, b.Name)
			if err != nil {
				fmt.Println("  ← tool error:", err)
				results = append(results, contentBlock{Type: "tool_result", ToolUseID: b.ID, Content: err.Error(), IsError: true})
				continue
			}
			fmt.Println("  ← tool result:", out)
			results = append(results, contentBlock{Type: "tool_result", ToolUseID: b.ID, Content: out})
		}
		msgs = append(msgs, message{Role: "user", Content: results})
	}
	log.Fatal("stopped: too many steps")
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
