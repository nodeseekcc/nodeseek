import { api, errText } from '../lib/api'
import { $, busy, formError } from '../lib/dom'
import { Editor, mountEditor } from '../lib/editor'

function goTo(redirect: string, hash = ''): void {
  const u = new URL(redirect, location.href)
  if (u.pathname === location.pathname && u.search === location.search) {
    history.replaceState(null, '', u.pathname + u.search + hash)
    location.reload()
  } else {
    location.href = u.pathname + u.search + hash
  }
}

function discussion(form: HTMLFormElement, ed: Editor): void {
  const submit = $<HTMLButtonElement>('button[type=submit]', form)
  form.addEventListener('submit', async (ev) => {
    ev.preventDefault()
    formError(form, '')
    const f = form.elements
    const title = (f.namedItem('title') as HTMLInputElement).value.trim()
    const category = (f.namedItem('category') as HTMLSelectElement).value
    const rank = Number((f.namedItem('rank') as HTMLSelectElement).value)
    if (!title) return formError(form, '请填写标题')
    if (!category) return formError(form, '请选择版块')
    if (!ed.value.trim()) return formError(form, '请填写正文')
    if (rank === 255 && !confirm('设为私有需要支付 10 鸡腿，确定吗？')) return
    try {
      await busy(submit, async () => {
        const r = await api('/api/content/new-discussion', { title, category, rank, content: ed.value })
        ed.clearDraft()
        location.href = r.redirect
      })
    } catch (e) {
      formError(form, errText(e))
    }
  })
}

function comment(form: HTMLFormElement, ed: Editor, postId: number): void {
  const submit = $<HTMLButtonElement>('button[type=submit]', form)
  form.addEventListener('submit', async (ev) => {
    ev.preventDefault()
    formError(form, '')
    if (!ed.value.trim()) return formError(form, '回复内容不能为空')
    try {
      await busy(submit, async () => {
        const r = await api('/api/content/new-comment', { postId, content: ed.value })
        ed.clearDraft()
        goTo(r.redirect, r.redirectHash || '')
      })
    } catch (e) {
      formError(form, errText(e))
    }
  })
}

/** Sets up a [data-compose] form; returns its editor for thread.ts. */
export function initCompose(form: HTMLFormElement, postId = 0): Editor | null {
  const ed = mountEditor(form)
  if (!ed) return null
  if (form.dataset.compose === 'discussion') discussion(form, ed)
  else comment(form, ed, postId)
  return ed
}
