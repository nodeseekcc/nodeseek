import './styles/base.css'
import './styles/layout.css'
import './styles/components.css'
import './styles/prose.css'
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
}

initTheme()
initSearchToggle()
initPage()
refreshTimes()
setInterval(refreshTimes, 60_000)
