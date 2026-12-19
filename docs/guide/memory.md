# 记忆系统：短期与长期记忆

大模型本身没有记忆，每次调用都是"失忆"的。所谓记忆，就是**程序在每次调用前把该记得的东西重新塞回提示词**。项目分两层：短期记忆（当前对话窗口）和长期记忆（跨会话记住用户偏好）。对应源码：`internal/memory/`、`internal/service/memorysvc.go` 以及 `chatsvc.go` 中的调用。

## ① 短期记忆：滑动窗口 + Token 预算

用户发来第 50 条消息时，不能把之前 49 条全塞给模型（太贵、还可能超上下文）。`internal/memory/short_term/short_term.go`：

```go
type ShortTermConfig struct {
    Window      int // 保留最近 N 条消息（Agent.memory_window，默认 20）
    TokenBudget int // 上下文 token 预算（默认 8192）
}

func (s *ShortTerm) Apply(msgs []llm.Message) []llm.Message {
    // ① 滑动窗口：只留最近 Window 条
    if len(msgs) > s.cfg.Window {
        msgs = msgs[len(msgs)-s.cfg.Window:]
    }
    out := []llm.Message{}
    if s.summary != "" {   // ② 若有历史摘要，作为 system 前缀
        out = append(out, llm.Message{Role: llm.RoleSystem, Content: "【历史对话摘要】" + s.summary})
    }
    out = append(out, msgs...)

    // ③ 超预算时压缩最旧的工具消息（它们通常最长且可重新获取）
    // 顺序：先丢窗口外 → 截断旧 tool 消息为 200 字并标记 …[compressed]
    return out
}
```

裁剪优先级的原则：**宁可压缩工具观察结果，也不丢用户说过的话和最终回答**。

## ② 长期记忆：抽取 → 去重合并 → 召回

思路借鉴 mem0（`internal/memory/long_term/long_term.go`）。以"用户说：我平时喜欢用 Go，最近在准备面试"为例：

```text
写入（每 memory_extract_every=6 条消息触发一次，异步失败不影响对话）：
  LLM 抽取事实 → ["用户偏好使用 Go 语言", "用户正在准备面试"]
  → 每条事实向量化
  → 在 Milvus 集合 memories 里找相似记忆
  → 把「已有候选记忆」+「新事实」交给 LLM 决定操作：
        ADD 新增 / UPDATE 更新旧记忆 / DELETE 删除过时记忆 / NOOP 重复忽略
  → 执行操作：写 memories 表 + 写向量

召回（对话前）：
  把用户当前问题向量化
  → Milvus 搜索 top 3 相似记忆
  → 只保留当前用户/当前 Agent 的、状态 active 的记忆
  → 拼成 "【关于用户的长期记忆】\n- ..." 注入 system prompt
```

抽取提示词（源码常量，可整段复制）：

```go
const extractPrompt = `从对话中提取关于用户的长期有用事实（偏好、背景、约束、进行中的事项）。
规则：1. 每条事实一句独立陈述；2. 只输出 JSON 数组，无其他文字；3. 无可提取内容输出 []。
示例：["用户偏好使用 Go 语言","用户正在准备系统设计面试"]`
```

操作判定提示词：

```go
const opsPrompt = `基于新记忆与已有记忆列表，判定每条新记忆的操作：
ADD(新增)、UPDATE(id,更新为)、DELETE(id,过时删除)、NOOP(重复忽略)。
只输出 JSON 数组：[{"op":"ADD","content":"..."},{"op":"UPDATE","id":1,"content":"..."},{"op":"DELETE","id":2}]`
```

### 关键实现：ExtractAndStore（简化）

