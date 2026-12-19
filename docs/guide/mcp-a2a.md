# MCP 与 A2A 协议集成

前面我们自己的工具都写在代码里。如果外部已有成百上千个现成工具（文件系统、GitHub、数据库、浏览器……），或者别的团队部署了另一个 Agent，怎么接入？答案是两个开放协议：

| 协议 | 连接什么 | 类比 | 本项目角色 |
|---|---|---|---|
| **MCP**（Model Context Protocol） | Agent ↔ 工具/资源 | 智能体的「USB 接口」 | **客户端**：接入外部 MCP Server 的工具 |
| **A2A**（Agent-to-Agent） | Agent ↔ Agent | 智能体的「名片 + 电话」 | **服务端 + 客户端**：暴露自己，也能委派别人 |

对应源码：`internal/mcp/`、`internal/a2a/`、`internal/service/mcpsvc.go`、`internal/service/a2asvc.go`。

## ① MCP 基础：一切皆是 JSON-RPC

MCP 也跑在 HTTP 上（Streamable HTTP 传输），请求/响应都是 JSON-RPC 2.0 格式：

```json
// 请求：握手
{ "jsonrpc": "2.0", "id": 1, "method": "initialize", "params": { "protocolVersion": "2025-03-26", "capabilities": {}, "clientInfo": { "name": "nexus-agent", "version": "1.0" } } }

// 请求：发现工具
{ "jsonrpc": "2.0", "id": 2, "method": "tools/list" }

// 请求：调用工具
{ "jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": { "name": "get_weather", "arguments": { "city": "北京" } } }
```

需要记住的 HTTP 细节（`internal/mcp/client.go`）：

- 所有请求都 `POST {base_url}`，`Content-Type: application/json`，`Accept: application/json, text/event-stream`；
- 服务端可能返回 JSON，也可能返回 SSE 流，客户端要兼容两种响应；
- 握手后服务端可能通过 `Mcp-Session-Id` 响应头下发会话 ID，后续请求要原样带回；
- 支持在 `headers` 里配置自定义鉴权头（如 `Authorization: Bearer ...`）。

客户端结构非常简洁：

```go
type Client struct {
    baseURL     string
    headers     map[string]string
    httpClient  *http.Client
    nextID      int64
    sessionID   string // Streamable HTTP 会话（Mcp-Session-Id 头）
    initialized bool
}
```

## ② 接入 MCP 工具的完整流程

管理后台「集成中心 → MCP」添加一个 Server 后，点击「同步工具」。`MCPService.SyncTools`（`internal/service/mcpsvc.go`）：

```text
① 建连握手：client.ListTools 内部惰性完成 initialize
② 工具发现：tools/list 拿到远程工具定义（name / description / inputSchema）
③ 全量替换：删除该 server 下旧工具记录，按新定义重新写入 tools 表
            code = "mcp:<serverID>:<远端工具名>"，type = mcp
④ 注册 handler：往工具注册表注册一个闭包，执行时再查库取最新 URL/headers，
            所以改了服务端地址不用重新注册
⑤ 状态回写：status=connected、last_health_at、tools_cache(JSONB)
```

核心片段：

```go
func (s *MCPService) SyncTools(ctx context.Context, serverID int64) ([]model.Tool, error) {
    srv, err := s.get(ctx, serverID)
    if err != nil {
        return nil, err
    }

    // ① 建连 → ② tools/list
    client := mcp.NewClient(srv.URL, parseHeaders(srv.Headers))
    defs, err := client.ListTools(ctx)
    if err != nil {
        s.markStatus(ctx, srv, "error")
        return nil, errcode.ErrMCPConnFail.WithCause(err)
    }

    // ③ 全量替换
    repo := s.svcs.Deps.Repos
    if err := repo.MCP.DeleteToolsByServer(ctx, srv.ID); err != nil {
        return nil, errcode.ErrInternal.WithCause(err)
    }
    var tools []model.Tool
    for _, d := range defs {
        params, _ := json.Marshal(schemaOrEmpty(d.InputSchema))
        t := model.Tool{
            Code: mcpToolCode(srv.ID, d.Name), Name: d.Name,
            Type: model.ToolTypeMCP, Description: d.Description,
            Parameters: params, MCPServerID: &srv.ID, TimeoutMs: 60000, Status: 1,
        }
        _ = repo.Tool.Create(ctx, &t)
        tools = append(tools, t)
        s.registerHandler(srv.ID, d.Name) // ④
    }

    // ⑤ 回写状态
    now := time.Now()
    srv.Status = "connected"
    srv.LastHealthAt = &now
    if cache, err := json.Marshal(defs); err == nil {
        srv.ToolsCache = cache
    }
    _ = repo.MCP.Update(ctx, srv)
    return tools, nil
}
```

**好看的地方**：MCP 工具同步后跟内置工具完全一样躺在 `tools` 表里。Agent 只要绑定了该工具的 `code`，ReAct 循环调用它时走的还是同一个 `tool.Executor`，不需要任何特判。这就是「协议适配层」的威力：接入新生态不改 Agent 核心。

远端调用（`registerHandler`）会重新查库构造最新 `mcp.Client`，调 `CallTool`，返回文本。若失败返回错误，执行器照旧包装成错误观察值回传给模型。

管理接口（admin）：`GET/POST/PUT/DELETE /api/v1/admin/mcp/servers`、`POST .../:id/sync`、`POST .../:id/health`、`POST .../:id/call`。

## ③ A2A：Agent 的名片与任务

A2A 用两个端点描述一个 Agent：

1. **名片（Agent Card）** `GET /.well-known/agent.json`

