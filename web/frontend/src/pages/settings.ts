import { renderSVG } from 'uqr'
import { api, errText } from '../lib/api'
import { $, $$, busy, formError, h } from '../lib/dom'
import { mountEditor } from '../lib/editor'
import { wireSendCode, emailRe } from '../lib/sendcode'
import { toast } from '../lib/toast'
import { Captcha } from '../lib/turnstile'

const passRe = /^[A-Za-z0-9._-]{6,18}$/
const field = (form: HTMLFormElement, name: string) => form.elements.namedItem(name) as HTMLInputElement
const submitBtn = (form: HTMLFormElement) => $<HTMLButtonElement>('button[type=submit]', form)

/** Runs fn on submit with error display and a busy button. */
function onSubmit(form: HTMLFormElement, fn: () => Promise<void>): void {
  form.addEventListener('submit', async (ev) => {
    ev.preventDefault()
    formError(form, '')
    try {
      await busy(submitBtn(form), fn)
    } catch (e) {
      formError(form, errText(e))
    }
  })
}

function profile(): void {
  const input = $<HTMLInputElement>('[data-avatar]')
  input?.addEventListener('change', async () => {
    const file = input.files?.[0]
    input.value = ''
    if (!file) return
    if (file.size > 4 << 20) return toast('图片不能超过 4 MB', 'error')
    const fd = new FormData()
    fd.append('img', file)
    try {
      const res = await fetch('/api/avatar/upload', { method: 'POST', body: fd, credentials: 'same-origin' })
      const data = await res.json().catch(() => ({}))
      if (!res.ok || data.success === false) throw new Error(data.message || '上传失败')
      const bust = `?t=${Date.now()}`
      $$<HTMLImageElement>('[data-avatar-img], .header-avatar img').forEach((img) => (img.src = img.src.split('?')[0] + bust))
      toast('头像已更新')
    } catch (e) {
      toast(errText(e), 'error')
    }
  })

  const form = $<HTMLFormElement>('form[data-setting=intro]')
  if (!form) return
  const readme = mountEditor(form)
  onSubmit(form, async () => {
    await api('/api/account/introduction', {
      bio: field(form, 'bio').value.trim(),
      signature: (form.elements.namedItem('signature') as HTMLTextAreaElement).value,
      readme: readme?.value ?? '',
    })
    toast('资料已保存')
  })
}

function home(): void {
  const form = $<HTMLFormElement>('form[data-setting=home]')
  if (!form) return
  onSubmit(form, async () => {
    const data = $$<HTMLInputElement>('input[name=cat]', form).map((c) => ({ category: c.value, showInIndex: c.checked }))
    await api('/api/homepage', { data })
    toast('已保存')
  })
}

/** Opens and closes the collapsible sub-forms; creates their captcha on first open. */
function toggles(): void {
  $$<HTMLButtonElement>('[data-toggle]').forEach((btn) => {
    const target = document.getElementById(btn.dataset.toggle!)
    if (!target) return
    btn.setAttribute('aria-expanded', 'false')
    btn.setAttribute('aria-controls', target.id)
    btn.addEventListener('click', () => {
      target.hidden = !target.hidden
      btn.setAttribute('aria-expanded', String(!target.hidden))
      if (!target.hidden) $<HTMLInputElement>('input:not([type=radio])', target)?.focus()
    })
  })
  for (const form of $$<HTMLFormElement>('form[data-sitekey]')) {
    wireSendCode(form, new LazyCaptcha(form))
  }
}

/** A Captcha that only renders once its form is visible. */
class LazyCaptcha {
  private c: Captcha | null = null
  constructor(private form: HTMLFormElement) {}
  private get(): Captcha {
    return (this.c ??= new Captcha($('.turnstile', this.form), this.form.dataset.sitekey || ''))
  }
  token(): Promise<string> {
    return this.get().token()
  }
  reset(): void {
    this.c?.reset()
  }
}

