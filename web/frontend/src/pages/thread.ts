import { api, errText } from '../lib/api'
import { $, $$, busy, formError, h, icon, signInURL } from '../lib/dom'
import { Editor } from '../lib/editor'
import { toast } from '../lib/toast'
import { initCompose } from './compose'

interface FloorInfo {
  f: number
  uid: number
  name: string
  mine?: boolean
  pinned?: boolean
  md?: string
}

interface Thread {
  postId: number
  page: number
  title: string
  rank: number
  locked: boolean
  me: number
  admin: boolean
  maxRank: number
  op: number
  collected: boolean
  floors: Record<string, FloorInfo>
}

declare global {
  interface Window {
    adminPanel?: { manage(info: unknown): void }
  }
}

const reactMsgs: Record<string, { self: string; again: string; done: string }> = {
  like: { self: '不能给自己加鸡腿', again: '已经加过鸡腿了', done: '已加鸡腿' },
  dislike: { self: '不能反对自己', again: '已经反对过了', done: '已反对' },
  upvote: { self: '不能给自己赠送星辰', again: '已经赠送过星辰了', done: '已赠送星辰' },
}

export function initThread(): void {
  const raw = $('#thread-data')?.textContent
  if (!raw) return
  const t: Thread = JSON.parse(raw)
  const replyForm = $<HTMLFormElement>('form[data-compose=comment]')
  const reply: Editor | null = replyForm ? initCompose(replyForm, t.postId) : null
  let menu: HTMLElement | null = null

  const floorEl = (el: Element) => el.closest<HTMLElement>('.floor[data-comment-id]')
  const info = (el: HTMLElement): [number, FloorInfo] => {
    const cid = Number(el.dataset.commentId)
    return [cid, t.floors[cid]]
  }
  const needSignIn = (): boolean => {
    if (t.me) return false
    location.href = signInURL()
    return true
  }
  const floorURL = (f: number) => `${location.origin}/post-${t.postId}-${t.page}#${f}`

  // ---- reactions ----------------------------------------------------------
  async function react(btn: HTMLButtonElement, kind: string): Promise<void> {
    if (needSignIn()) return
    const fl = floorEl(btn)!
    const [cid, fi] = info(fl)
    const m = reactMsgs[kind]
    if (fi?.mine) return toast(m.self, 'error')
    if (btn.classList.contains('on')) return toast(m.again)
    if (kind === 'dislike' && !confirm('反对将消耗 2 鸡腿，且无法撤销。确定吗？')) return
    try {
      const r = await busy(btn, () => api(`/api/statistics/${kind}`, { commentId: cid, action: 'add' }))
      btn.classList.add('on')
      btn.setAttribute('aria-pressed', 'true')
      $('span', btn)!.textContent = String(r.current)
      toast(m.done)
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  // ---- favourite ----------------------------------------------------------
  async function collect(btn: HTMLButtonElement): Promise<void> {
    const on = btn.classList.contains('on')
    try {
      await busy(btn, () => api('/api/statistics/collection', { postId: t.postId, action: on ? 'remove' : 'add' }))
      btn.classList.toggle('on', !on)
      btn.setAttribute('aria-pressed', String(!on))
      $('span', btn)!.textContent = on ? '收藏' : '已收藏'
      toast(on ? '已取消收藏' : '已收藏')
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  // ---- reply / quote ------------------------------------------------------
  function replyTo(fl: HTMLElement, quote: boolean): void {
    if (needSignIn()) return
    if (!reply) return toast(t.locked ? '该主题已锁定' : '无法回复', 'error')
    const [, fi] = info(fl)
    if (!fi) return
    const ref = `@${fi.name} #${fi.f}`
    if (!quote) {
      reply.appendBlock(ref + ' ')
    } else {
      const sel = window.getSelection()
      const prose = $('.prose', fl)!
      let text = sel && !sel.isCollapsed && prose.contains(sel.anchorNode) ? sel.toString() : prose.innerText
      text = text.trim().replace(/\n{2,}/g, '\n')
      if (text.length > 300) text = text.slice(0, 300) + '…'
      reply.appendBlock(`> ${ref}\n` + text.split('\n').map((l) => '> ' + l).join('\n') + '\n\n')
    }
    replyForm!.scrollIntoView({ behavior: 'smooth', block: 'center' })
  }

  // ---- floor menu ---------------------------------------------------------
  function closeMenu(): void {
    if (!menu) return
    $<HTMLButtonElement>('[data-act=menu][aria-expanded=true]')?.setAttribute('aria-expanded', 'false')
    menu.remove()
    menu = null
  }

  function openMenu(btn: HTMLButtonElement): void {
    const wasOpen = btn.getAttribute('aria-expanded') === 'true'
    closeMenu()
    if (wasOpen) return
    const fl = floorEl(btn)!
    const [cid, fi] = info(fl)
    if (!fi) return
    const items: [string, string, () => void][] = [
      ['link', '复制链接', () => navigator.clipboard.writeText(floorURL(fi.f)).then(() => toast('链接已复制'), () => prompt('复制链接', floorURL(fi.f)))],
    ]
    if (fi.md !== undefined && (!t.locked || t.admin)) items.push(['edit', '编辑', () => editFloor(fl, cid, fi)])
    if (t.me === t.op && fi.f > 0) items.push(['pin', fi.pinned ? '取消置顶' : '置顶', () => pin(cid, !fi.pinned)])
    if (t.me && !fi.mine) items.push(['flag', '举报', () => report(cid)])
    if (t.admin && window.adminPanel)
      items.push(['shield', '管理', () => window.adminPanel!.manage({ commentId: cid, floorIndex: fi.f, postId: t.postId, poster: { name: fi.name, uid: fi.uid } })])

    menu = h('div', { class: 'menu', role: 'menu' })
    for (const [ic, label, fn] of items) {
      const b = h('button', { type: 'button', role: 'menuitem' }, icon(ic), label)
      b.addEventListener('click', () => {
        closeMenu()
        fn()
      })
      menu.append(b)
    }
    document.body.append(menu)
    const r = btn.getBoundingClientRect()
    const mw = menu.offsetWidth
    menu.style.top = `${r.bottom + window.scrollY + 4}px`
    menu.style.left = `${Math.max(8, Math.min(r.right - mw, document.documentElement.clientWidth - mw - 8)) + window.scrollX}px`
    btn.setAttribute('aria-expanded', 'true')
    ;($('button', menu) as HTMLButtonElement | null)?.focus()
  }

  async function pin(cid: number, on: boolean): Promise<void> {
    try {
      await api('/api/content/pin-comment', { commentId: cid, action: on ? 'add' : 'remove' })
      location.reload()
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  // ---- inline edit --------------------------------------------------------
  function editFloor(fl: HTMLElement, cid: number, fi: FloorInfo): void {
    if ($('.floor-edit', fl)) return
    const prose = $('.prose', fl)!
    const main = fi.f === 0
    const form = h('form', { class: 'form floor-edit', novalidate: true })
    let title: HTMLInputElement | null = null
    let rank: HTMLSelectElement | null = null
    if (main) {
      title = h('input', { name: 'title', maxlength: '128', required: true, 'aria-label': '标题' })
      title.value = t.title
      rank = h('select', { name: 'rank', 'aria-label': '阅读权限' }, h('option', { value: '0' }, '所有人'))
      const top = Math.max(t.maxRank, t.rank === 255 ? 0 : t.rank)
      for (let i = 1; i <= top; i++) rank.append(h('option', { value: String(i) }, `Lv${i} 及以上`))
      rank.append(h('option', { value: '255' }, '仅自己（私有）'))
      rank.value = String(t.rank)
      form.append(h('div', { class: 'field-row' }, h('label', { class: 'field' }, h('span', {}, '标题'), title), h('label', { class: 'field' }, h('span', {}, '阅读权限'), rank)))
    }
    const host = h('div')
    form.append(host)
    const ed = new Editor(host, { value: fi.md ?? '', rows: 8 })
    const save = h('button', { type: 'submit', class: 'btn btn-primary' }, '保存')
    const cancel = h('button', { type: 'button', class: 'btn' }, '取消')
    form.append(h('p', { class: 'form-error', role: 'alert', hidden: true }), h('div', { class: 'form-actions' }, cancel, save))
    prose.hidden = true
    prose.after(form)
    ed.focus()
    cancel.addEventListener('click', () => {
      form.remove()
      prose.hidden = false
    })
    form.addEventListener('submit', async (ev) => {
      ev.preventDefault()
      formError(form, '')
      if (!ed.value.trim()) return formError(form, '内容不能为空')
      try {
        await busy(save, async () => {
          if (main) {
            const r = Number(rank!.value)
            if (r === 255 && t.rank !== 255 && !t.admin && !confirm('设为私有需要支付 10 鸡腿，确定吗？')) throw new Error('已取消')
            await api('/api/content/edit-discussion', { postId: t.postId, title: title!.value.trim(), rank: r, content: ed.value })
          } else {
            await api('/api/content/edit-comment', { commentId: cid, content: ed.value })
          }
        })
        history.replaceState(null, '', `#${fi.f}`)
        location.reload()
      } catch (e) {
        formError(form, errText(e))
      }
    })
  }

  // ---- report -------------------------------------------------------------
  let reasons: Promise<{ key: string; label: string }[]> | null = null
  async function report(cid: number): Promise<void> {
    reasons ??= api('/api/content/report-reasons').then((r) => r.data)
    let list: { key: string; label: string }[]
    try {
      list = await reasons
    } catch (e) {
      reasons = null
      return toast(errText(e), 'error')
    }
    const detail = h('textarea', { name: 'detail', rows: '3', maxlength: '500', placeholder: '补充说明（选填）' })
    const submit = h('button', { type: 'submit', class: 'btn btn-primary' }, '提交举报')
    const form = h(
      'form',
      { method: 'dialog', class: 'form' },
      h('h2', {}, '举报'),
      h('div', { class: 'radio-list', role: 'radiogroup', 'aria-label': '举报理由' }, ...list.map((r, i) => h('label', { class: 'check' }, h('input', { type: 'radio', name: 'reason', value: r.key, checked: i === 0 }), r.label))),
      detail,
      h('p', { class: 'form-error', role: 'alert', hidden: true }),
      h('div', { class: 'form-actions' }, h('button', { type: 'button', class: 'btn', 'data-close': '' }, '取消'), submit),
    )
    const dlg = h('dialog', { class: 'dialog', 'aria-label': '举报' }, form)
    document.body.append(dlg)
    dlg.addEventListener('close', () => dlg.remove())
    $('[data-close]', dlg)!.addEventListener('click', () => dlg.close())
    form.addEventListener('submit', async (ev) => {
      ev.preventDefault()
      const reason = (form.elements.namedItem('reason') as RadioNodeList).value
      try {
        await busy(submit, () => api('/api/content/report', { commentId: cid, reason, detail: detail.value.trim() }))
        dlg.close()
        toast('举报已提交，感谢反馈')
      } catch (e) {
        formError(form, errText(e))
      }
    })
    dlg.showModal()
  }

  // ---- event wiring -------------------------------------------------------
  document.addEventListener('click', (e) => {
    const target = e.target as HTMLElement
    if (menu && !menu.contains(target) && !target.closest('[data-act=menu]')) closeMenu()
    const rb = target.closest<HTMLButtonElement>('[data-react]')
    if (rb) return void react(rb, rb.dataset.react!)
    const ab = target.closest<HTMLButtonElement>('[data-act]')
    if (!ab) return
    switch (ab.dataset.act) {
      case 'collect':
        return void collect(ab)
      case 'reply':
      case 'quote':
        return replyTo(floorEl(ab)!, ab.dataset.act === 'quote')
      case 'menu':
        return openMenu(ab)
    }
  })
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && menu) {
      const btn = $<HTMLButtonElement>('[data-act=menu][aria-expanded=true]')
      closeMenu()
      btn?.focus()
    }
  })
  window.addEventListener('resize', closeMenu)

  // Highlight the floor named in the URL hash.
  const mark = () => {
    $$('.floor.is-target').forEach((f) => f.classList.remove('is-target'))
    const id = decodeURIComponent(location.hash.slice(1))
    if (id && /^\d+$/.test(id)) document.getElementById(id)?.classList.add('is-target')
  }
  window.addEventListener('hashchange', mark)
  mark()
}
