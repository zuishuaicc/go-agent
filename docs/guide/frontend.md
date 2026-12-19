# React 前端控制台

后端提供 HTTP + SSE 接口，前端是用户真正看到的地方：登录、流式对话、管理 Agent / 知识库 / 工作流 / 模型 / 集成。对应源码：`frontend/`。技术栈：React 18 + TypeScript（strict）+ Vite 7 + TailwindCSS 4 + Zustand 5 + React Router 7，Markdown 渲染用 `react-markdown` + `remark-gfm`，动画用 GSAP。

> 本章重点是**前端与后端的三个关键对接点**：HTTP 请求封装与自动刷新、POST + SSE 流式解析、状态管理。页面布局和组件样式可参考源码复制，不必背诵。

## ① 启动与目录

```bash
cd frontend
pnpm install
pnpm run dev      # http://localhost:5173
```

`vite.config.ts` 配置了代理：`/api` 和 `/healthz` → `http://localhost:8080`，所以开发时浏览器只和 5173 通信，无跨域问题。

```text
frontend/src/
├── main.tsx / App.tsx      # 挂载、路由入口
├── router.tsx              # 路由表 + RequireAuth / RequireAdmin 守卫
├── lib/
│   ├── request.ts          # fetch 封装、统一包络解包、401 自动刷新（单飞）
│   └── sse.ts              # POST /chat/stream 流式读取与帧解析
├── stores/
│   ├── auth.ts             # 登录态（access 内存，refresh localStorage），启动恢复会话
│   └── chat.ts             # 对话状态机：SSE 事件 → UI 状态
├── types/                  # 与后端字段对齐的 TS 类型
├── components/
│   ├── layout/             # AppLayout / Sidebar / Topbar
│   └── ui/                 # Modal / ConfirmDialog / Toast / primitives
└── pages/
    ├── LoginPage.tsx
    ├── chat/               # ChatPage / MessageBubble / TraceTimeline / Composer / SessionList
    ├── agents/             # AgentsPage
    ├── kbs/                # KnowledgeBasesPage / KBDetailPage（含检索测试台）
    ├── workflows/          # WorkflowsPage / WorkflowRunsPage（含 HITL 审批）
    ├── memories/           # MemoriesPage
    └── admin/              # ModelsAdminPage / IntegrationsPage
```

路由与守卫（`router.tsx`）：

```tsx
function RequireAuth({ children }: { children: ReactNode }) {
  const { user, bootstrapped } = useAuth();
  if (!bootstrapped) return <BootScreen />;                 // 防止刷新时闪跳登录页
  if (!user) return <Navigate to="/login" replace />;
  return <>{children}</>;
}

function RequireAdmin({ children }: { children: ReactNode }) {
  const user = useAuth((s) => s.user);
  if (user?.role !== 'admin') return <Navigate to="/chat" replace />;
  return <>{children}</>;
}
```

所有业务页都包在 `AppLayout` 里，子路由再嵌到 `RequireAuth` 下；`/admin/*` 额外套 `RequireAdmin`。

## ② Token 存储策略

| Token | 存哪里 | 原因 |
|---|---|---|
| access_token（15 分钟） | Zustand **内存**（`useAuth.accessToken`） | 关闭/刷新页面即丢，减少 XSS 盗取窗口；请求头由请求层注入 |
| refresh_token（7 天） | `localStorage`，key 为 `nx.refresh` | 刷新页面后还能用它静默换新 access，用户不必重新登录 |

页面刷新后的恢复流程（`stores/auth.ts` 的 `bootstrap`）：

```text
应用启动 → bootstrapped=false 显示启动屏
  → 读 localStorage 的 nx.refresh
  → refreshOnce() 调 /auth/refresh 换新 access
  → GET /me 取用户信息
  → 填 user → bootstrapped=true → 路由放行
```