function email(): void {
  const form = $<HTMLFormElement>('form[data-setting=email]')
  if (!form) return
  onSubmit(form, async () => {
    const email = field(form, 'email').value.trim()
    const captcha = field(form, 'captcha').value.trim()
    const password = field(form, 'password').value
    if (!emailRe.test(email)) throw new Error('请输入正确的邮箱地址')
    if (!captcha) throw new Error('请输入邮箱验证码')
    if (!password) throw new Error('请输入当前密码')
    await api('/api/account/changeEmail', { email, captcha, password })
    toast('邮箱已更换')
    setTimeout(() => location.reload(), 800)
  })
}

function password(): void {
  const form = $<HTMLFormElement>('form[data-setting=password]')
  if (!form) return
  const via = () => (form.querySelector<HTMLInputElement>('input[name=via]:checked')?.value ?? 'old') as 'old' | 'email'
  form.addEventListener('change', (e) => {
    if ((e.target as HTMLInputElement).name !== 'via') return
    $$('[data-via]', form).forEach((el) => (el.hidden = el.dataset.via !== via()))
  })
  onSubmit(form, async () => {
    const pw = field(form, 'password').value
    if (!passRe.test(pw)) throw new Error('新密码需为 6–18 位字母、数字或 . _ -')
    if (pw !== field(form, 'password2').value) throw new Error('两次输入的新密码不一致')
    if (via() === 'old') {
      const oldPassword = field(form, 'oldPassword').value
      if (!oldPassword) throw new Error('请输入原密码')
      await api('/api/account/changePassword', { oldPassword, password: pw })
    } else {
      const captcha = field(form, 'captcha').value.trim()
      if (!captcha) throw new Error('请输入邮箱验证码')
      await api('/api/account/changePasswordByEmail', { captcha, password: pw })
    }
    form.reset()
    form.hidden = true
    toast('密码已修改，其他设备需要重新登录')
  })
}

function otp(): void {
  const form = $<HTMLFormElement>('form[data-setting=otp]')
  if (!form) return
  const enabled = form.dataset.enabled === 'true'
  let scanning = false
  onSubmit(form, async () => {
    if (enabled) {
      const pw = field(form, 'password').value
      if (!pw) throw new Error('请输入当前密码')
      if (!confirm('关闭两步验证会降低账号安全性，确定吗？')) return
      await api('/api/account/otp', { action: 'remove', password: pw })
      toast('两步验证已关闭')
      setTimeout(() => location.reload(), 800)
      return
    }
    if (!scanning) {
      const pw = field(form, 'password').value
      if (!pw) throw new Error('请输入当前密码')
      const r = await api('/api/next/otp/begin', { password: pw })
      $('[data-qr]', form)!.innerHTML = renderSVG(r.uri, { border: 2 })
      $('[data-secret]', form)!.textContent = String(r.secret).replace(/(.{4})/g, '$1 ').trim()
      $('[data-otp-step=password]', form)!.hidden = true
      $('[data-otp-step=scan]', form)!.hidden = false
      submitBtn(form)!.textContent = '验证并开启'
      field(form, 'code').focus()
      scanning = true
      return
    }
    const code = field(form, 'code').value.trim()
    if (!/^\d{6}$/.test(code)) throw new Error('请输入 6 位验证码')
    await api('/api/next/otp/confirm', { code })
    toast('两步验证已开启')
    setTimeout(() => location.reload(), 800)
  })
}

function history(): void {
  const btn = $<HTMLButtonElement>('[data-history]')
  const box = document.getElementById('history')
  if (!btn || !box) return
  btn.addEventListener('click', async () => {
    if (!box.hidden) {
      box.hidden = true
      return
    }
    try {
      const r = await busy(btn, () => api('/api/account/signIn-history'))
      const list = r.historyIp as { ip: string; time: string }[]
      const fmt = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short' })
      $('ul', box)!.replaceChildren(
        ...(list.length ? list.map((x) => h('li', {}, h('code', {}, x.ip), h('time', { datetime: x.time }, fmt.format(new Date(x.time))))) : [h('li', { class: 'empty' }, '暂无记录')]),
      )
      box.hidden = false
    } catch (e) {
      toast(errText(e), 'error')
    }
  })
}

