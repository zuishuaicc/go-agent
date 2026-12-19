# 工作流引擎：YAML 编排与审批

有些任务不是"一次对话"能搞定的，而是固定流程：检索资料 → 写周报 → 人工审批 → 发送。工作流引擎让用户用 YAML 描述流程，由引擎自动执行、支持条件分支/并行/子流程，遇到需要人确认的节点就暂停，审批后从断点恢复。对应源码：`internal/workflow/`、`internal/service/workflowsvc.go`。

## ① DSL：用 YAML 描述流程

一个例子：

```yaml
name: 周报生成
desc: 检索团队资料生成周报并人工审批
input: [topic, author]
out: send
nodes:
  - key: search
    type: kb
    kb_id: 1
    query: "{{topic}} 最新进展"

  - key: write
    type: llm
    prompt: |
      根据资料撰写周报。资料：{{search.result}}
      作者：{{author}}
    model: deepseek-chat

  - key: audit
    type: human
    prompt: "请审批周报：{{write.result}}"

  - key: send
    type: tool
    tool_code: http_client
    args:
      url: "https://example.com/webhook"
edges: [search, write, audit, send]
```

顶层字段：

| 字段 | 说明 |
|---|---|
| `name` / `desc` | 名称、描述 |
| `input` | 声明需要哪些入参（运行时从输入 map 取值放入 state） |
| `nodes` | 节点列表，每个节点有唯一 `key` 和 `type` |
| `edges` | 边：支持线性简写 `[a, b, c]` 或结构化 `[{from: a, to: b}]`；省略时按节点声明顺序线性连接 |
| `out` | 指定最终输出取哪个节点的 result（默认最后） |

**节点类型**（`Node.Type`）：

| type | 作用 | 关键字段 |
|---|---|---|
| `llm` | 调模型生成文本（非流式） | `prompt`（支持 <code v-pre>{{变量}}</code> 模板）、`model`（模型别名，空用默认） |
| `tool` | 调用工具执行器 | `tool_code`、`args`（值支持模板插值） |
| `kb` | 检索知识库 | `kb_id`、`query` |
| `condition` | 条件分支 | `expr` 布尔表达式（expr-lang 对 state 求值）、`then`、`else` |
| `parallel` | 并行分支 | `branches: [节点key...]` |
| `human` | 人工审批（HITL） | `prompt` |
| `subflow` | 调用另一个工作流 | `workflow`（子工作流 ID） |

每个节点还有 `timeout_s` 单节点超时（秒）。

## ② 解析与静态校验

`ParseDSL(text)` 做 YAML 反序列化 + `Validate()`。校验规则：

1. `name` 必填、至少一个节点；
2. 节点 `key` 必填且不能重复；
3. `type` 必须是合法类型；
4. `edges` 引用的节点必须存在；
5. **DFS 染色判环**，不允许循环（`condition` 的 then/else 也视为后继）；
6. 省略 `edges` 时自动线性连接。

前端 API `POST /api/v1/workflows/validate` 可在保存前调用校验，把错误直接提示给用户。核心判环代码不复杂，建议读一下 `dsl.go` 的 `checkCycle`。

## ③ 执行引擎：状态机主循环

`internal/workflow/engine.go` 核心思想：**state 是一个 map**，存放入参和每个节点的输出，后续节点用 <code v-pre>{{节点key}}</code> 引用。

```go
func (e *Engine) drive(ctx context.Context, d *DSL, start string, state map[string]any) (*ExecResult, map[string]model.WorkflowStepRun, error) {
    steps := map[string]model.WorkflowStepRun{}
    cur := start
    // 防呆上限：节点数的 2 倍 + 8，防止条件分支反复横跳
    for i := 0; i < len(d.Nodes)*2+8 && cur != ""; i++ {
        n := e.node(d, cur)
        res, cond, wait, err := e.executeNode(ctx, d, n, state)

        steps[cur] = e.snapshot(n, res, err)    // 每步快照（用于持久化和恢复）
        if err != nil {
            return &ExecResult{Status: model.RunStatusFailed, Error: err.Error(), Output: state}, steps, nil
        }
        if wait {   // human 节点：暂停，等审批后 Resume
            return &ExecResult{Status: model.RunStatusWaiting, WaitKey: cur, Output: state}, steps, nil
        }
        state[cur] = res                        // 结果写入 state，供 {{cur}} 引用
        cur = d.Next(cur, cond)                 // 沿边找下一个节点（condition 走 then/else）
    }
    return &ExecResult{Status: model.RunStatusSucceeded, Output: state}, steps, nil
}
```

