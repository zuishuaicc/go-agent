# 记忆系统：短期与长期记忆

大模型本身没有记忆，每次调用都是"失忆"的。所谓记忆，就是**程序在每次调用前把该记得的东西重新塞回提示词**。项目分两层：短期记忆（当前对话窗口）和长期记忆（跨会话记住用户偏好）。对应源码：`internal/memory/`、`internal/service/memorysvc.go` 以及 `chatsvc.go` 中的调用。

## ① 短期记忆：滑动窗口 + Token 预算

用户发来第 50 条消息时，不能把之前 49 条全塞给模型（太贵、还可能超上下文）。`internal/memory/short_term/short_term.go` 完整源码：

<<< @/examples/reference/backend/internal/memory/short_term/short_term.go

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

完整 `internal/memory/long_term/long_term.go`（包含抽取提示词、操作判定提示词、`ExtractAndStore` 与 `Recall` 的完整实现）：

<<< @/examples/reference/backend/internal/memory/long_term/long_term.go

注意：向量库本身不带用户隔离查询条件时，必须回 PG 用 `ListActive(userID, agentID)` 做权限过滤，避免把 A 用户的记忆召回给 B 用户。这是**多租户安全的关键点**。

## ③ 在对话流程里如何接入

`chatsvc.go` 中：

- **召回**：`ag.MemoryLongEnabled == true` 且 memory manager 存在时，调用 `s.memory.Recall(...)`，结果拼进 `memoryBlock`，最终进入 system prompt；
- **抽取**：`pump` 在对话结束后，根据消息计数判断达到 `memory_extract_every`，在后台 goroutine 中调用 `ExtractAndStore`；
- **降级**：Milvus 的 `memories` 集合准备失败不阻断启动（日志警告），召回失败只记 warn，不影响正常对话。

Agent 配置表里有三个相关开关：`memory_enabled`（是否用短期历史）、`memory_window`（窗口大小）、`memory_long_enabled`（是否启用长期记忆）。默认助手（`agent_id=0`）不启用长期记忆；需要在「Agents」页面创建/编辑 Agent 时打开。

## ④ MemoryService 与接口

完整 `internal/service/memorysvc.go`：

<<< @/examples/reference/backend/internal/service/memorysvc.go

对应接口：

| 接口 | 作用 |
|---|---|
| `GET /api/v1/memories` | 列出当前用户的记忆（分页，不按状态过滤） |
| `POST /api/v1/memories/extract` | 手动触发一次记忆抽取 |
| `POST /api/v1/memories/:id/archive` | 归档某条记忆（status 变为 archived，不再召回） |
| `DELETE /api/v1/memories/:id` | 删除记忆（同时删向量） |

## ⑤ 本章验收

> 以下验收基于**完整后端** + 前端（`backend/` 已补全、容器与迁移已完成、已配置对话模型和 `bge-m3` embedding 模型；若只跑独立示例，见本章末尾的 `ch11-memory`）。

1. 在 Agents 里创建一个开启长期记忆的 Agent（或直接给现有 Agent 打开 `memory_long_enabled`）；
2. 和它说一句「记住：我喜欢用 Go 写后端」；
3. 继续聊几句触发抽取（默认每 6 条消息一次），或到「记忆」页面点「手动抽取」并填写该会话的 `session_id`，应看到生成的事实；
4. 新建一个会话继续问「我平时喜欢什么语言？」，开启长期记忆后应能召回。

## ⑥ 常见坑

| 问题 | 原因 | 解决 |
|---|---|---|
| 记忆页一直是空的 | 没开长期记忆 / 没触发抽取 / 没配 embedding 模型 | 检查 Agent 开关、手动点抽取；看后端日志 `long-term memory` |
| 记忆重复堆积 | LLM 判定操作不稳定 | 调整 `SimilarityThreshold`（默认 0.88）或提示词 |
| 召回错误用户的记忆 | 只在向量库过滤没回 PG 校验 | 必须按 `userID` 在 PG 过滤后再返回 |
| 启动日志警告 ensure memory collection failed | Milvus 没起或维度不对 | 确认 milvus 容器健康、embedding 维度与 `milvus.dim` 一致 |

## 本章完整可运行代码

完整示例位于 `docs/examples/go/ch11-memory/`，实现短期窗口 + 自动摘要、长期事实抽取与按用户召回。为了让示例离线可运行，长期抽取用关键词规则 + 内存切片模拟真实 `internal/memory/long_term` 的 LLM 抽取与 Milvus 向量召回（接口语义一致：按 userID 隔离、类别 + 内容去重、按查询相关度召回）。示例只用标准库；真实后端另需 Milvus SDK、Redis 与 GORM：

```bash
cd docs/examples/go
go mod download   # 首次拉代码后执行
go run ./ch11-memory
```

关键输出：

```text
long-term saved: [profile] 用户的名字是小明
long-term saved: [preference] 用户喜欢用 Go 写后端
--- long-term recall: query='Go' ---
[preference] 用户喜欢用 Go 写后端
```

完整 `main.go`：

<<< @/examples/go/ch11-memory/main.go

下一章把多个步骤编排成自动流程：[工作流引擎](/guide/workflow)。
