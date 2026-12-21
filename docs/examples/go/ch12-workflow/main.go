// 第 12 章完整可运行示例：与真实 internal/workflow 同构的 YAML DSL 引擎。
// 支持 nodes/edges、condition 分支、parallel 并行、human 审批暂停/恢复、循环校验与 context 超时。
// 为了让示例离线可跑，llm/tool/kb 节点使用本地桩函数；真实项目通过 Deps 注入 LLM 网关、工具执行器与 RAG 引擎。
// 运行：
//   AUTO_APPROVE=1 go run ./ch12-workflow
// 或手动输入 y/n 体验审批。
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/expr-lang/expr"
	"gopkg.in/yaml.v3"
)

// DSL 与 backend/internal/workflow/dsl.go 的字段保持一致。
type DSL struct {
	Name   string   `yaml:"name"`
	Desc   string   `yaml:"desc"`
	Input  []string `yaml:"input"`
	Nodes  []Node   `yaml:"nodes"`
	Edges  EdgeList `yaml:"edges"`
	OutKey string   `yaml:"out"`
}

type Node struct {
	Key      string         `yaml:"key"`
	Type     string         `yaml:"type"`
	Prompt   string         `yaml:"prompt"`
	Model    string         `yaml:"model"`
	KbID     int64          `yaml:"kb_id"`
	Query    string         `yaml:"query"`
	ToolCode string         `yaml:"tool_code"`
	Args     map[string]any `yaml:"args"`
	Expr     string         `yaml:"expr"`
	Then     string         `yaml:"then"`
	Else     string         `yaml:"else"`
	Branches []string       `yaml:"branches"`
	Workflow int64          `yaml:"workflow"`
	TimeoutS int            `yaml:"timeout_s"`
}

type Edge struct {
	From  string `yaml:"from"`
	To    string `yaml:"to"`
	Label string `yaml:"label"`
}

type EdgeList []Edge

// UnmarshalYAML 兼容 edges: [a,b,c] 与 edges: [{from: a, to: b}]。
func (l *EdgeList) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.SequenceNode && len(value.Content) > 0 &&
		value.Content[0].Kind == yaml.MappingNode {
		var es []Edge
		if err := value.Decode(&es); err != nil {
			return err
		}
		*l = es
		return nil
	}
	var keys []string
	if err := value.Decode(&keys); err != nil {
		return err
	}
	es := make([]Edge, 0, max(len(keys)-1, 0))
	for i := 0; i+1 < len(keys); i++ {
		es = append(es, Edge{From: keys[i], To: keys[i+1]})
	}
	*l = es
	return nil
}

func (d *DSL) Validate() error {
	if d.Name == "" {
		return errors.New("name is required")
	}
	if len(d.Nodes) == 0 {
		return errors.New("at least one node")
	}
	keys := map[string]bool{}
	for i := range d.Nodes {
		n := &d.Nodes[i]
		if n.Key == "" {
			return fmt.Errorf("node[%d] key required", i)
		}
		if keys[n.Key] {
			return fmt.Errorf("duplicate node key: %s", n.Key)
		}
		keys[n.Key] = true
		if !validNodeType(n.Type) {
			return fmt.Errorf("node %s: unknown type %q", n.Key, n.Type)
		}
	}
	if len(d.Edges) == 0 && len(d.Nodes) > 1 {
		for i := 0; i+1 < len(d.Nodes); i++ {
			d.Edges = append(d.Edges, Edge{From: d.Nodes[i].Key, To: d.Nodes[i+1].Key})
		}
	}
	for _, e := range d.Edges {
		if !keys[e.From] || !keys[e.To] {
			return fmt.Errorf("edge %s->%s references unknown node", e.From, e.To)
		}
	}
	return d.checkCycle()
}

