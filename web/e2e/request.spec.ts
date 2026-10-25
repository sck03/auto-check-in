import { test, expect } from '@playwright/test'
import { createServer } from 'node:http'
import { ConnectionChangedError, request, blob, setToken } from '../src/api'

test('请求超时覆盖完整 JSON 和图片响应体', async () => {
  const server = createServer((_req, res) => {
    res.writeHead(200, { 'Content-Type': 'application/json' })
    res.write('{')
    // Send headers immediately but leave the body stalled.
  })
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve))
  const address = server.address() as { port: number }
  const originalFetch = globalThis.fetch
  const originalWindow = globalThis.window
  globalThis.window = globalThis as unknown as Window & typeof globalThis
  globalThis.fetch = (input, options) =>
    originalFetch(`http://127.0.0.1:${address.port}${input}`, options)
  try {
    for (const read of [request, blob]) {
      const started = Date.now()
      const result = await Promise.race([
        read('/stalled', 'GET', undefined, { timeoutMs: 80 }).then(
          () => 'completed',
          () => 'aborted',
        ),
        new Promise<string>((resolve) => setTimeout(() => resolve('still reading'), 800)),
      ])
      expect(result).toBe('aborted')
      expect(Date.now() - started).toBeLessThan(800)
    }
  } finally {
    globalThis.fetch = originalFetch
    globalThis.window = originalWindow
    server.closeAllConnections()
    await new Promise<void>((resolve) => server.close(() => resolve()))
  }
})

test('条件读取复用未变化快照，更换令牌后清除缓存并隔离迟到响应', async () => {
  const originalFetch = globalThis.fetch
  const originalWindow = globalThis.window
  const originalStorage = globalThis.sessionStorage
  globalThis.window = globalThis as unknown as Window & typeof globalThis
  globalThis.sessionStorage = {
    setItem() {},
    removeItem() {},
    getItem() {
      return null
    },
  } as unknown as Storage
  const observed: { auth: string; etag: string | null }[] = []
  let release = () => {}
  const gate = new Promise<void>((resolve) => {
    release = resolve
  })
  globalThis.fetch = async (_input, options) => {
    const headers = new Headers(options?.headers)
    const auth = headers.get('Authorization') || ''
    const etag = headers.get('If-None-Match')
    observed.push({ auth, etag })
    if (auth === 'Bearer old-fixture-token') await gate
    const tag = auth === 'Bearer old-fixture-token' ? '"old"' : '"current"'
    return etag === tag
      ? new Response(null, { status: 304, headers: { ETag: tag } })
      : Response.json([{ account: auth }], { headers: { ETag: tag } })
  }
  try {
    setToken('current-fixture-token')
    const first = await request('/accounts')
    expect(await request('/accounts')).toBe(first)
    expect(observed.at(-1)?.etag).toBe('"current"')
    setToken('old-fixture-token')
    const old = request('/accounts')
    setToken('current-fixture-token')
    const current = await request('/accounts')
    expect(observed.at(-1)?.etag).toBeNull()
    release()
    await expect(old).rejects.toBeInstanceOf(ConnectionChangedError)
    expect(await request('/accounts')).toBe(current)
    expect(observed.at(-1)?.etag).toBe('"current"')
  } finally {
    release()
    setToken('')
    globalThis.fetch = originalFetch
    globalThis.window = originalWindow
    globalThis.sessionStorage = originalStorage
  }
})

test('切换连接后拒绝旧 304 和正在读取的正文，不向调用者返回旧账号', async () => {
  const originalFetch = globalThis.fetch
  const originalWindow = globalThis.window
  const originalStorage = globalThis.sessionStorage
  globalThis.window = globalThis as unknown as Window & typeof globalThis
  globalThis.sessionStorage = {
    setItem() {},
    removeItem() {},
    getItem() {
      return null
    },
  } as unknown as Storage
  try {
    for (const mode of ['304', 'body', 'error']) {
      let release = () => {}
      let started = () => {}
      const gate = new Promise<void>((resolve) => {
        release = resolve
      })
      const reading = new Promise<void>((resolve) => {
        started = resolve
      })
      let oldReads = 0
      globalThis.fetch = async (_input, options) => {
        const headers = new Headers(options?.headers)
        const old = headers.get('Authorization') === 'Bearer old-token'
        if (!old && headers.get('If-None-Match') === '"current"')
          return new Response(null, { status: 304, headers: { ETag: '"current"' } })
        if (!old) return Response.json([{ account: 'current' }], { headers: { ETag: '"current"' } })
        if (++oldReads === 1)
          return Response.json([{ account: 'old' }], { headers: { ETag: '"old"' } })
        if (mode === '304') {
          started()
          await gate
          return new Response(null, { status: 304, headers: { ETag: '"old"' } })
        }
        return new Response(
          new ReadableStream({
            start(controller) {
              controller.enqueue(new TextEncoder().encode(mode === 'body' ? '[' : '{'))
              started()
              void gate.then(() => {
                controller.enqueue(
                  new TextEncoder().encode(
                    mode === 'body'
                      ? '{"account":"old"}]'
                      : '"error":{"message":"old unauthorized"}}',
                  ),
                )
                controller.close()
              })
            },
          }),
          { status: mode === 'error' ? 401 : 200, headers: { ETag: '"old"' } },
        )
      }
      setToken('old-token')
      await request('/accounts')
      const old = request('/accounts')
      const rejected = expect(old).rejects.toBeInstanceOf(ConnectionChangedError)
      await reading
      setToken('current-token')
      const current = await request('/accounts')
      release()
      await rejected
      expect(await request('/accounts')).toBe(current)
    }
  } finally {
    setToken('')
    globalThis.fetch = originalFetch
    globalThis.window = originalWindow
    globalThis.sessionStorage = originalStorage
  }
})
