// /stardust/payment: the pop-up another site opens to ask for stardust.
// Query: member_id, diff, ref_id, description, onetime, callback-origin, nonce.
// The result goes back to window.opener as
// {type: 'stardust-payment', nonce, success, code, message}.
import { api, errText } from '../lib/api'
import { $, h } from '../lib/dom'

interface Request {
  receiver: number
  diff: number
  ref: number
  description: string
  onetime: boolean
  origin: string
  nonce: string
}

function readRequest(): Request {
  const q = new URLSearchParams(location.search)
  return {
    receiver: parseInt(q.get('member_id') || '', 10),
    diff: parseInt(q.get('diff') || '', 10),
    ref: parseInt(q.get('ref_id') || '', 10),
    description: q.get('description') || '',
    onetime: q.get('onetime') === 'true',
    origin: q.get('callback-origin') || '',
    nonce: q.get('nonce') || '',
  }
}

/** The origin of the page that opened this pop-up. It is remembered for the
 * tab, so it survives a sign-in in between. */
function openerOrigin(nonce: string): string {
  const key = 'pay-origin:' + nonce
  try {
    const ref = new URL(document.referrer)
    if (ref.origin !== location.origin) sessionStorage.setItem(key, ref.origin)
  } catch {
    /* no referrer */
  }
  return sessionStorage.getItem(key) || ''
}

export function initPayment(root: HTMLElement): void {
  const body = $<HTMLElement>('[data-pay-body]', root)
  if (!body) return
  const req = readRequest()
  let reported = false

  const report = (success: boolean, message: string | null, code: string | null = null) => {
    if (reported) return
    reported = true
    try {
      window.opener?.postMessage({ type: 'stardust-payment', nonce: req.nonce, success, code, message }, req.origin)
    } catch {
      /* opener gone or origin invalid */
    }
  }

  const finish = (success: boolean, message: string, code: string | null = null) => {
    report(success, success ? null : message, code)
    const close = h('button', { class: 'btn btn-primary', type: 'button' }, '关闭窗口')
    close.addEventListener('click', () => window.close())
    body.replaceChildren(
      h('p', { class: success ? 'pay-result ok' : 'pay-result err', role: 'status' }, message),
      h('div', { class: 'notice-actions' }, close),
    )
  }

  if (!(req.receiver > 0) || !(req.diff > 0) || !(req.ref > 0) || !req.origin) {
    finish(false, '付款参数不完整')
    return
  }
  if (!window.opener || openerOrigin(req.nonce) !== req.origin) {
    finish(false, '来源窗口不符合，请从发起付款的网站重新打开')
    return
  }

  void (async () => {
    let name: string
    try {
      const r = await api('/api/stardust/payment-prepare', { receiver_id: req.receiver, origin: req.origin })
      if (!r.allowedOrigin) {
        finish(false, '调用付款的网站未被授权')
        return
      }
      name = String(r.receiver_name)
    } catch (e) {
      finish(false, errText(e) || '获取付款信息失败')
      return
    }
    const pay = h('button', { class: 'btn btn-primary', type: 'button' }, '确认付款')
    const cancel = h('button', { class: 'btn', type: 'button' }, '取消')
    body.replaceChildren(
      h('dl', { class: 'pay-info' },
        h('dt', {}, '收款人'),
        h('dd', {}, h('img', { class: 'avatar', src: `/avatar/${req.receiver}.png`, alt: '', width: '24', height: '24' }), ` ${name}（UID ${req.receiver}）`),
        h('dt', {}, '金额'),
        h('dd', { class: 'pay-amount' }, `${req.diff} 星辰`),
        h('dt', {}, '备注'),
        h('dd', {}, req.description || '无'),
        h('dt', {}, '来源'),
        h('dd', {}, req.origin + (req.onetime ? ' · 只需付一次' : '')),
      ),
      h('div', { class: 'notice-actions' }, pay, cancel),
    )
    cancel.addEventListener('click', () => finish(false, '已取消付款', 'canceled'))
    pay.addEventListener('click', async () => {
      pay.disabled = cancel.disabled = true
      pay.textContent = '付款中…'
      try {
        await api('/api/stardust/send', { member_id: req.receiver, diff: req.diff, ref_id: req.ref, onetime: req.onetime })
        finish(true, `已向 ${name} 付款 ${req.diff} 星辰`)
      } catch (e) {
        finish(false, errText(e))
      }
    })
  })()

  window.addEventListener('beforeunload', () => report(false, '用户关闭了付款窗口', 'canceled'))
}