注意 `bootstrap` 做了**模块级单飞**：React 18 StrictMode 开发模式下 effect 会执行两次，如果两次都去 refresh，因为后端 refresh token 一次性轮换，必然一个成功一个失败，失败方清掉 localStorage 会把刚换到的新 token 也删掉。用一个共享 `bootstrapPromise` 并复用请求层的 `refreshOnce()` 根治。

## ③ HTTP 请求层与 401 自动刷新

`lib/request.ts` 是前端所有业务请求的唯一出口，它解决四个问题：

1. **拼统一格式并解包**：后端返回 `{code, message, data}`；`code !== 0` 抛出 `ApiError(code, message, status)`，业务代码直接拿 `data`，用 try/catch 展示 `errMsg(e)`；
2. **自动带凭证**：`Authorization: Bearer <accessToken>`；
3. **401 自动刷新并重放**：收到 401 → 刷新令牌 → 用新令牌重试原请求（仅一次）；
4. **刷新单飞**：多个请求同时 401 时只发一次 `/auth/refresh`，其余共用同一个 Promise，防止 refresh token 互相挤掉。

核心代码：

```ts
let refreshing: Promise<string | null> | null = null;

async function doRefresh(): Promise<string | null> {
  const refreshToken = localStorage.getItem('nx.refresh');
  if (!refreshToken) return null;
  try {
    const res = await fetch('/api/v1/auth/refresh', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ refresh_token: refreshToken }),
    });
    const env = await res.json();
    if (res.status !== 200 || env.code !== 0 || !env.data) return null;
    localStorage.setItem('nx.refresh', env.data.refresh_token);
    onTokenRefreshed(env.data.access_token); // 同步更新内存 access token
    return env.data.access_token;
  } catch {
    return null;
  }
}

export function refreshOnce(): Promise<string | null> {
  refreshing ??= doRefresh().finally(() => { refreshing = null; });
  return refreshing;
}
```

请求函数里的 401 分支：

```ts
if (res.status === 401 && retry401) {
  const newToken = await refreshOnce();
  if (newToken) {
    return request<T>(path, { ...options, retry401: false }); // 重放一次，关闭重试防死循环
  }
  onAuthExpired();                                            // 清登录态 → 路由跳 /login
  throw new ApiError(20101, '登录已过期', 401);
}
```

`request.ts` 和 `auth.ts` 之间通过 `bindAuthHooks(getAccess, onExpired, onRefreshed)` 注入回调，避免两个模块循环 import。

快捷方法：`http.get/post/put/delete/upload`；上传用 `FormData` 时不要手动设 `Content-Type`，让浏览器自动生成 boundary。

## ④ POST + SSE 流式解析

浏览器原生的 `EventSource` **只支持 GET 且不能加自定义请求头**，而我们的对话接口是 `POST /api/v1/chat/stream`（JSON body），并用 `Authorization: Bearer` 认证。所以只能用 `fetch` + `ReadableStream` 手动读字节、拆帧（`lib/sse.ts`）。

后端帧格式固定为：

```text
event: delta
data: {"content":"你"}

event: delta
data: {"content":"好"}

event: done
data: {"finish_reason":"stop"}

```

每个帧以**空行** `\n\n` 结束。核心解析逻辑：

```ts
const reader = res.body!.getReader();
const decoder = new TextDecoder();
let buf = '';
let terminal = false; // 是否收到过 done/error

for (;;) {
  const { done: eof, value } = await reader.read();
  if (eof) break;
  buf += decoder.decode(value, { stream: true });

  // 按空行切帧；最后一段可能是半帧（TCP 分包），留到下一轮再拼
  const frames = buf.split('\n\n');
  buf = frames.pop() ?? '';

  for (const frame of frames) {
    const event = frame.match(/^event: (.+)$/m)?.[1] ?? '';
    const raw = frame.match(/^data: (.+)$/m)?.[1] ?? '{}';
    if (!event) continue;
    if (event === 'done' || event === 'error') terminal = true;
    try {
      onEvent({ event, data: JSON.parse(raw) });
    } catch {
      // 单帧 JSON 损坏不影响整条流
    }
  }
}

// 流结束但既没有 done 也没有 error，才算连接异常中断
if (!terminal) {
  onEvent({ event: 'error', data: { code: -1, message: '连接中断，回答可能不完整，请重发' } });
}
```

