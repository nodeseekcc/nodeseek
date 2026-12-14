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

initTheme()
initSearchToggle()
refreshTimes()
setInterval(refreshTimes, 60_000)
