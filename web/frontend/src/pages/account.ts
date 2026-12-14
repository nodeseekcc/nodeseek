// Account and community pages that render data from the existing JSON APIs:
// check-in board, today's progress, coin and stardust ledgers, follows,
// invites, the moderation log and the lucky draw.
import { api, errText } from '../lib/api'
import { $, $$, busy, formError, h } from '../lib/dom'
import { relTime } from '../lib/time'
import { toast } from '../lib/toast'

const fmt = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'short', timeStyle: 'short' })
const when = (iso: string) => h('time', { datetime: iso, title: fmt.format(new Date(iso)), 'data-rel': '' }, relTime(new Date(iso)))
const signed = (n: number) => (n > 0 ? `+${n}` : String(n))
const diffCell = (n: number) => h('td', { class: 'num ' + (n > 0 ? 'pos' : n < 0 ? 'neg' : '') }, signed(n))
const user = (id: number, name: string) =>
  h('a', { class: 'user-chip', href: `/space/${id}` }, h('img', { class: 'avatar', src: `/avatar/${id}.png`, alt: '', width: '24', height: '24', loading: 'lazy' }), name)
const emptyRow = (cols: number, text: string) => h('tr', {}, h('td', { colspan: String(cols), class: 'empty' }, text))
const pageParam = () => Math.max(1, parseInt(new URLSearchParams(location.search).get('page') || '1') || 1)

/** Renders a prev/next pager into nav and calls go(page) on click. */
function pager(nav: HTMLElement | null, page: number, pages: number, go: (p: number) => void): void {
  if (!nav) return
  nav.hidden = pages <= 1
  if (pages <= 1) return
  const btn = (label: string, p: number, disabled: boolean) => {
    const b = h('button', { type: 'button', class: 'btn btn-sm', disabled }, label)
    b.addEventListener('click', () => go(p))
    return b
  }
  nav.replaceChildren(btn('上一页', page - 1, page <= 1), h('span', { class: 'hint' }, `第 ${page} / ${pages} 页`), btn('下一页', page + 1, page >= pages))
}

function setPage(p: number): void {
  const u = new URL(location.href)
  if (p > 1) u.searchParams.set('page', String(p))
  else u.searchParams.delete('page')
  history.replaceState(null, '', u)
  window.scrollTo({ top: 0 })
}

// ---- check-in ---------------------------------------------------------------

interface AttendRow {
  member_id: number
  member_name?: string
  gain: number
  created_at: string
}

async function board(root: HTMLElement): Promise<void> {
  const list = $('[data-board]', root.parentElement!)!
  const more = $('[data-more]', root.parentElement!)!
  let page = 1
  const load = async (reset: boolean) => {
    if (reset) page = 1
    const r = await api(`/api/attendance/board?page=${page}`)
    const rows = r.list as AttendRow[]
    const total = $('[data-total]', root)!
    total.hidden = false
    total.textContent = `今日 ${r.total} 人签到`
    const items = rows.map((x, i) =>
      h('li', { class: x.member_id === Number(document.body.dataset.uid) ? 'me' : '' }, h('span', { class: 'rank' }, String((page - 1) * 50 + i + 1)), user(x.member_id, x.member_name || ''), h('span', { class: 'gain' }, `+${x.gain} 鸡腿`), when(x.created_at)),
    )
    if (reset) list.replaceChildren(...(items.length ? items : [h('li', { class: 'empty' }, '今天还没有人签到')]))
    else list.append(...items)
    more.hidden = rows.length < 50
    const rec = $('[data-record]', root)
    if (rec && r.record) {
      rec.hidden = false
      rec.textContent = `今天已签到，获得 ${r.record.gain} 个鸡腿，排名第 ${r.order} 位。`
      $('[data-checkin]', root)!.hidden = true
    }
  }
  $('button', more)!.addEventListener('click', () => {
    page++
    void load(false)
  })
  root.addEventListener('click', async (e) => {
    const b = (e.target as HTMLElement).closest<HTMLButtonElement>('[data-attend]')
    if (!b) return
    try {
      const r = await busy(b, () => api(`/api/attendance${b.dataset.attend === 'random' ? '?random=true' : ''}`, {}))
      toast(r.message)
      await load(true)
    } catch (er) {
      toast(errText(er), 'error')
    }
  })
  await load(true)
}

