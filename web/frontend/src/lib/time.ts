// Mirrors relTimeZh in internal/app/next.go so refreshed labels match the
// server-rendered ones.
export function relTime(date: Date, now = Date.now()): string {
  const s = Math.max(0, Math.floor((now - date.getTime()) / 1000))
  if (s < 60) return '刚刚'
  if (s < 3600) return `${Math.floor(s / 60)} 分钟前`
  if (s < 86400) return `${Math.floor(s / 3600)} 小时前`
  if (s < 30 * 86400) return `${Math.floor(s / 86400)} 天前`
  const d = new Date(date.getTime() + 8 * 3600 * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`
}

export function refreshTimes(root: ParentNode = document): void {
  root.querySelectorAll<HTMLTimeElement>('time[data-rel]').forEach((el) => {
    const d = new Date(el.dateTime)
    if (!Number.isNaN(d.getTime())) el.textContent = relTime(d)
  })
}
