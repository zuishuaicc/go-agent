// 第 13 章完整可运行示例：最小 MCP JSON-RPC 端点 + A2A Agent Card / message/send。
// 协议字段与 backend/internal/mcp、backend/internal/a2a 对齐：
//   MCP: initialize / tools/list / tools/call
//   A2A: GET /.well-known/agent.json，POST /a2a JSON-RPC message/send / message/ping
// 运行：go run ./ch13-mcp-a2a
// 默认监听 :8083，可用 PORT 覆盖。
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

// A2A 协议类型（对应 internal/a2a/types.go）。
type AgentCard struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	URL         string   `json:"url"`
	Version     string   `json:"version"`
	Protocol    string   `json:"protocolVersion"`
	Capabilities struct {
		Streaming bool `json:"streaming"`
	} `json:"capabilities"`
	Skills []AgentSkill `json:"skills"`
}

type AgentSkill struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type Part struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

type Message struct {
	Role  string `json:"role"`
	Parts []Part `json:"parts"`
}

type Artifact struct {
	Name  string `json:"name,omitempty"`
	Parts []Part `json:"parts"`
}

type Task struct {
	ID        string     `json:"id"`
	State     string     `json:"status"`
	Messages  []Message  `json:"messages,omitempty"`
	Artifacts []Artifact `json:"artifacts,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeRPC(w http.ResponseWriter, id any, result any, rpcErr *rpcError) {
	resp := rpcResponse{JSONRPC: "2.0", ID: id, Result: result}
	if rpcErr != nil {
		resp.Result = nil
		resp.Error = rpcErr
	}
	writeJSON(w, http.StatusOK, resp)
}

func handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST only"})
		return
	}
	var req rpcRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeRPC(w, nil, nil, &rpcError{Code: -32700, Message: "parse error"})
		return
	}
	if req.JSONRPC != "2.0" {
		writeRPC(w, req.ID, nil, &rpcError{Code: -32600, Message: "invalid request"})
		return
	}

	switch req.Method {
	case "initialize":
		w.Header().Set("Mcp-Session-Id", "demo-session")
		writeRPC(w, req.ID, map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]string{"name": "go-agent-mcp-demo", "version": "1.0.0"},
		}, nil)
	case "notifications/initialized":
		writeJSON(w, http.StatusAccepted, map[string]any{})
	case "tools/list":
		writeRPC(w, req.ID, map[string]any{
			"tools": []any{
				map[string]any{
					"name":        "calculator",
					"description": "计算两个数字的加减乘除",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"a":  map[string]any{"type": "number"},
							"b":  map[string]any{"type": "number"},
							"op": map[string]any{"type": "string"},
						},
						"required": []string{"a", "b", "op"},
					},
				},
			},
		}, nil)
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeRPC(w, req.ID, nil, &rpcError{Code: -32602, Message: "invalid params"})
			return
		}
		if params.Name != "calculator" {
			writeRPC(w, req.ID, nil, &rpcError{Code: -32601, Message: "unknown tool: " + params.Name})
			return
		}
		var args struct {
			A  float64 `json:"a"`
			B  float64 `json:"b"`
			Op string  `json:"op"`
		}
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			writeRPC(w, req.ID, nil, &rpcError{Code: -32602, Message: "invalid arguments"})
			return
		}
		var value float64
		switch args.Op {
		case "+":
			value = args.A + args.B
		case "-":
			value = args.A - args.B
		case "*":
			value = args.A * args.B
		case "/":
			if args.B == 0 {
				writeRPC(w, req.ID, nil, &rpcError{Code: -32000, Message: "division by zero"})
				return
			}
			value = args.A / args.B
		default:
			writeRPC(w, req.ID, nil, &rpcError{Code: -32602, Message: "unsupported op"})
			return
		}
		writeRPC(w, req.ID, map[string]any{
			"content": []any{map[string]string{"type": "text", "text": fmt.Sprintf("%g", value)}},
		}, nil)
	default:
		writeRPC(w, req.ID, nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method})
	}
}

func agentCard(port string) AgentCard {
	card := AgentCard{
		Name:        "go-agent-demo",
		Description: "A2A 教学示例 Agent",
		URL:         "http://127.0.0.1:" + port + "/a2a",
		Version:     "2.0.0",
		Protocol:    "0.2.9",
		Skills: []AgentSkill{
			{Name: "chat", Description: "通用对话与工具调用"},
		},
	}
	card.Capabilities.Streaming = false
	return card
}

var taskSeq atomic.Int64

func handleA2A(port string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST only"})
			return
		}
		var req rpcRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeRPC(w, nil, nil, &rpcError{Code: -32700, Message: "parse error"})
			return
		}
		switch req.Method {
		case "message/send":
			var params struct {
				Message Message `json:"message"`
			}
			if err := json.Unmarshal(req.Params, &params); err != nil {
				writeRPC(w, req.ID, nil, &rpcError{Code: -32602, Message: "invalid params"})
				return
			}
			var texts []string
			for _, p := range params.Message.Parts {
				if p.Type == "text" && p.Text != "" {
					texts = append(texts, p.Text)
				}
			}
			answer := "echo: " + strings.Join(texts, " ")
			task := Task{
				ID:    fmt.Sprintf("task-%d-%d", time.Now().UnixMilli(), taskSeq.Add(1)),
				State: "completed",
				Messages: []Message{{
					Role:  "agent",
					Parts: []Part{{Type: "text", Text: answer}},
				}},
				Artifacts: []Artifact{{
					Name:  "answer",
					Parts: []Part{{Type: "text", Text: answer}},
				}},
			}
			writeRPC(w, req.ID, task, nil)
		case "message/ping":
			writeRPC(w, req.ID, map[string]any{"status": "alive", "time": time.Now()}, nil)
		default:
			writeRPC(w, req.ID, nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method})
		}
	}
}

func port() string {
	if p := os.Getenv("PORT"); p != "" {
		return p
	}
	return "8083"
}

func main() {
	p := port()
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", handleMCP)
	mux.HandleFunc("/.well-known/agent.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, agentCard(p))
	})
	mux.HandleFunc("/a2a", handleA2A(p))

	addr := ":" + p
	log.Printf("MCP endpoint:     http://127.0.0.1%s/mcp", addr)
	log.Printf("Agent Card:       http://127.0.0.1%s/.well-known/agent.json", addr)
	log.Printf("A2A endpoint:     http://127.0.0.1%s/a2a", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}
