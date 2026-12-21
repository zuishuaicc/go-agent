// 第 8 章完整可运行示例：工具注册表、JSON Schema 定义、统一执行器、超时与 panic recover。
// 结构与 backend/internal/tool 对齐：
//   BuiltinHandler(ctx, args map[string]any, raw string) (string, error)
//   Registry：Register / Get / Codes
//   Executor.Invoke 返回 ToolResult{Output, Elapsed, Status, ToolName}
// 运行：go run ./ch08-tools
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/expr-lang/expr"
)

type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type BuiltinHandler func(ctx context.Context, args map[string]any, raw string) (string, error)

type Registry interface {
	Register(code string, h BuiltinHandler)
	Get(code string) (BuiltinHandler, bool)
	Codes() []string
}

type registry struct {
	mu       sync.RWMutex
	handlers map[string]BuiltinHandler
}

func NewRegistry() Registry {
	return &registry{handlers: map[string]BuiltinHandler{}}
}

func (r *registry) Register(code string, h BuiltinHandler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers[code] = h
}

func (r *registry) Get(code string) (BuiltinHandler, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.handlers[code]
	return h, ok
}

func (r *registry) Codes() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	codes := make([]string, 0, len(r.handlers))
	for code := range r.handlers {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return codes
}

// ToolResult 工具执行结果（含指标，供事件流与 trace 使用）。
type ToolResult struct {
	Output   string `json:"output"`
	Elapsed  int64  `json:"elapsed_ms"`
	Status   string `json:"status"` // ok/error/timeout
	ToolName string `json:"tool"`
}

type Executor struct {
	reg            Registry
	defs           map[string]ToolDef
	defaultTimeout time.Duration
}

func NewExecutor(reg Registry, defs map[string]ToolDef, timeout time.Duration) *Executor {
	return &Executor{reg: reg, defs: defs, defaultTimeout: timeout}
}

func (e *Executor) List() []ToolDef {
	out := make([]ToolDef, 0, len(e.defs))
	for _, code := range e.reg.Codes() {
		if d, ok := e.defs[code]; ok {
			out = append(out, d)
		}
	}
	return out
}

// Invoke 统一执行管道：超时 context -> panic recover -> 查 handler -> 解析 argsJSON -> 结构化返回。
func (e *Executor) Invoke(ctx context.Context, name, argsJSON string) (res ToolResult) {
	start := time.Now()
	res = ToolResult{ToolName: name}
	defer func() {
		res.Elapsed = time.Since(start).Milliseconds()
	}()

	timeout := e.defaultTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	defer func() {
		if r := recover(); r != nil {
			res.Output = fmt.Sprintf(`{"error":"tool panic: %v"}`, r)
			res.Status = "error"
		}
	}()

	handler, ok := e.reg.Get(name)
	if !ok {
		res.Output = fmt.Sprintf(`{"error":"unknown tool: %s"}`, name)
		res.Status = "error"
		return res
	}

	var args map[string]any
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil && argsJSON != "" {
		res.Output = fmt.Sprintf(`{"error":"invalid tool args json: %v"}`, err)
		res.Status = "error"
		return res
	}

	out, err := handler(runCtx, args, argsJSON)
	if err == nil {
		res.Status = "ok"
		res.Output = out
		return res
	}
	if runCtx.Err() != nil {
		res.Status = "timeout"
	} else {
		res.Status = "error"
	}
	if out == "" {
		out = fmt.Sprintf(`{"error": %q}`, err.Error())
	}
	res.Output = out
	return res
}

// runCalculator 与 backend/internal/tool/builtin_simple.go 一致：expr-lang 沙箱求值。
func runCalculator(_ context.Context, args map[string]any, _ string) (string, error) {
	expression, _ := args["expression"].(string)
	if expression == "" {
		return "", errors.New("expression is required")
	}
	program, err := expr.Compile(expression, expr.AsFloat64(), expr.DisableAllBuiltins())
	if err != nil {
		return "", fmt.Errorf("invalid expression: %v", err)
	}
	out, err := expr.Run(program, nil)
	if err != nil {
		return "", fmt.Errorf("evaluate: %v", err)
	}
	val, ok := out.(float64)
	if !ok {
		return "", errors.New("expression must be numeric")
	}
	if val == math.Trunc(val) {
		return strconv.FormatFloat(val, 'f', -1, 64), nil
	}
	return strconv.FormatFloat(val, 'f', 6, 64), nil
}

func main() {
	reg := NewRegistry()
	reg.Register("calculator", runCalculator)
	reg.Register("panic_demo", func(ctx context.Context, args map[string]any, raw string) (string, error) {
		panic("boom from tool")
	})

	defs := map[string]ToolDef{
		"calculator": {
			Name:        "calculator",
			Description: "执行四则运算表达式求值，输入合法的数学表达式",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"expression": map[string]any{"type": "string", "description": "数学表达式"},
				},
				"required": []string{"expression"},
			},
		},
		"panic_demo": {
			Name:        "panic_demo",
			Description: "演示 panic 兜底",
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}

	exec := NewExecutor(reg, defs, 3*time.Second)
	rawDefs, _ := json.MarshalIndent(exec.List(), "", "  ")
	fmt.Println("tool definitions:")
	fmt.Println(string(rawDefs))

	ctx := context.Background()
	res := exec.Invoke(ctx, "calculator", `{"expression":"(1+2)*3"}`)
	fmt.Printf("calculator((1+2)*3) => output=%s status=%s elapsed_ms=%d\n", res.Output, res.Status, res.Elapsed)

	res = exec.Invoke(ctx, "calculator", `{"expression":""}`)
	fmt.Printf("calculator(empty) => output=%s status=%s\n", res.Output, res.Status)

	res = exec.Invoke(ctx, "panic_demo", `{}`)
	fmt.Printf("panic_demo => output=%s status=%s\n", res.Output, res.Status)

	res = exec.Invoke(ctx, "not_exist", `{}`)
	fmt.Printf("not_exist => output=%s status=%s\n", res.Output, res.Status)
}
