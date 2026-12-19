# ReAct 智能体与流式对话

这是全项目最核心的一章：把前面的大模型、工具、记忆、RAG 串成一个会思考、会行动的 Agent，并让它通过 SSE 把过程实时推给前端。对应源码：`internal/agent/`、`internal/service/chatsvc.go`、`internal/api/handler_chat.go`。

## ① ReAct 是什么

ReAct = **Reasoning（思考）+ Acting（行动）**。它不要求模型一次答对，而是允许循环：

```text
用户：北京今天天气怎么样？如果超过 30 度就提醒我少穿点

第 1 轮  思考：我需要查北京天气        → 行动：调用天气/搜索工具
         观察：北京今天 32℃
第 2 轮  思考：32 > 30，需要提醒       → 不再调用工具，直接回答
最终回答：北京今天 32℃，建议少穿点衣服。
```

在协议上就是不断往 `messages` 里追加消息：

```text
[system 人设] [user 问题]
  → 调模型 → 模型返回 tool_calls（不是最终答案）
  → 追加 assistant(tool_calls)
  → 执行工具 → 追加 tool(结果)
  → 再调模型 → 可能又要调工具 … → 直到模型返回普通文本（无 tool_calls）结束
```

需要三个"安全阀"防止死循环和失控：

1. **最大迭代次数** `max_iterations: 10`；
2. **单步超时 / 整轮超时** `step_timeout: 60s` / `run_timeout: 5m`；
3. **Token 预算**（控制上下文长度/成本）。

## ② 手撕版：约 40 行看懂核心

先读 `internal/agent/naive/react_loop.go`，它故意没有任何工程包装，只保留循环本质：

```go
func (a *NaiveAgent) Run(ctx context.Context, msgs []llm.Message) (string, error) {
    for step := 0; step < a.MaxIterations; step++ {
        // 安全阀：单步超时
        stepCtx, cancel := context.WithTimeout(ctx, a.StepTimeout)
        resp, _, err := a.Model.Chat(stepCtx, a.Desc, a.FbDesc, &llm.ChatRequest{
            Messages: msgs, Tools: a.Tools.Defs(), Stream: false,
        })
        cancel()
        if err != nil {
            return "", err
        }

        // 终止条件：模型没有要调用工具，说明这是最终答案
        if len(resp.ToolCalls) == 0 {
            return resp.Content, nil
        }

        // 把模型"想调用工具"这条消息也加入历史
        msgs = append(msgs, llm.Message{
            Role: llm.RoleAssistant, Content: resp.Content, ToolCalls: resp.ToolCalls,
        })

        // 执行每个工具调用，把结果作为 role=tool 消息回填
        for _, tc := range resp.ToolCalls {
            out, err := a.Tools.Invoke(ctx, tc.Name, tc.ArgsJSON)
            if err != nil {
                out = fmt.Sprintf(`{"error": %q}`, err.Error())
            }
            msgs = append(msgs, llm.Message{
                Role: llm.RoleTool, ToolCallID: tc.ID, Content: out,
            })
        }
    }
    return "", errcode.ErrMaxIteration
}
```

**建议合上文档自己默写这段循环三遍**，这就是 Agent 开发的基本功。

## ③ 事件协议：Agent 内部产出了什么

生产版要把过程实时推给前端，所以不让循环直接返回字符串，而是产出一串**事件（Event）**：

```go
type Event struct {
    Type string
    Data map[string]any
}
```

事件类型（`internal/agent/event.go`，与 SSE 的 `event:` 名一一对应）：

| 事件 | 含义 | Data 关键字段 |
|---|---|---|
| `meta` | 会话元信息 | `session_id`、多智能体时的 `expert` |
| `reasoning` | 增量思考过程 | `content` |
| `delta` | 增量回答文本 | `content` |
| `plan` | 计划（Plan-and-Execute） | 计划步骤 |
| `tool_call` | 模型要调用工具 | `id`、`name`、`args` |
| `tool_result` | 工具返回 | `id`、`result`、`ms`、`status` |
| `agent_event` | 多智能体事件 | `type: delegate/progress/merge`、`expert`、`detail` |
| `refs` | RAG 参考来源 | `items: [...]` |
| `usage` | Token 用量与成本 | `prompt_tokens`、`completion_tokens`、`model` |
| `approval` | HITL 审批请求 | — |
| `done` | 正常结束 | `finish_reason` |
| `error` | 失败结束 | `code`、`message` |

## ④ 生产版运行器 ReactRunner

