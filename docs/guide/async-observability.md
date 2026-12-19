# 异步任务与可观测性

一个能用的系统还需要三样「幕后能力」：耗时的活别堵住用户请求（异步任务）、出问题能定位是哪一步慢或错了（链路追踪 + 日志）、能看出系统整体健康度（指标监控）。对应源码：`internal/worker/`、`internal/observability/`、`deployments/`、`cmd/worker/main.go`。

## ① 为什么需要异步 Worker

上传一份 PDF 后要做：存原件 → 解析 → 分块 → 几百次 Embedding 调用 → 写向量库。这可能需要 10~60 秒。如果放在 HTTP 请求里同步做完：

- 用户界面一直转圈，容易超时；
- 上传接口无法横向扩容，被慢任务拖死；
- 解析失败无法重试。

所以设计成 **API 进程只收文件、投任务，独立 Worker 进程慢慢消费**。两者通过 Redis Streams 通信（选它而不是 Kafka 是因为教学项目只需要一个 Redis 容器，且 Redis Streams 自带消费组、ACK、Pending 列表，足够生产用）。

## ② Redis Streams 核心概念

| 概念 | 白话 | 对应 Redis 命令 |
|---|---|---|
| Stream | 一个只追加的消息日志，每条消息有自增 ID | `XADD` |
| Consumer Group | 一组消费者共同消费，每条消息只投递给组里一个成员 | `XGROUP CREATE` |
| Pending（PEL） | 已投递但未 ACK 的消息清单 | `XPENDING` |
| 阻塞读 | 没新消息就等着，不空转 | `XREADGROUP BLOCK 5000` |
| 认领僵死消息 | 某个 Worker 处理中宕机，消息一直未 ACK，其他 Worker 过一段时间把它领回来重做 | `XAUTOCLAIM` |
| 死信队列（DLQ） | 多次失败无法处理的消息转存另一条流，避免无限重试，留待人工排查 | `XADD stream:doc-etl:dlq` |

本项目命名（`internal/worker/worker.go`）：

- 文档任务流 `stream:doc-etl`，消费组 `g-docetl`，死信流 `stream:doc-etl:dlq`；
- 评估任务流 `stream:eval`（P2 预留）。

## ③ Worker 主循环实现

启动时创建消费组（已存在会返回 `BUSYGROUP`，忽略），按 `worker.concurrency`（默认 4）启动消费协程，再启动一个认领协程：

```go
func (w *Worker) Run(ctx context.Context) error {
    if err := w.rdb.XGroupCreateMkStream(ctx, StreamDocETL, GroupDocETL, "0").Err(); err != nil && !isBusyGroup(err) {
        return fmt.Errorf("create group %s: %w", GroupDocETL, err)
    }

    for i := 0; i < concurrency; i++ {
        go w.consumeLoop(ctx, StreamDocETL, GroupDocETL, w.handleDocETL)
    }
    go w.claimLoop(ctx, StreamDocETL, GroupDocETL, w.handleDocETL, claimInterval) // 默认 30s

    <-ctx.Done()
    return nil
}
```

消费一条消息的流程：

```go
res, err := w.rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
    Group:    group,
    Consumer: ConsumerName,
    Streams:  []string{stream, ">"}, // ">" 表示只读从未投递的新消息
    Count:    1,
    Block:    5 * time.Second,
}).Result()
// 取到消息后 → w.process(...)
```

`process` 做四件事：

```go
func (w *Worker) process(ctx context.Context, stream, group string, msg redis.XMessage, handler func(context.Context, int64) error) {
    docID, _ := strconv.ParseInt(fmt.Sprint(msg.Values["doc_id"]), 10, 64)
    if docID <= 0 {
        _ = w.rdb.XAck(ctx, stream, group, msg.ID).Err()
        return
    }
    if err := handler(ctx, docID); err != nil {
        w.deadLetter(ctx, stream, msg.ID, docID, err) // 失败 → 文档标记 failed + 写死信流
        return
    }
    _ = w.rdb.XAck(ctx, stream, group, msg.ID).Err() // 成功才 ACK
}
```

失败进入 `deadLetter` 时会把 `documents.status` 设为 `failed`、写入截断后的 `error` 信息，同时把 `{doc_id, error, original_id}` 放进 DLQ，随后 ACK 原消息（否则会一直 pending）。

