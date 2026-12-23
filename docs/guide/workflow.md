# 工作流引擎：YAML 编排与审批

有些任务不是"一次对话"能搞定的，而是固定流程：检索资料 → 写周报 → 人工审批 → 保存归档。工作流引擎让用户用 YAML 描述流程，由引擎自动执行、支持条件分支/并行/子流程，遇到需要人确认的节点就暂停，审批后从断点恢复。对应源码：`internal/workflow/`、`internal/service/workflowsvc.go`。

## ① DSL：用 YAML 描述流程

一个例子：

```yaml
name: 周报生成
desc: 检索团队资料生成周报，人工审批后保存归档
input: [topic, author]
out: archive
nodes:
  - key: search
    type: kb
    kb_id: 1
    query: "{{topic}} 最新进展"

  - key: write
    type: llm
    prompt: |
      根据资料撰写周报。资料：{{search}}
      作者：{{author}}
    model: deepseek-chat

  - key: audit
    type: human
    prompt: "请审批周报：{{write}}"

  - key: archive
    type: tool
    tool_code: file_ops
    args:
      operation: save
      path: "weekly-report.md"
      content: "{{write}}"
edges: [search, write, audit, archive]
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

前端 API `POST /api/v1/workflows/validate` 可在保存前调用校验，把错误直接提示给用户。完整 `internal/workflow/dsl.go`（DSL 结构、`ParseDSL`、`Validate`、`Next` 与 `checkCycle`）：

> **依赖安装**：本文件导入了第三方包 `gopkg.in/yaml.v3`（`v3.0.1`）。自己新建模块时，先执行 `go get gopkg.in/yaml.v3@v3.0.1` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/workflow/dsl.go

## ③ 执行引擎：状态机主循环

`internal/workflow/engine.go` 核心思想：**state 是一个 map**，存放入参和每个节点的输出，后续节点用 <code v-pre>{{节点key}}</code> 引用。完整源码：

> **依赖安装**：本文件导入了第三方包 `github.com/expr-lang/expr`（`v1.17.8`）。自己新建模块时，先执行 `go get github.com/expr-lang/expr@v1.17.8` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/workflow/engine.go

模板渲染 <code v-pre>RenderTemplate("你好 {{user}}", state)</code> 就是把 <code v-pre>{{key}}</code> 替换成 state 里的值；key 是节点 `key` 或 `input` 声明的入参名（如 <code v-pre>{{search}}</code>、<code v-pre>{{topic}}</code>），非字符串值会按 YAML 序列化。**不支持** <code v-pre>{{node.result}}</code> 这种属性访问写法。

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

运行与审批编排的完整实现 `internal/service/workflowsvc.go`（运行创建、state 快照、审批校验、恢复/取消、子流程回调）：

> **依赖安装**：本文件导入了第三方包 `gorm.io/datatypes`（`v1.2.7`）、`gorm.io/gorm`（`v1.30.0`）。自己新建模块时，先执行 `go get gorm.io/datatypes@v1.2.7 gorm.io/gorm@v1.30.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/service/workflowsvc.go

## ⑤ 依赖注入：不重复造轮子

工作流节点复用现有组件（`main.go`，完整入口见工程骨架章节）：

```go
svcs.Workflow.SetEngine(workflow.New(workflow.Deps{
	Gateway:      gateway,
	Tools:        executor,
	RAG:          ragEngine,
	ResolveModel: svcs.ResolveModelByAlias,
	GetKB:        svcs.Workflow.GetWorkflowLookup(),
	SubRunner:    svcs.Workflow.SubflowRunner(),
}))
```

引擎只依赖接口/回调，不直接查库；查库和权限校验在 service 层。

## ⑥ 本章验收

> 以下验收基于**完整后端** + 前端（`backend/` 已补全、容器与迁移已完成、已配置对话模型；若只跑独立示例，见本章末尾的 `ch12-workflow`）。

1. 前端进入「工作流」新建一个线性流程（或直接用上面的示例：把 `kb_id` 改成你的知识库 ID、`model` 改成已配置的 chat 模型别名），点校验应通过；
2. 运行后如果包含 `human` 节点，状态显示等待审批；
3. 在运行记录里点「通过」，流程继续执行并变成 succeeded，`file_ops` 节点会把周报保存到后端启动目录下的 `data/files/weekly-report.md`；点「驳回」变成 canceled；
4. 故意写一个带环的 DSL（`edges: [{from: a, to: b}, {from: b, to: a}]`），校验应报 cycle 错误。

## ⑦ 常见坑

| 问题 | 原因 | 解决 |
|---|---|---|
| 校验报 unknown node | edges 里 key 写错 | 核对节点 key |
| <code v-pre>{{search}}</code> 取不到值 | 节点 key / 入参名写错，或用了不支持的 <code v-pre>{{search.result}}</code> 写法 | 确认模板里的名字与节点 key 或 `input` 入参名一致；先看运行详情里该节点的 output |
| LLM 节点报模型不存在 | 模型别名写错 | 用左侧导航「模型管理」里存在的 chat 模型别名 |
| 审批后没有继续 | run 不是 waiting 状态 / 非创建者审批 | 检查 run 状态和用户权限 |
| `condition` 表达式报错 | expr 语法/变量名错误 | 用简单表达式先测试，如 `approved == true` |

## 本章完整可运行代码

完整示例位于 `docs/examples/go/ch12-workflow/`，使用与真实源码一致的 `nodes` / `edges` DSL（`tool`、`condition`、`human` 节点），包含 YAML 解析与静态校验、条件分支、人工审批暂停/恢复、循环保护和 context 超时。示例依赖 `github.com/expr-lang/expr` 与 `gopkg.in/yaml.v3`（统一模块已声明；自己建模块时执行 `go get github.com/expr-lang/expr@v1.17.8 gopkg.in/yaml.v3@v3.0.1`）：

```bash
cd docs/examples/go
go mod download   # 首次拉代码后执行
AUTO_APPROVE=1 go run ./ch12-workflow
```

预期输出：

```text
== node collect ==
collect: 收集到 3 条日报记录（topic=Go Agent 教学）
== node check ==
condition count > 0 => true
== node approve ==
waiting approval at node approve
approval auto-approved by AUTO_APPROVE=1
== node publish ==
publish: 已发布 3 条记录
workflow finished: daily-report
```

不设置 `AUTO_APPROVE=1` 时会在审批节点等待输入 `y/n`。

### `workflow.yaml`

<<< @/examples/go/ch12-workflow/workflow.yaml

### `main.go`

> **依赖安装**：本文件导入了第三方包 `github.com/expr-lang/expr`（`v1.17.8`）、`gopkg.in/yaml.v3`（`v3.0.1`）。自己新建模块时，先执行 `go get github.com/expr-lang/expr@v1.17.8 gopkg.in/yaml.v3@v3.0.1` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/go/ch12-workflow/main.go

下一章接入外部生态：[MCP 与 A2A](/guide/mcp-a2a)。