```go
func (m *Manager) ExtractAndStore(ctx context.Context, userID int64, agentID *int64, msgs []llm.Message) error {
    // 1. 把最近消息拼成文本，让低成本模型抽取事实 JSON 数组
    resp, _, err := m.gateway.Chat(ctx, m.extractMdl(), nil, &llm.ChatRequest{...})
    // 解析出 facts []string；解析失败或为空则静默返回

    // 2. 事实批量向量化
    factVecs, err := m.gateway.Embed(ctx, m.embedMdl(), facts)

    // 3. 用第一条事实向量搜索相似记忆，从 PG 取对应用户的 active 记忆作为候选
    existing, _ := m.store.Search(ctx, m.collection, factVecs[0], 10)

    // 4. 让 LLM 输出操作数组 ADD/UPDATE/DELETE/NOOP
    // 5. 逐个执行：写入/更新 PG + Upsert 向量；DELETE/NOOP 相应处理
    return nil
}
```

### 召回：Recall

```go
func (m *Manager) Recall(ctx context.Context, userID int64, agentID *int64, query string) ([]model.Memory, error) {
    vec, err := m.gateway.Embed(ctx, m.embedMdl(), []string{query})
    if err != nil { return nil, err }
    hits, err := m.store.Search(ctx, m.collection, vec[0], m.cfg.RecallTopK)
    // 按 userID / agentID 过滤，只返回当前用户有权访问的 active 记忆
    // 同时 HitCount++、LastHitAt 更新，便于前端展示命中次数
    return out, nil
}
```

注意：向量库本身不带用户隔离查询条件时，必须回 PG 用 `ListActive(userID, agentID)` 做权限过滤，避免把 A 用户的记忆召回给 B 用户。这是**多租户安全的关键点**。

## ③ 在对话流程里如何接入

`chatsvc.go` 中：

- **召回**：`ag.MemoryLongEnabled == true` 且 memory manager 存在时，调用 `s.memory.Recall(...)`，结果拼进 `memoryBlock`，最终进入 system prompt；
- **抽取**：`pump` 在对话结束后，根据消息计数判断达到 `memory_extract_every`，在后台 goroutine 中调用 `ExtractAndStore`；
- **降级**：Milvus 的 `memories` 集合准备失败不阻断启动（日志警告），召回失败只记 warn，不影响正常对话。

Agent 配置表里有三个相关开关：`memory_enabled`（是否用短期历史）、`memory_window`（窗口大小）、`memory_long_enabled`（是否启用长期记忆）。默认助手（`agent_id=0`）不启用长期记忆；需要在「Agents」页面创建/编辑 Agent 时打开。

## ④ MemoryService 与接口

`internal/service/memorysvc.go` 提供：

| 接口 | 作用 |
|---|---|
| `GET /api/v1/memories` | 列出当前用户的记忆（按状态/Agent 过滤） |
| `POST /api/v1/memories/extract` | 手动触发一次记忆抽取 |
| `POST /api/v1/memories/:id/archive` | 归档某条记忆（status 变为 archived，不再召回） |
| `DELETE /api/v1/memories/:id` | 删除记忆（同时删向量） |

## ⑤ 本章验收

1. 在 Agents 里创建一个开启长期记忆的 Agent（或直接给现有 Agent 打开 `memory_long_enabled`）；
2. 和它说一句「记住：我喜欢用 Go 写后端」；
3. 继续聊几句触发抽取（默认每 6 条消息一次），或到「记忆」页面点手动抽取，应看到生成的事实；
4. 新建一个会话继续问「我平时喜欢什么语言？」，开启长期记忆后应能召回。

## ⑥ 常见坑

| 问题 | 原因 | 解决 |
|---|---|---|
| 记忆页一直是空的 | 没开长期记忆 / 没触发抽取 / 没配 embedding 模型 | 检查 Agent 开关、手动点抽取；看后端日志 `long-term memory` |
| 记忆重复堆积 | LLM 判定操作不稳定 | 调整 `SimilarityThreshold`（默认 0.88）或提示词 |
| 召回错误用户的记忆 | 只在向量库过滤没回 PG 校验 | 必须按 `userID` 在 PG 过滤后再返回 |
| 启动日志警告 ensure memory collection failed | Milvus 没起或维度不对 | 确认 milvus 容器健康、embedding 维度与 `milvus.dim` 一致 |

下一章把多个步骤编排成自动流程：[工作流引擎](/guide/workflow)。
