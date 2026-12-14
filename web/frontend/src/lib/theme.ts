const root = document.documentElement

function setTheme(theme: 'light' | 'dark'): void {
  root.dataset.theme = theme
  // Same cookie as the classic interface, so both follow one preference.
  document.cookie = `colorscheme=${theme}; path=/; max-age=${365 * 86400}; samesite=lax`
}

export function initTheme(): void {
  document.querySelectorAll<HTMLButtonElement>('.theme-toggle').forEach((btn) => {
    btn.addEventListener('click', () => {
      setTheme(root.dataset.theme === 'dark' ? 'light' : 'dark')
    })
  })
}