Worker 的入口 `cmd/worker/main.go` 与 API 启动非常像：读配置 → 连 PG/Redis/Milvus → 构造 LLM 网关、向量库、Repo、RAG 引擎 → `worker.New(...).Run(ctx)`。**注意**它也需要 `security.NewEncryptor(cfg.SecretKey)` 来解密模型 API Key，并且和 API 使用同一份 `configs/config.yaml`。

> 想自己写更严格的重试？可以结合 `XPENDING` 读出投递次数 `DeliveryCount`，超过 `worker.max_retry` 再进 DLQ。当前教学实现采取「单次处理失败即进 DLQ + 标记 failed」，便于观察，同学可自行演进。

## ④ 三条可观测性支柱

| 支柱 | 解决什么问题 | 本项目技术 | 入口 |
|---|---|---|---|
| **Logs 日志** | 某时刻发生了什么错误 | zap JSON 日志，强制带 `trace_id` | 进程 stdout |
| **Traces 链路追踪** | 一次请求慢在哪一步、跨了哪些调用 | OpenTelemetry → OTLP HTTP → Jaeger | Jaeger UI `:16686` |
| **Metrics 指标** | 整体 QPS、延迟分布、Token 消耗、错误率 | Prometheus 指标 + 采集 | `/metrics`、Grafana `:3004` |

三者用同一个 `trace_id` 串起来：日志里打 trace_id，Jaeger 里按 trace_id 查整条链路。

## ⑤ 链路追踪（OpenTelemetry）

`internal/observability/otel.go`：

```go
func InitTracer(ctx context.Context, endpoint string) (func(context.Context) error, error) {
    // endpoint 例如 http://127.0.0.1:4318；为空则不启用（返回 no-op）
    exp, err := otlptracehttp.New(ctx,
        otlptracehttp.WithEndpoint(u.Host),
        otlptracehttp.WithInsecure(),
    )
    res, _ := resource.New(ctx, resource.WithAttributes(semconv.ServiceName("nexus-agent")))
    tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp), sdktrace.WithResource(res))
    otel.SetTracerProvider(tp)
    otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
        propagation.TraceContext{}, propagation.Baggage{},
    ))
    return tp.Shutdown, nil
}
```

**巧妙的设计**：不启用追踪时，OTel 默认返回 no-op 的 Tracer/Span，所以业务代码里到处写 `ctx, span := observability.StartSpan(ctx, "llm.chat")`、`defer span.End()` 不会在禁用时产生任何开销，也不需要 `if enabled` 判断。

链路长什么样：

```text
HTTP POST /api/v1/chat/stream          （server span，入口中间件创建）
 └─ chat.build_context                 （组装上下文）
     ├─ memory.recall                   （长期记忆召回）
     ├─ rag.retrieve                    （知识库检索）
     │   ├─ rag.embed                   （问题向量化）
     │   ├─ rag.dense / rag.bm25        （两路检索）
     │   └─ rag.fuse                    （RRF）
     └─ llm.chat_stream                 （模型调用，第 1 轮）
         └─ tool.invoke calculator      （工具执行）
             └─ llm.chat_stream         （模型调用，第 2 轮）
```

关键细节（SSE 长连接）：普通 HTTP handler 返回时 span 就结束，但如果 handler 返回后后台 goroutine 还在写 SSE，链路会提前截断。因此 `middleware.go` 用 `TakeRootSpan(c)` 把根 span 的生命周期交给 SSE 写入协程，等最后一个 `done` 事件写完后才 `End()`。这就是为什么在 Jaeger 里看到的是完整的几秒甚至几十秒链路，而不是几毫秒。

启动 Obs 栈：

```bash
cd backend
docker compose -f deployments/docker-compose.yaml --profile obs up -d
# 或 make compose-up（同时启动 full 栈：ollama/searxng）
```

访问 `http://localhost:16686` 打开 Jaeger，Service 选 `nexus-agent`，点 Find Traces。

## ⑥ 指标（Prometheus）

`internal/observability/metrics.go` 定义了 10 个核心指标（全部是全局单例，用 `promauto` 自动注册）：

