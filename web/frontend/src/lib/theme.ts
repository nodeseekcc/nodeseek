const root = document.documentElement

function setTheme(theme: 'light' | 'dark'): void {
  root.dataset.theme = theme
  // The server reads this cookie to render the right theme without a flash.
  document.cookie = `colorscheme=${theme}; path=/; max-age=${365 * 86400}; samesite=lax`
}

export function initTheme(): void {
  document.querySelectorAll<HTMLButtonElement>('.theme-toggle').forEach((btn) => {
    btn.addEventListener('click', () => {
      setTheme(root.dataset.theme === 'dark' ? 'light' : 'dark')
    })
  })
}
