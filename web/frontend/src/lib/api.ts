export class ApiError extends Error {}

export type Json = Record<string, any>

/** fetch + JSON with the server's {success:false, message} convention. */
export async function api<T extends Json = Json>(url: string, body?: unknown, headers: Record<string, string> = {}): Promise<T> {
  const init: RequestInit = { credentials: 'same-origin', headers: { accept: 'application/json', ...headers } }
  if (body !== undefined) {
    init.method = 'POST'
    init.body = JSON.stringify(body)
    ;(init.headers as Record<string, string>)['content-type'] = 'application/json'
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
