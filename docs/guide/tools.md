# 工具系统：给模型装上手脚

大模型本身只能"说话"，不能算数、不能上网、不能查你的数据库。**工具（Tool / Function Calling）** 就是给模型装上的手脚：我们告诉模型"有哪些工具可用、参数长什么样"，模型需要时返回一个"我要调用某个工具"的指令，程序执行完把结果还给模型，模型再组织答案。

对应源码：`internal/tool/`，以及 `migrations/002_seed.up.sql` 中预置的 8 个内置工具。

## ① 工具是怎么被描述的

每个工具在 `tools` 表里有一条记录，最关键的是 `description`（给模型看）和 `parameters`（JSON Schema，规定参数）：

```json
{
  "code": "calculator",
  "description": "执行四则运算表达式求值，输入合法的数学表达式，例如 (1+2)*3",
  "parameters": {
    "type": "object",
    "properties": {
      "expression": { "type": "string", "description": "数学表达式" }
    },
    "required": ["expression"]
  }
}
```

> **教学重点**：工具描述的质量直接决定模型调用得准不准。描述要写清"做什么、什么时候用、参数格式"，不要写成模糊的一句话。

## ② 工具注册表（Registry）

内置工具的 Go 实现登记在一张"名字 → 函数"的表里。接口定义见 `internal/tool/executor.go`：

<<< @/examples/reference/backend/internal/tool/executor.go

实现见 `internal/tool/registry.go`（用 `sync.RWMutex` 保护 map，支持并发读写；同 code 覆盖注册，便于测试替换）：

<<< @/examples/reference/backend/internal/tool/registry.go

`main.go` 启动时注册它们（摘自 `cmd/server/main.go`，完整入口见工程骨架章节）：

```go
reg := tool.NewRegistry()
tool.RegisterSimple(reg)                                       // calculator, datetime
tool.RegisterWeb(reg, tool.SearchConfig{SearxngURL: cfg.Search.SearxngURL}) // web_search, http_client；未配置 DomainWhitelist 时 http_client 会拒绝所有域名
tool.RegisterFiles(reg, tool.FileOpsConfig{BaseDir: "./data/files", MaxSize: 10 << 20})
tool.RegisterDBQuery(reg, db)                                  // db_query
// code_exec 仅在 sandbox.enabled=true 时注册
// kb_search 在 RAG 引擎构造后注册
```

预置的 8 个工具：

| code | 功能 | 是否危险 | 说明 |
|---|---|---|---|
| `calculator` | 四则运算表达式 | 否 | 用 `expr` 库编译求值，不用危险的 `eval` |
| `datetime` | 当前时间/加减天数/日期差 | 否 | 支持时区 |
| `web_search` | 联网搜索 | 否 | 调用 SearXNG（需要 full profile） |
| `http_client` | GET 请求 | 否 | 只允许白名单域名；默认 `DomainWhitelist` 为空，会拒绝所有地址，需在注册时显式配置允许的域名 |
| `code_exec` | 执行 Python/Go/Shell 代码 | **是** | Docker 沙箱 + 无网络 + 资源限制 + 审计 |
| `file_ops` | 读/写会话文件 | **是** | 限制在授权目录内 |
| `db_query` | 只读 SQL 查询 | **是** | 只允许 SELECT，防注入 |
| `kb_search` | 知识库混合检索 | 否 | 依赖 RAG 引擎 |

以上 8 个内置工具的种子数据完整定义在 `migrations/002_seed.up.sql`：

<<< @/examples/reference/backend/migrations/002_seed.up.sql

## ③ 写一个最简单的工具：calculator

完整实现 `internal/tool/builtin_simple.go`（`RegisterSimple`、`runCalculator`、`runDatetime`）：

> **依赖安装**：本文件导入了第三方包 `github.com/expr-lang/expr`（`v1.17.8`）。自己新建模块时，先执行 `go get github.com/expr-lang/expr@v1.17.8` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/tool/builtin_simple.go

其中 `runCalculator` 用 `expr.Compile(..., expr.AsFloat64(), expr.DisableAllBuiltins())` 只允许算术运算并禁用所有内置函数，避免任意代码执行；参数名是 `expression`。

请留意两点：
1. **Args 是 `map[string]any`**，从 JSON 解析来的数字是 `float64`，取参数要断言并处理失败；
2. **返回字符串**：这就是给模型看的"观察结果"（Observation）。可以返回 JSON 字符串，模型能读懂。

## ④ 统一执行器：所有工具调用的唯一入口

Agent 不直接调 handler，而是调 `tool.Executor` 接口（完整定义见上文 `executor.go`，核心签名如下）：

```go
type Executor interface {
    // 列出某个 Agent 可用的工具定义（给模型看的 JSON Schema）
    List(agentToolsJSON string) ([]llm.ToolDef, error)
    // 执行工具：返回结构化观察文本
    Invoke(ctx context.Context, agentToolsJSON, name, argsJSON string) ToolResult
}

type ToolResult struct {
    Output   string `json:"output"`
    Elapsed  int64  `json:"elapsed_ms"`
    Status   string `json:"status"` // ok/error/timeout
    ToolName string `json:"tool"`
}
```

`List` 做三件事：解析 Agent 的 `tools` 字段（只绑定该 Agent 允许用的工具）→ 查 `tools` 表 → 转成 `llm.ToolDef`（name/description/parameters）。**Agent 只能看到配置里绑定的工具**，不是所有工具都能用。

`Invoke` 是一条完整的安全管道：超时控制 → panic recover → 查注册表 → 解析 argsJSON → 执行 handler → 按成功/超时/错误包装成 `ToolResult`，并把错误结构化回传模型。完整 `internal/tool/executor_impl.go`：

