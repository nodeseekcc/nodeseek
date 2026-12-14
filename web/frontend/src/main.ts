import './styles/base.css'
import './styles/layout.css'
import './styles/components.css'
import './styles/prose.css'
import './styles/inbox.css'
import './styles/account.css'
import { initTheme } from './lib/theme'
import { refreshTimes } from './lib/time'

function initSearchToggle(): void {
  const form = document.querySelector<HTMLFormElement>('.header-search')
  const toggle = document.querySelector<HTMLButtonElement>('.search-toggle')
  if (!form || !toggle) return
  toggle.addEventListener('click', () => {
    form.classList.add('open')
    form.querySelector('input')?.focus()
  })
  form.querySelector('input')?.addEventListener('blur', () => form.classList.remove('open'))
}

function initPage(): void {
  const auth = document.querySelector<HTMLFormElement>('form[data-auth]')
  if (auth) void import('./pages/auth').then((m) => m.initAuth(auth))
  const compose = document.querySelector<HTMLFormElement>('form[data-compose=discussion]')
  if (compose) void import('./pages/compose').then((m) => m.initCompose(compose))
  if (document.getElementById('thread-data')) void import('./pages/thread').then((m) => m.initThread())
  if (document.querySelector('.inbox')) void import('./pages/inbox').then((m) => m.initInbox())
  if (document.querySelector('.settings')) void import('./pages/settings').then((m) => m.initSettings())
  if (document.querySelector('.prose a[data-href^="nsapp://"]')) void import('./lib/nsapp').then((m) => m.upgradeEmbeds())
  const page = document.querySelector<HTMLElement>('[data-page]')
  if (page?.dataset.page === 'payment') void import('./pages/payment').then((m) => m.initPayment(page))
  else if (page) void import('./pages/account').then((m) => m.initAccount(page))
  const manage = document.querySelector<HTMLButtonElement>('[data-admin-user]')
  manage?.addEventListener('click', () => {
    const admin = (window as { adminPanel?: { manage(info: unknown): void } }).adminPanel
    admin?.manage({ poster: { uid: Number(manage.dataset.adminUser), name: manage.dataset.name } })
  })
  const claim = document.getElementById('ns-claim')
  if (claim) void import('./pages/claim').then((m) => m.initClaim(claim))
  const follow = document.querySelector<HTMLButtonElement>('[data-follow]')
  if (follow) void import('./pages/profile').then((m) => m.initFollow(follow))
}

declare global {
  interface Window {
    resizeIframe?: (el: HTMLIFrameElement) => void
  }
}

// Embedded bilibili players call resizeIframe(this) on load; keep them 16:9.
window.resizeIframe = (el) => {
  el.style.height = `${Math.round((el.clientWidth * 9) / 16)}px`
}

// The previous frontend installed a caching service worker; /sw.js now
// removes itself, and this drops any registration that is still around.
void navigator.serviceWorker?.getRegistrations().then((regs) => regs.forEach((r) => void r.unregister()))

initTheme()
initSearchToggle()
initPage()
refreshTimes()
setInterval(refreshTimes, 60_000)