async function progress(root: HTMLElement): Promise<void> {
  const [p, b] = await Promise.all([api('/api/progress/today'), api('/api/attendance/board?page=1')])
  const card = (label: string, used: number, max: number, note: string) =>
    h(
      'div',
      { class: 'progress-card' },
      h('span', { class: 'label' }, label),
      h('b', {}, `${used} / ${max}`),
      h('span', { class: 'meter', role: 'progressbar', 'aria-valuemin': '0', 'aria-valuemax': String(max), 'aria-valuenow': String(used) }, h('span', { style: `width:${max ? Math.min(100, (used / max) * 100) : 0}%` })),
      h('span', { class: 'hint' }, note),
    )
  $('[data-progress]', root)!.replaceChildren(
    card('发帖奖励', p.postBonusCount, p.maxPostBonusCount, '每天前几个主题各奖励鸡腿'),
    card('回帖奖励', p.commentBonusCount, p.maxCommentBonusCount, '每天前几条回复各奖励鸡腿'),
    card('免费加鸡腿', p.freeLikeUsed, p.maxFreeLike, '用完后加鸡腿需要消耗自己的鸡腿'),
  )
  const st = $('[data-attend-status]', root.parentElement!)!
  st.replaceChildren(
    b.record ? h('p', {}, `今天已签到，获得 ${b.record.gain} 个鸡腿，排名第 ${b.order} 位（共 ${b.total} 人）。`) : h('p', {}, '今天还没有签到。', h('a', { href: '/board' }, '去签到')),
  )
}

// ---- ledgers ----------------------------------------------------------------

async function credit(root: HTMLElement): Promise<void> {
  const tbody = $('tbody', root)!
  const go = async (page: number) => {
    const r = await api(`/api/account/credit/page-${page}`)
    const rows = r.data as [number, number, string, string][]
    tbody.replaceChildren(...(rows.length ? rows.map(([diff, bal, reason, t]) => h('tr', {}, h('td', {}, when(t)), h('td', {}, reason), diffCell(diff), h('td', { class: 'num' }, String(bal)))) : [emptyRow(4, '暂无记录')]))
    pager($('[data-pager]', root), page, Math.ceil(r.total / 20), (p) => {
      setPage(p)
      void go(p).catch((e) => toast(errText(e), 'error'))
    })
  }
  await go(pageParam())
}

const stardustType: Record<string, string> = { upvote: '点赞', transfer: '转账', admin: '管理员调整' }

async function stardust(root: HTMLElement): Promise<void> {
  const q = new URLSearchParams(location.search)
  const uid = q.get('member_id') || root.dataset.me || ''
  const tbody = $('tbody', root)!
  const more = $('[data-more]', root)!
  let cursor = ''
  const load = async (reset: boolean) => {
    const r = await api(`/api/stardust/list?member_id=${uid}&count=50${cursor ? `&before_id=${cursor}` : ''}`)
    const rows = (r.records as { id: number; peer_id: number; type: string; diff: number; result: number; created_at: string; comment_id?: number }[]).map((x) =>
      h(
        'tr',
        {},
        h('td', {}, when(x.created_at)),
        h('td', {}, stardustType[x.type] || x.type),
        h('td', {}, x.peer_id ? h('a', { href: `/space/${x.peer_id}` }, `UID ${x.peer_id}`) : '—'),
        diffCell(x.diff),
        h('td', { class: 'num' }, String(x.result)),
      ),
    )
    if (reset) tbody.replaceChildren(...(rows.length ? rows : [emptyRow(5, '暂无记录')]))
    else tbody.append(...rows)
    cursor = r.cursor ? String(r.cursor) : ''
    more.hidden = !r.exist_more
  }
  $('button', more)!.addEventListener('click', () => void load(false).catch((e) => toast(errText(e), 'error')))
  await load(true)
}

// ---- follows ----------------------------------------------------------------