> **依赖安装**：本文件导入了第三方包 `go.opentelemetry.io/otel`（`v1.46.0`）。自己新建模块时，先执行 `go get go.opentelemetry.io/otel@v1.46.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/tool/executor_impl.go

**最重要的设计原则**：工具出错时不要抛异常终止 Agent，而是把错误结构化地返回给模型（`{"error": "..."}`），这样模型能自我修正——比如参数写错了看到报错后重试一次。

## ⑤ 危险工具与沙箱

`is_dangerous=true` 的工具（code_exec、file_ops、db_query）需要额外保护：

- **Agent 层**把危险工具集合放进 `RunInput.DangerousTools`，前端可提示，工作流层可做人工审批（HITL）；
- `db_query` 只用只读连接/校验，拒绝非 SELECT、禁止分号多语句；
- `http_client` 校验 URL 域名白名单；当前 `main.go` 注册时未传 `DomainWhitelist`，默认配置下所有请求都会被拒绝，需要使用时可把允许的域名加入 `tool.SearchConfig.DomainWhitelist`；
- `code_exec` 走 `internal/tool/sandbox.go`：用 Docker SDK 创建一次性容器，`NetworkMode: "none"`（无网络）、内存 512MB、1 CPU、最多 64 个进程（防 fork 炸弹）、超时强杀，并且**只存代码的 sha256 哈希**到 `sandbox_executions` 表，不存代码原文。

完整 `internal/tool/sandbox.go`：

> **依赖安装**：本文件导入了第三方包 `github.com/docker/docker`（`v28.5.2+incompatible`）。自己新建模块时，先执行 `go get github.com/docker/docker@v28.5.2+incompatible` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/tool/sandbox.go

沙箱默认关闭：`configs/config.yaml` 中 `sandbox.enabled: false`。打开前需构建镜像 `nexus/sandbox:latest`（包含 python3/go/sh）并在宿主机能连 Docker。

## ⑥ 从「模型想调用」到「真正执行」

模型返回的 `tool_calls` 长这样（JSON 字符串参数）：

```json
{
  "id": "call_abc123",
  "name": "calculator",
  "args": { "expression": "(1+2)*3" }
}
```

执行后程序把结果作为一条 `role=tool` 消息回填：

```json
{ "role": "tool", "tool_call_id": "call_abc123", "content": "9" }
```

下一轮请求把这段对话历史再发给模型，模型就知道算出来是 9，可以回答用户了。这套"请求 → 执行 → 回填 → 再请求"的循环，就是下一章的 ReAct Agent。

## ⑦ 动手：新增一个内置工具

以新增 `echo` 工具为例（练习用，生产没必要）：

1. 在 `internal/tool/builtin_simple.go` 写 handler：
   ```go
   func runEcho(_ context.Context, args map[string]any, _ string) (string, error) {
       text, _ := args["text"].(string)
       if text == "" {
           return "", fmt.Errorf("text is required")
       }
       return "echo: " + text, nil
   }
   ```
2. 在 `RegisterSimple` 中加一行：`r.Register("echo", runEcho)`；
3. 在数据库 `tools` 表插入定义（前端没有工具管理页，直接用 SQL/psql 插入）：
   ```sql
   INSERT INTO tools (code, name, type, description, parameters, handler, timeout_ms)
   VALUES ('echo', '回声', 'builtin', '原样返回输入文本',
           '{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}',
           'echo', 5000);
   ```
4. 在 Agent 配置里绑定该工具，然后对话验证模型会调用它。

## ⑧ 本章验收

> 以下验收基于**完整后端**（`backend/` 已补全、容器与迁移已完成、已配置对话模型；若用独立示例，见本章末尾的 `ch08-tools`）。

- 在对话里对绑定了 `calculator` 的 Agent 说「帮我算 (123+456)*7」，应看到工具调用事件及结果 `4053`（在 SSE 中表现为 `tool_call` → `tool_result` 事件，前端显示决策链）；
- 看 `GET /api/v1/tools` 返回的列表（登录后）包含 8 个工具。

## 本章完整可运行代码

完整示例位于 `docs/examples/go/ch08-tools/`，实现：工具注册表、JSON Schema 定义、参数解析、超时、panic recover 与结构化 ToolResult，内置 calculator 与真实 `internal/tool/builtin_simple.go` 一致（`expression` + expr-lang 沙箱求值）。示例的第三方依赖是 `github.com/expr-lang/expr`（统一模块已声明；自己建模块时 `go get github.com/expr-lang/expr@v1.17.8`）：

```bash
cd docs/examples/go
go mod download   # 首次拉代码后执行
go run ./ch08-tools
```

预期输出：

```text
tool definitions:
[
  {
    "name": "calculator",
    "description": "执行四则运算表达式求值，输入合法的数学表达式",
    "parameters": {
      "properties": {
        "expression": {
          "description": "数学表达式",
          "type": "string"
        }
      },
      "required": [
        "expression"
      ],
      "type": "object"
    }
  },
  {
    "name": "panic_demo",
    "description": "演示 panic 兜底",
    "parameters": {
      "properties": {},
      "type": "object"
    }
  }
]
calculator((1+2)*3) => output=9 status=ok elapsed_ms=0
calculator(empty) => output={"error": "expression is required"} status=error
panic_demo => output={"error":"tool panic: boom from tool"} status=error
not_exist => output={"error":"unknown tool: not_exist"} status=error
```

完整 `main.go`：

> **依赖安装**：本文件导入了第三方包 `github.com/expr-lang/expr`（`v1.17.8`）。自己新建模块时，先执行 `go get github.com/expr-lang/expr@v1.17.8` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/go/ch08-tools/main.go

下一章把这些能力串起来：[ReAct 智能体与流式对话](/guide/agent)。
