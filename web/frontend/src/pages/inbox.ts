import { api, errText } from '../lib/api'
import { $, busy, formError } from '../lib/dom'
import { mountEditor } from '../lib/editor'
import { toast } from '../lib/toast'

const markField: Record<string, string> = { reply: 'replys', atme: 'atMe' }
const markPath: Record<string, string> = { reply: 'reply-to-me', atme: 'at-me' }

function notifications(list: HTMLElement): void {
  const kind = list.dataset.kind!
  // Mark one item read as the user follows it; keepalive lets it finish during navigation.
  list.addEventListener('click', (e) => {
    const a = (e.target as HTMLElement).closest<HTMLAnchorElement>('[data-notify]')
    if (!a) return
    const li = a.closest('.notify')!
    if (!li.classList.contains('unread')) return
    li.classList.remove('unread')
    fetch(`/api/notification/${markPath[kind]}/markViewed`, {
      method: 'POST',
      keepalive: true,
      credentials: 'same-origin',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ [markField[kind]]: [a.dataset.notify] }),
    }).catch(() => {})
  })
  const all = $<HTMLButtonElement>(`[data-mark-all="${kind}"]`)
  all?.addEventListener('click', async () => {
    try {
      await busy(all, () => api(`/api/notification/${markPath[kind]}/markViewed?all=true`, {}))
      list.querySelectorAll('.unread').forEach((el) => el.classList.remove('unread'))
      document.querySelector('.tabs [aria-current=page] .count')?.remove()
      toast('已全部标为已读')
    } catch (e) {
      toast(errText(e), 'error')
    }
  })
}

function chat(form: HTMLFormElement): void {
  const log = $('.chat-log')!
  log.scrollTop = log.scrollHeight
  const ids = (log.dataset.unread || '').split(',').filter(Boolean)
  if (ids.length) api('/api/notification/message/markViewed', { messages: ids }).catch(() => {})
  const ed = mountEditor(form)
  if (!ed) return
  const to = Number(form.dataset.message)
  form.addEventListener('submit', async (ev) => {
    ev.preventDefault()
    formError(form, '')
    if (!ed.value.trim()) return formError(form, '不能发送空内容')
    try {
      await busy($<HTMLButtonElement>('button[type=submit]', form), () => api('/api/notification/message/send', { receiverUid: to, content: ed.value, markdown: true }))
      ed.clearDraft()
      location.reload()
    } catch (e) {
      formError(form, errText(e))
    }
  })
}

export function initInbox(): void {
  const list = $('.notify-list')
  if (list) notifications(list)
  const form = $<HTMLFormElement>('form[data-message]')
  if (form) chat(form)
}