async function fans(root: HTMLElement): Promise<void> {
  const list = $('[data-list]', root)!
  const show = async () => {
    const tab = location.hash === '#fans' ? 'fans' : 'follow'
    $$<HTMLAnchorElement>('[data-tab]', root).forEach((a) => (a.dataset.tab === tab ? a.setAttribute('aria-current', 'page') : a.removeAttribute('aria-current')))
    list.replaceChildren(h('li', { class: 'empty' }, '加载中…'))
    const r = await api(`/api/fans/${tab}`)
    const members = r.memberList as { member_id: number; member_name: string; bio?: string; followed?: boolean }[]
    list.replaceChildren(
      ...(members.length
        ? members.map((m) => {
            const btn = h('button', { type: 'button', class: 'btn btn-sm' + (m.followed ? ' on' : ''), 'data-uid': String(m.member_id) }, m.followed ? '已关注' : '关注')
            return h('li', {}, user(m.member_id, m.member_name), m.bio ? h('span', { class: 'hint bio' }, m.bio) : '', btn)
          })
        : [h('li', { class: 'empty' }, tab === 'fans' ? '还没有粉丝' : '还没有关注任何人')]),
    )
  }
  list.addEventListener('click', async (e) => {
    const b = (e.target as HTMLElement).closest<HTMLButtonElement>('button[data-uid]')
    if (!b) return
    const on = b.classList.contains('on')
    try {
      await busy(b, () => api(on ? '/api/fans/del' : '/api/fans/add', { followed_member_id: Number(b.dataset.uid) }))
      b.classList.toggle('on', !on)
      b.textContent = on ? '关注' : '已关注'
    } catch (er) {
      toast(errText(er), 'error')
    }
  })
  window.addEventListener('hashchange', () => void show())
  await show()
}

// ---- invites ----------------------------------------------------------------

async function invite(root: HTMLElement): Promise<void> {
  const tbody = $('tbody', root)!
  const cfg = await api('/api/invite/config').catch(() => null)
  const cost = cfg?.payment?.coin?.cost
  if (cost) $('[data-cost]', root)!.textContent = `每个 ${cost} 鸡腿`
  const go = async (page: number) => {
    const r = await api(`/api/invite/list?page=${page}`)
    const rows = r.data as { code: string; applied: number; created_at: string }[]
    tbody.replaceChildren(
      ...(rows.length
        ? rows.map((x) => {
            const link = `${location.origin}/register.html?invite=${encodeURIComponent(x.code)}`
            const copy = h('button', { type: 'button', class: 'btn btn-sm', 'data-copy': link, disabled: !!x.applied }, '复制注册链接')
            return h('tr', {}, h('td', {}, h('code', {}, x.code)), h('td', {}, x.applied ? h('span', { class: 'badge' }, '已使用') : h('span', { class: 'badge badge-brand' }, '未使用')), h('td', {}, when(x.created_at)), h('td', { class: 'num' }, copy))
          })
        : [emptyRow(4, '还没有邀请码')]),
    )
    const size = Math.max(rows.length, 20)
    pager($('[data-pager]', root), page, Math.ceil(r.total / size), (p) => {
      setPage(p)
      void go(p)
    })
  }
  root.addEventListener('click', async (e) => {
    const t = e.target as HTMLElement
    const c = t.closest<HTMLButtonElement>('[data-copy]')
    if (c) {
      navigator.clipboard.writeText(c.dataset.copy!).then(() => toast('已复制'), () => prompt('复制链接', c.dataset.copy!))
      return
    }
    const b = t.closest<HTMLButtonElement>('[data-buy]')
    if (!b) return
    if (!confirm(`购买一个邀请码${cost ? `需要 ${cost} 鸡腿` : ''}，确定吗？`)) return
    try {
      await busy(b, () => api('/api/invite/buyOne', { payment: 'coin' }))
      toast('购买成功')
      await go(1)
    } catch (er) {
      toast(errText(er), 'error')
    }
  })
  await go(pageParam())
}

// ---- moderation log ---------------------------------------------------------

function describe(raw: string, catName: (k: string) => string): string[] {
  let q: Record<string, any>
  try {
    q = JSON.parse(raw)
  } catch {
    return []
  }
  const out: string[] = []
  const on = (b: boolean, yes: string, no: string) => out.push(b ? yes : no)
  if (q.coin?.coin_diff) out.push(`鸡腿 ${signed(q.coin.coin_diff)}${q.coin.reason ? `（${q.coin.reason}）` : ''}`)
  if (q.stardust?.stardust_diff) out.push(`星辰 ${signed(q.stardust.stardust_diff)}`)
  const ps = q.postSummary
  if (ps) {
    if (ps.title) out.push(`标题改为「${ps.title}」`)
    if (ps.category) out.push(`移动到「${catName(ps.category)}」`)
    if (ps.rank !== undefined) out.push(ps.rank === 255 ? '设为私有' : ps.rank ? `阅读权限 Lv${ps.rank}` : '阅读权限：所有人')
    if (ps.locked !== undefined) on(ps.locked, '锁定主题', '解除锁定')
    if (ps.award !== undefined) on(ps.award, '加为精华', '取消精华')
    if (ps.pinned !== undefined) on(ps.pinned, '置顶主题', '取消置顶')
    if (ps.rotate !== undefined) on(ps.rotate, '加入推荐', '取消推荐')
  }
  if (q.hideComment) on(q.hideComment.status, '隐藏内容', '取消隐藏')
  if (q.pinComment) on(q.pinComment.status, '置顶评论', '取消置顶评论')
  if (q.deleteComment) on(q.deleteComment.status, '删除内容', '恢复内容')
  if (q.suspend) out.push(q.suspend.status ? `禁言 ${q.suspend.value} 天` : '解除禁言')
  if (q.role) out.push(`${q.role.status ? '授予' : '撤销'}角色「${q.role.name}」`)
  return out
}

