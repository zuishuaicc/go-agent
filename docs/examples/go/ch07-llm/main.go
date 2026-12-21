// 第 7 章完整可运行示例：OpenAI 兼容协议的 SSE 流式调用。
// 对齐 internal/llm/openai_compatible.go 的 consumeStream：解析 content、reasoning_content、
// 按 index 聚合分片的 tool_calls、finish_reason 与 usage，最后统一发终帧。
// 不配置环境变量时自动启动本地 mock 服务；配置后可调用真实模型：
//   LLM_BASE_URL=https://api.deepseek.com/v1 LLM_API_KEY=sk-xxx LLM_MODEL=deepseek-chat go run ./ch07-llm
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"time"
)

type ToolCall struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ArgsJSON string `json:"args"`
}

type Message struct {
	Role             string     `json:"role"`
	Content          string     `json:"content"`
	ReasoningContent string     `json:"reasoning_content,omitempty"`
	ToolCalls        []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string     `json:"tool_call_id,omitempty"`
}

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

type StreamEvent struct {
	Content          string
	ReasoningContent string
	ToolCalls        []ToolCall
	FinishReason     string
	Usage            *Usage
	Model            string
}

type chatRequest struct {
	Model         string    `json:"model"`
	Messages      []Message `json:"messages"`
	Stream        bool      `json:"stream"`
	StreamOptions struct {
		IncludeUsage bool `json:"include_usage"`
	} `json:"stream_options"`
}

type openaiCall struct {
	Index    int    `json:"index"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments,omitempty"`
	} `json:"function"`
}

type openaiUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

// streamChat 发起 POST /v1/chat/completions，解析 SSE 帧并发送到 out。
func streamChat(ctx context.Context, client *http.Client, baseURL, apiKey, model string, msgs []Message) (<-chan StreamEvent, <-chan error) {
	out := make(chan StreamEvent)
	errCh := make(chan error, 1)

	go func() {
		defer close(out)
		defer close(errCh)

		reqBody := chatRequest{Model: model, Messages: msgs, Stream: true}
		reqBody.StreamOptions.IncludeUsage = true
		body, err := json.Marshal(reqBody)
		if err != nil {
			errCh <- err
			return
		}
		url := strings.TrimRight(baseURL, "/") + "/chat/completions"
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			errCh <- err
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}

		resp, err := client.Do(req)
		if err != nil {
			errCh <- err
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			b, _ := io.ReadAll(resp.Body)
			errCh <- fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
			return
		}

		emit := func(ev StreamEvent) bool {
			select {
			case out <- ev:
				return true
			case <-ctx.Done():
				errCh <- ctx.Err()
				return false
			}
		}

		type callAgg struct {
			id, name, args strings.Builder
		}
		aggs := map[int]*callAgg{}
		var finish string
		var usage *Usage
		respModel := model

		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "[DONE]" {
				break
			}
			var frame struct {
				Model   string `json:"model"`
				Choices []struct {
					Delta struct {
						Content          string       `json:"content"`
						ReasoningContent string       `json:"reasoning_content"`
						ToolCalls        []openaiCall `json:"tool_calls"`
					} `json:"delta"`
					FinishReason *string `json:"finish_reason"`
				} `json:"choices"`
				Usage *openaiUsage `json:"usage"`
			}
			if err := json.Unmarshal([]byte(data), &frame); err != nil {
				continue // 跳过无法解析的帧（部分供应商会发注释帧）
			}
			if frame.Model != "" {
				respModel = frame.Model
			}
			for _, ch := range frame.Choices {
				d := ch.Delta
				if d.ReasoningContent != "" {
					if !emit(StreamEvent{ReasoningContent: d.ReasoningContent, Model: respModel}) {
						return
					}
				}
				if d.Content != "" {
					if !emit(StreamEvent{Content: d.Content, Model: respModel}) {
						return
					}
				}
				for _, tc := range d.ToolCalls {
					agg := aggs[tc.Index]
					if agg == nil {
						agg = &callAgg{}
						aggs[tc.Index] = agg
					}
					if tc.ID != "" {
						agg.id.WriteString(tc.ID)
					}
					if tc.Function.Name != "" {
						agg.name.WriteString(tc.Function.Name)
					}
					agg.args.WriteString(tc.Function.Arguments)
				}
				if ch.FinishReason != nil && *ch.FinishReason != "" {
					finish = *ch.FinishReason
				}
			}
			if frame.Usage != nil {
				usage = &Usage{PromptTokens: frame.Usage.PromptTokens, CompletionTokens: frame.Usage.CompletionTokens}
			}
		}
		if err := scanner.Err(); err != nil {
			errCh <- err
			return
		}

		// 终帧：携带按 index 聚合完成的工具调用、finish_reason 与 usage。
		indexes := make([]int, 0, len(aggs))
		for idx := range aggs {
			indexes = append(indexes, idx)
		}
		sort.Ints(indexes)
		calls := make([]ToolCall, 0, len(indexes))
		for _, idx := range indexes {
			a := aggs[idx]
			calls = append(calls, ToolCall{ID: a.id.String(), Name: a.name.String(), ArgsJSON: a.args.String()})
		}
		if len(calls) > 0 {
			finish = "tool_calls"
		}
		emit(StreamEvent{ToolCalls: calls, FinishReason: finish, Usage: usage, Model: respModel})
	}()

	return out, errCh
}

