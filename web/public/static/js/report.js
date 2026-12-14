/*
 * Report button for posts and comments.
 *
 * Adds a “举报” item to every comment menu rendered by the legacy bundle
 * (except on the viewer's own content) and opens a small dialog that posts to
 *   POST /api/content/report  {commentId, reason, detail}
 */
(function () {
  if (window.__nskReport) return;
  window.__nskReport = true;

  var cfg = window.__config__ || {};
  var me = cfg.user && cfg.user.member_id;
  if (!me) return;

  var REASONS = [
    ['spam', '垃圾广告', '推广引流、刷屏、无意义的广告内容'],
    ['scam', '诈骗 / 钓鱼', '虚假交易、骗取钱财或账号密码'],
    ['porn', '色情低俗', ''],
    ['abuse', '人身攻击 / 辱骂', '针对他人的侮辱、谩骂或骚扰'],
    ['flame', '引战 / 恶意灌水', ''],
    ['privacy', '泄露他人隐私', '公开他人的真实信息、联系方式等'],
    ['illegal', '违法违规', '赌博、毒品、恶意软件等'],
    ['other', '其他', '请在下方说明具体原因']
  ];
  var MAX_DETAIL = 500;
  var reported = {};

  var css = '' +
    '.nsk-report-mask{position:fixed;inset:0;background:rgba(0,0,0,.45);z-index:9998;display:flex;align-items:center;justify-content:center;padding:12px}' +
    '.nsk-report{background:#fff;color:#222;width:min(440px,100%);max-height:92vh;overflow:auto;border-radius:10px;padding:16px 20px;box-shadow:0 8px 30px rgba(0,0,0,.3);font-size:14px;box-sizing:border-box}' +
    '.dark-layout .nsk-report{background:#2b2b2b;color:#ddd}' +
    '.nsk-report h3{margin:0 0 4px;font-size:17px}' +
    '.nsk-report .sub{color:#888;font-size:12px;margin:0 0 12px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}' +
    '.nsk-report .reasons{display:grid;grid-template-columns:1fr 1fr;gap:6px}' +
    '@media (max-width:420px){.nsk-report .reasons{grid-template-columns:1fr}}' +
    '.nsk-report .reason{display:flex;gap:6px;align-items:flex-start;border:1px solid #ddd;border-radius:6px;padding:7px 8px;cursor:pointer;line-height:1.35}' +
    '.dark-layout .nsk-report .reason{border-color:#555}' +
    '.nsk-report .reason:hover{border-color:#2ea44f}' +
    '.nsk-report .reason.on{border-color:#2ea44f;background:rgba(46,164,79,.08)}' +
    '.nsk-report .reason input{margin:2px 0 0}' +
    '.nsk-report .reason small{display:block;color:#888;font-size:12px}' +
    '.nsk-report textarea{width:100%;box-sizing:border-box;margin-top:12px;min-height:76px;padding:6px 8px;border:1px solid #bbb;border-radius:6px;background:inherit;color:inherit;font:inherit;resize:vertical}' +
    '.nsk-report .meta{display:flex;justify-content:space-between;color:#888;font-size:12px;margin-top:4px}' +
    '.nsk-report .err{color:#d73a49;font-size:13px;margin-top:8px;min-height:1em}' +
    '.nsk-report .ops{display:flex;justify-content:flex-end;gap:10px;margin-top:10px}' +
    '.nsk-report .ops button{padding:6px 16px;border-radius:5px;border:1px solid #888;background:#f5f5f5;color:#222;cursor:pointer;font:inherit}' +
    '.nsk-report .ops button.primary{background:#d73a49;border-color:#d73a49;color:#fff}' +
    '.nsk-report .ops button[disabled]{opacity:.6;cursor:default}' +
    '.nsk-report .tip{color:#888;font-size:12px;margin-top:10px;line-height:1.5}';

  function el(tag, attrs, children) {
    var e = document.createElement(tag);
    attrs = attrs || {};
    for (var k in attrs) {
      if (k === 'text') e.textContent = attrs[k];
      else if (k === 'checked') e.checked = !!attrs[k];
      else e.setAttribute(k, attrs[k]);
    }
    (children || []).forEach(function (c) { if (c) e.appendChild(typeof c === 'string' ? document.createTextNode(c) : c); });
    return e;
  }
  function alertMsg(msg) { (window.mscAlert || window.alert)(msg); }

  function openDialog(item) {
    var commentId = Number(item.getAttribute('data-comment-id'));
    var floor = item.id === '0' ? 0 : Number(item.id);
    if (!document.getElementById('nsk-report-style')) {
      var st = el('style', { id: 'nsk-report-style' });
      st.textContent = css;
      document.head.appendChild(st);
    }
    var author = item.querySelector('.author-name');
    var titleEl = document.querySelector('.post-title-link');
    var target = (floor === 0 ? '主题帖' : '#' + floor + ' 楼') + (author ? ' · ' + author.textContent.trim() : '') +
      (titleEl ? ' · ' + titleEl.textContent.trim() : '');

    var chosen = '';
    var reasonBoxes = REASONS.map(function (r) {
      var radio = el('input', { type: 'radio', name: 'nsk-report-reason', value: r[0] });
      var box = el('label', { 'class': 'reason' }, [radio, el('span', null, [r[1], r[2] ? el('small', { text: r[2] }) : null])]);
      radio.addEventListener('change', function () {
        chosen = r[0];
        reasonBoxes.forEach(function (b) { b.classList.toggle('on', b === box); });
        detail.placeholder = chosen === 'other' ? '请说明举报原因（必填）' : '补充说明（选填），例如违规的具体位置、相关链接等';
        err.textContent = '';
      });
      return box;
    });
    var detail = el('textarea', { maxlength: String(MAX_DETAIL), placeholder: '补充说明（选填），例如违规的具体位置、相关链接等' });
    var counter = el('span', { text: '0 / ' + MAX_DETAIL });
    detail.addEventListener('input', function () { counter.textContent = detail.value.length + ' / ' + MAX_DETAIL; });
    var err = el('div', { 'class': 'err', role: 'alert' });
    var cancel = el('button', { type: 'button', text: '取消' });
    var submit = el('button', { type: 'button', 'class': 'primary', text: '提交举报' });
    var box = el('div', { 'class': 'nsk-report', role: 'dialog', 'aria-modal': 'true', 'aria-label': '举报' }, [
      el('h3', { text: '举报' }),
      el('div', { 'class': 'sub', text: target, title: target }),
      el('div', { 'class': 'reasons', role: 'radiogroup', 'aria-label': '举报原因' }, reasonBoxes),
      detail,
      el('div', { 'class': 'meta' }, [el('span', { text: '举报内容仅管理员可见' }), counter]),
      err,
      el('div', { 'class': 'ops' }, [cancel, submit]),
      el('div', { 'class': 'tip', text: '举报会先由系统自动审核，再由管理员复核。恶意举报可能影响你的账号。' })
    ]);
    var mask = el('div', { 'class': 'nsk-report-mask' }, [box]);
    function close() {
      document.removeEventListener('keydown', onKey);
      if (mask.parentNode) mask.parentNode.removeChild(mask);
    }
    function onKey(e) { if (e.key === 'Escape') close(); }
    mask.addEventListener('click', function (e) { if (e.target === mask) close(); });
    cancel.addEventListener('click', close);
    document.addEventListener('keydown', onKey);
    submit.addEventListener('click', function () {
      var text = detail.value.trim();
      if (!chosen) { err.textContent = '请选择举报原因'; return; }
      if (chosen === 'other' && !text) { err.textContent = '选择“其他”时请填写举报说明'; detail.focus(); return; }
      submit.disabled = true;
      submit.textContent = '提交中…';
      fetch('/api/content/report', {
        method: 'POST', credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ commentId: commentId, reason: chosen, detail: text })
      }).then(function (r) { return r.json(); }).then(function (res) {
        if (res.success) {
          reported[commentId] = true;
          markReported(item);
          close();
          alertMsg(res.message || '举报已提交');
        } else {
          err.textContent = res.message || '提交失败';
          if (/已经举报/.test(res.message || '')) { reported[commentId] = true; markReported(item); }
          submit.disabled = false;
          submit.textContent = '提交举报';
        }
      }).catch(function () {
        err.textContent = '网络错误，请稍后再试';
        submit.disabled = false;
        submit.textContent = '提交举报';
      });
    });
    document.body.appendChild(mask);
    setTimeout(function () { var f = box.querySelector('input'); if (f) f.focus(); }, 30);
  }

  function markReported(item) {
    var b = item.querySelector('.nsk-report-btn');
    if (b) { b.classList.add('clicked'); b.title = '已举报'; b.lastChild.textContent = '已举报'; }
  }

  function authorId(item) {
    var a = item.querySelector('.author-name');
    var m = a && /\/space\/(\d+)/.exec(a.getAttribute('href') || '');
    return m ? Number(m[1]) : 0;
  }

  function decorate(item) {
    var menu = item.querySelector('.comment-menu');
    if (!menu || menu.querySelector('.nsk-report-btn')) return;
    if (authorId(item) === me) return;
    var cid = item.getAttribute('data-comment-id');
    if (!cid) return;
    var btn = el('div', { 'class': 'menu-item nsk-report-btn', title: '举报', role: 'button', tabindex: '0' });
    // reuse the menu's scoped style attribute (data-v-xxxx)
    var sib = menu.querySelector('.menu-item');
    if (sib) for (var i = 0; i < sib.attributes.length; i++) {
      var at = sib.attributes[i];
      if (at.name.indexOf('data-v-') === 0) btn.setAttribute(at.name, at.value);
    }
    var svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('class', 'iconpark-icon');
    if (sib) for (var j = 0; j < sib.attributes.length; j++) {
      if (sib.attributes[j].name.indexOf('data-v-') === 0) svg.setAttribute(sib.attributes[j].name, '');
    }
    var use = document.createElementNS('http://www.w3.org/2000/svg', 'use');
    use.setAttribute('href', '#report');
    svg.appendChild(use);
    btn.appendChild(svg);
    btn.appendChild(el('span', { text: '举报' }));
    btn.addEventListener('click', function () {
      if (reported[Number(cid)]) { alertMsg('你已经举报过这条内容，请等待处理'); return; }
      openDialog(item);
    });
    btn.addEventListener('keydown', function (e) { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); btn.click(); } });
    menu.appendChild(btn);
    if (reported[Number(cid)]) markReported(item);
  }

  function scan() {
    var items = document.querySelectorAll('.content-item[data-comment-id]');
    for (var i = 0; i < items.length; i++) decorate(items[i]);
  }

  scan();
  // comment pages loaded later, and menus re-rendered by the legacy bundle
  var pending = false;
  new MutationObserver(function () {
    if (pending) return;
    pending = true;
    setTimeout(function () { pending = false; scan(); }, 50);
  }).observe(document.body, { childList: true, subtree: true });
})();