还有两个细节：

- **中断**：返回 `{ abort, done }`，`abort()` 调 `AbortController.abort()` 响应用户点「停止」；`catch` 时判断 `AbortError` 不算网络错误，不弹错误提示；
- **认证**：SSE 无法走请求层的 401 自动重放，所以要显式传 `token`（进入聊天页时请求层已确保 token 新鲜）；后端也不接受把 token 放 URL 查询参数（防止进访问日志/历史）。

## ⑤ 对话状态机：12 种事件 → UI

`stores/chat.ts` 是前端的心脏，把后端事件映射成界面状态：

| SSE 事件 | UI 变化 |
|---|---|
| `meta` | 新建助手消息气泡占位，记录 `session_id`（新会话首次发消息时创建） |
| `reasoning` | 气泡内折叠区灰色思考文字逐步追加 |
| `plan` | 计划卡片逐条勾选 |
| `tool_call` | 决策链时间线追加「调用中」节点（工具名、参数） |
| `tool_result` | 回填该节点结果、耗时、状态 |
| `agent_event` | 多智能体委派动效（delegate/progress/merge + expert） |
| `refs` | 气泡底部引用角标（文件名 + 页码） |
| `usage` | 成本 / token 角标 |
| `delta` | 正文打字机式追加 |
| `done` | 终态：解禁输入框，重新拉取会话列表同步服务端事实 |
| `error` | 显示错误条与重试入口，解禁输入框 |
| `approval` | 审批提示（配合工作流） |

流结束后从服务端重新拉会话列表，确保标题、消息数等与后端一致（**服务端是唯一事实源**）。刷新页面后，历史消息里持久化的 `metadata.agent_trace` 会被还原成 `TraceTimeline` 决策链时间线，所以刷新不会丢失思考过程。

其他页面职责：

- **Agents**：新建/编辑 Agent（系统提示词、模型、绑定工具、绑定知识库、记忆窗口/长期记忆开关、类型 host/plan-and-execute/react）；
- **知识库**：创建（自动对应一个 Milvus 集合）、上传文档、查看处理状态与分块、检索测试台；
- **工作流**：YAML 编辑（可先调校验接口）、运行、运行历史、待审批节点通过/驳回；
- **记忆**：列出/归档/删除长期记忆，手动触发抽取；
- **管理后台**：模型供应商与模型配置（API Key 只回显打码摘要）、MCP 与 A2A 集成中心。

## ⑥ 类型对齐与常见坑

`types/` 下 TS 接口要与后端 JSON 字段一致（snake_case，如 `session_id`、`model_config_id`、`access_token`）。后端字段名以 `internal/model/*.go` 和 handler 的请求结构体为准。

| 现象 | 原因 | 解决 |
|---|---|---|
| 刷新页面后弹「连接中断」 | 早期版本流结束无条件补发 error | 现在以是否收到 `done/error` 判断，检查该逻辑 |
| 偶发被踢回登录页 | 并发 refresh 未单飞或 bootstrap 被调两次 | 使用 `refreshOnce()` + `bootstrapPromise` |
| 流式内容偶尔缺字/截断 | 按行读取而未缓冲半帧 | 必须 `split('\n\n')` 后 `pop()` 留尾 |
| 上传失败或后端收不到文件 | 手动设了 `Content-Type: application/json` | 用 `http.upload` 传 FormData |
| 后端改了字段前端报 undefined | TS 类型/字段名未同步 | 对照 Go struct 的 json tag 修改 |
| 前端请求 404 | Vite 代理未生效或后端没启动 | 检查 `vite.config.ts` proxy 与 `lsof -i:8080` |

下一章把所有东西打包上线：[联调、测试与上线](/guide/deploy)。
