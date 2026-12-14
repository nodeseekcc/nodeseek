export class ApiError extends Error {}

export type Json = Record<string, any>

// Endpoints behind the server's optional request signing (VERIFY_DYNAMIC_SIGN).
const signedRe = /^\/api\/(vote|stardust|promotion)\//

/** x-dynamic-sign: sha1 of method, full URL, user agent and body. */
async function dynamicSign(method: string, url: string, body: string): Promise<string> {
  if (!crypto.subtle) return 'a'.repeat(40) // plain-HTTP origins; the server accepts this there
  const full = new URL(url, location.href).href
  const data = new TextEncoder().encode(`${method}\n\n${full}\n\n${navigator.userAgent}\n\n${body}`)
  const sum = new Uint8Array(await crypto.subtle.digest('SHA-1', data))
  return Array.from(sum, (b) => b.toString(16).padStart(2, '0')).join('')
}

/** fetch + JSON with the server's {success:false, message} convention. */
export async function api<T extends Json = Json>(url: string, body?: unknown, headers: Record<string, string> = {}): Promise<T> {
  const init: RequestInit = { credentials: 'same-origin', headers: { accept: 'application/json', ...headers } }
  const h = init.headers as Record<string, string>
  if (body !== undefined) {
    init.method = 'POST'
    init.body = JSON.stringify(body)
    h['content-type'] = 'application/json'
  }
  if (signedRe.test(new URL(url, location.href).pathname)) {
    h['x-dynamic-sign'] = await dynamicSign(init.method || 'GET', url, (init.body as string) || '')
  }
  let res: Response
  try {
    res = await fetch(url, init)
  } catch {
    throw new ApiError('网络错误，请检查连接后重试')
  }
  let data: Json
  try {
    data = await res.json()
  } catch {
    throw new ApiError(`请求失败（${res.status}）`)
  }
  if (data.success === false || !res.ok) {
    throw new ApiError(String(data.message || `请求失败（${res.status}）`))
  }
  return data as T
}

export function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e)
}