function blocked(): void {
  const form = $<HTMLFormElement>('form[data-setting=block]')
  if (!form) return
  const card = form.closest<HTMLElement>('.form')!
  form.addEventListener('submit', async (ev) => {
    ev.preventDefault()
    formError(card, '')
    const name = field(form, 'name').value.trim()
    if (!name) return formError(card, '请输入用户名')
    if (!confirm(`确定屏蔽 ${name} 吗？`)) return
    try {
      await busy(submitBtn(form), () => api('/api/block-list/add', { block_member_name: name }))
      location.reload()
    } catch (e) {
      formError(card, errText(e))
    }
  })
  card.addEventListener('click', async (e) => {
    const b = (e.target as HTMLElement).closest<HTMLButtonElement>('[data-unblock]')
    if (!b) return
    try {
      await busy(b, () => api('/api/block-list/del', { block_member_id: Number(b.dataset.unblock) }))
      b.closest('li')!.remove()
      toast('已移除')
    } catch (err) {
      toast(errText(err), 'error')
    }
  })
}

declare global {
  interface Window {
    Telegram?: { Login: { auth(opts: { bot_id: string; request_access?: string }, cb: (user: Record<string, unknown> | false) => void): void } }
  }
}

/** Loads Telegram's login widget and asks the user to authorize the bot. */
async function telegramAuth(botId: string): Promise<Record<string, unknown>> {
  if (!window.Telegram) {
    await new Promise<void>((resolve, reject) => {
      const s = document.createElement('script')
      s.src = 'https://telegram.org/js/telegram-widget.js?22'
      s.onload = () => resolve()
      s.onerror = () => reject(new Error('无法加载 Telegram 组件，请检查网络'))
      document.head.append(s)
    })
  }
  return new Promise((resolve, reject) => {
    window.Telegram!.Login.auth({ bot_id: botId, request_access: 'write' }, (user) => (user ? resolve(user) : reject(new Error('未完成 Telegram 授权'))))
  })
}

function telegram(): void {
  const btn = $<HTMLButtonElement>('[data-telegram]')
  if (!btn) return
  btn.addEventListener('click', () =>
    busy(btn, async () => {
      try {
        if (btn.dataset.telegram === 'unbind') {
          if (!confirm('解除绑定后将不再通过 Telegram 接收通知，确定吗？')) return
          await api('/api/account/unbind-telegram', {})
          toast('已解除绑定')
        } else {
          const { botId } = await api('/api/telegram/botid')
          await api('/api/account/bind-telegram', await telegramAuth(String(botId)))
          toast('绑定成功')
        }
        setTimeout(() => location.reload(), 800)
      } catch (e) {
        toast(errText(e), 'error')
      }
    }),
  )
}

function appearance(): void {
  const festive = $<HTMLInputElement>('[data-pref=enable_festivous_style]')
  festive?.addEventListener('change', async () => {
    try {
      await api('/api/preference/set', { enable_festivous_style: festive.checked })
      const st = document.getElementById('festive-css') as HTMLStyleElement | null
      if (st) st.disabled = !festive.checked
      toast(festive.checked ? '已显示节日装饰' : '已隐藏节日装饰')
    } catch (e) {
      festive.checked = !festive.checked
      toast(errText(e), 'error')
    }
  })
  const form = $<HTMLFormElement>('form[data-setting=style]')
  if (!form) return
  onSubmit(form, async () => {
    await api('/api/style', { style: (form.elements.namedItem('style') as HTMLTextAreaElement).value })
    toast('样式已保存，刷新页面后生效')
  })
}

export function initSettings(): void {
  profile()
  home()
  toggles()
  email()
  password()
  otp()
  telegram()
  history()
  appearance()
  blocked()
}
