---
layout: home

hero:
  name: NexusAgent 学习手册
  text: 从 0 到 1 手写 Go 智能体平台
  tagline: 写给没有 Go 和 Agent 基础的小白：每一章都能照抄代码、跑出结果，再读懂原理。
  actions:
    - theme: brand
      text: 开始学习
      link: /guide/roadmap
    - theme: alt
      text: 先跑起来
      link: /guide/env
    - theme: alt
      text: 术语表
      link: /appendix/glossary

features:
  - title: 按里程碑推进
    details: 从环境搭建 → Go 基础 → 后台骨架 → LLM 网关 → ReAct → RAG → 工作流 → 前端 → 上线，共 15 章，每章都有完整可运行示例与上手验收步骤。
  - title: 代码可直接复制
    details: 核心逻辑逐段贴出并解释作用；重复性的模型定义、路由、配置读取等直接给出现成代码或对应源码位置。
  - title: 对照真实源码
    details: 所有代码片段都来自仓库里的真实实现，章节末尾标注对应文件，方便边学边翻源码。
  - title: 面向小白
    details: Go 语法、goroutine、SSE、向量检索、ReAct 等概念都用生活化类比讲清楚，不默认你懂 Agent 开发。
---

## 这套文档怎么用

1. **先读「学习路线」**：知道整个项目由哪些模块组成，以及先后依赖关系。
2. **跟着「环境搭建」跑通一次完整流程**：先看到效果（登录 → 配模型 → 对话），再回头拆解。
3. **按章节顺序实现**：每一章都包含「本章目标 → 概念解释 → 动手实现 → 代码说明 → 验收 → 常见坑」。
4. **卡住时查附录**：术语表、接口速查、常见错误排错。

::: tip 学习方式建议
不要一上来追求理解每一行。第一遍：照着步骤把功能跑通，观察现象；第二遍：读「代码说明」理解每段代码的作用；第三遍：合上文档自己重写核心函数（比如 `NaiveAgent.Run`、`Fuse` 融合检索）。
:::

## 项目能力一览

| 能力 | 你会学到 |
|---|---|
| 后台地基 | 配置管理、结构化日志、路由与中间件、统一错误码 |
| 数据层 | PostgreSQL 表设计、SQL 迁移、GORM 数据访问 |
| 认证安全 | bcrypt 密码、JWT 双 Token、Redis 白名单轮换、AES-GCM 加密 |
| 大模型网关 | OpenAI 兼容协议、流式解析、重试 / 熔断 / 限流 / 降级 |
| 工具系统 | JSON Schema 工具定义、注册表、执行器、沙箱 |
| 智能体 | Function Calling、ReAct 循环、SSE 事件流、多智能体 Host/Expert |
| RAG | 文档解析、分块、向量化、 Milvus、稠密 + 关键词混合检索、RRF |
| 记忆 | 短期窗口裁剪、长期记忆抽取与去重合并 |
| 工作流 | YAML DSL、条件分支、并行、HITL 人工审批与恢复 |
| 协议集成 | MCP 客户端（JSON-RPC）、A2A 智能体互联 |
| 可观测 | Redis Streams 异步任务、OpenTelemetry / Jaeger、Prometheus / Grafana |
| 前端 | React + TypeScript + Zustand、双 Token 自动刷新、POST SSE 解析 |
