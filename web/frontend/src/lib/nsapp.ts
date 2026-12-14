// nsapp:// links inside posts: polls (nsapp://vote?id=N) become inline poll
// cards, stardust requests (nsapp://stardust-receive?...) open a payment
// dialog. The renderer keeps the target in data-href.
import { api, errText } from './api'
import { busy, formError, h, signInURL } from './dom'
import { toast } from './toast'

interface VoteItem {
  vote_item_id: number
  text: string
  count: number
  voted: boolean
  voters: number[]
}

interface Vote {
  id: number
  title: string
  uid: number
  isPublic: boolean
  locked: boolean
  multiple: boolean
  items: VoteItem[]
}

const me = (): number => Number(document.body.dataset.uid || 0)

function parse(href: string): URLSearchParams | null {
  const i = href.indexOf('?')
  return i < 0 ? null : new URLSearchParams(href.slice(i + 1))
}

export function upgradeEmbeds(root: ParentNode = document): void {
  root.querySelectorAll<HTMLAnchorElement>('a[data-href^="nsapp://vote"]').forEach((a) => {
    const id = Number(parse(a.dataset.href!)?.get('id'))
    if (!id) return
    const box = h('div', { class: 'poll', 'data-vote': String(id) }, h('p', { class: 'hint' }, '投票加载中…'))
    a.replaceWith(box)
    void loadPoll(box, id)
  })
  root.querySelectorAll<HTMLAnchorElement>('a[data-href^="nsapp://stardust-receive"]').forEach((a) => {
    const q = parse(a.dataset.href!)
    if (!q) return
    const diff = Number(q.get('diff'))
    a.classList.add('stardust-link')
    a.textContent = `🌌 赠送 ${diff || ''} 星辰${q.get('description') ? '：' + q.get('description') : ''}`
    a.addEventListener('click', (e) => {
      e.preventDefault()
      void payStardust(q)
    })
  })
}

async function loadPoll(box: HTMLElement, id: number): Promise<void> {
  try {
    const r = await api(`/api/vote/info/${id}`)
    renderPoll(box, r.vote as Vote)
  } catch (e) {
    box.replaceChildren(h('p', { class: 'hint' }, `${errText(e)}（投票 #${id}）`))
  }
}

function renderPoll(box: HTMLElement, v: Vote): void {
  const total = v.items.reduce((n, it) => n + it.count, 0)
  const votedAny = v.items.some((it) => it.voted)
  const canVote = me() > 0 && !votedAny && !v.locked
  const type = v.multiple ? 'checkbox' : 'radio'
  const form = h('form', { class: 'poll-form' })
  for (const it of v.items) {
    const pct = total ? Math.round((it.count / total) * 100) : 0
    const row = h(
      'label',
      { class: 'poll-item' + (it.voted ? ' voted' : '') },
      canVote ? h('input', { type, name: 'item', value: String(it.vote_item_id) }) : '',
      h('span', { class: 'poll-text' }, it.text, it.voted ? h('span', { class: 'badge badge-brand' }, '我的选择') : ''),
      h('span', { class: 'poll-count' }, `${it.count} 票 · ${pct}%`),
      h('span', { class: 'poll-bar', 'aria-hidden': 'true' }, h('span', { style: `width:${pct}%` })),
    )
    if (v.isPublic && it.voters.length) {
      row.append(
        h(
          'span',
          { class: 'poll-voters' },
          ...it.voters.map((uid) => h('a', { href: `/space/${uid}`, title: `UID ${uid}` }, h('img', { class: 'avatar', src: `/avatar/${uid}.png`, alt: '', width: '20', height: '20', loading: 'lazy' }))),
        ),
      )
    }
    form.append(row)
  }
  const foot = h('div', { class: 'poll-foot' }, h('span', { class: 'hint' }, `共 ${total} 票 · ${v.multiple ? '多选' : '单选'} · ${v.isPublic ? '公开投票' : '匿名投票'}${v.locked ? ' · 已锁定' : ''}`))
  const err = h('p', { class: 'form-error', role: 'alert', hidden: true })
  if (canVote) {
    const btn = h('button', { type: 'submit', class: 'btn btn-sm btn-primary' }, '投票')
    foot.append(btn)
    form.addEventListener('submit', async (e) => {
      e.preventDefault()
      const ids = Array.from(form.querySelectorAll<HTMLInputElement>('input[name=item]:checked'), (i) => Number(i.value))
      if (!ids.length) return formError(box, '请先选择')
      if (!confirm('投票提交后不能修改，确定吗？')) return
      try {
        await busy(btn, () => api('/api/vote/voteforitem', { ids }))
        await loadPoll(box, v.id)
        toast('投票成功')
      } catch (er) {
        formError(box, errText(er))
      }
    })
  } else if (!me()) {
    foot.append(h('a', { class: 'btn btn-sm', href: signInURL() }, '登录后投票'))
  }
  if (me() && me() === v.uid && !v.locked) {
    const lock = h('button', { type: 'button', class: 'btn btn-sm' }, '锁定投票')
    lock.addEventListener('click', async () => {
      if (!confirm('锁定后不能再投票，也不能解锁。确定吗？')) return
      try {
        await busy(lock, () => api(`/api/vote/lock/${v.id}`, { locked: true }))
        await loadPoll(box, v.id)
      } catch (er) {
        formError(box, errText(er))
      }
    })
    foot.append(lock)
  }
  form.append(foot)
  box.replaceChildren(h('div', { class: 'poll-title' }, h('b', {}, v.title)), form, err)
}