func (d *DSL) checkCycle() error {
	adj := map[string][]string{}
	for _, e := range d.Edges {
		adj[e.From] = append(adj[e.From], e.To)
	}
	for i := range d.Nodes {
		n := &d.Nodes[i]
		if n.Type == "condition" {
			if n.Then != "" {
				adj[n.Key] = append(adj[n.Key], n.Then)
			}
			if n.Else != "" {
				adj[n.Key] = append(adj[n.Key], n.Else)
			}
		}
	}
	const white, gray, black = 0, 1, 2
	color := map[string]int{}
	var dfs func(string) error
	dfs = func(k string) error {
		color[k] = gray
		for _, next := range adj[k] {
			switch color[next] {
			case gray:
				return fmt.Errorf("cycle detected at node %s", next)
			case white:
				if err := dfs(next); err != nil {
					return err
				}
			}
		}
		color[k] = black
		return nil
	}
	for i := range d.Nodes {
		if color[d.Nodes[i].Key] == white {
			if err := dfs(d.Nodes[i].Key); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *DSL) Next(key string, condResult bool) string {
	for i := range d.Nodes {
		n := &d.Nodes[i]
		if n.Key == key && n.Type == "condition" {
			target := n.Else
			if condResult {
				target = n.Then
			}
			if target != "" {
				return target
			}
		}
	}
	for _, e := range d.Edges {
		if e.From == key {
			return e.To
		}
	}
	return ""
}

func (d *DSL) StartKey() string {
	if len(d.Edges) > 0 {
		return d.Edges[0].From
	}
	return d.Nodes[0].Key
}

func validNodeType(t string) bool {
	switch t {
	case "llm", "tool", "kb", "condition", "parallel", "human", "subflow":
		return true
	}
	return false
}

func RenderTemplate(tpl string, state map[string]any) string {
	out := tpl
	for k, v := range state {
		out = strings.ReplaceAll(out, "{{"+k+"}}", fmt.Sprint(v))
	}
	return out
}

type ExecResult struct {
	Status  string
	Output  map[string]any
	WaitKey string
	Error   string
}

type Engine struct {
	tools map[string]func(context.Context, map[string]any) (string, error)
}

func (e *Engine) Run(ctx context.Context, d *DSL, input map[string]any) (*ExecResult, error) {
	state := map[string]any{}
	for k, v := range input {
		state[k] = v
	}
	return e.drive(ctx, d, d.StartKey(), state)
}

// Resume 从 human 节点的下一节点继续，避免再次停在审批节点。
func (e *Engine) Resume(ctx context.Context, d *DSL, state map[string]any) (*ExecResult, error) {
	var waitKey string
	for i := range d.Nodes {
		if d.Nodes[i].Type == "human" {
			waitKey = d.Nodes[i].Key
			break
		}
	}
	if waitKey == "" {
		return nil, errors.New("no human node to resume")
	}
	return e.drive(ctx, d, d.Next(waitKey, true), state)
}

func (e *Engine) drive(ctx context.Context, d *DSL, start string, state map[string]any) (*ExecResult, error) {
	cur := start
	for i := 0; i < len(d.Nodes)*2+8 && cur != ""; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n := node(d, cur)
		if n == nil {
			return nil, fmt.Errorf("node %q not found", cur)
		}
		fmt.Printf("== node %s ==\n", n.Key)
		val, cond, wait, err := e.executeNode(ctx, d, n, state)
		if err != nil {
			return &ExecResult{Status: "failed", Error: err.Error(), Output: state}, nil
		}
		if wait {
			return &ExecResult{Status: "waiting_approval", WaitKey: cur, Output: state}, nil
		}
		if n.Type != "condition" {
			state[n.Key] = val
		}
		cur = d.Next(cur, cond)
	}
	return &ExecResult{Status: "succeeded", Output: state}, nil
}

func node(d *DSL, key string) *Node {
	for i := range d.Nodes {
		if d.Nodes[i].Key == key {
			return &d.Nodes[i]
		}
	}
	return nil
}

func (e *Engine) executeNode(ctx context.Context, d *DSL, n *Node, state map[string]any) (any, bool, bool, error) {
	if n.TimeoutS > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(n.TimeoutS)*time.Second)
		defer cancel()
	}
	switch n.Type {
	case "tool":
		h, ok := e.tools[n.ToolCode]
		if !ok {
			return nil, false, false, fmt.Errorf("unknown tool: %s", n.ToolCode)
		}
		args := map[string]any{}
		for k, v := range n.Args {
			if s, ok := v.(string); ok {
				args[k] = RenderTemplate(s, state)
			} else {
				args[k] = v
			}
		}
		out, err := h(ctx, args)
		return out, false, false, err
	case "condition":
		ok, err := evalExpr(n.Expr, state)
		fmt.Printf("condition %s => %v\n", n.Expr, ok)
		return nil, ok, false, err
	case "human":
		return RenderTemplate(n.Prompt, state), false, true, nil
	case "parallel":
		return e.runParallel(ctx, d, n, state)
	case "llm":
		// 示例用桩：真实项目注入 llm.Gateway 调用。
		return "（示例 LLM 输出）" + RenderTemplate(n.Prompt, state), false, false, nil
	case "kb":
		return fmt.Sprintf("（示例检索 kb_id=%d query=%s）", n.KbID, RenderTemplate(n.Query, state)), false, false, nil
	case "subflow":
		return nil, false, false, errors.New("subflow 需要 service 层注入 SubRunner，示例未启用")
	default:
		return nil, false, false, fmt.Errorf("unsupported node type: %s", n.Type)
	}
}

