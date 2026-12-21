import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import {
  bootstrapUser,
  getAccessToken,
  login,
  setAccessToken,
  type User,
} from './lib/api'
import { streamChat, type StreamHandle } from './lib/sse'

interface UiMessage {
  role: 'user' | 'assistant'
  content: string
}

export default function App() {
  const [user, setUser] = useState<User | null>(null)
  const [username, setUsername] = useState('admin')
  const [password, setPassword] = useState('')
  const [input, setInput] = useState('')
  const [messages, setMessages] = useState<UiMessage[]>([])
  const [error, setError] = useState('')
  const [streaming, setStreaming] = useState(false)
  const handleRef = useRef<StreamHandle | null>(null)

  useEffect(() => {
    bootstrapUser()
      .then((u) => {
        if (u) setUser(u)
      })
      .catch(() => undefined)
  }, [])

  async function onLogin(e: FormEvent) {
    e.preventDefault()
    setError('')
    try {
      const data = await login(username, password)
      setUser(data.user)
    } catch (err) {
      setError(err instanceof Error ? err.message : '登录失败')
    }
  }

  function logout() {
    handleRef.current?.abort()
    setAccessToken(null)
    localStorage.removeItem('nx.refresh')
    setUser(null)
    setMessages([])
  }

  function onSend(e: FormEvent) {
    e.preventDefault()
    const content = input.trim()
    if (!content || streaming) return

    setInput('')
    setError('')
    setStreaming(true)
    setMessages((prev) => [
      ...prev,
      { role: 'user', content },
      { role: 'assistant', content: '' },
    ])

    const handle = streamChat(
      '/api/v1/chat/stream',
      { content },
      (ev) => {
        if (ev.event === 'delta') {
          const delta = String(ev.data.content ?? '')
          setMessages((prev) => {
            const next = [...prev]
            const last = next[next.length - 1]
            if (last?.role === 'assistant') {
              next[next.length - 1] = { ...last, content: last.content + delta }
            }
            return next
          })
        } else if (ev.event === 'error') {
          setError(String(ev.data.message ?? '流式响应出错'))
        }
      },
      getAccessToken(),
    )
    handleRef.current = handle
    handle.done
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setError(err instanceof Error ? err.message : '请求失败')
      })
      .finally(() => {
        setStreaming(false)
        handleRef.current = null
      })
  }

  if (!user) {
    return (
      <main style={{ maxWidth: 360, margin: '80px auto', fontFamily: 'sans-serif' }}>
        <h2>NexusAgent 登录</h2>
        <form onSubmit={onLogin}>
          <p>
            <input
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              placeholder="用户名"
              style={{ width: '100%', padding: 8 }}
            />
          </p>
          <p>
            <input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="密码"
              style={{ width: '100%', padding: 8 }}
            />
          </p>
          <button type="submit" style={{ width: '100%', padding: 8 }}>
            登录
          </button>
        </form>
        {error && <p style={{ color: 'crimson' }}>{error}</p>}
      </main>
    )
  }

  return (
    <main style={{ maxWidth: 760, margin: '40px auto', fontFamily: 'sans-serif' }}>
      <header style={{ display: 'flex', justifyContent: 'space-between' }}>
        <strong>当前用户：{user.username}</strong>
        <button onClick={logout}>退出登录</button>
      </header>
      <section style={{ minHeight: 320, border: '1px solid #ddd', padding: 16, margin: '16px 0' }}>
        {messages.length === 0 && <p style={{ color: '#888' }}>输入问题开始流式对话</p>}
        {messages.map((m, i) => (
          <p key={i} style={{ whiteSpace: 'pre-wrap' }}>
            <strong>{m.role === 'user' ? '我' : '助手'}：</strong>
            {m.content}
          </p>
        ))}
      </section>
      {error && <p style={{ color: 'crimson' }}>{error}</p>}
      <form onSubmit={onSend} style={{ display: 'flex', gap: 8 }}>
        <input
          value={input}
          onChange={(e) => setInput(e.target.value)}
          placeholder="输入消息..."
          style={{ flex: 1, padding: 8 }}
        />
        <button type="submit" disabled={streaming}>
          {streaming ? '回答中...' : '发送'}
        </button>
        {streaming && (
          <button type="button" onClick={() => handleRef.current?.abort()}>
            停止
          </button>
        )}
      </form>
    </main>
  )
}
