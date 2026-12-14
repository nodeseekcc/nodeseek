// The lucky draw, compatible with the original site's /lucky page: the same link
// gives the same winners. Randomness is the drand mainnet beacon for the
// reveal time; it seeds cyrb128 + sfc32 (bryc, public domain), whose values
// order the floors.

const DRAND_CHAIN = '8990e7a9aaed2ffed73dbd7092123d6f289930540d7651336225dc172e51b2ce'
const DRAND_GENESIS = 1595431050
const DRAND_PERIOD = 30

export interface Floor {
  floor_id: number
  member_id: number
  member_name: string
}

export interface Entry extends Floor {
  dup: boolean
  available: boolean
  reason?: string
  number?: number
}

export interface Draw {
  post: number
  time: number // reveal time, ms
  count: number
  start: number
  removeDuplicated: boolean
}

export function drandRound(timeMs: number): number {
  return Math.floor((timeMs / 1000 - DRAND_GENESIS) / DRAND_PERIOD)
}

export async function drandRandomness(timeMs: number): Promise<string> {
  const res = await fetch(`https://api.drand.sh/${DRAND_CHAIN}/public/${drandRound(timeMs)}`)
  if (!res.ok) throw new Error(`获取随机信标失败（${res.status}）`)
  const data = await res.json()
  return String(data.randomness)
}

function cyrb128(str: string): [number, number, number, number] {
  let h1 = 1779033703
  let h2 = 3144134277
  let h3 = 1013904242
  let h4 = 2773480762
  for (let i = 0; i < str.length; i++) {
    const k = str.charCodeAt(i)
    h1 = h2 ^ Math.imul(h1 ^ k, 597399067)
    h2 = h3 ^ Math.imul(h2 ^ k, 2869860233)
    h3 = h4 ^ Math.imul(h3 ^ k, 951274213)
    h4 = h1 ^ Math.imul(h4 ^ k, 2716044179)
  }
  h1 = Math.imul(h3 ^ (h1 >>> 18), 597399067)
  h2 = Math.imul(h4 ^ (h2 >>> 22), 2869860233)
  h3 = Math.imul(h1 ^ (h3 >>> 17), 951274213)
  h4 = Math.imul(h2 ^ (h4 >>> 19), 2716044179)
  return [(h1 ^ h2 ^ h3 ^ h4) >>> 0, (h2 ^ h1) >>> 0, (h3 ^ h1) >>> 0, (h4 ^ h1) >>> 0]
}

function sfc32(a: number, b: number, c: number, d: number): () => number {
  return () => {
    a >>>= 0
    b >>>= 0
    c >>>= 0
    d >>>= 0
    let t = (a + b) | 0
    a = b ^ (b >>> 9)
    b = (c + (c << 3)) | 0
    c = (c << 21) | (c >>> 11)
    d = (d + 1) | 0
    t = (t + d) | 0
    c = (c + t) | 0
    return (t >>> 0) / 4294967296
  }
}

/** A permutation of 0..n-1 derived from seed. */
export function permutation(seed: string, n: number): number[] {
  const rnd = sfc32(...cyrb128(seed))
  const vals: { v: number; i: number }[] = []
  for (let i = 0; i < n; i++) vals.push({ v: rnd(), i })
  return vals.sort((x, y) => x.v - y.v).map((x) => x.i)
}

/** Picks winners exactly like the original page did. */
export function pick(floors: Floor[], seed: string, d: Draw): Entry[] {
  const data: Entry[] = floors.map((f) => ({ ...f, dup: false, available: false }))
  const seen = new Set<number>()
  data.forEach((e, i) => {
    if (i < d.start) return
    if (seen.has(e.member_id)) e.dup = true
    else seen.add(e.member_id)
  })
  const out: Entry[] = []
  let won = 0
  for (const idx of permutation(seed, data.length)) {
    if (won >= d.count) break
    const e = data[idx]
    if (e.floor_id < d.start) {
      e.available = false
      e.reason = '低于起始楼层'
      continue
    }
    if (e.dup && d.removeDuplicated) {
      e.available = false
      e.reason = '重复'
    } else {
      e.available = true
      won++
    }
    out.push(e)
  }
  out.sort((x, y) => x.floor_id - y.floor_id)
  while (out.length && !out[out.length - 1].available) out.pop()
  let n = 0
  for (const e of out) if (e.available) e.number = ++n
  return out
}

export function drawURL(d: Draw): string {
  return `${location.origin}/lucky?post=${d.post}&time=${d.time}&count=${d.count}&start=${d.start}&duplicate=${!d.removeDuplicated}&mode=view`
}

export function parseDraw(q: URLSearchParams): Draw | null {
  if (q.get('mode') !== 'view') return null
  const d = {
    post: parseInt(q.get('post') || ''),
    time: parseInt(q.get('time') || ''),
    count: parseInt(q.get('count') || ''),
    start: parseInt(q.get('start') || ''),
    removeDuplicated: q.get('duplicate') === 'false',
  }
  return [d.post, d.time, d.count, d.start].every(Number.isFinite) ? d : null
}

export function floorLink(post: number, floor: number): string {
  const page = floor <= 0 ? 1 : Math.floor((floor - 1) / 10) + 1
  return `/post-${post}-${page}#${floor}`
}
