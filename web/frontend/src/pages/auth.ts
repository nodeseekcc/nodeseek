import { api, errText } from '../lib/api'
import { $, afterAuthURL, busy, formError } from '../lib/dom'
import { Captcha } from '../lib/turnstile'
import { toast } from '../lib/toast'

const val = (form: HTMLFormElement, name: string): string =>
  ((form.elements.namedItem(name) as HTMLInputElement | null)?.value ?? '').trim()

const emailRe = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
const userRe = /^[\p{Script=Han}A-Za-z0-9-]{2,15}$/u
const passRe = /^[A-Za-z0-9._-]{6,18}$/

function done(redirect?: string): void {
  const to = afterAuthURL()
  location.href = to !== '/' ? to : redirect || '/'
}

/** Wires the "发送验证码" button with a 60s cooldown. */
function wireSendCode(form: HTMLFormElement, captcha: Captcha): void {
  const btn = $<HTMLButtonElement>('[data-send-code]', form)
  if (!btn) return
  const label = btn.textContent || '发送验证码'
  btn.addEventListener('click', async () => {
    const email = val(form, 'email')
    if (!emailRe.test(email)) {
      formError(form, '请输入正确的邮箱地址')
      return
    }
    formError(form, '')
    try {
      await busy(btn, async () => {
        const token = await captcha.token()
        try {
          await api('/api/email', { email, mode: btn.dataset.sendCode, token })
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
    const t = setInterval(() => {
      btn.textContent = `${--left} 秒后重发`
      if (left <= 0) {
        clearInterval(t)
        btn.disabled = false
        btn.textContent = label
      }
    }, 1000)
    btn.textContent = `${left} 秒后重发`
  })
}

function signIn(form: HTMLFormElement, captcha: Captcha): void {
  let otpSession = ''
  const submit = $<HTMLButtonElement>('button[type=submit]', form)
  form.addEventListener('submit', async (ev) => {
    ev.preventDefault()
    formError(form, '')
    try {
      await busy(submit, async () => {
        if (otpSession) {
          const code = val(form, 'otp_code')
          if (!/^\d{6}$/.test(code)) throw new Error('请输入 6 位验证码')
          const r = await api('/api/account/signIn', { otp_code: code, otp_session: otpSession })
          return done(r.redirect)
        }
        const username = val(form, 'username')
        const password = (form.elements.namedItem('password') as HTMLInputElement).value
        if (!username || !password) throw new Error('请输入用户名和密码')
        const token = await captcha.token()
        let r
        try {
          r = await api('/api/account/signIn', { username, password }, { 'x-captcha-token': token })
        } finally {
          captcha.reset()
        }
        if (r.need2FA) {
          otpSession = r.otpSession
          $('[data-step=password]', form)!.hidden = true
          $('[data-step=otp]', form)!.hidden = false
          $<HTMLInputElement>('[name=otp_code]', form)!.focus()
          submit!.textContent = '验证'
          return
        }
        done(r.redirect)
      })
    } catch (e) {
      const msg = errText(e)
      formError(form, msg)
      if (otpSession && /过期/.test(msg)) {
        otpSession = ''
        $('[data-step=password]', form)!.hidden = false
        $('[data-step=otp]', form)!.hidden = true
        submit!.textContent = '登录'
      }
    }
  })
}

function emailSignIn(form: HTMLFormElement, captcha: Captcha): void {
  wireSendCode(form, captcha)
  const submit = $<HTMLButtonElement>('button[type=submit]', form)
  form.addEventListener('submit', async (ev) => {
    ev.preventDefault()
    formError(form, '')
    const email = val(form, 'email')
    const code = val(form, 'code')
    if (!emailRe.test(email)) return formError(form, '请输入正确的邮箱地址')
    if (!code) return formError(form, '请输入邮箱验证码')
    try {
      await busy(submit, async () => done((await api('/api/account/emailSignIn', { email, code })).redirect))
    } catch (e) {
      formError(form, errText(e))
    }
  })
}

function register(form: HTMLFormElement, captcha: Captcha): void {
  wireSendCode(form, captcha)
  const submit = $<HTMLButtonElement>('button[type=submit]', form)
  form.addEventListener('submit', async (ev) => {
    ev.preventDefault()
    formError(form, '')
    const body = {
      username: val(form, 'username'),
      password: (form.elements.namedItem('password') as HTMLInputElement).value,
      email: val(form, 'email'),
      captcha: val(form, 'captcha'),
      inviteCode: val(form, 'inviteCode'),
    }
    const inviteInput = form.elements.namedItem('inviteCode') as HTMLInputElement
    const problem = !userRe.test(body.username)
      ? '用户名需为 2–15 位中文、字母、数字或 -'
      : !passRe.test(body.password)
        ? '密码需为 6–18 位字母、数字或 . _ -'
        : !emailRe.test(body.email)
          ? '请输入正确的邮箱地址'
          : !body.captcha
            ? '请输入邮箱验证码'
            : inviteInput.required && !body.inviteCode
              ? '请输入邀请码'
              : !(form.elements.namedItem('agree') as HTMLInputElement).checked
                ? '请先同意服务条款'
                : ''
    if (problem) return formError(form, problem)
    try {
      await busy(submit, async () => {
        const r = await api('/api/account/register', body)
        toast('注册成功，欢迎加入')
        location.href = r.redirect || '/'
      })
    } catch (e) {
      formError(form, errText(e))
    }
  })
}

export function initAuth(form: HTMLFormElement): void {
  const captcha = new Captcha($('.turnstile', form), form.dataset.sitekey || '')
  switch (form.dataset.auth) {
    case 'signin':
      return signIn(form, captcha)
    case 'email':
      return emailSignIn(form, captcha)
    case 'register':
      return register(form, captcha)
  }
}