async function payStardust(q: URLSearchParams): Promise<void> {
  if (!me()) {
    location.href = signInURL()
    return
  }
  const to = Number(q.get('member_id'))
  const diff = Number(q.get('diff'))
  const ref = Number(q.get('ref_id')) || 100
  if (!to || !diff) return toast('星辰链接无效', 'error')
  if (to === me()) return toast('不能给自己转账', 'error')
  try {
    const r = await api('/api/stardust/payment-prepare', { receiver_id: to, origin: location.origin })
    const desc = q.get('description')
    if (!confirm(`转账 ${diff} 星辰给 ${r.receiver_name}${desc ? `（${desc}）` : ''}，转出后不可退回。确定吗？`)) return
    await api('/api/stardust/send', { member_id: to, diff, ref_id: ref, onetime: q.get('onetime') === 'true' })
    toast('已赠送星辰')
  } catch (e) {
    toast(errText(e), 'error')
  }
}

// ---- editor dialogs ---------------------------------------------------------

function dialog(title: string, body: HTMLElement[], submitLabel: string, onSubmit: (form: HTMLFormElement) => Promise<void>): void {
  const submit = h('button', { type: 'submit', class: 'btn btn-primary' }, submitLabel)
  const cancel = h('button', { type: 'button', class: 'btn' }, '取消')
  const form = h('form', { class: 'form', novalidate: true }, h('h2', {}, title), ...body, h('p', { class: 'form-error', role: 'alert', hidden: true }), h('div', { class: 'form-actions' }, cancel, submit))
  const dlg = h('dialog', { class: 'dialog', 'aria-label': title }, form)
  document.body.append(dlg)
  dlg.addEventListener('close', () => dlg.remove())
  cancel.addEventListener('click', () => dlg.close())
  form.addEventListener('submit', async (e) => {
    e.preventDefault()
    formError(form, '')
    try {
      await busy(submit, () => onSubmit(form))
      dlg.close()
    } catch (er) {
      formError(form, errText(er))
    }
  })
  dlg.showModal()
}

/** Asks for a new poll, creates it and calls insert with its nsapp link. */
export function createPollDialog(insert: (text: string) => void): void {
  const title = h('input', { name: 'title', maxlength: '100', required: true, placeholder: '投票主题' })
  const list = h('div', { class: 'poll-edit-items' })
  const addItem = (v = '') => {
    const input = h('input', { name: 'item', maxlength: '100', placeholder: `选项 ${list.childElementCount + 1}` })
    input.value = v
    const del = h('button', { type: 'button', class: 'btn btn-sm', 'aria-label': '删除选项' }, '删除')
    const row = h('div', { class: 'input-group' }, input, del)
    del.addEventListener('click', () => list.childElementCount > 2 && row.remove())
    list.append(row)
  }
  addItem()
  addItem()
  const more = h('button', { type: 'button', class: 'btn btn-sm' }, '添加选项')
  more.addEventListener('click', () => list.childElementCount < 50 && addItem())
  const multiple = h('input', { type: 'checkbox', name: 'multiple' })
  const isPublic = h('input', { type: 'checkbox', name: 'public', checked: true })
  dialog(
    '创建投票',
    [
      h('label', { class: 'field' }, h('span', {}, '主题'), title),
      h('div', { class: 'field' }, h('span', { class: 'label' }, '选项'), list, more),
      h('label', { class: 'check' }, multiple, '允许多选'),
      h('label', { class: 'check' }, isPublic, '公开投票人'),
      h('p', { class: 'hint' }, '投票创建后不能修改。'),
    ],
    '创建并插入',
    async (form) => {
      const items = Array.from(form.querySelectorAll<HTMLInputElement>('input[name=item]'), (i) => i.value.trim())
      if (!title.value.trim()) throw new Error('请填写投票主题')
      if (items.some((x) => !x)) throw new Error('选项不能为空')
      const r = await api('/api/vote/info', { title: title.value.trim(), multiple: multiple.checked, isPublic: isPublic.checked, items })
      insert(` nsapp://vote?id=${r.vote.id} `)
    },
  )
}

/** Builds a stardust request link for the current user. */
export function stardustRequestDialog(insert: (text: string) => void): void {
  const diff = h('input', { name: 'diff', type: 'number', min: '1', value: '10', required: true })
  const desc = h('input', { name: 'description', maxlength: '50', placeholder: '例如：感谢分享' })
  const onetime = h('input', { type: 'checkbox', name: 'onetime' })
  dialog(
    '插入星辰收款链接',
    [
      h('label', { class: 'field' }, h('span', {}, '数额'), diff),
      h('label', { class: 'field' }, h('span', {}, '备注'), desc),
      h('label', { class: 'check' }, onetime, '每人只能支付一次'),
      h('p', { class: 'hint' }, '读者点击链接后，可以向你赠送星辰。'),
    ],
    '插入',
    async () => {
      const n = Number(diff.value)
      if (!Number.isInteger(n) || n <= 0) throw new Error('数额必须为正整数')
      const ref = onetime.checked ? Math.floor(Date.now() / 1000) : 100
      const q = new URLSearchParams({ member_id: String(me()), ref_id: String(ref), description: desc.value.trim(), diff: String(n), onetime: String(onetime.checked) })
      insert(` nsapp://stardust-receive?${q.toString()} `)
    },
  )
}

