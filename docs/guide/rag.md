# RAG 知识库：让模型读你的文档

**RAG（Retrieval-Augmented Generation，检索增强生成）**：模型不知道你公司内部的文档，那就先把文档切片存进向量库，用户提问时先检索出最相关的几段，拼进提示词让模型「开卷考试」。

对应源码：`internal/rag/`、`internal/vector/`、`internal/service/kbsvc.go`、`internal/worker/worker.go`。

## ① 先理解几个词

| 词 | 白话 |
|---|---|
| **分块（Chunk）** | 把长文档切成 500 字左右的小段，每段是检索的最小单位 |
| **Embedding（向量化）** | 把一段文字变成一串数字（如 1024 个浮点数），语义相近的文字向量距离近 |
| **向量数据库 Milvus** | 专门存向量并快速找"最相似 topK"的数据库 |
| **稠密检索** | 用向量找语义相似（问"怎么请假"能找到"休假流程"） |
| **关键词检索 / BM25** | 按字面词命中打分（专有名词、错误码、编号用这个更准） |
| **RRF** | 把两路检索结果按名次融合成一个分数 |
| **Rerank（重排）** | 用专门模型对候选再精排一次（可选，本项目未配置时自动跳过） |

## ② 两条流程：写入和查询

```text
【写入 Index（异步）】
前端上传文件
 → KBService.UploadDoc：校验大小/类型，写 documents(pending)，传 MinIO 存原件
 → Redis Stream 投递任务 {doc_id}
 → Worker 消费：
     取原文 → loader 解析(pdf/docx/md/txt/html) → status=chunking
     → splitter 分块 → 分块写 PG(document_chunks) 得到 chunk.ID
     → 批量调 Embedding 模型 → 向量写 Milvus(集合 kb_{id})，主键=chunk.ID
     → 更新 doc 统计，status=ready

【检索 Retrieve（同步）】
用户提问
 → 问题向量化 → Milvus 找 top 25 相似分块（稠密）
 → 关键词分词 → PG 里做 BM25-lite 打分取 top 25（关键词）
 → RRF 融合 → 按 chunk ID 回 PG 补正文
 → (有 rerank 模型则重排) → 截取 top 5 → 拼成 refs + 上下文注入 system
```

状态机：`pending → parsing → chunking → embedding(内部) → ready / failed`。任何一步失败写 `documents.error` 并进死信队列。

## ③ 上传与投递任务

完整 `internal/service/kbsvc.go`（上传校验、MinIO 对象键、落库、投递 Redis Stream，以及知识库 CRUD 与检索测试）：

> **依赖安装**：本文件导入了第三方包 `github.com/minio/minio-go/v7`（`v7.3.0`）。自己新建模块时，先执行 `go get github.com/minio/minio-go/v7@v7.3.0` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/service/kbsvc.go

为什么传输文件后是异步解析？PDF 解析和向量化可能几十秒，同步等会让 HTTP 请求超时；异步后接口立刻返回 `pending`，前端轮询文档状态即可。**记得另开终端跑 `make run-worker`**，否则文档永远停在 `pending`。

创建知识库时 `CreateKB` 会自动创建 Milvus 集合 `kb_{id}`（维度来自 `config.yaml` 的 `milvus.dim: 1024`，必须与 embedding 模型输出维度一致）。

## ④ 解析与分块

- **Loader**（`internal/rag/loader/loader.go`）：按扩展名分发
  - PDF 用 `dslipak/pdf` 逐页提取文本（保留页码，引用可显示"第几页"）
  - DOCX 本质是 zip，用标准库解压读 `word/document.xml` 去标签，不引重依赖
  - md/txt/html 去标签按约 1024 字符分「页」模拟页码
- **Splitter**（`internal/rag/splitter/splitter.go`）：先按 Markdown 标题 (`#`) 分段，再递归按分隔符优先级 `\n\n → \n → 。 → . → 空格 → 硬切` 切到 `chunk_size`（默认 512 字符），块之间保留 `chunk_overlap`（默认 64 字符）重叠，避免一句话被从中间切断导致语义丢失。

完整 `internal/rag/loader/loader.go`：

> **依赖安装**：本文件导入了第三方包 `github.com/dslipak/pdf`（`v0.0.2`）。自己新建模块时，先执行 `go get github.com/dslipak/pdf@v0.0.2` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/rag/loader/loader.go

完整 `internal/rag/splitter/splitter.go`（按标题分段、按分隔符优先级递归切块、块间保留 overlap）：

<<< @/examples/reference/backend/internal/rag/splitter/splitter.go

## ⑤ 向量库写入与检索

`vector.Store` 是对向量库的抽象接口（`internal/vector/store.go`），Milvus 实现是 `milvus_store.go`。完整接口定义：

<<< @/examples/reference/backend/internal/vector/store.go

Milvus 是 schema-first："插入不会自动建集合"。`EnsureCollection` 幂等执行：不存在就建集合 schema（`id / doc_id / seq / page / content / dense` 向量列）→ 建 HNSW 索引 → Load。集合分为知识库集合 `kb_{id}` 和长期记忆集合 `memories`（字段略有不同）。完整 Milvus 实现 `internal/vector/milvus_store.go`：

> **依赖安装**：本文件导入了第三方包 `github.com/milvus-io/milvus-sdk-go/v2`（`v2.4.2`）。自己新建模块时，先执行 `go get github.com/milvus-io/milvus-sdk-go/v2@v2.4.2` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/vector/milvus_store.go

写入与检索流程都在 `internal/rag/engine/engine.go`。完整源码：

> **依赖安装**：本文件导入了第三方包 `gorm.io/datatypes`（`v1.2.7`）。自己新建模块时，先执行 `go get gorm.io/datatypes@v1.2.7` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/rag/engine/engine.go

