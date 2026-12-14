interface TurnstileAPI {
  render(el: HTMLElement, opts: Record<string, unknown>): string
  reset(id: string): void
}

declare global {
  interface Window {
    turnstile?: TurnstileAPI
  }
}

let loader: Promise<TurnstileAPI> | null = null

function load(): Promise<TurnstileAPI> {
  loader ??= new Promise((resolve, reject) => {
    const s = document.createElement('script')
    s.src = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'
    s.async = true
    s.onload = () => (window.turnstile ? resolve(window.turnstile) : reject(new Error('人机验证加载失败')))
    s.onerror = () => reject(new Error('人机验证加载失败，请检查网络'))
    document.head.append(s)
  })
  return loader
}

/** One Turnstile widget. With no site key every token is "" (the server then skips the check). */
export class Captcha {
  private id = ''
  private tok = ''
  private waiters: ((t: string) => void)[] = []
  private api: TurnstileAPI | null = null

  constructor(private el: HTMLElement | null, private sitekey: string) {
    if (!el || !sitekey) return
    load()
      .then((api) => {
        this.api = api
        this.id = api.render(el, {
          sitekey,
          theme: document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light',
          language: 'zh-cn',
          callback: (t: string) => {
            this.tok = t
            this.waiters.splice(0).forEach((w) => w(t))
          },
          'expired-callback': () => (this.tok = ''),
          'error-callback': () => (this.tok = ''),
        })
      })
      .catch(() => {
        el.textContent = '人机验证加载失败，请刷新重试'
      })
  }

  /** Waits (up to 20s) for the widget to produce a token. */
  token(): Promise<string> {
    if (!this.el || !this.sitekey) return Promise.resolve('')
    if (this.tok) return Promise.resolve(this.tok)
    return new Promise((resolve, reject) => {
      const t = setTimeout(() => reject(new Error('请先完成人机验证')), 20_000)
      this.waiters.push((v) => {
        clearTimeout(t)
        resolve(v)
      })
    })
  }

  /** Tokens are single-use: call after every request that consumed one. */
  reset(): void {
    this.tok = ''
    if (this.api && this.id) this.api.reset(this.id)
  }
}
