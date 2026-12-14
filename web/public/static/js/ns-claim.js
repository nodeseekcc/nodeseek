(() => {
  const panel = document.querySelector('#ns-claim')
  if (!panel) return
  const form = panel.querySelector('form')
  const start = panel.querySelector('#ns-start')
  const link = panel.querySelector('#ns-proof')
  const status = panel.querySelector('[role=status]')
  async function send(action, body) {
    const buttons = panel.querySelectorAll('button')
    buttons.forEach(b => { b.disabled = true })
    status.textContent = action === 'prepare' ? '正在生成链接…' : '正在核对 README…'
    try {
      const response = await fetch('/api/account/nodeseek/' + panel.dataset.uid + '/' + action, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-NS-Claim': '1' },
        body: JSON.stringify(body)
      })
      const data = await response.json()
      if (!data.success) {
        status.textContent = data.message
      } else if (action === 'prepare') {
        form.hidden = false
        link.value = data.link
        start.textContent = '重新生成链接'
        status.textContent = ''
        link.select()
      } else {
        form.reset()
        window.alert((data.message || '认领成功') + '。现在可以删除 README 中的验证链接。')
        location.assign(data.redirect)
      }
    } catch {
      status.textContent = '请求失败，请稍后再试。'
    } finally {
      buttons.forEach(b => { b.disabled = false })
    }
  }
  start.onclick = () => send('prepare', {})
  panel.querySelector('#ns-copy').onclick = async () => {
    link.select()
    try {
      await navigator.clipboard.writeText(link.value)
      status.textContent = '验证链接已复制。'
    } catch {
      status.textContent = '已选中链接，请手动复制。'
    }
  }
  form.onsubmit = event => {
    event.preventDefault()
    send('claim', { password: panel.querySelector('#ns-password').value })
  }
})()
