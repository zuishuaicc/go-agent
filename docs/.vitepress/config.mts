import { defineConfig } from 'vitepress'

export default defineConfig({
  lang: 'zh-CN',
  title: 'NexusAgent 学习手册',
  description: '从 0 到 1 手写一个 Go 智能体平台：Go 零基础 → ReAct / RAG / 工作流 / MCP / A2A → 上线',
  cleanUrls: true,
  lastUpdated: true,
  head: [
    ['meta', { name: 'theme-color', content: '#5c73e6' }],
  ],
  themeConfig: {
    nav: [
      { text: '首页', link: '/' },
      { text: '学习路线', link: '/guide/roadmap' },
      { text: '环境准备', link: '/guide/env' },
      { text: '附录', link: '/appendix/glossary' },
    ],
    sidebar: [
      {
        text: '开始之前',
        items: [
          { text: '学习路线与项目全景', link: '/guide/roadmap' },
          { text: '环境搭建与首次跑通', link: '/guide/env' },
          { text: '渐进式开发与调试路线', link: '/guide/incremental' },
          { text: 'Go 零基础速成', link: '/guide/go-basics' },
        ],
      },
      {
        text: '阶段一：后端工程地基',
        items: [
          { text: '工程骨架：配置 / 日志 / HTTP', link: '/guide/skeleton' },
          { text: '数据层：PostgreSQL 与 GORM', link: '/guide/database' },
          { text: '认证与安全：JWT / 加密', link: '/guide/auth' },
        ],
      },
      {
        text: '阶段二：AI 核心能力',
        items: [
          { text: 'LLM 网关：接入大模型', link: '/guide/llm' },
          { text: '工具系统：给模型装上手脚', link: '/guide/tools' },
          { text: 'ReAct 智能体与流式对话', link: '/guide/agent' },
          { text: 'RAG 知识库：让模型读你的文档', link: '/guide/rag' },
          { text: '记忆系统：短期与长期记忆', link: '/guide/memory' },
        ],
      },
      {
        text: '阶段三：进阶与平台化',
        items: [
          { text: '工作流引擎：YAML 编排与审批', link: '/guide/workflow' },
          { text: 'MCP 与 A2A 协议集成', link: '/guide/mcp-a2a' },
          { text: '异步任务与可观测性', link: '/guide/async-observability' },
          { text: 'React 前端控制台', link: '/guide/frontend' },
          { text: '联调、测试与上线', link: '/guide/deploy' },
        ],
      },
      {
        text: '附录',
        items: [
          { text: '术语表', link: '/appendix/glossary' },
          { text: '接口与 SSE 事件速查', link: '/appendix/api' },
          { text: '完整后端源码（可直接复制）', link: '/appendix/source' },
          { text: '常见问题与排错', link: '/appendix/faq' },
        ],
      },
    ],
    outline: { level: [2, 3], label: '本页大纲' },
    docFooter: { prev: '上一章', next: '下一章' },
    search: { provider: 'local' },
    footer: {
      message: '配套源码：NexusAgent —— 从零手写 Go 智能体平台',
      copyright: 'MIT License',
    },
  },
})