源码 `internal/agent/runtime/runner.go`。相比教学版多了：

- 流式调用模型（`ChatStream`），边收边发 `delta` / `reasoning` 事件；
- 记录决策链（Thought / Action / Observation）到 `agent_trace`；
- 指标打点（首 token 延迟、迭代次数、token 数）；
- 统一超时安全阀；
- 消费方中途退出时安全发送事件，避免 goroutine 泄露。

核心循环结构（简化但保留逻辑）：

```go
func (r *ReactRunner) loop(ctx context.Context, in *RunInput, toolDefs []llm.ToolDef, events chan<- agent.Event) {
    defer close(events)
    runCtx, cancel := context.WithTimeout(ctx, r.runTimeout)
    defer cancel()

    var finalContent string
    for step := 0; step < in.MaxIterations; step++ {
        stepCtx, stepCancel := context.WithTimeout(runCtx, r.stepTimeout)

        // 1. 流式调模型
        stream, _, err := r.gateway.ChatStream(stepCtx, in.Primary, in.Fallback, &llm.ChatRequest{
            Messages: in.Messages, Tools: toolDefs, Stream: true,
        })
        // ... err 处理略

        var content, reasoning string
        var calls []llm.ToolCall
        for ev := range stream {
            if ev.Content != "" {
                content += ev.Content
                emit(events, agent.EvtDelta(ev.Content))        // 推给前端
            }
            if ev.ReasoningContent != "" {
                reasoning += ev.ReasoningContent
                emit(events, agent.EvtReasoning(ev.ReasoningContent))
            }
            if ev.ToolCalls != nil {
                calls = ev.ToolCalls
            }
            // usage / finishReason 同理累计
        }
        stepCancel()

        // 2. 没有工具调用 => 最终答案
        if len(calls) == 0 {
            finalContent = content
            break
        }

        // 3. 有工具调用 => 回填 assistant 消息，执行每个工具，回填 tool 消息
        in.Messages = append(in.Messages, llm.Message{Role: llm.RoleAssistant, Content: content, ToolCalls: calls})
        for _, tc := range calls {
            emit(events, agent.EvtToolCall(tc.ID, tc.Name, tc.ArgsJSON))
            res := r.exec.Invoke(runCtx, in.ToolsJSON, tc.Name, tc.ArgsJSON)
            emit(events, agent.EvtToolResult(tc.ID, res.Output, res.Elapsed, res.Status))
            in.Messages = append(in.Messages, llm.Message{
                Role: llm.RoleTool, ToolCallID: tc.ID, Content: res.Output,
            })
        }
    }
    // 4. 收尾：记录决策链、发出 usage 和 done（或超限报错）
}
```

> 注意：这里 `in.Messages` 是整个对话的消息列表（system + 历史 + 本轮），工具循环追加的中间消息在本轮结束后**不会全部落库**（助手最终回复会落库），这样下一轮对话上下文不会被旧工具细节撑爆。

## ⑤ 对话编排：一次请求的完整流水线

`internal/service/chatsvc.go` 的 `Stream` 方法是最重要的业务函数，注释写得很清楚：

```text
① 会话保障（没有就新建，校验归属）
② 加载 Agent 配置（system prompt、模型、工具、知识库、记忆开关）
③ 用户消息落库
④ 组装上下文 buildRunInput：
    - 模型解析（主模型 + 备用模型，解密 API Key）
    - 短期记忆：最近 N 条历史消息
    - 长期记忆：向量召回相关记忆，拼进 system
    - RAG：按 Agent 绑定知识库检索，拼参考资料 + refs
    - 人设 system prompt 组装（含 Prompt 注入防护）
    - 短期窗口裁剪 + Token 预算
⑤ 选择运行器：Host 多智能体 or 单 ReAct
⑥ pump 协程：meta 先行 → 转发事件 → 落库助手消息 → 写决策链 → 统计用量
⑦ 异步触发长期记忆抽取（每 N 条消息一次）
```

其中 `buildRunInput` 是"增强生成"的核心：`system = 人设 + 记忆 + RAG 参考资料`，任何一路失败都降级不阻塞，保证"回答永远出得来"。

需要落库的助手消息字段很多：最终文本、`reasoning_content`、`tool_calls`、`refs` 引用、`prompt_tokens/completion_tokens`、`first_token_ms`、`latency_ms`、`trace_id`，以及决策链 `metadata.agent_trace`（刷新页面后前端还能还原思考过程时间线）。

