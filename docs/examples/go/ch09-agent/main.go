// 第 9 章完整可运行示例：最小 ReAct 循环（模型 -> 工具 -> 模型 -> 最终回答）。
// 用脚本化 LLM 模拟“模型决定调用工具”的过程，因此不需要 API Key。
// 运行：go run ./ch09-agent
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	Name             string     `json:"name,omitempty"`
}

const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

type LLM interface {
	Chat(ctx context.Context, messages []Message) (Message, error)
}

type ToolFunc func(ctx context.Context, args string) (string, error)

type Agent struct {
	llm      LLM
	tools    map[string]ToolFunc
	maxSteps int
}

func New(llm LLM, maxSteps int) *Agent {
	return &Agent{llm: llm, tools: make(map[string]ToolFunc), maxSteps: maxSteps}
}

func (a *Agent) RegisterTool(name string, fn ToolFunc) {
	a.tools[name] = fn
}

// Run 执行 ReAct 循环：调用模型；没有工具调用就直接返回；有则执行工具并继续下一轮。
func (a *Agent) Run(ctx context.Context, input string) (string, error) {
	messages := []Message{{Role: RoleUser, Content: input}}

	for step := 1; step <= a.maxSteps; step++ {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		default:
		}

		msg, err := a.llm.Chat(ctx, messages)
		if err != nil {
			return "", err
		}
		messages = append(messages, msg)
		fmt.Printf("[step %d] assistant content=%q tool_calls=%d\n", step, msg.Content, len(msg.ToolCalls))

		if len(msg.ToolCalls) == 0 {
			return msg.Content, nil
		}

		for _, call := range msg.ToolCalls {
			fn, ok := a.tools[call.Name]
			result := ""
			if !ok {
				result = fmt.Sprintf(`{"error":"unknown tool: %s"}`, call.Name)
			} else {
				out, err := fn(ctx, call.ArgsJSON)
				if err != nil {
					result = fmt.Sprintf(`{"error":%q}`, err.Error())
				} else {
					result = out
				}
			}
			fmt.Printf("[step %d] tool=%s args=%s result=%s\n", step, call.Name, call.ArgsJSON, result)
			messages = append(messages, Message{Role: RoleTool, Content: result, ToolCallID: call.ID})
		}
	}
	return "", fmt.Errorf("agent stopped: max steps (%d) reached", a.maxSteps)
}

// ScriptedLLM 按预设脚本返回消息，用来代替真实大模型。
type ScriptedLLM struct {
	replies []Message
	index   int
}

func (s *ScriptedLLM) Chat(ctx context.Context, messages []Message) (Message, error) {
	select {
	case <-ctx.Done():
		return Message{}, ctx.Err()
	default:
	}
	if s.index >= len(s.replies) {
		return Message{}, errors.New("scripted llm: no more replies")
	}
	reply := s.replies[s.index]
	s.index++
	return reply, nil
}

type addArgs struct {
	A int `json:"a"`
	B int `json:"b"`
}

func main() {
	llm := &ScriptedLLM{replies: []Message{
		{
			Role: RoleAssistant,
			ToolCalls: []ToolCall{
				{ID: "call_1", Name: "add", ArgsJSON: `{"a":123,"b":456}`},
			},
		},
		{
			Role:    "assistant",
			Content: "计算完成：123 + 456 = 579。",
		},
	}}

	agent := New(llm, 5)
	agent.RegisterTool("add", func(ctx context.Context, args string) (string, error) {
		var a addArgs
		if err := json.Unmarshal([]byte(args), &a); err != nil {
			return "", fmt.Errorf("invalid args: %w", err)
		}
		return fmt.Sprintf("%d", a.A+a.B), nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	answer, err := agent.Run(ctx, "帮我计算 123 + 456")
	fmt.Println("final answer:", strings.TrimSpace(answer), "err:", err)
}
