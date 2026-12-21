// POST + SSE 流式解析：fetch + ReadableStream，按空行拆帧。
export interface SSEEvent {
  event: string
  data: Record<string, unknown>
}

export interface StreamHandle {
  abort: () => void
  done: Promise<void>
}

export function streamChat(
  path: string,
  body: unknown,
  onEvent: (ev: SSEEvent) => void,
  token?: string | null,
): StreamHandle {
  const controller = new AbortController()

  const done = (async () => {
    const headers: Record<string, string> = { 'Content-Type': 'application/json' }
    if (token) headers.Authorization = `Bearer ${token}`

    const res = await fetch(path, {
      method: 'POST',
      headers,
      body: JSON.stringify(body),
      signal: controller.signal,
    })
    if (!res.ok || !res.body) {
      throw new Error(`SSE request failed: ${res.status}`)
    }

    const reader = res.body.getReader()
    const decoder = new TextDecoder()
    let buf = ''
    let terminal = false

    for (;;) {
      const { done: eof, value } = await reader.read()
      if (eof) break
      buf += decoder.decode(value, { stream: true })

      // TCP 可能拆包/粘包：按 \n\n 切帧，最后半帧留到下一轮。
      const frames = buf.split('\n\n')
      buf = frames.pop() ?? ''

      for (const frame of frames) {
        const event = frame.match(/^event: (.+)$/m)?.[1] ?? ''
        const raw = frame.match(/^data: (.+)$/m)?.[1] ?? '{}'
        if (!event) continue
        if (event === 'done' || event === 'error') terminal = true
        try {
          onEvent({ event, data: JSON.parse(raw) as Record<string, unknown> })
        } catch {
          // 单帧 JSON 损坏不影响后续帧
        }
      }
    }

    if (!terminal) {
      onEvent({
        event: 'error',
        data: { code: -1, message: '连接中断，回答可能不完整，请重发' },
      })
    }
  })()

  return { abort: () => controller.abort(), done }
}