async function ruling(root: HTMLElement): Promise<void> {
  const list = $('[data-rows]', root)!
  const form = $<HTMLFormElement>('[data-search]', root)!
  const input = form.elements.namedItem('search') as HTMLInputElement
  input.value = new URLSearchParams(location.search).get('search') || ''
  const cats = new Map<string, string>()
  document.querySelectorAll<HTMLAnchorElement>('.cat-nav a[href^="/categories/"]').forEach((a) => cats.set(a.getAttribute('href')!.split('/').pop()!, a.textContent || ''))
  const go = async (page: number) => {
    const q = input.value.trim()
    const r = await api(`/api/admin/ruling/page-${page}${q ? `?search=${encodeURIComponent(q)}` : ''}`)
    const total = $('[data-total]', root)!
    total.hidden = false
    total.textContent = `共 ${r.total} 条`
    const rows = r.data as { id: number; request: string; admin_member_id: number; admin_member_name: string; target_member_id: number; target_member_name: string; post_id: number; floor_index: number; created_at: string }[]
    list.replaceChildren(
      ...(rows.length
        ? rows.map((x) => {
            const acts = describe(x.request, (k) => cats.get(k) || k)
            const where = x.post_id > 0 ? h('a', { href: `/post-${x.post_id}-${x.floor_index <= 0 ? 1 : Math.floor((x.floor_index - 1) / 10) + 1}#${x.floor_index}` }, x.floor_index > 0 ? `主题 ${x.post_id} #${x.floor_index}` : `主题 ${x.post_id}`) : ''
            return h(
              'li',
              {},
              h('div', { class: 'ruling-head' }, user(x.target_member_id, x.target_member_name), where, when(x.created_at)),
              h('div', { class: 'ruling-acts' }, ...(acts.length ? acts : ['处理']).map((s) => h('span', { class: 'badge' }, s))),
              h('div', { class: 'hint' }, `处理人：${x.admin_member_name} · 记录 #${x.id}`),
            )
          })
        : [h('li', { class: 'empty' }, '没有记录')]),
    )
    pager($('[data-pager]', root), page, Math.min(100, Math.ceil(r.total / 20)), (p) => {
      setPage(p)
      void go(p)
    })
  }
  form.addEventListener('submit', (e) => {
    e.preventDefault()
    const u = new URL(location.href)
    u.searchParams.delete('page')
    if (input.value.trim()) u.searchParams.set('search', input.value.trim())
    else u.searchParams.delete('search')
    history.replaceState(null, '', u)
    void go(1)
  })
  await go(pageParam())
}

// ---- lucky draw -------------------------------------------------------------

