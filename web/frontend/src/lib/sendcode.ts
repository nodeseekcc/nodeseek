import { api, errText } from './api'
import { $, busy, formError } from './dom'
import type { Captcha } from './turnstile'
import { toast } from './toast'

export const emailRe = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

/**
 * Wires every [data-send-code=<mode>] button in form to POST /api/email,
 * with a 60s cooldown. Mode "password" mails the account's own address.
 */
export function wireSendCode(form: HTMLFormElement, captcha: Pick<Captcha, 'token' | 'reset'>): void {
  form.querySelectorAll<HTMLButtonElement>('[data-send-code]').forEach((btn) => {
    const label = btn.textContent || '发送验证码'
    const mode = btn.dataset.sendCode!
    btn.addEventListener('click', async () => {
      const email = ($<HTMLInputElement>('[name=email]', form)?.value ?? '').trim()
      if (mode !== 'password' && !emailRe.test(email)) {
        formError(form, '请输入正确的邮箱地址')
        return
      }
      formError(form, '')
      try {
        await busy(btn, async () => {
          const token = await captcha.token()
          try {
            await api('/api/email', { email, mode, token })
          } finally {
            captcha.reset()
          }
        })
      } catch (e) {
        formError(form, errText(e))
        return
      }
      toast('验证码已发送，请查收邮件')
      let left = 60
      btn.disabled = true
      btn.textContent = `${left} 秒后重发`
      const t = setInterval(() => {
        btn.textContent = `${--left} 秒后重发`
        if (left <= 0) {
          clearInterval(t)
          btn.disabled = false
          btn.textContent = label
        }
      }, 1000)
    })
  })
}
