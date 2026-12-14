import { api, errText } from '../lib/api'
import { busy } from '../lib/dom'
import { toast } from '../lib/toast'

export function initFollow(btn: HTMLButtonElement): void {
  btn.addEventListener('click', async () => {
    const on = btn.classList.contains('on')
    try {
      await busy(btn, () => api(on ? '/api/fans/del' : '/api/fans/add', { followed_member_id: Number(btn.dataset.follow) }))
      btn.classList.toggle('on', !on)
      btn.setAttribute('aria-pressed', String(!on))
      btn.textContent = on ? '关注' : '已关注'
    } catch (e) {
      toast(errText(e), 'error')
    }
  })
}