// mockOpenAI 模拟 OpenAI 兼容的流式接口（含 reasoning_content、content 与 usage 终帧）。
func mockOpenAI() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		write := func(v any) {
			payload, _ := json.Marshal(v)
			fmt.Fprintf(w, "data: %s\n\n", payload)
			if flusher != nil {
				flusher.Flush()
			}
		}
		write(map[string]any{"model": "deepseek-chat", "choices": []any{map[string]any{
			"delta": map[string]string{"reasoning_content": "先组织一下回答。"},
		}}})
		for _, part := range []string{"你好，", "这是", "流式", "响应。"} {
			write(map[string]any{"model": "deepseek-chat", "choices": []any{map[string]any{
				"delta": map[string]string{"content": part},
			}}})
		}
		write(map[string]any{"model": "deepseek-chat", "choices": []any{map[string]any{
			"delta": map[string]string{}, "finish_reason": "stop",
		}}, "usage": map[string]int{"prompt_tokens": 12, "completion_tokens": 8}})
		fmt.Fprint(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
}

func main() {
	baseURL := os.Getenv("LLM_BASE_URL")
	apiKey := os.Getenv("LLM_API_KEY")
	model := os.Getenv("LLM_MODEL")
	if model == "" {
		model = "deepseek-chat"
	}

	if baseURL == "" {
		mock := mockOpenAI()
		defer mock.Close()
		baseURL = mock.URL
		fmt.Println("[mock] 使用本地模拟 LLM；设置 LLM_BASE_URL/LLM_API_KEY 可调用真实模型")
	} else {
		fmt.Printf("[real] 调用 %s model=%s\n", baseURL, model)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	stream, errCh := streamChat(ctx, &http.Client{}, baseURL, apiKey, model, []Message{
		{Role: "user", Content: "用一句话介绍 Go 的 channel"},
	})

	var content strings.Builder
	for ev := range stream {
		if ev.ReasoningContent != "" {
			fmt.Print("[reasoning] ", ev.ReasoningContent)
		}
		if ev.Content != "" {
			if content.Len() == 0 {
				fmt.Print("\nassistant> ")
			}
			content.WriteString(ev.Content)
			fmt.Print(ev.Content)
		}
		if ev.ToolCalls != nil {
			for _, tc := range ev.ToolCalls {
				fmt.Printf("\n[tool_call] id=%s name=%s args=%s", tc.ID, tc.Name, tc.ArgsJSON)
			}
		}
		if ev.Usage != nil {
			fmt.Printf("\n[usage] prompt_tokens=%d completion_tokens=%d finish_reason=%s model=%s\n",
				ev.Usage.PromptTokens, ev.Usage.CompletionTokens, ev.FinishReason, ev.Model)
		}
	}
	if err := <-errCh; err != nil && !errors.Is(err, context.Canceled) {
		panic(err)
	}
}