## ⑥ Handler：Channel 转 SSE

`internal/api/handler_chat.go` 的 `Chat` 只干一件事：把 `events` channel 转写成 HTTP SSE 流。**SSE（Server-Sent Events）** 是一种基于 HTTP 长连接的服务器推送格式：

```text
event: delta
data: {"content":"你"}

event: delta
data: {"content":"好"}

event: done
data: {"finish_reason":"stop"}
```

每个事件两行 + 一个空行作为帧边界。关键代码：

```go
func (h *Handler) Chat(ctx context.Context, c *app.RequestContext) {
    // 1. 解析请求体 {session_id?, agent_id?, content, model_config_id?}
    // 2. 调 service 拿到事件 channel
    events, err := h.svcs.Chat.Stream(ctx, userID(c), &service.ChatInput{ /* ... */ })
    if err != nil {
        Fail(c, err)
        return
    }

    // 3. 用 io.Pipe 构造流式响应体
    pr, pw := io.Pipe()
    c.Response.Header.Set("Content-Type", "text/event-stream")
    c.Response.Header.Set("Cache-Control", "no-cache")
    c.Response.Header.Set("X-Accel-Buffering", "no")
    c.Response.SetBodyStream(pr, -1)

    // 4. 后台 goroutine 把事件写进 pipe
    go func() {
        defer pw.Close()
        for ev := range events {
            data, _ := json.Marshal(ev.Data)
            fmt.Fprintf(pw, "event: %s\ndata: %s\n\n", ev.Type, data)
        }
    }()
}
```

两个容易忽略的点：
- Hertz 默认写超时要设为 `0`（`server.WithWriteTimeout(0)`），否则长回答/长连接会被掐断；
- SSE 是长连接，OTel 的根 span 生命周期比 handler 长，所以用 `TakeRootSpan(c)` 接管，等流写完才 End（否则 Jaeger 里链路耗时只有几毫秒）。

## ⑦ 多智能体：Host-Expert 模式

当 Agent 类型是 `host` 时，不直接跑单 ReAct，而是 `internal/agent/host/host.go` 的 `HostRouter`：

```text
用户问题
  → Host 模型看「专家清单」（名字 + 能力描述）做一次非流式"选人"
  → 选定 Expert：发出 agent_event(delegate) 事件，然后把问题交给该专家的 ReactRunner
  → Expert 自己用专属 system prompt / 工具 / 模型跑 ReAct
  → Host 聚合结果转述给用户（发出 merge 事件）
  → 没有匹配专家时 Host 直答
```

**为什么要分 Host/Expert？** 每个专家上下文隔离、工具集更小更专注、路由一次比全塞给一个 Agent 更省 Token、更好维护。前端在对话里能看到"Host 委派给了哪个专家"。

另外还有 `plan-and-execute` 规划器（`runtime/planner.go`）：让模型先输出 JSON 子任务计划，再逐步执行，失败最多 replan 一次。

## ⑧ 本章验收

1. 启动后端、前端，登录后对话：「请用计算器算一下 (123+456)*7」；
2. 页面上应看到：思考过程（若有）→ 工具调用卡片（calculator，参数）→ 工具结果 4053 → 最终回答；
3. 用 `curl -N` 调 `/api/v1/chat/stream` 能看到 `event: meta/delta/tool_call/tool_result/usage/done` 顺序事件；
4. 刷新页面，历史消息和决策链时间线仍然在（因为落了 `messages` 表）。

## ⑨ 常见坑

| 问题 | 原因 | 解决 |
|---|---|---|
| SSE 很久没输出最后一次性返回 | 反向代理缓冲或没设 `X-Accel-Buffering`/Hertz WriteTimeout | 检查响应头与 `WithWriteTimeout(0)` |
| 模型不调用工具 | 工具描述太差 / 未绑定工具 / 模型不支持 function calling | 改进 description，在 Agent 配置里绑定工具，换支持工具调用的模型 |
| 报 `Agent 超过最大迭代次数` | 模型反复调工具不收敛 | 提高工具描述质量、检查工具是否返回错误、适当调大 `max_iterations` |
| 对话报模型未配置 | 没配默认 chat 模型 | 去管理后台新增 chat 模型并设默认 |
| 思考过程不显示 | 普通模型无 `reasoning_content`；或未使用推理模型 | 正常现象；用 deepseek-reasoner 等模型可看到 |

下一章给 Agent 装上"外挂资料库"：[RAG 知识库](/guide/rag)。