| 指标名 | 类型 | 标签 | 含义 |
|---|---|---|---|
| `chat_first_token_seconds` | Histogram | `model` | 首 token 延迟（体验的关键指标） |
| `llm_tokens_total` | Counter | `model`,`direction` | Prompt/Completion Token 用量 |
| `llm_cost_total` | Counter | `model` | 估算调用成本（元） |
| `llm_requests_total` | Counter | `model`,`status` | 模型请求数及成功/失败 |
| `llm_latency_seconds` | Histogram | `model` | 模型调用延迟 |
| `tool_calls_total` | Counter | `tool`,`status` | 工具调用计数 |
| `tool_latency_seconds` | Histogram | `tool` | 工具延迟 |
| `rag_search_seconds` | Histogram | `stage` | 检索各阶段延迟（dense/bm25/fused/rerank） |
| `agent_iterations` | Histogram | — | ReAct 循环迭代次数分布 |
| `stream_active_sessions` | Gauge | — | 当前活跃 SSE 流数量（并发对话数） |

`/metrics` 端点把这些指标输出为 Prometheus 文本格式（由于 Hertz 的上下文不是标准 `http.ResponseWriter`，`router.go` 里手动用 `expfmt` 编码输出）。

Prometheus 采集配置 `deployments/prometheus/prometheus.yml`：

```yaml
scrape_configs:
  - job_name: nexus-agent
    metrics_path: /metrics
    static_configs:
      - targets: ["host.docker.internal:8080"]  # 后端跑在宿主机，容器内用 host.docker.internal 访问
```

Grafana（`http://localhost:3004`，账号 `admin / admin`）已通过 provisioning 配好 Prometheus 数据源，建一个 Panel 查询 `rate(llm_tokens_total[5m])` 或 `histogram_quantile(0.95, rate(llm_latency_seconds_bucket[5m]))` 即可看到曲线。

**自己验证**：

```bash
curl -s http://localhost:8080/metrics | grep -E '^(agent_iterations|llm_requests_total|tool_calls_total)' | head
```

## ⑦ 性能分析：pprof

`main.go` 额外在 `localhost:6060` 启动 Go 自带的 pprof（只监听本地，**生产绝不能暴露**）：

```go
go func() { _ = http.ListenAndServe("localhost:6060", nil) }()
```

常用命令：

```bash
# 看当前所有 goroutine 堆栈（排查泄露/卡死）
curl -s "http://localhost:6060/debug/pprof/goroutine?debug=1" | head -30

# 采样 15 秒 CPU 并打开火焰图（需要本机安装 graphviz）
go tool pprof -http :8090 "http://localhost:6060/debug/pprof/profile?seconds=15"

# 看堆内存
go tool pprof -http :8090 "http://localhost:6060/debug/pprof/heap"
```

## ⑧ 日志（zap）

`internal/observability/logger` 全局 JSON 日志：

```go
logger.Init(cfg.Log.Level, cfg.Log.Format) // format=console 时输出彩色可读格式，适合本地
observability.LogInfo("nexus-agent server started", "port", cfg.HTTP.Port, "env", cfg.Env)
```

- 本地开发把 `log.format` 改成 `console` 更好读；
- 每条请求失败日志带 `cause`（真实内部错误），但 HTTP 响应里不泄露内部原因（见响应包络章节）。

## ⑨ 压测入门（k6）

项目根 `backend/` 下带了两个 k6 脚本（需自行安装 [k6](https://k6.io)）：

```bash
cd backend
k6 run k6-healthz.js                 # 每秒 500 个请求压 /healthz，验证纯框架吞吐
BASE=http://localhost:8080 k6 run k6-login.js
```

`k6-healthz.js` 阈值：错误率 < 1%、P95 < 50ms。`/healthz` 不查库不调模型，代表系统天花板；想测真实对话，需要用带 token 的 SSE 脚本自行编写（注意每轮都消耗模型费用）。

## ⑩ 本章验收

- [ ] 启动 obs profile 后，Jaeger 里能搜到 `nexus-agent` 的完整对话链路，包含 `llm.chat_stream` 和 `tool.invoke` span；
- [ ] `/metrics` 中 `agent_iterations`、`llm_tokens_total` 随着对话增长；
- [ ] 上传一个损坏或过大的文件（或停掉 Worker 后再上传），了解 `documents.status=failed` / 一直 pending 的含义；
- [ ] 能在 Grafana 里手建一个延迟 P95 图表。

下一章：用 React 做一个好用的控制台 —— [React 前端控制台](/guide/frontend)。
