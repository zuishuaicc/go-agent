# LLM 网关：接入大模型

模型是 Agent 的大脑。本章要理解：应用如何跟不同厂商的大模型对话、如何流式接收一个字一个字蹦出来的回答，以及如何用网关统一处理重试、限流、熔断和降级。对应源码：`internal/llm/`、`internal/service/modelsvc.go`。

## ① 先理解 OpenAI 兼容协议

现在国内外大多数模型厂商（DeepSeek、通义千问、智谱、Kimi、豆包、Ollama……）都提供与 OpenAI 相同格式的 HTTP 接口，核心就两个地址：

- `POST {base_url}/chat/completions` —— 对话（流入参数 `stream: true` 开流式）
- `POST {base_url}/embeddings` —— 把文本转成向量（给 RAG 用，见后续章节）

请求体长这样：

```json
{
  "model": "deepseek-chat",
  "messages": [
    { "role": "system", "content": "你是一个助手" },
    { "role": "user", "content": "你好" }
  ],
  "temperature": 0.7,
  "stream": true
}
```

`role` 四种：`system`（人设/规则）、`user`（用户）、`assistant`（模型回复）、`tool`（工具返回结果）。后面 ReAct 循环就是靠这四种消息推进的。

## ② 内部统一类型

不同厂商字段稍有差异，项目在 `internal/llm/types.go` 定义统一结构，业务层只认这些类型：

```go
type Message struct {
    Role             string     `json:"role"`
    Content          string     `json:"content"`
    ReasoningContent string     `json:"reasoning_content,omitempty"` // 推理模型思考过程
    ToolCalls        []ToolCall `json:"tool_calls,omitempty"`        // 模型想调用工具
    ToolCallID       string     `json:"tool_call_id,omitempty"`      // role=tool 时对应哪次调用
}

type ToolCall struct {
    ID       string `json:"id"`
    Name     string `json:"name"`
    ArgsJSON string `json:"args"`
}

type StreamEvent struct {
    Content          string     // 增量文本
    ReasoningContent string     // 增量思考
    ToolCalls        []ToolCall // 聚合完成的工具调用（流结束时给一次）
    FinishReason     string
    Usage            *Usage
    Model            string
}
```

## ③ Provider 接口与实现

```go
type Provider interface {
    Chat(ctx context.Context, desc *ModelDescriptor, req *ChatRequest) (*ChatResponse, error)
    ChatStream(ctx context.Context, desc *ModelDescriptor, req *ChatRequest) (<-chan StreamEvent, error)
    Embed(ctx context.Context, desc *ModelDescriptor, texts []string) ([][]float32, error)
    Rerank(ctx context.Context, desc *ModelDescriptor, query string, docs []string, topN int) ([]RerankResult, error)
}
```

`NewProvider(code)` 按供应商代码返回 `openaiCompatibleProvider`（DeepSeek、通义、智谱、Kimi、豆包、Ollama 都走这一套，只是 `baseURL` 和 `apiKey` 不同）。**新增一家 OpenAI 兼容的厂商，通常只要在数据库里加一条供应商记录，不用改代码。**

## ④ 流式解析（最核心的一段）

调用带 `stream: true` 后，上游会以 SSE 格式不断返回：

```text
data: {"choices":[{"delta":{"content":"你"}}]}
data: {"choices":[{"delta":{"content":"好"}}]}
data: [DONE]
```

`internal/llm/openai_compatible.go` 的 `consumeStream` 读取每一行，解析 `data:`，把增量通过 channel 发给调用方。**关键坑**：`tool_calls` 的参数是分片到达的，必须按 `index` 聚合拼起来，最后再统一发一次。核心逻辑简化如下：

```go
func (p *openaiCompatibleProvider) consumeStream(ctx context.Context, body io.ReadCloser, events chan<- StreamEvent) {
    defer close(events)
    defer body.Close()

    type callAgg struct{ id, name, args strings.Builder }
    aggs := map[int]*callAgg{}   // index -> 聚合中的工具调用

    emit := func(ev StreamEvent) {
        select {
        case events <- ev:
        case <-ctx.Done():       // 上游取消时退出，避免 goroutine 泄露
        }
    }

    scanner := bufio.NewScanner(body)
    for scanner.Scan() {
        line := scanner.Text()
        if !strings.HasPrefix(line, "data:") {
            continue
        }
        data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
        if data == "[DONE]" {
            break
        }
        // 解析 frame（结构见源码；此处省略结构体定义）
        // 1) delta.content -> emit(StreamEvent{Content: ...})
        // 2) delta.reasoning_content -> emit(StreamEvent{ReasoningContent: ...})
        // 3) delta.tool_calls -> 按 index 追加 id / name / arguments 片段
        // 4) finish_reason / usage 记录到局部变量
    }
    // 流结束后统一发出聚合后的 tool_calls 和 usage
    emit(StreamEvent{ToolCalls: calls, FinishReason: finish, Usage: usage, Model: model})
}
```