async function lucky(root: HTMLElement): Promise<void> {
  const L = await import('../lib/lucky')
  const form = $<HTMLFormElement>('[data-lucky-form]', root)!
  const view = $('[data-lucky-view]', root)!
  const d = L.parseDraw(new URLSearchParams(location.search))
  const f = (n: string) => form.elements.namedItem(n) as HTMLInputElement
  const local = (ms: number) => {
    const t = new Date(ms - new Date().getTimezoneOffset() * 60000)
    return t.toISOString().slice(0, 16)
  }
  f('time').value = local(d ? d.time : Date.now() + 86400000)
  if (d) {
    f('post').value = String(d.post)
    f('count').value = String(d.count)
    f('start').value = String(d.start)
    f('dedupe').checked = d.removeDuplicated
  }
  const linkBox = $('[data-link]', form)!
  form.addEventListener('submit', (e) => {
    e.preventDefault()
    formError(form, '')
    const nd = {
      post: parseInt(f('post').value.replace(/\D+/g, '')),
      time: new Date(f('time').value).getTime(),
      count: parseInt(f('count').value),
      start: parseInt(f('start').value),
      removeDuplicated: f('dedupe').checked,
    }
    if (!nd.post) return formError(form, '请填写主题 ID')
    if (!nd.time) return formError(form, '请选择开奖时间')
    if (!(nd.count > 0)) return formError(form, '奖品数量至少为 1')
    if (!(nd.start >= 0)) return formError(form, '起始楼层不能为负数')
    const url = L.drawURL(nd)
    linkBox.hidden = false
    $<HTMLInputElement>('input', linkBox)!.value = url
    $<HTMLAnchorElement>('[data-open]', linkBox)!.href = url
  })
  linkBox.addEventListener('click', (e) => {
    const b = (e.target as HTMLElement).closest<HTMLButtonElement>('[data-copy]')
    if (!b) return
    const url = $<HTMLInputElement>('input', linkBox)!.value
    const text = b.dataset.copy === 'md' ? `[开奖链接](${url})` : url
    navigator.clipboard.writeText(text).then(() => toast('已复制'), () => prompt('复制', text))
  })
  if (!d) return

  form.hidden = true
  view.hidden = false
  const info = h('p', { class: 'hint' }, `主题 `, h('a', { href: `/post-${d.post}-1` }, `#${d.post}`), ` · 开奖时间 ${fmt.format(new Date(d.time))} · 奖品 ${d.count} 份 · 从 ${d.start} 楼起${d.removeDuplicated ? ' · 同一用户只算一次' : ''}`)
  const edit = h('button', { type: 'button', class: 'btn btn-sm' }, '修改参数')
  edit.addEventListener('click', () => {
    form.hidden = false
    view.hidden = true
  })
  view.replaceChildren(info, h('p', { class: 'hint' }, '正在开奖…'))
  if (Date.now() <= d.time) {
    const left = Math.ceil((d.time - Date.now()) / 60000)
    view.replaceChildren(info, h('p', { class: 'lucky-wait' }, `还没到开奖时间，约 ${left} 分钟后开奖。到时刷新本页即可查看结果。`), edit)
    return
  }
  try {
    const [floors, seed] = await Promise.all([api(`/api/content/floor-data?postId=${d.post}&time=${d.time}`), L.drandRandomness(d.time)])
    const result = L.pick(floors.data, seed, d)
    const me = Number(document.body.dataset.uid || 0)
    const mine = result.find((x) => x.member_id === me)
    const verdict = !me ? '登录后在抽奖主题下回复即可参与' : mine?.available ? '恭喜中奖 🎁' : '谢谢参与 😥'
    const list = h(
      'ol',
      { class: 'lucky-list' },
      ...result.map((x) =>
        h('li', { class: x.available ? '' : 'out' }, h('span', { class: 'rank' }, x.available ? String(x.number) : '—'), h('a', { href: L.floorLink(d.post, x.floor_id) }, `#${x.floor_id}`), user(x.member_id, x.member_name), x.reason ? h('span', { class: 'hint' }, x.reason) : ''),
      ),
    )
    const at = h('button', { type: 'button', class: 'btn btn-sm' }, '复制中奖通知')
    at.addEventListener('click', () => {
      const text = result.filter((x) => x.available).map((x) => `@${x.member_name} [#${x.floor_id}](${L.floorLink(d.post, x.floor_id)})`).join(' ') + ' 恭喜中奖🎁'
      navigator.clipboard.writeText(text).then(() => toast('已复制，可以粘贴到回复中'), () => prompt('复制', text))
    })
    view.replaceChildren(
      info,
      h('p', { class: 'lucky-verdict' + (mine?.available ? ' win' : '') }, verdict),
      result.length ? list : h('p', { class: 'empty' }, '没有符合条件的楼层'),
      h('p', { class: 'hint' }, `随机信标：drand 第 ${L.drandRound(d.time)} 轮，共 ${floors.data.length} 个楼层参与计算。`),
      h('div', { class: 'form-actions' }, edit, at),
    )
  } catch (e) {
    view.replaceChildren(info, h('p', { class: 'form-error' }, errText(e)), edit)
  }
}

const pages: Record<string, (root: HTMLElement) => Promise<void>> = { board, progress, credit, stardust, fans, invite, ruling, lucky }

export function initAccount(root: HTMLElement): void {
  const fn = pages[root.dataset.page || '']
  fn?.(root).catch((e) => toast(errText(e), 'error'))
}