节点分发：

```go
switch n.Type {
case "llm":       return e.runLLM(ctx, n, state)
case "tool":      return e.runTool(ctx, n, state)
case "kb":        return e.runKB(ctx, n, state)
case "condition": ok, err := evalExpr(n.Expr, state); return nil, ok, false, err
case "parallel":  return e.runParallel(ctx, d, n, state)
case "human":     return RenderTemplate(n.Prompt, state), false, true, nil  // wait=true
case "subflow":   return e.runSubflow(ctx, n, state)
}
```

模板渲染 <code v-pre>RenderTemplate("你好 {{user}}", state)</code> 就是把 <code v-pre>{{key}}</code> 替换成 state 里的值；LLM 调用的结果格式约定为可访问 `.result`（<code v-pre>{{search.result}}</code>）。

并行节点：并行执行各分支，收集结果放入 state；子流程通过 service 注入的 `SubRunner` 递归执行，避免包循环依赖。

## ④ HITL 人工审批：暂停与恢复

**HITL（Human-In-The-Loop，人在回路）**：高风险动作（发邮件、改数据库）前必须人点确认。

流程：

```text
Run：
  service 解析 DSL → engine.Run → 执行到 human 节点返回 waiting_approval + WaitKey
  → 持久化 workflow_runs：status=waiting_approval、input、已完成 steps 快照
  → 返回给前端，页面显示"待审批"

Approve(approved=true)：
  → 校验 run 状态是 waiting
  → 回放 state：input + 所有 succeeded 步骤的 output 反序列化回 state
  → state["approved"] = true
  → engine.Resume(dsl, state)：从 human 节点之后继续执行
  → 更新 run 状态 succeeded/failed，写入 finished_at

Approve(approved=false)：
  → 不恢复执行，直接标记 canceled，输出 {"approved": false}
```

`Resume` 的关键点（源码注释强调）：不能从 human 节点本身开始 drive，否则 `executeNode` 又返回 wait=true 再次暂停，必须从 `d.Next(waitKey, true)` 开始。

接口：

```text
POST /api/v1/workflows           创建（name/desc/dsl）
PUT  /api/v1/workflows/:id       更新
POST /api/v1/workflows/validate  仅校验 DSL
POST /api/v1/workflows/run       执行 {workflow_id, input}
GET  /api/v1/workflows/runs      运行历史
GET  /api/v1/workflows/runs/:id  运行详情（含 steps/state）
POST /api/v1/workflows/runs/:id/approve   {approved: true/false}
```

## ⑤ 依赖注入：不重复造轮子

工作流节点复用现有组件（`main.go`）：

```go
svcs.Workflow.SetEngine(workflow.New(workflow.Deps{
    Gateway:      gateway,                     // llm 节点
    Tools:        executor,                    // tool 节点
    RAG:          ragEngine,                   // kb 节点
    ResolveModel: svcs.ResolveModelByAlias,    // alias -> 描述符
    GetKB:        ...,
    SubRunner:    svcs.Workflow.SubflowRunner(),
}))
```

引擎只依赖接口/回调，不直接查库；查库和权限校验在 service 层。

## ⑥ 本章验收

1. 前端进入「工作流」新建一个线性流程（或直接用上面的示例改一下 `kb_id`），点校验应通过；
2. 运行后如果包含 `human` 节点，状态显示等待审批；
3. 在运行记录里点「通过」，流程继续执行并变成 succeeded；点「驳回」变成 canceled；
4. 故意写一个带环的 DSL（`edges: [{from: a, to: b}, {from: b, to: a}]`），校验应报 cycle 错误。

## ⑦ 常见坑

| 问题 | 原因 | 解决 |
|---|---|---|
| 校验报 unknown node | edges 里 key 写错 | 核对节点 key |
| <code v-pre>{{search.result}}</code> 取不到值 | 节点输出的字段名不是 result | 先看运行详情里该节点的 output 结构 |
| LLM 节点报模型不存在 | 模型别名写错 | 用管理后台里存在的 chat 模型别名 |
| 审批后没有继续 | run 不是 waiting 状态 / 非创建者审批 | 检查 run 状态和用户权限 |
| `condition` 表达式报错 | expr 语法/变量名错误 | 用简单表达式先测试，如 `approved == true` |

下一章接入外部生态：[MCP 与 A2A](/guide/mcp-a2a)。
