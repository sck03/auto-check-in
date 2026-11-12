async (a) => {
  if (location.origin !== a.origin) return {status: 0, body: ''};
  const key = Symbol.for('auto-check-in.requests');
  const requests = globalThis[key] ||= {pending: new Map(), canceled: 0n};
  if (a.cancel) {
    const id = BigInt(a.cancel);
    if (id > requests.canceled) requests.canceled = id;
    requests.pending.get(a.cancel)?.abort();
    return;
  }
  // Requests are serialized per session. Retain the cancellation watermark so
  // an older CDP evaluate arriving after its abort cannot start another fetch.
  if (BigInt(a.id) <= requests.canceled) throw new DOMException('Request canceled', 'AbortError');
  const controller = new AbortController();
  requests.pending.set(a.id, controller);
  try {
    const send = async () => {
    const response = await fetch(a.path, {
      method: a.method, headers: a.headers, credentials: 'include', cache: 'no-store',
      redirect: 'error', body: a.body === null ? undefined : JSON.stringify(a.body),
      signal: controller.signal,
    });
    const reader = response.body?.getReader();
    const decoder = new TextDecoder();
    const chunks = [];
    let bytes = 0;
    if (reader) {
      try {
        while (true) {
          const {done, value} = await reader.read();
          if (done) break;
          bytes += value.byteLength;
          if (bytes > a.limit) {
            await reader.cancel();
            throw Error('response exceeds 1 MiB');
          }
          chunks.push(decoder.decode(value, {stream: true}));
        }
      } finally {
        reader.releaseLock();
      }
    }
    return {status: response.status, body: chunks.join('') + decoder.decode(),
      retryAfter: response.headers.get('Retry-After') || ''};
    };
    return await (a.authRefresh && navigator.locks
      ? navigator.locks.request('new-api:auth-refresh', {mode: 'exclusive', signal: controller.signal}, send)
      : send());
  } finally {
    requests.pending.delete(a.id);
    if (!requests.pending.size && !requests.canceled) delete globalThis[key];
  }
}
