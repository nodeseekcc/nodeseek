let box: HTMLElement | null = null

export function toast(msg: string, kind: 'ok' | 'error' = 'ok'): void {
  if (!box) {
    box = document.createElement('div')
    box.className = 'toasts'
    box.setAttribute('role', 'status')
    box.setAttribute('aria-live', 'polite')
    document.body.append(box)
  }
  const el = document.createElement('div')
  el.className = `toast toast-${kind}`
  el.textContent = msg
  box.append(el)
  setTimeout(() => {
    el.classList.add('out')
    setTimeout(() => el.remove(), 300)
  }, kind === 'error' ? 4000 : 2500)
}
