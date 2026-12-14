// Claiming a profile synced from NodeSeek: the user puts a one-time link in
// their NodeSeek README, then the server checks it and hands over the account.
import { api, errText } from '../lib/api'
import { $, busy, formError } from '../lib/dom'
import { toast } from '../lib/toast'

export function initClaim(panel: HTMLElement): void {
  const uid = panel.dataset.uid
  const start = $<HTMLButtonElement>('[data-claim-start]', panel)!
  const form = $<HTMLFormElement>('[data-claim-form]', panel)!
  const link = $<HTMLInputElement>('[data-claim-link]', panel)!
  const status = $<HTMLElement>('[data-claim-status]', panel)!
  const headers = { 'X-NS-Claim': '1' }

  start.addEventListener('click', () =>
    busy(start, async () => {
      status.textContent = '正在生成链接…'
      try {
        const r = await api(`/api/account/nodeseek/${uid}/prepare`, {}, headers)
        form.hidden = false
        link.value = String(r.link)
        start.textContent = '重新生成链接'
        status.textContent = ''
        link.select()
      } catch (e) {
        status.textContent = errText(e)
      }
    }),
  )

  $('[data-claim-copy]', panel)!.addEventListener('click', async () => {
    link.select()
    try {
      await navigator.clipboard.writeText(link.value)
      toast('验证链接已复制')
    } catch {
      toast('已选中链接，请手动复制')
    }
  })

  form.addEventListener('submit', (ev) => {
    ev.preventDefault()
    const btn = $<HTMLButtonElement>('button[type=submit]', form)!
    const password = (form.elements.namedItem('password') as HTMLInputElement).value
    formError(form, '')
    void busy(btn, async () => {
      status.textContent = '正在核对 README…'
      try {
        const r = await api(`/api/account/nodeseek/${uid}/claim`, { password }, headers)
        form.reset()
        status.textContent = ''
        toast(`${r.message || '认领成功'}，现在可以删除 README 中的验证链接`)
        setTimeout(() => location.assign(String(r.redirect || '/')), 1500)
      } catch (e) {
        status.textContent = ''
        formError(form, errText(e))
      }
    })
  })
}