func (e *Engine) runParallel(ctx context.Context, d *DSL, n *Node, state map[string]any) (any, bool, bool, error) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	out := map[string]any{}
	var firstErr error
	for _, key := range n.Branches {
		bn := node(d, key)
		if bn == nil {
			continue
		}
		wg.Add(1)
		go func(bn *Node) {
			defer wg.Done()
			val, _, _, err := e.executeNode(ctx, d, bn, state)
			mu.Lock()
			defer mu.Unlock()
			if err != nil && firstErr == nil {
				firstErr = err
			}
			out[bn.Key] = val
		}(bn)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, false, false, firstErr
	}
	return out, false, false, nil
}

func evalExpr(expression string, state map[string]any) (bool, error) {
	if expression == "" {
		return true, nil
	}
	program, err := expr.Compile(expression, expr.Env(state), expr.AsBool(), expr.DisableAllBuiltins())
	if err != nil {
		return false, fmt.Errorf("expr compile: %w", err)
	}
	out, err := expr.Run(program, state)
	if err != nil {
		return false, fmt.Errorf("expr run: %w", err)
	}
	ok, _ := out.(bool)
	return ok, nil
}

func askApproval(ctx context.Context) (bool, error) {
	if os.Getenv("AUTO_APPROVE") == "1" {
		fmt.Println("approval auto-approved by AUTO_APPROVE=1")
		return true, nil
	}
	fmt.Print("approve? (y/n): ")
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		ch <- result{line: line, err: err}
	}()
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case r := <-ch:
		if r.err != nil {
			return false, r.err
		}
		answer := strings.ToLower(strings.TrimSpace(r.line))
		return answer == "y" || answer == "yes", nil
	}
}

func main() {
	data, err := os.ReadFile("ch12-workflow/workflow.yaml")
	if err != nil {
		panic(err)
	}
	var wf DSL
	if err := yaml.Unmarshal(data, &wf); err != nil {
		panic(err)
	}
	if err := wf.Validate(); err != nil {
		panic(err)
	}

	engine := &Engine{tools: map[string]func(context.Context, map[string]any) (string, error){
		"collect": func(ctx context.Context, args map[string]any) (string, error) {
			count := 3
			fmt.Printf("collect: 收集到 %d 条日报记录（topic=%v）\n", count, args["topic"])
			return fmt.Sprintf("%d", count), nil
		},
		"publish": func(ctx context.Context, args map[string]any) (string, error) {
			if fmt.Sprint(args["approved"]) != "true" {
				return "", errors.New("publish requires approval")
			}
			fmt.Printf("publish: 已发布 %v 条记录\n", args["records"])
			return "published", nil
		},
		"skip": func(ctx context.Context, args map[string]any) (string, error) {
			fmt.Println("skip: 没有可发布的记录")
			return "skipped", nil
		},
	}}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	input := map[string]any{"topic": "Go Agent 教学", "author": "alice", "count": 3}
	res, err := engine.Run(ctx, &wf, input)
	if err != nil {
		panic(err)
	}
	if res.Status == "waiting_approval" {
		fmt.Printf("waiting approval at node %s\n", res.WaitKey)
		ok, err := askApproval(ctx)
		if err != nil {
			panic(err)
		}
		if !ok {
			fmt.Println("approval rejected, workflow canceled")
			return
		}
		res.Output["approved"] = true
		res, err = engine.Resume(ctx, &wf, res.Output)
		if err != nil {
			panic(err)
		}
	}
	if res.Status == "failed" {
		panic(res.Error)
	}
	fmt.Println("workflow finished:", wf.Name)
}
