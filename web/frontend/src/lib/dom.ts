export const $ = <T extends Element = HTMLElement>(sel: string, root: ParentNode = document): T | null => root.querySelector<T>(sel)
export const $$ = <T extends Element = HTMLElement>(sel: string, root: ParentNode = document): T[] => Array.from(root.querySelectorAll<T>(sel))

export function h<K extends keyof HTMLElementTagNameMap>(tag: K, attrs: Record<string, string | boolean> = {}, ...kids: (Node | string)[]): HTMLElementTagNameMap[K] {
  const el = document.createElement(tag)
  for (const [k, v] of Object.entries(attrs)) {
    if (v === false) continue
    if (k === 'class') el.className = String(v)
    else el.setAttribute(k, v === true ? '' : v)
  }
  el.append(...kids)
  return el
}

export function icon(name: string, cls = 'icon icon-sm'): SVGSVGElement {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
  svg.setAttribute('class', cls)
  svg.setAttribute('aria-hidden', 'true')
  const use = document.createElementNS('http://www.w3.org/2000/svg', 'use')
  use.setAttribute('href', `#i-${name}`)
  svg.append(use)
  return svg
}

/** Shows msg in the form's .form-error, or hides it when msg is empty. */
export function formError(form: HTMLElement, msg: string): void {
  const el = $('.form-error', form)
  if (!el) return
  el.textContent = msg
  el.hidden = !msg
}

/** Disables a button while fn runs. */
export async function busy<T>(btn: HTMLButtonElement | null, fn: () => Promise<T>): Promise<T> {
  if (btn) {
    btn.disabled = true
    btn.setAttribute('aria-busy', 'true')
  }
  try {
    return await fn()
  } finally {
    if (btn) {
      btn.disabled = false
      btn.removeAttribute('aria-busy')
    }
  }
}

/** Where to go after signing in: ?redirect=, then a same-site referrer, then /. */
export function afterAuthURL(): string {
  const q = new URLSearchParams(location.search).get('redirect')
  if (q && q.startsWith('/') && !q.startsWith('//')) return q
  try {
    const ref = new URL(document.referrer)
    if (ref.origin === location.origin && !/^\/(signIn|emailSignIn|register)\.html/.test(ref.pathname)) {
      return ref.pathname + ref.search + ref.hash
    }
  } catch {
    /* no referrer */
  }
  return '/'
}

export function signInURL(): string {
  return '/signIn.html?redirect=' + encodeURIComponent(location.pathname + location.search + location.hash)
}
