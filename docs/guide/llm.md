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

不同厂商字段稍有差异，项目在 `internal/llm/types.go` 定义统一结构，业务层只认这些类型。完整源码：

<<< @/examples/reference/backend/internal/llm/types.go

`StreamEvent` 把文本增量、推理增量、聚合后的工具调用、结束原因和 Token 用量统一成同一套事件。

## ③ Provider 接口与实现

完整 `internal/llm/provider.go`：

<<< @/examples/reference/backend/internal/llm/provider.go

`NewProvider(code)` 按供应商代码返回 `openaiCompatibleProvider`（DeepSeek、通义、智谱、Kimi、豆包、Ollama 都走这一套，只是 `baseURL` 和 `apiKey` 不同）。**新增一家 OpenAI 兼容的厂商，通常只要在数据库里加一条供应商记录，不用改代码。**

## ④ 流式解析（最核心的一段）

调用带 `stream: true` 后，上游会以 SSE 格式不断返回：

```text
data: {"choices":[{"delta":{"content":"你"}}]}
data: {"choices":[{"delta":{"content":"好"}}]}
data: [DONE]
```

`internal/llm/openai_compatible.go` 的 `consumeStream` 读取每一行，解析 `data:`，把增量通过 channel 发给调用方。**关键坑**：`tool_calls` 的参数是分片到达的，必须按 `index` 聚合拼起来，最后再统一发一次。完整 `internal/llm/openai_compatible.go`（包含请求构造、重试配合、错误响应读取与完整流式聚合）：

<<< @/examples/reference/backend/internal/llm/openai_compatible.go

**为什么要 Channel？** HTTP 响应一行行读是"生产者"，Agent 主循环是"消费者"，两者速度不同。用带缓冲的 channel 解耦：上游产出一段就塞进 channel，消费者 `for ev := range stream` 逐个处理。

## ⑤ 网关：熔断 / 限流 / 重试 / 失败转移

直接调 Provider 很脆弱：上游限流、网络抖动、某个供应商挂了都会让对话失败。`internal/llm/gateway.go` 统一包了一层保护，完整源码：

> **依赖安装**：本文件导入了第三方包 `go.opentelemetry.io/otel`（`v1.46.0`）、`go.opentelemetry.io/otel/trace`（`v1.46.0`）。自己新建模块时，先执行 `go get go.opentelemetry.io/otel@v1.46.0 go.opentelemetry.io/otel/trace@v1.46.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/llm/gateway.go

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

`ModelDescriptor` 是给网关用的"已解密"描述（完整定义见上文 `types.go`）：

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

数据库**没有预置模型配置**，只有预置供应商。首次使用必须去左侧导航「模型管理」（页面上方是「模型供应商」，下方是「模型配置」）：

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

> `configs/config.yaml` 中的 `llm.local` 目前只是预留字段，源码没有读取它来切换模型；切换供应商/模型请始终通过「模型管理」里的模型配置完成。

## ⑦ 本章验收

以下验收基于**完整后端**（`backend/` 已补全、依赖已安装、容器与 `make migrate` 已完成，且已在「模型管理」配置好对话模型）。直接验证独立示例见本章末尾的 `ch07-llm`。

用管理员登录后调用对话接口，观察流式输出：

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
data: {"session_id":"sess_demo_001"}

event: delta
data: {"content":"Go"}

event: delta
data: {"content":" 是"}

event: usage
data: {"prompt_tokens":18,"completion_tokens":12,"model":"deepseek-chat"}

event: done
data: {"finish_reason":"stop"}
```

> 实际一次回答会连续收到多条 `delta` 帧；上面只展示开头两帧和最终帧，`session_id` 与 token 数值以真实返回为准。

## 本章完整可运行代码

完整示例位于 `docs/examples/go/ch07-llm/`。不配置环境变量时，程序会自动启动本地 mock SSE 服务，离线也能运行。本章示例只用 Go 标准库（`net/http` / `encoding/json`）；统一模块首次运行先下载已有依赖：

```bash
cd docs/examples/go
go mod download   # 首次拉代码后执行
go run ./ch07-llm
```

预期输出：

```text
[mock] 使用本地模拟 LLM；设置 LLM_BASE_URL/LLM_API_KEY 可调用真实模型
[reasoning] 先组织一下回答。
assistant> 你好，这是流式响应。
[usage] prompt_tokens=12 completion_tokens=8 finish_reason=stop model=deepseek-chat
```

调用真实 OpenAI 兼容服务：

```bash
LLM_BASE_URL=https://api.deepseek.com/v1 \
LLM_API_KEY=sk-你的key \
LLM_MODEL=deepseek-chat \
go run ./ch07-llm
```

完整 `main.go`（请求构造、SSE `data:` 帧解析、`reasoning_content`/`content` 增量、按 index 聚合 `tool_calls`、usage/finish_reason 终帧、`[DONE]` 处理、context 超时）：

<<< @/examples/go/ch07-llm/main.go

这些事件是怎么产生的，下一章造好工具后再讲完整的 Agent 循环。先看：[工具系统](/guide/tools)。
