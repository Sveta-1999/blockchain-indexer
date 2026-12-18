// Command agent answers questions about the user's indexed Ethereum data.
// Claude decides which tools to call; we run them against our own REST API.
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

	"github.com/Sveta-1999/blockchain-indexer/internal/agent"
	"github.com/joho/godotenv"
)

const anthropicURL = "https://api.anthropic.com/v1/messages"

const systemPrompt = `You answer questions about Ethereum data stored in the user's own indexer.
Use the tools to get real data; never invent hashes, numbers or addresses.
value_wei is a string in wei: 1 ETH = 10^18 wei. Convert to ETH when you show amounts.
If a list has a next_cursor and the user needs more, call the tool again with that cursor.
Answer in plain text without Markdown formatting.`

type message struct {
	Role    string         `json:"role"`
	Content []contentBlock `json:"content"`
}

type contentBlock struct {
	Type string `json:"type"`

	Text string `json:"text,omitempty"`

	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`

	ToolUseID string `json:"tool_use_id,omitempty"`
	Content   string `json:"content,omitempty"`
	IsError   bool   `json:"is_error,omitempty"`
}

type request struct {
	Model     string       `json:"model"`
	MaxTokens int          `json:"max_tokens"`
	System    string       `json:"system,omitempty"`
	Tools     []agent.Tool `json:"tools,omitempty"`
	Messages  []message    `json:"messages"`
}

type response struct {
	Content    []contentBlock `json:"content"`
	StopReason string         `json:"stop_reason"`
	Usage      struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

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
	_ = godotenv.Load()

	apiKey := os.Getenv("ANTHROPIC_API_KEY")
	if apiKey == "" {
		log.Fatal("ANTHROPIC_API_KEY is not set (put it in .env)")
	}
	model := envOr("AGENT_MODEL", "claude-haiku-5-5")
	apiBase := envOr("API_BASE_URL", "http://localhost:8081")

	question := "What is the latest block in my indexer?"
	if len(os.Args) > 1 {
		question = strings.Join(os.Args[1:], " ")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	httpc := &http.Client{Timeout: 30 * time.Second}
	tools := &agent.Executor{BaseURL: apiBase, HTTP: httpc}

	msgs := []message{{Role: "user", Content: []contentBlock{{Type: "text", Text: question}}}}
	fmt.Println("you:", question)

	for step := 1; step <= 8; step++ {
		resp, err := callModel(ctx, httpc, apiKey, request{
			Model: model, MaxTokens: 1024, System: systemPrompt, Tools: agent.Tools, Messages: msgs,
		})
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("  [step %d: stop_reason=%s, tokens in=%d out=%d]\n",
			step, resp.StopReason, resp.Usage.InputTokens, resp.Usage.OutputTokens)

		msgs = append(msgs, message{Role: "assistant", Content: resp.Content})

		if resp.StopReason != "tool_use" {
			for _, b := range resp.Content {
				if b.Type == "text" {
					fmt.Println("\nclaude:", b.Text)
				}
			}
			return
		}

		var results []contentBlock
		for _, b := range resp.Content {
			if b.Type != "tool_use" {
				continue
			}
			fmt.Printf("  → %s %s\n", b.Name, string(b.Input))
			out, err := tools.Run(ctx, b.Name, b.Input)
			if err != nil {
				fmt.Println("  ← error:", err)
				results = append(results, contentBlock{Type: "tool_result", ToolUseID: b.ID, Content: err.Error(), IsError: true})
				continue
			}
			fmt.Printf("  ← %d bytes\n", len(out)) // results can be long; just show the size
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