```json
{
  "name": "NexusAgent",
  "description": "通用智能体平台，支持 ReAct 对话与工具调用",
  "url": "http://127.0.0.1:8082/a2a",
  "version": "2.0.0",
  "protocolVersion": "0.2.9",
  "capabilities": { "streaming": false },
  "skills": [{ "id": "", "name": "chat", "description": "通用对话与工具调用" }]
}
```

2. **JSON-RPC 端点** `POST /a2a`，支持方法：

| 方法 | 作用 |
|---|---|
| `message/send` | 发送一条文本消息，同步返回一个 `Task` |
| `message/ping` | 存活探测 |
| （定义保留）`tasks/get` | 查询任务状态 |

任务状态：`submitted → working → completed / failed`。教学版实现同步等待结果，返回 `Task{ID, State: completed, Messages: [agent 回答], Artifacts: [{name:"answer", ...}]}`。

服务端代码在 `internal/a2a/server.go`，协议层极薄——它不包含任何 Agent 逻辑，而是通过回调把文本交给业务层执行：

```go
type AgentFunc func(ctx context.Context, text string) (string, error)

func NewServer(card *AgentCard, handler AgentFunc) *Server { ... }
```

`main.go` 装配时把回调接到平台的对话服务，并监听独立端口 `:8082`：

```go
func startA2AServer(cfg *config.Config, svcs *service.Services) {
    card := &a2a.AgentCard{
        Name: cfg.A2A.Name, Description: cfg.A2A.Desc,
        URL:  fmt.Sprintf("http://127.0.0.1:%s/a2a", cfg.A2A.Port),
        Version: "2.0.0", Protocol: "0.2.9",
        Skills: []a2a.AgentSkill{{Name: "chat", Description: "通用对话与工具调用"}},
    }
    handler := func(ctx context.Context, text string) (string, error) {
        return svcs.A2A.InvokeLocal(ctx, 0, text) // 0 = 默认助手
    }
    mux := http.NewServeMux()
    a2a.NewServer(card, handler).RegisterRoutes(mux)
    go http.ListenAndServe(":"+cfg.A2A.Port, mux)
}
```

注意：主业务在 Hertz（`:8080`），A2A 用标准库 `net/http` 单独开 `:8082`，互不影响。是否启用由 `configs/config.yaml` 的 `a2a.enabled` 控制。

## ④ 作为 A2A 客户端：委派任务

`A2AService`（`internal/service/a2asvc.go`）维护一张远程 Agent 登记表：

- **注册**：用户填 `base_url` → 先 `FetchCard` 拉 `/.well-known/agent.json` 验活 → 存下名片快照，状态 `connected`；不可达地址直接拒绝入库。
- **健康检查**：重新拉名片，刷新快照和状态。
- **委派任务** `SendTask`：调 `client.SendMessage(baseURL, text)` → 从返回的 `Task.Artifacts` / `Messages` 提取文本。

客户端调用（`internal/a2a/client.go` 逻辑）：

```text
FetchCard(baseURL)  → GET {baseURL}/.well-known/agent.json
SendMessage(baseURL, text)
  → POST {baseURL}/a2a
    body: {"jsonrpc":"2.0","id":1,"method":"message/send",
           "params":{"message":{"role":"user","parts":[{"type":"text","text":text}]}}}
  → 解析 result 为 Task，返回
```

管理接口（admin）：`GET/POST/DELETE /api/v1/admin/a2a/agents`、`POST .../:id/health`、`POST .../:id/tasks`。

## ⑤ 动手验收

**验证本平台 A2A 端点**：

```bash
# 看名片
curl -s http://localhost:8082/.well-known/agent.json | python3 -m json.tool

# 直接给平台发一条 A2A 消息
curl -s -X POST http://localhost:8082/a2a \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"message/send","params":{"message":{"role":"user","parts":[{"type":"text","text":"用一句话介绍你自己"}]}}}'
```

返回 `task.state=completed` 和 `artifacts` 里的回答，说明成功了。

**接入一个 MCP Server**（示例：官方 filesystem server 或任意 Streamable HTTP MCP 服务）：

1. 先在终端确认 MCP Server 的 HTTP 地址可访问（很多本地 MCP Server 是 stdio 模式，需要配合 `mcp-proxy`/supergateway 这类工具转成 HTTP；本项目只支持 **Streamable HTTP**，不直接拉 stdio 子进程）；
2. 管理后台 → 集成中心 → 新增 MCP 服务（名称、URL、可选的 headers JSON）；
3. 点「同步工具」，能看到工具列表；
4. 在 Agent 编辑页勾选这些 `mcp:*` 工具，对话验证模型能调用它。

## ⑥ 常见坑

| 现象 | 原因 | 解决 |
|---|---|---|
| MCP 同步报连接失败 | 地址用了 stdio 或 127.0.0.1 在容器里指代错误；Server 未启动 | 确认是 HTTP/Streamable HTTP 地址且本机可访问；检查 headers 鉴权 |
| 同步后工具列表为空 | Server 返回 0 个工具或 schema 解析失败 | 用 curl 手动发 `tools/list` 看原始返回 |
| 调用 MCP 工具超时 | 远端工具慢（默认超时 60s） | 优化远端或调整工具 `timeout_ms` |
| A2A 注册失败 | 目标未实现 `/.well-known/agent.json` 或跨域/地址不可达 | 先用 curl 访问名片地址 |
| A2A 任务返回 failed | 对端 Agent 内部报错 | 查看对端日志；本平台若报模型未配置，先配模型 |

下一章看支撑这些能力稳定运行的幕后设施：[异步任务与可观测性](/guide/async-observability)。