**为什么要 Channel？** HTTP 响应一行行读是"生产者"，Agent 主循环是"消费者"，两者速度不同。用带缓冲的 channel 解耦：上游产出一段就塞进 channel，消费者 `for ev := range stream` 逐个处理。

## ⑤ 网关：熔断 / 限流 / 重试 / 失败转移

直接调 Provider 很脆弱：上游限流、网络抖动、某个供应商挂了都会让对话失败。`internal/llm/gateway.go` 统一包了一层保护：

```go
type Gateway struct {
    providers  map[string]Provider
    breakers   map[string]*CircuitBreaker // 熔断：某供应商错误率过高就暂时跳过它
    semaphores map[string]*Semaphore      // 并发上限：每供应商最多 16 个并发请求
    retryCfg   RetryConfig                // 重试：指数退避，3 次
    cfg        *config.LLM
}
```

调用流程：

```text
Gateway.Chat/ChatStream
   → 熔断器允许吗？不允许直接返回 ErrCircuitOpen
   → 信号量抢并发名额（满了排队）
   → 重试（仅 429/5xx/网络错误；流式只在首字节前重试）
   → 调 Provider
   → 记录指标 + 更新熔断器
   → 主模型失败且配置了 fallback 模型 → 自动换备用模型再试一次
```

流式降级的限制：**只有首事件到达前失败才能切备用**，流到一半断了没法重放重来——这是流式接口的天然限制。

配置在 `configs/config.yaml`：

```yaml
llm:
  max_conns_per_provider: 16
  circuit_error_rate: 0.3      # 错误率超过 30% 熔断
  circuit_open: 60s            # 熔断 60 秒后尝试恢复
  retry_max: 3
  stream_first_token_timeout: 30s
  default_chat: deepseek-chat
  default_embedding: bge-m3
```

## ⑥ 模型配置存在哪里

两层的设计：

```text
model_providers（供应商：base_url + 加密后的 api_key）
   ├── deepseek  https://api.deepseek.com/v1
   ├── qwen      https://dashscope.aliyuncs.com/compatible-mode/v1
   └── ollama    http://127.0.0.1:11434/v1

model_configs（具体模型：归属供应商 + 模型名 + 别名 + 类型）
   ├── deepseek-chat  (type=chat)
   └── bge-m3         (type=embedding)
```

`ModelDescriptor` 是给网关用的"已解密"描述：

```go
type ModelDescriptor struct {
    ProviderCode string // deepseek
    BaseURL      string
    APIKey       string // 已解密
    ModelName    string // 上游真实模型名
    Temperature  float32
    TopP         float32
    MaxTokens    int
}
```

**网关不查库**：查库、解密 API Key 在 `service` 层完成（`Services.ResolveModel` / `DefaultChat`），网关只负责调用。这样网关可以独立单测，也避免业务逻辑渗进基础设施层。

### 首次配置步骤（重要）

数据库**没有预置模型配置**，只有预置供应商。首次使用必须去「管理后台 → 模型配置」：

1. **模型供应商**：编辑 `deepseek`，填入你的 API Key 保存（加密后入库）；
2. **模型配置**：新增一条类型 `chat` 的模型：
   - 供应商：DeepSeek
   - 模型名：`deepseek-chat`
   - 别名：`deepseek-chat`
   - 勾选默认 / 优先级靠前；
3. **RAG 需要的向量模型**：新增 `embedding` 类型，别名必须叫 `bge-m3`（对应配置里的 `llm.default_embedding`）。DeepSeek 没有 embedding 接口，可以：
   - 用 Ollama：在 compose 的 `full` profile 启动 ollama，`ollama pull bge-m3`，新增供应商 `ollama`（已预置）下的模型 `bge-m3`（type=embedding）；
   - 或者新增供应商如 SiliconFlow（`https://api.siliconflow.cn/v1`）并配置 `BAAI/bge-m3`。

别名 `deepseek-chat` / `bge-m3` 是配置里的约定，不要写错。

## ⑦ 本章验收

最简单方式：启动后端并配好模型，用管理员登录后调用对话接口，观察流式输出：

```bash
TOKEN=$(curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"你的密码"}' | python3 -c "import sys,json;print(json.load(sys.stdin)['data']['access_token'])")

curl -N -X POST http://localhost:8080/api/v1/chat/stream \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"content":"用一句话介绍 Go 语言"}'
```

你会看到类似：

```text
event: meta
data: {"session_id":"..."}

event: delta
data: {"content":"Go"}

event: delta
data: {"content":" 是"}
...
event: usage
data: {"prompt_tokens":...,"completion_tokens":...,"model":"deepseek-chat"}

event: done
data: {"finish_reason":"stop"}
```

这些事件是怎么产生的，下一章造好工具后再讲完整的 Agent 循环。先看：[工具系统](/guide/tools)。