注意 `embedMdl` 是一个**函数**（`func() *llm.ModelDescriptor`），每次调用实时查库解析，这样管理员在后台换了 embedding 模型后不用重启服务。

## ⑥ 混合检索与 RRF 融合

这是 RAG 最有意思的部分（下面代码摘自上文完整 `engine.go` 的 `Engine.Retrieve`，只保留主干调用顺序）：

```go
// ① 稠密检索：问题向量 → Milvus top 25
queryVecs, err := e.gateway.Embed(ctx, e.embedMdl(), []string{query})
denseHits, err := e.store.Search(ctx, kb.MilvusCollection, queryVecs[0], int(e.cfg.DenseTopK))

// ② 关键词检索：查询分词（英文按词、中文按 2-gram）→ PG BM25-lite top 25
terms := extractTerms(query)                 // "如何请假" -> ["如何","何请","请假"]
kwHits, _ := e.repo.KeywordSearch(ctx, kb.ID, terms, int(e.cfg.SparseTopK))

// ③ RRF 融合
fused := Fuse(denseHits, kwHits, e.cfg.RRFK, int(e.cfg.FusedTopN))

// ④ 回表补正文（Milvus 的 content 列可能为空/需要权威数据，按 chunk.ID 回 PG 查）
// ⑤ 可选 Rerank；⑥ 截断 FinalTopK=5，组装 []Ref 返回
```

**RRF 公式**（`internal/rag/engine/fusion.go`）：

```text
score(d) = Σ  1 / (k + rank_i(d))      k 默认 60，rank 从 1 开始
```

只跟"名次"有关，不关心两路原始分数一个 0.8 一个 12.5 不可比的问题。完整 `internal/rag/engine/fusion.go`：

> **依赖安装**：本文件导入了第三方包 `gorm.io/datatypes`（`v1.2.7`）。自己新建模块时，先执行 `go get gorm.io/datatypes@v1.2.7` 安装依赖；使用仓库或 `docs/examples/go` 示例模块时依赖已写入 `go.mod`，执行 `go mod download` 即可。

<<< @/examples/reference/backend/internal/rag/engine/fusion.go

> 小坑（源码注释专门提醒）：若启用 rerank，阈值过滤用的是 rerank 分数（0~1）；未启用时分数是 RRF 分（约 0.01~0.03），所以阈值过滤只在 rerank 生效时应用，否则会误杀全部结果。

## ⑦ 检索结果怎么进入对话

两条路径：

1. **自动注入**：Agent 配置了 `kb_ids`，`chatsvc.buildRunInput` 在对话前调用 `retrieveKBs` 检索多个知识库，把内容拼成 system 提示（`BuildContext`），并把 `refs` 通过 SSE `refs` 事件推给前端展示引用来源；
2. **工具调用**：Agent 绑定了 `kb_search` 工具，模型自己决定什么时候、查哪个知识库（参数 `kb_id` + `query`）。

## ⑧ 检索测试台与验收

> 以下验收基于**完整后端** + 前端 + Worker（`backend/` 已补全、`make compose-core` 与 `make migrate` 已完成，并已配置对话模型和 embedding 模型；若只跑独立示例，见本章末尾的 `ch10-rag`）。

1. 确认已配置好 embedding 模型（别名 `bge-m3`，1024 维；DeepSeek 不支持 embedding，可用 Ollama 或 SiliconFlow）并启动 Worker（`cd backend && make run-worker`）；
2. 前端进入「知识库」→ 新建知识库 → 上传一个 txt/md/pdf；
3. 文档状态从 pending 变为 ready，查看分块列表；
4. 在检索测试台输入问题，能看到命中的分块、页码、分数；
5. 创建一个绑定该知识库的 Agent，问文档里的内容，回答应带引用。

## ⑨ 常见坑

| 问题 | 原因 | 解决 |
|---|---|---|
| 文档一直 `pending` | Worker 没启动，或 Redis Stream 没被消费 | `make run-worker` |
| 文档 `failed` | 解析失败/embedding 调用失败，看 `documents.error` | 检查文件是否加密 PDF、embedding 模型和 Key |
| 检索不到 | embedding 维度与 `milvus.dim` 不一致；或未 ready | 重建知识库/集合；确认模型维度 1024 |
| 建知识库报"未找到可用的向量化模型配置" | 没有 embedding 类型模型 | 左侧导航「模型管理」新增 `bge-m3` embedding 模型 |
| 中文关键词检索差 | 教学版用 bigram 分词 | 可演进为 jieba 等分词器 |
| MinIO 上传失败 | bucket 权限/凭据 | 核对 `configs/config.yaml` 与 compose 中 minioadmin |

## 本章完整可运行代码

完整示例位于 `docs/examples/go/ch10-rag/`。为了让示例离线也能运行，用“字符 bigram 哈希”代替真实 embedding；换成真实模型时只需替换 `embed` 函数，把 `Store` 换成 Milvus。示例只用标准库；真实后端额外使用 Milvus SDK、`github.com/dslipak/pdf`、GORM，完整依赖见[环境搭建 → 安装 Go 模块依赖](/guide/env#安装-go-模块依赖)：

```bash
cd docs/examples/go
go mod download   # 首次拉代码后执行
go run ./ch10-rag
```

示例离线用字符 bigram 哈希向量做稠密检索，然后打印两条命中片段和拼好的提示词；实际输出以运行结果为准（top1 为 doc-2 的首个片段，top2 为 doc-1 的片段）。

完整 `main.go`：

<<< @/examples/go/ch10-rag/main.go

下一章：让 Agent 记住用户——[记忆系统](/guide/memory)。
