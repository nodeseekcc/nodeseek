/*
 * Admin console (/control) — standalone single-page app.
 * No framework, no build step. All server data is rendered with
 * createElement/textContent; the only HTML insertion is the sanitized,
 * server-rendered post body inside the bounded .post-preview container.
 * API: /api/admin/control/* and /api/admin/{target,manage}.
 */
(function () {
  'use strict';

  var root = document.getElementById('app');
  if (!root) return;
  var ME = {
    site: root.getAttribute('data-site') || '社区',
    name: root.getAttribute('data-user') || '',
    uid: parseInt(root.getAttribute('data-uid'), 10) || 0,
    creater: root.getAttribute('data-creater') === 'true'
  };
  var API = '/api/admin/control';

  /* =====================================================================
   * DOM helpers
   * ===================================================================== */
  var PROPS = { value: 1, checked: 1, disabled: 1, selected: 1, hidden: 1, multiple: 1, required: 1, readOnly: 1, indeterminate: 1, htmlFor: 1, tabIndex: 1 };

  function h(tag, props) {
    var el = document.createElement(tag);
    if (props) for (var k in props) if (Object.prototype.hasOwnProperty.call(props, k)) setProp(el, k, props[k]);
    for (var i = 2; i < arguments.length; i++) add(el, arguments[i]);
    return el;
  }
  function setProp(el, k, v) {
    if (v === undefined || v === null || v === false) return;
    if (k === 'class') el.className = v;
    else if (k === 'text') el.textContent = String(v);
    else if (k === 'style' && typeof v === 'object') { for (var s in v) el.style.setProperty(s, v[s]); }
    else if (k === 'dataset') { for (var d in v) el.dataset[d] = v[d]; }
    else if (k.slice(0, 2) === 'on' && typeof v === 'function') el.addEventListener(k.slice(2).toLowerCase(), v);
    else if (PROPS[k]) el[k] = v;
    else el.setAttribute(k, v === true ? '' : String(v));
  }
  function add(el) {
    for (var i = 1; i < arguments.length; i++) addOne(el, arguments[i]);
    return el;
  }
  function addOne(el, c) {
    if (c === undefined || c === null || c === false || c === true) return;
    if (Array.isArray(c)) { c.forEach(function (x) { addOne(el, x); }); return; }
    if (c instanceof Node) el.appendChild(c);
    else el.appendChild(document.createTextNode(String(c)));
  }
  function clear(el) { while (el.firstChild) el.removeChild(el.firstChild); return el; }
  function replace(el) { clear(el); for (var i = 1; i < arguments.length; i++) add(el, arguments[i]); return el; }

  var SVGNS = 'http://www.w3.org/2000/svg';
  function s(tag, attrs) {
    var el = document.createElementNS(SVGNS, tag);
    if (attrs) for (var k in attrs) {
      var v = attrs[k];
      if (v === undefined || v === null || v === false) continue;
      if (k === 'text') el.textContent = String(v);
      else if (k === 'class') el.setAttribute('class', v);
      else if (k.slice(0, 2) === 'on' && typeof v === 'function') el.addEventListener(k.slice(2).toLowerCase(), v);
      else el.setAttribute(k, String(v));
    }
    for (var i = 2; i < arguments.length; i++) add(el, arguments[i]);
    return el;
  }

  var uidSeq = 0;
  function uid(p) { uidSeq++; return (p || 'x') + '-' + uidSeq; }

  /* =====================================================================
   * Icons — hand-drawn 24×24 stroke icons
   * "c cx cy r" circle, "r x y w h rx" rect, anything else is path data
   * ===================================================================== */
  var ICONS = {
    dashboard: ['r 3 3 7 9 1.5', 'r 14 3 7 5 1.5', 'r 14 12 7 9 1.5', 'r 3 16 7 5 1.5'],
    review: ['M12 3l7 3v5c0 4.5-3 8.3-7 10-4-1.7-7-5.5-7-10V6l7-3z', 'M9 12l2 2 4-4'],
    flag: ['M5 21V4', 'M5 4h11.5l-2.2 4.2 2.2 4.3H5'],
    posts: ['M7 3h7l5 5v12a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1z', 'M14 3v5h5', 'M9 13h6', 'M9 17h6'],
    comments: ['M4 5h16v11H9.5L4 20V5z', 'M8 9h8', 'M8 12.5h5'],
    users: ['c 9 8 3.5', 'M2.5 20c.8-3.5 3.4-5.5 6.5-5.5s5.7 2 6.5 5.5', 'M15.5 4.6a3.5 3.5 0 0 1 0 6.8', 'M18 14.8c1.9.7 3.1 2.4 3.5 5.2'],
    folder: ['M3 6.5A1.5 1.5 0 0 1 4.5 5H9l2 2.2h8.5A1.5 1.5 0 0 1 21 8.7v9.8a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 18.5v-12z'],
    link: ['M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1', 'M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1'],
    store: ['M4 9l1.5-5h13L20 9', 'M4 9h16v1.3a2.7 2.7 0 0 1-5.3 0 2.7 2.7 0 0 1-5.4 0 2.7 2.7 0 0 1-5.3 0V9z', 'M5.5 12.5V20h13v-7.5', 'M10 20v-4h4v4'],
    megaphone: ['M4 10v4a1 1 0 0 0 1 1h2l8 4V5L7 9H5a1 1 0 0 0-1 1z', 'M18.5 9a3.5 3.5 0 0 1 0 6', 'M8 15.5l1 4.5h2.5l-1-4'],
    sliders: ['M4 7h9', 'M17 7h3', 'c 15 7 2', 'M4 17h3', 'M11 17h9', 'c 9 17 2', 'M4 12h3.5', 'M11.5 12H20'],
    words: ['M5 6.5V5h14v1.5', 'M12 5v14', 'M9 19h6', 'M3.5 12.5h17'],
    ban: ['c 12 12 9', 'M5.6 5.6l12.8 12.8'],
    activity: ['M3 12h4l3-8 4 16 3-8h4'],
    sparkle: ['M12 3l1.8 4.7 4.7 1.8-4.7 1.8L12 16l-1.8-4.7L5.5 9.5l4.7-1.8L12 3z', 'M18.5 14.5l.8 2.2 2.2.8-2.2.8-.8 2.2-.8-2.2-2.2-.8 2.2-.8z'],
    terminal: ['r 3 4 18 16 2', 'M7 9l3 3-3 3', 'M13 15h4'],
    gear: ['c 12 12 3', 'M10.3 3h3.4l.6 2.4 2 .9 2.2-1.3 2.4 2.4-1.3 2.2.9 2 2.4.6v3.4l-2.4.6-.9 2 1.3 2.2-2.4 2.4-2.2-1.3-2 .9-.6 2.4h-3.4l-.6-2.4-2-.9-2.2 1.3-2.4-2.4 1.3-2.2-.9-2L3 13.7v-3.4l2.4-.6.9-2-1.3-2.2 2.4-2.4 2.2 1.3 2-.9z'],
    clipboard: ['M9 3.5h6v3H9z', 'M9 5H6a1 1 0 0 0-1 1v14a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V6a1 1 0 0 0-1-1h-3', 'M9 12h6', 'M9 16h4'],
    scale: ['M12 4v16', 'M7.5 20h9', 'M5 7h14', 'M5 7l-3 6a3 3 0 0 0 6 0L5 7', 'M19 7l-3 6a3 3 0 0 0 6 0l-3-6'],
    external: ['M14 4h6v6', 'M20 4l-9 9', 'M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5'],
    home: ['M4 11l8-7 8 7', 'M6 9.5V20h12V9.5', 'M10 20v-5h4v5'],
    sun: ['c 12 12 4', 'M12 2.5v2', 'M12 19.5v2', 'M2.5 12h2', 'M19.5 12h2', 'M5.3 5.3l1.4 1.4', 'M17.3 17.3l1.4 1.4', 'M5.3 18.7l1.4-1.4', 'M17.3 6.7l1.4-1.4'],
    moon: ['M20 14.5A8 8 0 1 1 9.5 4a6.5 6.5 0 0 0 10.5 10.5z'],
    menu: ['M4 6h16', 'M4 12h16', 'M4 18h16'],
    x: ['M6 6l12 12', 'M18 6L6 18'],
    search: ['c 11 11 6.5', 'M16 16l4.5 4.5'],
    chevL: ['M15 6l-6 6 6 6'],
    chevR: ['M9 6l6 6-6 6'],
    check: ['M5 12.5l4.5 4.5L19 7'],
    plus: ['M12 5v14', 'M5 12h14'],
    trash: ['M4 7h16', 'M10 11v6', 'M14 11v6', 'M6 7l1 13h10l1-13', 'M9 7V4h6v3'],
    edit: ['M4 20h4L19 9l-4-4L4 16v4z', 'M13.5 6.5l4 4'],
    refresh: ['M20 11a8 8 0 1 0-2.3 5.7', 'M20 4v7h-7'],
    alert: ['M12 4l9 16H3l9-16z', 'M12 10v4', 'M12 17h.01'],
    info: ['c 12 12 9', 'M12 11v5', 'M12 8h.01'],
    lock: ['r 5 11 14 9 2', 'M8 11V8a4 4 0 0 1 8 0v3'],
    pin: ['M9 4h6l-1 5 3 3v2H7v-2l3-3-1-5z', 'M12 14v6'],
    star: ['M12 4l2.5 5 5.5.8-4 3.9.9 5.5L12 16.6l-4.9 2.6.9-5.5-4-3.9 5.5-.8z'],
    logout: ['M14 4h5v16h-5', 'M10 8l-4 4 4 4', 'M6 12h10'],
    key: ['c 8 15 4', 'M11 12l9-9', 'M17 6l3 3', 'M14.5 8.5l2 2'],
    coin: ['c 12 12 8.5', 'M9 12h6', 'M12 9v6'],
    clock: ['c 12 12 9', 'M12 7v5l3 2'],
    flask: ['M9 3h6', 'M10 3v6L4.5 18.5A1.6 1.6 0 0 0 5.9 21h12.2a1.6 1.6 0 0 0 1.4-2.5L14 9V3', 'M7 15h10'],
    inbox: ['M3 13l3-8h12l3 8', 'M3 13v6h18v-6', 'M3 13h5l1 2h6l1-2h5'],
    eyeOff: ['M3 3l18 18', 'M10.6 6.1A9.6 9.6 0 0 1 12 6c5 0 8.5 4.5 9.5 6-.5.8-1.6 2.2-3.1 3.5', 'M6.6 7.6C4.6 9 3.2 11 2.5 12c1 1.5 4.5 6 9.5 6 1.6 0 3-.4 4.3-1.1', 'M9.9 9.9a3 3 0 0 0 4.2 4.2'],
    shield: ['M12 3l7 3v5c0 4.5-3 8.3-7 10-4-1.7-7-5.5-7-10V6l7-3z'],
    upload: ['M12 16V4', 'M7 9l5-5 5 5', 'M4 16v3a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-3'],
    table: ['r 3.5 4.5 17 15 1.5', 'M3.5 9.5h17', 'M3.5 14.5h17', 'M9.5 9.5v10'],
    chart: ['M4 4v16h16', 'M7.5 15l3.5-4 3 3 5-6'],
    server: ['r 3.5 4 17 7 1.5', 'r 3.5 13 17 7 1.5', 'M7 7.5h.01', 'M7 16.5h.01'],
    user: ['c 12 8 4', 'M4.5 20.5c1-4 4-6 7.5-6s6.5 2 7.5 6'],
    flame: ['M12 3c1 3.5 5 5.5 5 10a5 5 0 0 1-10 0c0-2.2 1-3.6 2-4.6.3 1.6 1 2.6 2 3.1-.6-3 .2-5.8 1-8.5z'],
    globe: ['c 12 12 9', 'M3 12h18', 'M12 3c2.5 2.6 3.7 5.6 3.7 9s-1.2 6.4-3.7 9c-2.5-2.6-3.7-5.6-3.7-9S9.5 5.6 12 3z']
  };
  function icon(name, cls) {
    var el = s('svg', { 'class': 'icon' + (cls ? ' ' + cls : ''), viewBox: '0 0 24 24', 'aria-hidden': 'true', focusable: 'false' });
    (ICONS[name] || ICONS.info).forEach(function (d) {
      var p = d.split(' ');
      if (p[0] === 'c' && p.length === 4) el.appendChild(s('circle', { cx: p[1], cy: p[2], r: p[3] }));
      else if (p[0] === 'r' && p.length === 6) el.appendChild(s('rect', { x: p[1], y: p[2], width: p[3], height: p[4], rx: p[5] }));
      else el.appendChild(s('path', { d: d }));
    });
    return el;
  }

  /* =====================================================================
   * Formatting
   * ===================================================================== */
  function pad(n) { return n < 10 ? '0' + n : '' + n; }
  function toDate(v) {
    if (!v) return null;
    var d = v instanceof Date ? v : new Date(v);
    return isNaN(d.getTime()) ? null : d;
  }
  function fmtDate(d) { return d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate()); }
  function fmtAbs(v) {
    var d = toDate(v);
    if (!d) return '';
    return fmtDate(d) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes()) + ':' + pad(d.getSeconds());
  }
  function fmtRel(v) {
    var d = toDate(v);
    if (!d) return '';
    var diff = (Date.now() - d.getTime()) / 1000, a = Math.abs(diff), past = diff >= 0, n, u;
    if (a < 45) return past ? '刚刚' : '即将';
    if (a < 3600) { n = Math.max(1, Math.round(a / 60)); u = ' 分钟'; }
    else if (a < 86400) { n = Math.round(a / 3600); u = ' 小时'; }
    else if (a < 86400 * 30) { n = Math.round(a / 86400); u = ' 天'; }
    else if (a < 86400 * 365) { n = Math.round(a / (86400 * 30)); u = ' 个月'; }
    else { n = Math.floor(a / (86400 * 365)); u = ' 年'; }
    return n + u + (past ? '前' : '后');
  }
  function timeEl(v, cls) {
    var d = toDate(v);
    if (!d) return h('span', { 'class': 'faint' }, '—');
    return h('time', { datetime: d.toISOString(), title: fmtAbs(d), 'class': cls || null, 'data-rel': '1' }, fmtRel(d));
  }
  setInterval(function () {
    var list = document.querySelectorAll('time[data-rel]');
    for (var i = 0; i < list.length; i++) list[i].textContent = fmtRel(list[i].getAttribute('datetime'));
  }, 60000);

  function daysSince(v) {
    var d = toDate(v);
    return d ? Math.max(0, Math.floor((Date.now() - d.getTime()) / 86400000)) : null;
  }
  function accountAge(v) {
    var n = daysSince(v);
    if (n === null) return '';
    if (n < 1) return '注册不到 1 天';
    if (n < 365) return '注册 ' + n + ' 天';
    return '注册 ' + (n / 365).toFixed(1).replace(/\.0$/, '') + ' 年';
  }
  function num(n) { return (Number(n) || 0).toLocaleString('zh-CN'); }
  function compact(n) {
    n = Number(n) || 0;
    if (Math.abs(n) >= 1e8) return (n / 1e8).toFixed(1).replace(/\.0$/, '') + '亿';
    if (Math.abs(n) >= 1e4) return (n / 1e4).toFixed(1).replace(/\.0$/, '') + '万';
    return num(n);
  }
  function fmtBytes(b) {
    b = Number(b) || 0;
    var u = ['B', 'KB', 'MB', 'GB', 'TB'], i = 0;
    while (b >= 1024 && i < u.length - 1) { b /= 1024; i++; }
    return (i ? b.toFixed(1) : b) + ' ' + u[i];
  }
  function fmtDuration(sec) {
    sec = Math.max(0, Math.floor(Number(sec) || 0));
    var d = Math.floor(sec / 86400), hh = Math.floor(sec % 86400 / 3600), m = Math.floor(sec % 3600 / 60);
    if (d) return d + ' 天 ' + hh + ' 小时';
    if (hh) return hh + ' 小时 ' + m + ' 分';
    if (m) return m + ' 分 ' + (sec % 60) + ' 秒';
    return sec + ' 秒';
  }
  function postURL(id, floor) {
    floor = Number(floor) || 0;
    if (floor <= 0) return '/post-' + id + '-1';
    return '/post-' + id + '-' + (Math.floor((floor - 1) / 10) + 1) + '#' + floor;
  }
  function str(v) { return v === null || v === undefined ? '' : String(v); }

  /* highlight(text, terms) → array of nodes with <mark> around matched terms (text only, never HTML) */
  function highlight(text, terms) {
    text = str(text);
    if (!terms || !terms.length || !text) return [text];
    var clean = terms.filter(function (t) { return t && String(t).trim(); }).map(function (t) { return String(t).replace(/[.*+?^${}()|[\]\\]/g, '\\$&'); });
    if (!clean.length) return [text];
    var re = new RegExp('(' + clean.join('|') + ')', 'gi'), out = [], last = 0, m;
    while ((m = re.exec(text)) !== null) {
      if (m[0] === '') { re.lastIndex++; continue; }
      if (m.index > last) out.push(text.slice(last, m.index));
      out.push(h('mark', null, m[0]));
      last = m.index + m[0].length;
    }
    if (last < text.length) out.push(text.slice(last));
    return out;
  }

  /* =====================================================================
   * Labels
   * ===================================================================== */
  var KIND = { sensitive_word: '敏感词', link_limit: '链接限制', duplicate: '重复内容', new_account: '新用户', low_level: '低等级', rate_limit: '频率限制', ip_ban: 'IP封禁', register_limit: '注册限制', email_domain: '邮箱域名', ai_flag: 'AI审核', report_hide: '举报隐藏', report_ai: 'AI举报审核' };
  var ACT = { block: '拦截', review: '送审', replace: '替换', log: '记录' };
  var ACT_COLOR = { block: 'red', review: 'orange', replace: 'blue', log: '' };
  var VERDICT = { pass: '通过', review: '需人工复核', reject: '拒绝' };
  var VERDICT_COLOR = { pass: 'green', review: 'orange', reject: 'red' };
  var AI_FEATURE = { moderation: '内容审核', report: '举报审核', summary: '帖子总结', test: '测试' };
  var AI_STATUS = { ok: '成功', error: '失败', refusal: '拒答' };
  var RANKS = [[0, '公开'], [1, 'Lv1 及以上'], [2, 'Lv2 及以上'], [3, 'Lv3 及以上'], [4, 'Lv4 及以上'], [5, 'Lv5 及以上'], [6, 'Lv6 及以上'], [255, '私有（仅作者）']];
  function rankLabel(r) { for (var i = 0; i < RANKS.length; i++) if (RANKS[i][0] === r) return RANKS[i][1]; return String(r); }

  function badge(text, color, ic) { return h('span', { 'class': 'badge' + (color ? ' ' + color : '') }, ic ? icon(ic) : null, text); }
  function kindBadge(k) { return badge(KIND[k] || k || '未知', 'violet'); }
  function actBadge(a) { return badge(ACT[a] || a || '—', ACT_COLOR[a] || ''); }
  function lvBadge(lv) { return lv === undefined || lv === null ? null : h('span', { 'class': 'lv', title: '等级 ' + lv }, 'Lv' + lv); }

  /* =====================================================================
   * API
   * ===================================================================== */
  function ApiError(message, status) { this.message = message; this.status = status; }
  ApiError.prototype = Object.create(Error.prototype);
  ApiError.prototype.name = 'ApiError';

  function qs(params) {
    if (!params) return '';
    var p = new URLSearchParams();
    Object.keys(params).forEach(function (k) {
      var v = params[k];
      if (v !== undefined && v !== null && v !== '') p.set(k, v);
    });
    var out = p.toString();
    return out ? '?' + out : '';
  }
  function request(method, path, body) {
    var url = path.indexOf('/api/') === 0 ? path : API + path;
    var opt = { method: method, credentials: 'same-origin', headers: { Accept: 'application/json' } };
    if (body !== undefined) { opt.headers['Content-Type'] = 'application/json'; opt.body = JSON.stringify(body); }
    return fetch(url, opt).then(function (r) {
      if (r.status === 401 || r.status === 403) throw new ApiError('登录已失效或没有权限，请刷新页面后重新登录', r.status);
      return r.json().catch(function () { throw new ApiError('服务器返回了无法解析的响应（HTTP ' + r.status + '）', r.status); });
    }, function () { throw new ApiError('网络错误，请检查网络连接后重试'); });
  }
  /* call(): resolves with the JSON body when success, rejects with ApiError(message) otherwise */
  function call(method, path, body) {
    return request(method, path, body).then(function (res) {
      if (!res || res.success !== true) throw new ApiError((res && res.message) || '操作失败');
      return res;
    });
  }
  function GET(path, params) { return call('GET', path + qs(params)); }
  function POST(path, body) { return call('POST', path, body || {}); }
  function DEL(path) { return call('DELETE', path); }
  function errMsg(e) { return (e && e.message) || '操作失败'; }

  /* =====================================================================
   * Toasts
   * ===================================================================== */
  var toastBox = h('div', { 'class': 'toasts', role: 'status', 'aria-live': 'polite' });
  function toast(msg, kind, ms) {
    kind = kind || 'ok';
    var close;
    var el = h('div', { 'class': 'toast ' + kind, role: kind === 'error' ? 'alert' : null },
      icon(kind === 'ok' ? 'check' : kind === 'error' ? 'alert' : 'info', 't-icon'),
      h('div', { 'class': 't-msg' }, msg),
      h('button', { type: 'button', 'class': 'icon-btn', 'aria-label': '关闭通知', onclick: function () { close(); } }, icon('x')));
    toastBox.appendChild(el);
    var timer = setTimeout(function () { close(); }, ms || (kind === 'error' ? 6000 : 3200));
    close = function () {
      clearTimeout(timer);
      el.classList.add('leaving');
      setTimeout(function () { if (el.parentNode) el.parentNode.removeChild(el); }, 220);
    };
  }

  /* =====================================================================
   * Modal dialogs (native <dialog>: focus trap + Esc for free)
   * ===================================================================== */
  function modal(opts) {
    var titleId = uid('dlg');
    var dlg = h('dialog', { 'class': 'modal' + (opts.wide ? ' wide' : ''), 'aria-labelledby': titleId });
    var body = h('div', { 'class': 'modal-body' });
    var foot = h('div', { 'class': 'modal-foot' });
    var done = false;
    function close(result) {
      if (done) return;
      done = true;
      if (dlg.open) dlg.close();
      if (dlg.parentNode) dlg.parentNode.removeChild(dlg);
      if (opts.onClose) opts.onClose(result);
    }
    dlg.addEventListener('cancel', function (e) { e.preventDefault(); e.stopPropagation(); close(undefined); });
    dlg.addEventListener('keydown', function (e) { if (e.key === 'Escape') e.stopPropagation(); });
    dlg.appendChild(h('div', { 'class': 'modal-head' },
      opts.icon ? h('div', { 'class': 'modal-icon' + (opts.danger ? ' danger' : '') }, icon(opts.icon)) : null,
      h('h2', { id: titleId }, opts.title),
      h('button', { type: 'button', 'class': 'icon-btn', 'aria-label': '关闭', onclick: function () { close(undefined); } }, icon('x'))));
    dlg.appendChild(body);
    dlg.appendChild(foot);
    document.body.appendChild(dlg);
    var api = { el: dlg, body: body, foot: foot, close: close };
    if (opts.build) opts.build(api);
    dlg.showModal();
    var focusEl = dlg.querySelector('[autofocus]') || body.querySelector('input,select,textarea') || foot.querySelector('.btn-primary,.btn-danger');
    if (focusEl) focusEl.focus();
    return api;
  }

  /* confirmBox → Promise<boolean>. opts.requireText makes the user type a phrase. */
  function confirmBox(opts) {
    return new Promise(function (resolve) {
      modal({
        title: opts.title || '确认操作', icon: opts.danger ? 'alert' : 'info', danger: opts.danger,
        onClose: function (r) { resolve(r === true); },
        build: function (m) {
          if (opts.message) add(m.body, h('p', { 'class': 'muted' }, opts.message));
          var input = null;
          if (opts.requireText) {
            var id = uid('confirm');
            input = h('input', { 'class': 'input', id: id, autocomplete: 'off', autofocus: true });
            add(m.body, h('div', { 'class': 'field', style: { 'margin-top': '12px' } },
              h('label', { 'for': id }, '请输入「', opts.requireText, '」以确认'), input));
          }
          var ok = h('button', { type: 'button', 'class': 'btn ' + (opts.danger ? 'btn-danger' : 'btn-primary'), disabled: !!opts.requireText }, opts.okText || '确定');
          if (input) input.addEventListener('input', function () { ok.disabled = input.value.trim() !== opts.requireText; });
          ok.addEventListener('click', function () { m.close(true); });
          add(m.foot, h('button', { type: 'button', 'class': 'btn', onclick: function () { m.close(false); } }, '取消'), ok);
        }
      });
    });
  }

  /* =====================================================================
   * Drawer (single instance, right side)
   * ===================================================================== */
  var Drawer = (function () {
    var state = null;
    function onKey(e) {
      if (!state || document.querySelector('dialog[open]')) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        close();
      } else if (e.key === 'Tab') {
        var f = focusables(state.panel);
        if (!f.length) return;
        var first = f[0], last = f[f.length - 1];
        if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus(); }
        else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
        else if (!state.panel.contains(document.activeElement)) { e.preventDefault(); first.focus(); }
      }
    }
    function focusables(el) {
      return Array.prototype.filter.call(el.querySelectorAll('a[href],button:not([disabled]),input:not([disabled]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])'),
        function (x) { return x.offsetParent !== null; });
    }
    /* open({title, sub, wide, onClose}) → {body, foot, setTitle, setSub, isOpen} */
    function open(opts) {
      var restore = state ? state.restore : document.activeElement;
      if (state) teardown();
      var titleId = uid('drawer');
      var titleEl = h('h2', { id: titleId }, opts.title || '');
      var subEl = h('div', { 'class': 'sub' });
      if (opts.sub) add(subEl, opts.sub);
      var body = h('div', { 'class': 'drawer-body' });
      var foot = h('div', { 'class': 'drawer-foot', hidden: true });
      var overlay = h('div', { 'class': 'drawer-overlay', onclick: function () { close(); } });
      var panel = h('aside', { 'class': 'drawer' + (opts.wide ? ' wide' : ''), role: 'dialog', 'aria-modal': 'true', 'aria-labelledby': titleId },
        h('div', { 'class': 'drawer-head' },
          h('div', { 'class': 'titles' }, titleEl, subEl),
          h('button', { type: 'button', 'class': 'icon-btn', 'aria-label': '关闭详情（Esc）', title: '关闭（Esc）', onclick: function () { close(); } }, icon('x'))),
        body, foot);
      document.body.appendChild(overlay);
      document.body.appendChild(panel);
      document.addEventListener('keydown', onKey);
      document.body.style.overflow = 'hidden';
      var handle = {
        body: body, foot: foot, panel: panel, alive: true,
        setTitle: function (t) { titleEl.textContent = t; },
        setSub: function () { clear(subEl); for (var i = 0; i < arguments.length; i++) add(subEl, arguments[i]); }
      };
      state = { overlay: overlay, panel: panel, onClose: opts.onClose, restore: restore, handle: handle };
      setTimeout(function () { if (state && state.panel === panel) panel.querySelector('.icon-btn').focus(); }, 30);
      return handle;
    }
    function teardown() {
      if (!state) return;
      state.handle.alive = false;
      if (state.overlay.parentNode) state.overlay.parentNode.removeChild(state.overlay);
      if (state.panel.parentNode) state.panel.parentNode.removeChild(state.panel);
      document.removeEventListener('keydown', onKey);
      document.body.style.overflow = '';
    }
    /* close(silent): silent=true skips onClose (used when the route already changed) */
    function close(silent) {
      if (!state) return;
      var st = state;
      teardown();
      state = null;
      if (st.restore && st.restore.focus && document.contains(st.restore)) st.restore.focus();
      if (!silent && st.onClose) st.onClose();
    }
    return { open: open, close: close, isOpen: function () { return !!state; } };
  })();

  /* =====================================================================
   * Small UI building blocks
   * ===================================================================== */
  function btn(label, opts) {
    opts = opts || {};
    return h('button', {
      type: opts.type || 'button', 'class': 'btn' + (opts.cls ? ' ' + opts.cls : ''), onclick: opts.onClick, title: opts.title,
      disabled: opts.disabled, 'aria-label': opts.aria
    }, opts.icon ? icon(opts.icon) : null, label);
  }
  /* busy(button, promiseFn): disables the button and shows a spinner while running */
  function busy(button, fn) {
    if (button.disabled) return Promise.resolve();
    button.disabled = true;
    var sp = h('span', { 'class': 'spinner', 'aria-hidden': 'true' });
    if (button.tagName === 'BUTTON') button.insertBefore(sp, button.firstChild);
    var p;
    try { p = Promise.resolve(fn()); } catch (e) { p = Promise.reject(e); }
    return p.then(function (v) { done(); return v; }, function (e) { done(); throw e; });
    function done() { button.disabled = false; if (sp.parentNode) sp.parentNode.removeChild(sp); }
  }
  function stateBox(kind, title, text, action) {
    var ic = kind === 'error' ? 'alert' : kind === 'success' ? 'check' : kind === 'empty' ? 'inbox' : 'info';
    return h('div', { 'class': 'state ' + kind, role: kind === 'error' ? 'alert' : null },
      h('div', { 'class': 'state-icon' }, icon(ic)), h('h3', null, title), text ? h('p', null, text) : null, action || null);
  }
  function errorState(e, retry) {
    return stateBox('error', '加载失败', errMsg(e), retry ? btn('重试', { icon: 'refresh', onClick: retry }) : null);
  }
  function loadingRows(n, cols) {
    var box = h('div', { 'class': 'skeleton-rows', 'aria-busy': 'true', 'aria-label': '加载中' });
    for (var i = 0; i < (n || 6); i++) {
      var row = h('div', { 'class': 'skel-row' });
      for (var j = 0; j < (cols || 4); j++) row.appendChild(h('div', { 'class': 'skel', style: { flex: j === 1 ? '3' : '1' } }));
      box.appendChild(row);
    }
    return box;
  }
  function loadingInline(text) { return h('div', { 'class': 'loading-inline' }, h('span', { 'class': 'spinner' }), text || '加载中…'); }
  function callout(kind, title, text, ic) {
    return h('div', { 'class': 'callout ' + (kind || ''), role: kind === 'danger' ? 'alert' : null },
      icon(ic || (kind === 'danger' || kind === 'warn' ? 'alert' : kind === 'ok' ? 'check' : 'info')),
      h('div', { 'class': 'grow' }, title ? h('b', { 'class': 'callout-title' }, title) : null, text || null));
  }
  function pageHead(title, desc, actions, extra) {
    return h('div', { 'class': 'page-head' },
      h('div', { 'class': 'titles' }, h('h1', null, title, extra || null), desc ? h('p', { 'class': 'desc' }, desc) : null),
      actions && actions.length ? h('div', { 'class': 'actions' }, actions) : null);
  }
  function avatar(id, name, cls) {
    var letter = (str(name).trim()[0] || '?').toUpperCase();
    var box = h('span', { 'class': 'avatar' + (cls ? ' ' + cls : ''), 'aria-hidden': 'true' }, letter);
    if (id) {
      var img = h('img', { src: '/avatar/' + id + '.png', alt: '', loading: 'lazy' });
      img.addEventListener('load', function () { clear(box); box.appendChild(img); });
    }
    return box;
  }

  /* form helpers */
  function field(label, input, opts) {
    opts = opts || {};
    if (!input.id) input.id = uid('f');
    var help = opts.help !== undefined && opts.help !== null ? h('div', { 'class': 'help', id: input.id + '-help' }, opts.help) : null;
    var err = h('div', { 'class': 'err', id: input.id + '-err', hidden: true });
    if (help) input.setAttribute('aria-describedby', help.id + ' ' + err.id);
    else input.setAttribute('aria-describedby', err.id);
    var el = h('div', { 'class': 'field' + (opts.span ? ' span-2' : '') },
      h('label', { 'for': input.id }, label, opts.required ? h('span', { 'class': 'req', 'aria-hidden': 'true' }, '*') : null),
      opts.wrap ? opts.wrap : input, help, err);
    el._input = input;
    el._err = err;
    var clearErr = function () { if (!err.hidden) setFieldError(el, ''); };
    input.addEventListener('input', clearErr);
    input.addEventListener('change', clearErr);
    return el;
  }
  function setFieldError(fieldEl, msg) {
    if (!fieldEl) return;
    fieldEl._err.textContent = msg || '';
    fieldEl._err.hidden = !msg;
    if (msg) fieldEl._input.setAttribute('aria-invalid', 'true'); else fieldEl._input.removeAttribute('aria-invalid');
  }
  function formErrorBox() {
    var el = h('div', { 'class': 'form-error', role: 'alert', hidden: true });
    return {
      el: el,
      show: function (msg) { replace(el, icon('alert'), h('div', null, msg)); el.hidden = false; },
      hide: function () { el.hidden = true; clear(el); }
    };
  }
  function input(attrs) { return h('input', Object.assign({ 'class': 'input', type: 'text' }, attrs || {})); }
  function select(options, value, attrs) {
    var el = h('select', Object.assign({ 'class': 'select' }, attrs || {}));
    options.forEach(function (o) {
      var v = Array.isArray(o) ? o[0] : o, t = Array.isArray(o) ? o[1] : o;
      el.appendChild(h('option', { value: String(v), selected: String(v) === String(value) }, t));
    });
    return el;
  }
  function textarea(attrs) { return h('textarea', Object.assign({ 'class': 'textarea', rows: 4 }, attrs || {})); }
  function switchEl(label, desc, checked, attrs) {
    var inp = h('input', Object.assign({ type: 'checkbox', role: 'switch', checked: !!checked }, attrs || {}));
    var lab = h('label', { 'class': 'switch' }, inp, h('span', { 'class': 'track', 'aria-hidden': 'true' }),
      h('span', { 'class': 'switch-text' }, h('b', null, label), desc ? h('span', null, desc) : null));
    lab._input = inp;
    return lab;
  }
  function checkbox(label, checked, attrs) {
    var inp = h('input', Object.assign({ type: 'checkbox', checked: !!checked }, attrs || {}));
    var lab = h('label', { 'class': 'check' }, inp, label);
    lab._input = inp;
    return lab;
  }
  function radioCards(name, options, value) {
    var box = h('div', { 'class': 'radio-cards', role: 'radiogroup' });
    options.forEach(function (o) {
      box.appendChild(h('label', { 'class': 'radio-card' },
        h('input', { type: 'radio', name: name, value: o[0], checked: o[0] === value }),
        h('div', null, h('b', null, o[1]), o[2] ? h('span', null, o[2]) : null)));
    });
    box.getValue = function () { var c = box.querySelector('input:checked'); return c ? c.value : ''; };
    box.setValue = function (v) { var c = box.querySelector('input[value="' + v + '"]'); if (c) c.checked = true; };
    return box;
  }
  function tabs(items, onSelect, current) {
    var bar = h('div', { 'class': 'tabs', role: 'tablist' });
    var buttons = items.map(function (it) {
      var b = h('button', { type: 'button', 'class': 'tab', role: 'tab', 'aria-selected': it.key === current ? 'true' : 'false', tabIndex: it.key === current ? 0 : -1 }, it.label,
        it.count !== undefined && it.count !== null ? h('span', { 'class': 'count-pill' }, String(it.count)) : null);
      b.addEventListener('click', function () { selectTab(it.key, true); });
      b.addEventListener('keydown', function (e) {
        var i = items.indexOf(it);
        if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
          e.preventDefault();
          var n = items[(i + (e.key === 'ArrowRight' ? 1 : items.length - 1)) % items.length];
          selectTab(n.key, true);
          buttons[items.indexOf(n)].focus();
        }
      });
      bar.appendChild(b);
      return b;
    });
    function selectTab(key, fire) {
      items.forEach(function (it, i) {
        buttons[i].setAttribute('aria-selected', it.key === key ? 'true' : 'false');
        buttons[i].tabIndex = it.key === key ? 0 : -1;
      });
      if (fire) onSelect(key);
    }
    bar.select = selectTab;
    return bar;
  }

  /* =====================================================================
   * Theme
   * ===================================================================== */
  var THEME_KEY = 'nsk-admin-theme';
  var mql = window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null;
  function storedTheme() { try { var t = localStorage.getItem(THEME_KEY); return t === 'light' || t === 'dark' ? t : ''; } catch (e) { return ''; } }
  function effectiveTheme() { return storedTheme() || (mql && mql.matches ? 'dark' : 'light'); }
  var themeBtn;
  function applyTheme() {
    var t = storedTheme();
    if (t) document.documentElement.setAttribute('data-theme', t);
    else document.documentElement.removeAttribute('data-theme');
    if (themeBtn) {
      var dark = effectiveTheme() === 'dark';
      replace(themeBtn, icon(dark ? 'sun' : 'moon'));
      themeBtn.setAttribute('aria-label', dark ? '切换到浅色模式' : '切换到深色模式');
      themeBtn.title = dark ? '浅色模式' : '深色模式';
    }
    document.dispatchEvent(new CustomEvent('admin-theme'));
  }
  function toggleTheme() {
    try { localStorage.setItem(THEME_KEY, effectiveTheme() === 'dark' ? 'light' : 'dark'); } catch (e) { /* storage disabled */ }
    applyTheme();
  }
  if (mql) {
    var onScheme = function () { if (!storedTheme()) applyTheme(); };
    if (mql.addEventListener) mql.addEventListener('change', onScheme); else if (mql.addListener) mql.addListener(onScheme);
  }
  applyTheme();

  /* =====================================================================
   * Navigation model
   * ===================================================================== */
  var NAV = [
    { group: '', items: [{ key: 'dashboard', label: '概览', icon: 'dashboard' }] },
    { group: '内容', items: [
      { key: 'review', label: '审核队列', icon: 'review', badge: 'pending' },
      { key: 'reports', label: '举报处理', icon: 'flag', badge: 'reports' },
      { key: 'posts', label: '帖子', icon: 'posts' },
      { key: 'comments', label: '评论', icon: 'comments' }] },
    { group: '用户', items: [{ key: 'members', label: '用户管理', icon: 'users' }] },
    { group: '运营', items: [
      { key: 'categories', label: '版块', icon: 'folder' },
      { key: 'friend-links', label: '友情链接', icon: 'link' },
      { key: 'providers', label: '合作商家', icon: 'store' },
      { key: 'promotions', label: '广告', icon: 'megaphone' }] },
    { group: '风控', items: [
      { key: 'risk-config', label: '风控策略', icon: 'sliders' },
      { key: 'words', label: '敏感词', icon: 'words' },
      { key: 'ip-bans', label: 'IP 封禁', icon: 'ban' },
      { key: 'risk-events', label: '风控日志', icon: 'activity', badge: 'risk24h', neutral: true }] },
    { group: 'AI', items: [
      { key: 'ai', label: '模型配置', icon: 'sparkle' },
      { key: 'ai-logs', label: 'AI 日志', icon: 'terminal' }] },
    { group: '系统', items: [
      { key: 'settings', label: '站点设置', icon: 'gear' },
      { key: 'logs', label: '操作日志', icon: 'clipboard' },
      { href: '/ruling', label: '公开处罚记录', icon: 'scale' }] }
  ];
  var ROUTES = {};
  function route(key, def) { ROUTES[key] = def; }
  function navInfo(key) {
    for (var i = 0; i < NAV.length; i++) for (var j = 0; j < NAV[i].items.length; j++)
      if (NAV[i].items[j].key === key) return { group: NAV[i].group, item: NAV[i].items[j] };
    return null;
  }

  /* =====================================================================
   * Shell
   * ===================================================================== */
  var navLinks = {}, navBadges = {};
  var sidebar = h('aside', { 'class': 'sidebar', id: 'admin-sidebar', 'aria-label': '后台导航' });
  var scrim = h('div', { 'class': 'scrim', hidden: true, onclick: function () { setSidebar(false); } });
  var content = h('main', { 'class': 'content', id: 'admin-main', tabIndex: -1 });
  var crumbs = h('div', { 'class': 'crumbs' });
  var menuBtn = h('button', { type: 'button', 'class': 'icon-btn menu-btn', 'aria-label': '打开导航菜单', 'aria-controls': 'admin-sidebar', 'aria-expanded': 'false', onclick: function () { setSidebar(!sidebar.classList.contains('open')); } }, icon('menu'));
  themeBtn = h('button', { type: 'button', 'class': 'icon-btn', onclick: toggleTheme });

  function setSidebar(open) {
    sidebar.classList.toggle('open', open);
    scrim.hidden = !open;
    menuBtn.setAttribute('aria-expanded', open ? 'true' : 'false');
    if (open) { var a = sidebar.querySelector('a[aria-current="page"]') || sidebar.querySelector('a'); if (a) a.focus(); }
  }

  function buildShell() {
    var nav = h('nav', { 'class': 'nav' });
    NAV.forEach(function (g) {
      var gid = uid('navg');
      var ul = h('div', { 'class': 'nav-group', role: g.group ? 'group' : null, 'aria-labelledby': g.group ? gid : null });
      if (g.group) ul.appendChild(h('div', { 'class': 'nav-group-title', id: gid }, g.group));
      g.items.forEach(function (it) {
        var a;
        if (it.href) {
          a = h('a', { href: it.href, target: '_blank', rel: 'noopener' }, icon(it.icon), h('span', { 'class': 'label' }, it.label), icon('external', 'ext'), h('span', { 'class': 'sr-only' }, '（新窗口打开）'));
        } else {
          a = h('a', { href: '#/' + it.key }, icon(it.icon), h('span', { 'class': 'label' }, it.label));
          if (it.badge) {
            var b = h('span', { 'class': 'nav-badge' + (it.neutral ? ' neutral' : ''), hidden: true });
            navBadges[it.badge] = b;
            a.appendChild(b);
          }
          navLinks[it.key] = a;
        }
        a.addEventListener('click', function () { if (window.innerWidth <= 960) setSidebar(false); });
        ul.appendChild(a);
      });
      nav.appendChild(ul);
    });
    add(sidebar,
      h('div', { 'class': 'brand' },
        h('span', { 'class': 'brand-mark', 'aria-hidden': 'true' }, icon('shield')),
        h('div', { 'class': 'brand-text' }, h('div', { 'class': 'brand-name' }, ME.site), h('div', { 'class': 'brand-sub' }, '管理后台'))),
      nav);
    var topbar = h('header', { 'class': 'topbar' },
      menuBtn, crumbs, h('div', { 'class': 'spacer' }),
      h('a', { 'class': 'btn btn-ghost btn-sm', href: '/', title: '返回前台' }, icon('home'), h('span', { 'class': 'front-text' }, '返回前台')),
      themeBtn,
      h('div', { 'class': 'user-chip', title: '当前管理员：' + ME.name }, avatar(ME.uid, ME.name), h('span', { 'class': 'name' }, ME.name),
        h('span', { 'class': 'sr-only' }, '当前管理员 ' + ME.name)));
    clear(root);
    add(root,
      h('a', { 'class': 'skip-link', href: '#admin-main', onclick: function (e) { e.preventDefault(); content.focus(); } }, '跳到主要内容'),
      h('div', { 'class': 'layout' }, sidebar, scrim, h('div', { 'class': 'main' }, topbar, content)));
    document.body.appendChild(toastBox);
    applyTheme();
  }

  /* =====================================================================
   * Badges (pending review count, 24h risk events)
   * ===================================================================== */
  var badgeState = { pending: 0, risk24h: 0, reports: 0 };
  function refreshBadges() {
    return GET('/badges').then(function (res) {
      var d = res.data || {};
      badgeState.pending = d.pending || 0;
      badgeState.risk24h = d.risk24h || 0;
      badgeState.reports = d.reports || 0;
      ['pending', 'risk24h', 'reports'].forEach(function (k) {
        var b = navBadges[k];
        if (!b) return;
        var n = badgeState[k];
        b.hidden = !n;
        b.textContent = n > 99 ? '99+' : String(n);
        b.setAttribute('aria-label', ({ pending: '待审核 ', reports: '待处理举报 ', risk24h: '24 小时风控事件 ' })[k] + n);
      });
      document.dispatchEvent(new CustomEvent('admin-badges', { detail: badgeState }));
    }).catch(function () { /* badges are best-effort */ });
  }
  setInterval(function () { if (!document.hidden) refreshBadges(); }, 60000);

  /* =====================================================================
   * Router: #/page[/id][?query]
   * ===================================================================== */
  var current = null, navByApp = false;
  function parseHash() {
    var raw = location.hash.replace(/^#\/?/, '');
    var qi = raw.indexOf('?');
    var path = qi >= 0 ? raw.slice(0, qi) : raw;
    var query = {};
    new URLSearchParams(qi >= 0 ? raw.slice(qi + 1) : '').forEach(function (v, k) { query[k] = v; });
    var parts = path.split('/').filter(Boolean);
    var id = '';
    try { id = parts[1] ? decodeURIComponent(parts[1]) : ''; } catch (e) { id = ''; }
    return { page: parts[0] || 'dashboard', id: id, query: query };
  }
  function buildHash(page, id, query) {
    var q = qs(query);
    return '#/' + page + (id ? '/' + encodeURIComponent(id) : '') + q;
  }
  function go(page, id, query, replaceState) {
    var hash = buildHash(page, id, query);
    if (hash === location.hash) { onRoute(); return; }
    navByApp = true;
    if (replaceState) { history.replaceState(null, '', hash); onRoute(); }
    else location.hash = hash;
  }
  function onRoute() {
    var r = parseHash();
    r.byApp = navByApp;
    navByApp = false;
    if (!ROUTES[r.page]) {
      history.replaceState(null, '', '#/dashboard');
      r = { page: 'dashboard', id: '', query: {}, byApp: true };
    }
    if (current && current.page === r.page && current.inst && current.inst.update) {
      current.inst.update(r);
      return;
    }
    Drawer.close(true);
    if (current && current.inst && current.inst.destroy) current.inst.destroy();
    clear(content);
    var def = ROUTES[r.page];
    var info = navInfo(def.nav || r.page);
    Object.keys(navLinks).forEach(function (k) {
      if (k === (def.nav || r.page)) navLinks[k].setAttribute('aria-current', 'page');
      else navLinks[k].removeAttribute('aria-current');
    });
    replace(crumbs,
      info && info.group ? [h('span', { 'class': 'group' }, info.group), h('span', { 'class': 'sep', 'aria-hidden': 'true' }, '/')] : null,
      h('b', null, def.title));
    document.title = def.title + ' · ' + ME.site + ' 管理后台';
    window.scrollTo(0, 0);
    current = { page: r.page, inst: null };
    try {
      current.inst = def.render(content, r) || {};
    } catch (e) {
      add(content, errorState(e, function () { location.reload(); }));
      if (window.console) console.error(e);
    }
    if (r.byApp || document.activeElement === document.body) content.focus({ preventScroll: true });
  }
  window.addEventListener('hashchange', onRoute);

  /* open a member / post detail from anywhere: on the owning list page it is
   * routed (#/members/12), elsewhere it opens over the current page */
  function openMember(id) {
    if (current && current.page === 'members' && current.inst && current.inst.openDetail) current.inst.openDetail(String(id));
    else memberDrawer(id, {});
  }
  function openPost(id) {
    if (current && current.page === 'posts' && current.inst && current.inst.openDetail) current.inst.openDetail(String(id));
    else postDrawer(id, {});
  }
  function memberLink(id, name, extra) {
    if (!id) return h('span', { 'class': 'faint' }, name || '—');
    return h('button', { type: 'button', 'class': 'link-btn', title: '查看用户 #' + id, onclick: function (e) { e.stopPropagation(); openMember(id); } }, name || ('#' + id), extra || null);
  }

  /* shared caches */
  var catPromise = null;
  function getCategories(force) {
    if (force || !catPromise) {
      catPromise = GET('/categories').then(function (r) { return r.data || []; });
      catPromise.catch(function () { catPromise = null; });
    }
    return catPromise;
  }
  function catOptions(list, allLabel) {
    var opts = allLabel ? [['', allLabel]] : [];
    list.forEach(function (c) { opts.push([c.key, c.cn_text + '（' + c.key + '）']); });
    return opts;
  }

  /* =====================================================================
   * Pagination
   * ===================================================================== */
  function pager(total, page, size, onPage, onSize, sizes) {
    var pages = Math.max(1, Math.ceil(total / size));
    var nav = h('nav', { 'class': 'pager', 'aria-label': '分页' });
    function pg(label, p, opts) {
      opts = opts || {};
      return h('button', { type: 'button', 'class': 'pg', disabled: opts.disabled, 'aria-label': opts.aria || ('第 ' + p + ' 页'), 'aria-current': opts.current ? 'page' : null, onclick: function () { onPage(p); } }, label);
    }
    nav.appendChild(pg(icon('chevL'), page - 1, { disabled: page <= 1, aria: '上一页' }));
    var list = [];
    if (pages <= 7) { for (var i = 1; i <= pages; i++) list.push(i); }
    else {
      list.push(1);
      var a = Math.max(2, page - 1), b = Math.min(pages - 1, page + 1);
      if (page <= 3) { a = 2; b = 4; }
      if (page >= pages - 2) { a = pages - 3; b = pages - 1; }
      if (a > 2) list.push('…');
      for (var j = a; j <= b; j++) list.push(j);
      if (b < pages - 1) list.push('…');
      list.push(pages);
    }
    list.forEach(function (p) {
      if (p === '…') nav.appendChild(h('span', { 'class': 'gap', 'aria-hidden': 'true' }, '…'));
      else nav.appendChild(pg(String(p), p, { current: p === page }));
    });
    nav.appendChild(pg(icon('chevR'), page + 1, { disabled: page >= pages, aria: '下一页' }));
    var sizeSel = null;
    if (onSize) {
      sizeSel = select((sizes || [20, 50, 100]).map(function (n) { return [n, n + ' 条/页']; }), size, { 'class': 'select size-select', 'aria-label': '每页条数' });
      sizeSel.addEventListener('change', function () { onSize(parseInt(sizeSel.value, 10)); });
    }
    return h('div', { 'class': 'table-foot' },
      h('span', null, '共 ', h('b', { 'class': 'num' }, num(total)), ' 条', pages > 1 ? '，第 ' + page + ' / ' + pages + ' 页' : ''),
      sizeSel, nav);
  }

  /* =====================================================================
   * ListPage — header, filter bar, table with selection + bulk bar,
   * pagination, loading/empty/error states, routed detail drawer.
   * ===================================================================== */
  function ListPage(el, route0, o) {
    var ctx = { query: {}, res: null, list: [], selected: [], el: el, opts: o };
    var detailDepth = 0, reqSeq = 0, currentId = '';
    var defaults = o.defaults || {};
    var sizes = o.sizes || [20, 50, 100];
    var defSize = o.defaultSize || sizes[0];

    function Q(k) { var v = ctx.query[k]; return v !== undefined && v !== '' ? v : (defaults[k] !== undefined ? defaults[k] : ''); }
    ctx.Q = Q;
    function cleaned(q) {
      var out = {};
      Object.keys(q).forEach(function (k) {
        var v = q[k];
        if (v === undefined || v === null || v === '') return;
        if (defaults[k] !== undefined && String(defaults[k]) === String(v)) return;
        if (k === 'page' && String(v) === '1') return;
        if (k === 'size' && String(v) === String(defSize)) return;
        out[k] = String(v);
      });
      return out;
    }
    function setQuery(patch, keepPage) {
      var q = Object.assign({}, ctx.query, patch);
      if (!keepPage) delete q.page;
      go(o.page, '', cleaned(q));
    }
    ctx.setQuery = setQuery;

    /* header */
    var headActions = o.headActions ? o.headActions(ctx) : [];
    var countPill = h('span', { 'class': 'count-pill', hidden: true });
    if (!o.noHead) el.appendChild(pageHead(o.title, o.desc, headActions, countPill));

    /* filters */
    var form = null, fields = {};
    if (o.filters && o.filters.length) {
      form = h('form', { 'class': 'filters', role: 'search', 'aria-label': o.title + '筛选' });
      o.filters.forEach(function (f) {
        var ctl, id = uid('flt');
        if (f.type === 'select') {
          ctl = select(typeof f.options === 'function' ? [['', '加载中…']] : f.options, '', { id: id, name: f.key });
          if (typeof f.options === 'function') f.options().then(function (opts) {
            var v = ctl.value;
            clear(ctl);
            opts.forEach(function (op) { ctl.appendChild(h('option', { value: String(op[0]) }, op[1])); });
            ctl.value = Q(f.key) || v || '';
          });
          ctl.addEventListener('change', function () { submit(); });
          form.appendChild(h('div', { 'class': 'f' }, h('label', { 'for': id }, f.label), ctl));
        } else if (f.type === 'check') {
          ctl = h('input', { type: 'checkbox', id: id });
          ctl.addEventListener('change', function () { submit(); });
          form.appendChild(h('div', { 'class': 'f check-f' }, h('label', { 'class': 'check', 'for': id }, ctl, f.label)));
        } else {
          ctl = input({ id: id, name: f.key, placeholder: f.placeholder || '', type: f.type === 'search' ? 'search' : 'text', autocomplete: 'off', inputmode: f.inputmode || null });
          var wrap = f.type === 'search' ? h('div', { 'class': 'search-input' }, icon('search'), ctl) : ctl;
          form.appendChild(h('div', { 'class': 'f' + (f.wide ? ' wide' : '') }, h('label', { 'for': id }, f.label), wrap));
        }
        fields[f.key] = { def: f, ctl: ctl };
      });
      var resetBtn = btn('重置', { cls: 'btn-ghost', onClick: function () { go(o.page, '', {}); } });
      form.appendChild(h('div', { 'class': 'f-actions' }, btn('查询', { type: 'submit', cls: 'btn-primary', icon: 'search' }), resetBtn));
      form.addEventListener('submit', function (e) { e.preventDefault(); submit(); });
      el.appendChild(form);
    }
    function submit() {
      var patch = {};
      Object.keys(fields).forEach(function (k) {
        var f = fields[k];
        if (f.def.type === 'check') patch[k] = f.ctl.checked ? f.def.on : (f.def.off || '');
        else patch[k] = f.ctl.value.trim();
      });
      setQuery(patch);
    }
    function syncForm() {
      Object.keys(fields).forEach(function (k) {
        var f = fields[k];
        if (f.def.type === 'check') f.ctl.checked = Q(k) === f.def.on;
        else f.ctl.value = Q(k);
      });
    }

    var beforeBox = h('div');
    var bodyBox = h('div');
    var footBox = h('div');
    var card = h('div', { 'class': 'card table-card' }, bodyBox, footBox);
    var bulkCount = h('span', { 'class': 'count' });
    var bulkBar = h('div', { 'class': 'bulk-bar', role: 'region', 'aria-label': '批量操作', hidden: true });
    if (o.bulk) {
      add(bulkBar, bulkCount, o.bulk(ctx), h('span', { 'class': 'spacer' }),
        btn('取消选择', { cls: 'btn-sm', onClick: function () { setSelected([]); } }));
    }
    add(el, beforeBox, card, bulkBar);

    /* selection */
    var headCheck = null, rowChecks = [];
    function setSelected(ids) {
      ctx.selected = ids.slice();
      rowChecks.forEach(function (rc) {
        var on = ctx.selected.indexOf(rc.id) >= 0;
        rc.input.checked = on;
        if (rc.row) rc.row.classList.toggle('selected', on);
      });
      if (headCheck) {
        headCheck.checked = rowChecks.length > 0 && ctx.selected.length === rowChecks.length;
        headCheck.indeterminate = ctx.selected.length > 0 && ctx.selected.length < rowChecks.length;
      }
      bulkBar.hidden = !ctx.selected.length;
      bulkCount.textContent = '已选 ' + ctx.selected.length + ' 项';
      if (o.onSelection) o.onSelection(ctx);
    }
    ctx.setSelected = setSelected;
    ctx.registerCheck = function (id, inputEl, rowEl) {
      rowChecks.push({ id: id, input: inputEl, row: rowEl });
      inputEl.addEventListener('change', function () {
        var sel = ctx.selected.filter(function (x) { return x !== id; });
        if (inputEl.checked) sel.push(id);
        setSelected(sel);
      });
    };
    ctx.makeHeadCheck = function (label) {
      headCheck = h('input', { type: 'checkbox', 'aria-label': label || '全选本页' });
      headCheck.addEventListener('change', function () {
        setSelected(headCheck.checked ? rowChecks.map(function (r) { return r.id; }) : []);
      });
      return headCheck;
    };

    /* default table renderer */
    function renderTable(list) {
      rowChecks = []; headCheck = null;
      var cols = o.columns;
      var thead = h('tr', null,
        o.selectable ? h('th', { 'class': 'col-check', scope: 'col' }, ctx.makeHeadCheck()) : null,
        cols.map(function (c) { return h('th', { scope: 'col', 'class': c.cls || null }, c.label); }));
      var tbody = h('tbody');
      list.forEach(function (row) {
        var key = o.rowKey ? o.rowKey(row) : row.id;
        var tr = h('tr', { 'class': o.rowClass ? o.rowClass(row) || null : null });
        if (o.selectable) {
          var cb = h('input', { type: 'checkbox', 'aria-label': '选择 #' + key });
          ctx.registerCheck(key, cb, tr);
          tr.appendChild(h('td', { 'class': 'col-check' }, cb));
        }
        cols.forEach(function (c) { tr.appendChild(h('td', { 'class': c.cls || null }, c.render ? c.render(row, ctx) : str(row[c.key]))); });
        tbody.appendChild(tr);
      });
      return h('div', { 'class': 'table-wrap' }, h('table', { 'class': 'data' }, h('thead', null, thead), tbody));
    }

    function load() {
      var seq = ++reqSeq;
      var page = parseInt(Q('page'), 10) || 1;
      var size = parseInt(Q('size'), 10) || defSize;
      if (ctx.res) bodyBox.classList.add('refreshing');
      else replace(bodyBox, loadingRows(6, 5));
      var params = o.params ? o.params(ctx) : {};
      if (o.paged !== false) { params.page = page; params.size = size; }
      return GET(o.endpoint, params).then(function (res) {
        if (seq !== reqSeq || !el.isConnected) return;
        bodyBox.classList.remove('refreshing');
        ctx.res = res;
        ctx.list = res.data || [];
        var total = res.total !== undefined ? res.total : ctx.list.length;
        countPill.hidden = false;
        countPill.textContent = num(total);
        if (o.paged !== false && total > 0 && !ctx.list.length && page > 1) {
          setQuery({ page: Math.max(1, Math.ceil(total / size)) }, true);
          return;
        }
        replace(beforeBox, o.before ? o.before(res, ctx) : null);
        if (!ctx.list.length) {
          rowChecks = []; headCheck = null;
          replace(bodyBox, o.empty ? o.empty(ctx) : stateBox('empty', hasFilters() ? '没有符合条件的记录' : (o.emptyTitle || '暂无记录'), hasFilters() ? '试试调整或重置筛选条件。' : (o.emptyText || '')));
        } else {
          replace(bodyBox, o.renderBody ? o.renderBody(ctx.list, ctx) : renderTable(ctx.list));
        }
        if (o.paged !== false && total > 0) {
          replace(footBox, pager(total, page, size, function (p) { setQuery({ page: p }, true); window.scrollTo({ top: 0, behavior: 'smooth' }); },
            function (n) { setQuery({ size: n }); }, sizes));
        } else clear(footBox);
        setSelected([]);
        if (o.afterLoad) o.afterLoad(res, ctx);
      }, function (e) {
        if (seq !== reqSeq || !el.isConnected) return;
        bodyBox.classList.remove('refreshing');
        ctx.res = null;
        replace(bodyBox, errorState(e, load));
        clear(footBox);
      });
    }
    ctx.reload = load;
    function hasFilters() {
      return Object.keys(fields).some(function (k) { return ctx.query[k] !== undefined && ctx.query[k] !== '' && String(ctx.query[k]) !== String(defaults[k] || ''); });
    }

    /* bulk helper */
    ctx.runBulk = function (button, endpoint, action, label, opts) {
      opts = opts || {};
      var ids = ctx.selected.slice();
      if (!ids.length) return;
      var pre = opts.confirm ? confirmBox({ title: label + '？', message: opts.confirm.replace('{n}', ids.length), danger: opts.danger, okText: label }) : Promise.resolve(true);
      return pre.then(function (ok) {
        if (!ok) return;
        var body = Object.assign({ ids: ids.map(Number), action: action }, opts.extra || {});
        return busy(button, function () {
          return POST(endpoint, body).then(function (res) {
            var n = res.affected !== undefined ? res.affected : ids.length;
            toast(label + '：已处理 ' + n + ' 项' + (n < ids.length ? '（其余项状态不适用）' : ''), n ? 'ok' : 'info');
            load();
            refreshBadges();
          });
        }).catch(function (e) { toast(errMsg(e), 'error'); });
      });
    };

    /* detail routing */
    ctx.openDetail = function (id) {
      id = String(id);
      if (id === currentId && Drawer.isOpen()) return;
      if (id === currentId) { showDetail(id); return; }
      detailDepth++;
      go(o.page, id, cleaned(ctx.query));
    };
    function closeDetail() {
      currentId = '';
      if (detailDepth > 0) { var n = detailDepth; detailDepth = 0; history.go(-n); }
      else go(o.page, '', cleaned(ctx.query), true);
    }
    function showDetail(id) {
      currentId = id;
      if (o.onDetail) o.onDetail(id, { onClose: closeDetail, onChanged: function () { load(); } });
    }

    function apply(r, first) {
      if (!r.byApp) detailDepth = 0;
      var oldKey = JSON.stringify(cleaned(ctx.query)), newKey = JSON.stringify(cleaned(r.query));
      ctx.query = Object.assign({}, r.query);
      if (first || oldKey !== newKey) { syncForm(); load(); }
      if (r.id && o.onDetail) { if (r.id !== currentId || !Drawer.isOpen()) showDetail(r.id); }
      else if (!r.id && currentId) { currentId = ''; Drawer.close(true); }
    }
    apply(route0, true);
    return { update: function (r) { apply(r, false); }, openDetail: ctx.openDetail, ctx: ctx };
  }

  /* shared bulk-bar builders */
  function bulkButtons(ctx, endpoint, defs) {
    return defs.map(function (d) {
      var b = h('button', { type: 'button', 'class': 'btn btn-sm' + (d.danger ? ' danger' : '') }, d.icon ? icon(d.icon) : null, d.label);
      b.addEventListener('click', function () {
        if (d.run) d.run(b);
        else ctx.runBulk(b, endpoint, d.action, d.label, { confirm: d.confirm, danger: d.danger });
      });
      return b;
    });
  }
  function bulkMore(ctx, endpoint, defs, label) {
    var sel = h('select', { 'class': 'select', 'aria-label': label || '更多批量操作' },
      h('option', { value: '' }, label || '更多操作…'),
      defs.map(function (d) { return h('option', { value: d.action }, d.label); }));
    sel.addEventListener('change', function () {
      var d = defs.filter(function (x) { return x.action === sel.value; })[0];
      sel.value = '';
      if (!d) return;
      if (d.run) d.run(sel);
      else ctx.runBulk(sel, endpoint, d.action, d.label, { confirm: d.confirm, danger: d.danger });
    });
    return sel;
  }

  /* =====================================================================
   * Charts — hand-written inline SVG.
   * Colors come from CSS custom properties (validated palette), so theme
   * switches recolor without re-rendering. Single y-axis per chart; trend
   * series with different scales are drawn as small multiples.
   * ===================================================================== */
  function niceTicks(max, count) {
    count = count || 2;
    if (!(max > 0)) return [0, 1];
    var raw = max / count, p = Math.pow(10, Math.floor(Math.log(raw) / Math.LN10)), f = raw / p;
    var step = (f <= 1 ? 1 : f <= 2 ? 2 : (f <= 2.5 && p >= 10) ? 2.5 : f <= 5 ? 5 : 10) * p;
    step = Math.max(1, Math.round(step));
    var ticks = [0];
    while (ticks[ticks.length - 1] < max) ticks.push(ticks[ticks.length - 1] + step);
    return ticks;
  }
  function tickLabel(v) { return v >= 10000 ? compact(v) : num(v); }
  var WEEK = ['日', '一', '二', '三', '四', '五', '六'];
  function dayLabel(day, withWeek) {
    var p = String(day).split('-');
    var s2 = p.length === 3 ? p[1] + '-' + p[2] : String(day);
    if (withWeek && p.length === 3) {
      var d = new Date(+p[0], +p[1] - 1, +p[2]);
      s2 += '（周' + WEEK[d.getDay()] + '）';
    }
    return s2;
  }
  function observeWidth(elm, fn) {
    var last = 0;
    var run = function () { var w = Math.floor(elm.clientWidth); if (w > 0 && w !== last) { last = w; fn(w); } };
    if (window.ResizeObserver) { var ro = new ResizeObserver(run); ro.observe(elm); }
    else window.addEventListener('resize', run);
    requestAnimationFrame(run);
  }

  /* crosshair group: hovering one small multiple marks the same day on all */
  function chartGroup() {
    var charts = [];
    return {
      add: function (c) { charts.push(c); },
      set: function (i, from) { charts.forEach(function (c) { c.show(i, c === from); }); },
      clear: function () { charts.forEach(function (c) { c.hide(); }); }
    };
  }

  /* lineChart: one series, 2px line, 10% area wash, end dot + end label,
   * crosshair + tooltip listing every series at that day, keyboard support */
  function lineChart(opts) {
    var wrap = h('div', { 'class': 'mchart' });
    var total = opts.values.reduce(function (a, b) { return a + b; }, 0);
    wrap.appendChild(h('div', { 'class': 'mchart-title' },
      h('span', { 'class': 'key', style: { background: opts.color } }), opts.label,
      h('span', { 'class': 'total' }, num(total), h('span', null, opts.totalSuffix || ' 合计'))));
    var holder = h('div');
    var tip = h('div', { 'class': 'chart-tip', hidden: true, 'aria-hidden': 'true' });
    add(wrap, holder, tip);
    var H = opts.height || 128, M = { l: 34, r: 34, t: 10, b: 22 };
    var g = { svg: null, x: null, y: null, cross: null, dot: null, w: 0, idx: -1 };
    var vals = opts.values, n = vals.length;
    var api = {
      show: function (i, withTip) {
        if (!g.svg || i < 0 || i >= n) return;
        g.idx = i;
        var x = g.x(i), y = g.y(vals[i]);
        g.cross.setAttribute('x1', x); g.cross.setAttribute('x2', x);
        g.cross.setAttribute('visibility', 'visible');
        g.dot.setAttribute('cx', x); g.dot.setAttribute('cy', y);
        g.dot.setAttribute('visibility', 'visible');
        if (withTip) {
          clear(tip);
          tip.appendChild(h('div', { 'class': 'tip-head' }, dayLabel(opts.days[i], true)));
          opts.tipRows(i).forEach(function (r) {
            tip.appendChild(h('div', { 'class': 'tip-row' }, h('span', { 'class': 'lk', style: { background: r.color } }), h('b', null, num(r.value)), h('span', null, r.label)));
          });
          tip.hidden = false;
          var tw = tip.offsetWidth, left = x + 14;
          if (left + tw > g.w) left = x - tw - 14;
          tip.style.left = Math.max(0, left) + 'px';
          tip.style.top = (M.t + 18) + 'px';
        } else tip.hidden = true;
      },
      hide: function () {
        g.idx = -1;
        tip.hidden = true;
        if (g.cross) { g.cross.setAttribute('visibility', 'hidden'); g.dot.setAttribute('visibility', 'hidden'); }
      }
    };
    function draw(w) {
      g.w = w;
      var pw = Math.max(40, w - M.l - M.r), ph = H - M.t - M.b;
      var max = Math.max.apply(null, vals.concat([0]));
      var ticks = niceTicks(max, 2), top = ticks[ticks.length - 1];
      g.x = function (i) { return M.l + (n <= 1 ? pw / 2 : i * pw / (n - 1)); };
      g.y = function (v) { return M.t + ph - (v / top) * ph; };
      var last = n - 1, peak = vals.indexOf(max);
      var svg = s('svg', { width: w, height: H, viewBox: '0 0 ' + w + ' ' + H, role: 'img', tabindex: '0',
        'aria-label': opts.label + '，近 ' + n + ' 天合计 ' + total + '，最近一天 ' + vals[last] + '，峰值 ' + max + '（' + dayLabel(opts.days[peak]) + '）。使用左右方向键逐日查看。' });
      ticks.forEach(function (t) {
        var y = Math.round(g.y(t)) + 0.5;
        svg.appendChild(s('line', { 'class': t === 0 ? 'chart-axis' : 'chart-grid', x1: M.l, x2: M.l + pw, y1: y, y2: y }));
        svg.appendChild(s('text', { 'class': 'chart-text', x: M.l - 6, y: y + 3.5, 'text-anchor': 'end', text: tickLabel(t) }));
      });
      [0, Math.floor(last / 2), last].forEach(function (i, k) {
        svg.appendChild(s('text', { 'class': 'chart-text', x: g.x(i), y: H - 6, 'text-anchor': k === 0 ? 'start' : k === 2 ? 'end' : 'middle', text: dayLabel(opts.days[i]) }));
      });
      var line = '', area = '';
      vals.forEach(function (v, i) { line += (i ? 'L' : 'M') + g.x(i).toFixed(1) + ' ' + g.y(v).toFixed(1); });
      area = line + 'L' + g.x(last).toFixed(1) + ' ' + g.y(0) + 'L' + g.x(0).toFixed(1) + ' ' + g.y(0) + 'Z';
      svg.appendChild(s('path', { d: area, style: 'fill:' + opts.color + ';fill-opacity:.1;stroke:none' }));
      svg.appendChild(s('path', { d: line, style: 'fill:none;stroke:' + opts.color + ';stroke-width:2;stroke-linejoin:round;stroke-linecap:round' }));
      g.cross = s('line', { 'class': 'chart-cross', y1: M.t, y2: M.t + ph, visibility: 'hidden' });
      svg.appendChild(g.cross);
      svg.appendChild(s('circle', { cx: g.x(last), cy: g.y(vals[last]), r: 4, style: 'fill:' + opts.color + ';stroke:var(--chart-surface);stroke-width:2' }));
      svg.appendChild(s('text', { 'class': 'chart-text strong', x: g.x(last) + 7, y: g.y(vals[last]) + 4, text: num(vals[last]) }));
      g.dot = s('circle', { r: 4.5, visibility: 'hidden', style: 'fill:' + opts.color + ';stroke:var(--chart-surface);stroke-width:2' });
      svg.appendChild(g.dot);
      var hit = s('rect', { x: M.l - 6, y: 0, width: pw + 12, height: H, fill: 'transparent' });
      function idxAt(evt) {
        var r = svg.getBoundingClientRect();
        var px = (evt.clientX - r.left) * (w / r.width);
        return Math.max(0, Math.min(last, Math.round((px - M.l) / pw * last)));
      }
      hit.addEventListener('pointermove', function (e) { opts.group.set(idxAt(e), api); });
      hit.addEventListener('pointerdown', function (e) { opts.group.set(idxAt(e), api); });
      hit.addEventListener('pointerleave', function () { opts.group.clear(); });
      svg.appendChild(hit);
      svg.addEventListener('keydown', function (e) {
        if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight' && e.key !== 'Home' && e.key !== 'End') return;
        e.preventDefault();
        var i = g.idx < 0 ? last : g.idx;
        i = e.key === 'Home' ? 0 : e.key === 'End' ? last : Math.max(0, Math.min(last, i + (e.key === 'ArrowRight' ? 1 : -1)));
        opts.group.set(i, api);
      });
      svg.addEventListener('focus', function () { opts.group.set(g.idx < 0 ? last : g.idx, api); });
      svg.addEventListener('blur', function () { opts.group.clear(); });
      g.svg = svg;
      replace(holder, svg);
    }
    observeWidth(holder, draw);
    opts.group.add(api);
    return wrap;
  }

  /* sparkline: de-emphasis line, current value dot in accent; decorative */
  function sparkline(values) {
    var w = 74, hh = 28, n = values.length, max = Math.max.apply(null, values.concat([1]));
    var x = function (i) { return 2 + i * (w - 6) / Math.max(1, n - 1); };
    var y = function (v) { return hh - 3 - (v / max) * (hh - 6); };
    var d = values.map(function (v, i) { return (i ? 'L' : 'M') + x(i).toFixed(1) + ' ' + y(v).toFixed(1); }).join('');
    return s('svg', { 'class': 'spark', viewBox: '0 0 ' + w + ' ' + hh, 'aria-hidden': 'true', focusable: 'false' },
      s('path', { d: d, style: 'fill:none;stroke:var(--spark);stroke-width:1.5;stroke-linejoin:round;stroke-linecap:round' }),
      s('circle', { cx: x(n - 1), cy: y(values[n - 1]), r: 2.5, style: 'fill:var(--series-1);stroke:var(--chart-surface);stroke-width:1.5' }));
  }

  /* horizontal bar list: one series, ≤14px bars, 4px rounded data end,
   * value at the tip, per-bar hover/focus tooltip */
  function barList(items, opts) {
    opts = opts || {};
    var wrap = h('div', { 'class': 'mchart' });
    var holder = h('div');
    var tip = h('div', { 'class': 'chart-tip', hidden: true, 'aria-hidden': 'true' });
    add(wrap, holder, tip);
    var total = items.reduce(function (a, b) { return a + b.value; }, 0) || 1;
    var max = Math.max.apply(null, items.map(function (i) { return i.value; }).concat([1]));
    function draw(w) {
      var rowH = 28, barH = 14, labelW = Math.min(112, Math.max(64, w * 0.28)), valueW = 36;
      var pw = Math.max(20, w - labelW - valueW - 8), H = items.length * rowH + 4;
      var svg = s('svg', { width: w, height: H, viewBox: '0 0 ' + w + ' ' + H, role: 'list', 'aria-label': opts.label || '' });
      svg.appendChild(s('line', { 'class': 'chart-axis', x1: labelW + 0.5, x2: labelW + 0.5, y1: 0, y2: H }));
      items.forEach(function (it, i) {
        var y0 = i * rowH + 2, by = y0 + (rowH - barH) / 2, bw = it.value > 0 ? Math.max(3, it.value / max * pw) : 0;
        var share = Math.round(it.value / total * 1000) / 10;
        var gEl = s('g', { 'class': 'bar-hit', tabindex: '0', role: 'listitem', 'aria-label': it.label + '：' + it.value + (opts.unit || '') + '，占 ' + share + '%' });
        gEl.appendChild(s('rect', { 'class': 'bar-bg', x: 0, y: y0, width: w, height: rowH, rx: 4, fill: 'transparent' }));
        var lab = it.label.length > 8 ? it.label.slice(0, 7) + '…' : it.label;
        gEl.appendChild(s('text', { 'class': 'chart-text', x: labelW - 8, y: y0 + rowH / 2 + 4, 'text-anchor': 'end', text: lab, style: 'font-size:12px;fill:var(--text)' }));
        if (bw > 0) {
          var r = Math.min(4, bw / 2), x0 = labelW + 1;
          var d = 'M' + x0 + ' ' + by + 'h' + (bw - r) + 'a' + r + ' ' + r + ' 0 0 1 ' + r + ' ' + r + 'v' + (barH - 2 * r) + 'a' + r + ' ' + r + ' 0 0 1 ' + (-r) + ' ' + r + 'h' + (-(bw - r)) + 'z';
          gEl.appendChild(s('path', { 'class': 'bar-mark', d: d, style: 'fill:' + (opts.color || 'var(--series-1)') }));
        }
        gEl.appendChild(s('text', { 'class': 'chart-text strong', x: labelW + 1 + bw + 6, y: y0 + rowH / 2 + 4, text: num(it.value) }));
        var showTip = function () {
          replace(tip, h('div', { 'class': 'tip-head' }, it.label),
            h('div', { 'class': 'tip-row' }, h('span', { 'class': 'lk', style: { background: opts.color || 'var(--series-1)' } }), h('b', null, num(it.value)), h('span', null, (opts.unit || '') + ' · 占 ' + share + '%')));
          tip.hidden = false;
          var left = Math.min(labelW + bw + 40, w - tip.offsetWidth);
          tip.style.left = Math.max(0, left) + 'px';
          tip.style.top = Math.max(0, y0 - 8) + 'px';
        };
        gEl.addEventListener('pointerenter', showTip);
        gEl.addEventListener('focus', showTip);
        gEl.addEventListener('pointerleave', function () { tip.hidden = true; });
        gEl.addEventListener('blur', function () { tip.hidden = true; });
        if (it.onClick) {
          gEl.style.cursor = 'pointer';
          gEl.addEventListener('click', it.onClick);
          gEl.addEventListener('keydown', function (e) { if (e.key === 'Enter') it.onClick(); });
        }
        svg.appendChild(gEl);
      });
      replace(holder, svg);
    }
    observeWidth(holder, draw);
    return wrap;
  }

  /* =====================================================================
   * 概览 Dashboard
   * ===================================================================== */
  route('dashboard', {
    title: '概览',
    render: function (el) {
      var updated = h('span', { 'class': 'small faint' });
      var refreshBtn = btn('刷新', { icon: 'refresh', onClick: function () { busy(refreshBtn, load); } });
      el.appendChild(pageHead('概览', '社区运行状况一览：用户与内容增长、待处理事项、风控与 AI 运行情况。', [updated, refreshBtn]));
      var body = h('div');
      el.appendChild(body);
      var loaded = false;
      function load() {
        if (!loaded) replace(body, h('div', { 'class': 'card' }, loadingRows(8, 4)));
        else body.classList.add('refreshing');
        return GET('/dashboard').then(function (res) {
          if (!el.isConnected) return;
          loaded = true;
          body.classList.remove('refreshing');
          replace(body, renderDash(res.data || {}));
          replace(updated, '更新于 ', timeEl(new Date()));
        }, function (e) {
          body.classList.remove('refreshing');
          replace(body, errorState(e, load));
        });
      }
      load();
      refreshBadges();
      var timer = setInterval(function () { if (!document.hidden && !Drawer.isOpen()) load(); }, 120000);
      return { destroy: function () { clearInterval(timer); } };
    }
  });

  function renderDash(d) {
    var T = d.totals || {}, td = d.today || {}, trend = d.trend || [], sys = d.system || {};
    var series = function (k) { return trend.map(function (r) { return Number(r[k]) || 0; }); };
    var last14 = function (k) { return series(k).slice(-14); };
    function kpi(label, ic, value, delta, opts) {
      opts = opts || {};
      var tag = opts.href ? 'a' : 'div';
      return h(tag, { 'class': 'card kpi' + (opts.alert ? ' alert' : ''), href: opts.href || null },
        h('div', { 'class': 'k-label' }, icon(ic), label),
        h('div', { 'class': 'k-value' }, value),
        h('div', { 'class': 'k-delta' }, delta),
        opts.spark && trend.length ? opts.spark : null);
    }
    var up = function (n, suffix) { return [h('span', { 'class': n > 0 ? 'up' : '' }, (n > 0 ? '+' : '') + num(n)), suffix]; };
    var kpis = h('div', { 'class': 'kpis' },
      kpi('用户总数', 'users', compact(T.members), up(td.members, '今日新增'), { spark: sparkline(last14('members')) }),
      kpi('帖子', 'posts', compact(T.posts), up(td.posts, '今日新帖'), { spark: sparkline(last14('posts')) }),
      kpi('评论', 'comments', compact(T.comments), up(td.comments, '今日新评论'), { spark: sparkline(last14('comments')) }),
      kpi('待审核', 'review', num(T.pending), T.pending ? [h('span', { 'class': 'badge orange' }, icon('alert'), '需要处理'), '去审核'] : '队列已清空',
        { href: '#/review', alert: T.pending > 0 }),
      kpi('风控事件 · 24h', 'activity', num(T.risk24h), '查看风控日志', { href: '#/risk-events', spark: sparkline(last14('risk')) }),
      kpi('AI 调用 · 24h', 'sparkle', num(T.ai24h), T.aiErrors24h ? [h('span', { 'class': 'badge red' }, '失败 ' + num(T.aiErrors24h)), '查看日志'] : '无失败调用',
        { href: '#/ai-logs' }));

    var today = h('div', { 'class': 'card today-strip' },
      h('span', { 'class': 't-title' }, icon('clock'), '今日'),
      [['新用户', td.members], ['新帖', td.posts], ['新评论', td.comments], ['登录用户', td.signins], ['签到', td.attendance]].map(function (p) {
        return h('span', { 'class': 't-item' }, p[0], h('b', null, num(p[1])));
      }));

    /* trend: small multiples, synced crosshair, table view toggle */
    var SERIES = [
      { key: 'members', label: '新用户', color: 'var(--series-1)' },
      { key: 'posts', label: '新帖子', color: 'var(--series-2)' },
      { key: 'comments', label: '新评论', color: 'var(--series-3)' },
      { key: 'risk', label: '风控事件', color: 'var(--series-4)' }
    ];
    var days = trend.map(function (r) { return r.day; });
    var group = chartGroup();
    var tipRows = function (i) { return SERIES.map(function (sr) { return { label: sr.label, color: sr.color, value: Number(trend[i][sr.key]) || 0 }; }); };
    var multiples = h('div', { 'class': 'multiples' }, SERIES.map(function (sr) {
      return lineChart({ label: sr.label, color: sr.color, values: series(sr.key), days: days, group: group, tipRows: tipRows });
    }));
    var tableView = h('div', { 'class': 'data-table-view', hidden: true },
      h('table', { 'class': 'data' },
        h('caption', { 'class': 'sr-only' }, '近 30 天每日新增'),
        h('thead', null, h('tr', null, h('th', { scope: 'col' }, '日期'), SERIES.map(function (sr) { return h('th', { scope: 'col', 'class': 'num' }, sr.label); }))),
        h('tbody', null, trend.slice().reverse().map(function (r) {
          return h('tr', null, h('td', { 'class': 'num', style: { 'text-align': 'left' } }, r.day), SERIES.map(function (sr) { return h('td', { 'class': 'num' }, num(r[sr.key])); }));
        }))));
    var viewBtn = btn('数据表', { cls: 'btn-sm btn-ghost', icon: 'table' });
    viewBtn.setAttribute('aria-pressed', 'false');
    viewBtn.addEventListener('click', function () {
      var showTable = tableView.hidden;
      tableView.hidden = !showTable;
      multiples.hidden = showTable;
      viewBtn.setAttribute('aria-pressed', showTable ? 'true' : 'false');
      replace(viewBtn, icon(showTable ? 'chart' : 'table'), showTable ? '图表' : '数据表');
    });
    var trendCard = h('section', { 'class': 'card', 'aria-labelledby': 'trend-h' },
      h('div', { 'class': 'card-head' }, h('h2', { id: 'trend-h' }, '近 30 天趋势'), h('span', { 'class': 'sub' }, '每日新增，按北京时间统计；各图纵轴独立'),
        h('div', { 'class': 'tools' }, viewBtn)),
      h('div', { 'class': 'card-body' }, multiples, tableView));

    /* category distribution */
    var cats = (d.categories || []).map(function (c) {
      return { label: c.name || c.key, value: Number(c.count) || 0, onClick: function () { go('posts', '', { category: c.key }); } };
    });
    var catCard = h('section', { 'class': 'card' },
      h('div', { 'class': 'card-head' }, h('h2', null, '版块分布'), h('span', { 'class': 'sub' }, '各版块帖子数（不含已删除），点击查看帖子')),
      h('div', { 'class': 'card-body' }, cats.length ? barList(cats, { unit: ' 帖', label: '各版块帖子数' }) : stateBox('empty', '暂无版块')));

    var hot = d.hotPosts || [];
    var hotCard = h('section', { 'class': 'card' },
      h('div', { 'class': 'card-head' }, h('h2', null, '7 天热帖'), h('div', { 'class': 'tools' }, h('a', { href: '#/posts?sort=comments', 'class': 'small' }, '全部帖子'))),
      h('div', { 'class': 'card-body' }, hot.length ? h('ol', { 'class': 'list' }, hot.map(function (p, i) {
        return h('li', null,
          h('span', { 'class': 'badge' + (i < 3 ? ' blue' : ''), style: { 'min-width': '24px', 'justify-content': 'center' } }, String(i + 1)),
          h('div', { 'class': 'li-main' },
            h('button', { type: 'button', 'class': 'link-btn plain li-title', title: p.title, onclick: function () { openPost(p.id); } }, p.title),
            h('div', { 'class': 'li-sub' }, '浏览 ' + num(p.views), h('span', null, '评论 ' + num(p.comment_count)),
              h('a', { href: postURL(p.id), target: '_blank', rel: 'noopener', 'aria-label': '在前台打开（新窗口）' }, icon('external')))));
      })) : stateBox('empty', '近 7 天没有新帖')));

    var rm = d.recentMembers || [];
    var memCard = h('section', { 'class': 'card' },
      h('div', { 'class': 'card-head' }, h('h2', null, '最新注册'), h('div', { 'class': 'tools' }, h('a', { href: '#/members', 'class': 'small' }, '全部用户'))),
      h('div', { 'class': 'card-body' }, rm.length ? h('ul', { 'class': 'list' }, rm.map(function (m) {
        return h('li', null, avatar(m.id, m.name),
          h('div', { 'class': 'li-main' }, memberLink(m.id, m.name),
            h('div', { 'class': 'li-sub' }, timeEl(m.created_at), m.register_ip ? h('span', { 'class': 'mono' }, m.register_ip) : null)),
          h('span', { 'class': 'li-side' }, 'UID ' + m.id));
      })) : stateBox('empty', '暂无用户')));

    var rr = d.recentRisk || [];
    var riskCard = h('section', { 'class': 'card' },
      h('div', { 'class': 'card-head' }, h('h2', null, '最近风控事件'), h('div', { 'class': 'tools' }, h('a', { href: '#/risk-events', 'class': 'small' }, '风控日志'))),
      h('div', { 'class': 'card-body' }, rr.length ? h('ul', { 'class': 'list' }, rr.map(function (e) {
        return h('li', null,
          h('div', { 'class': 'li-main' },
            h('div', { 'class': 'row', style: { gap: '6px' } }, kindBadge(e.kind), actBadge(e.action), e.member_id ? memberLink(e.member_id, e.member_name) : h('span', { 'class': 'faint small' }, '游客')),
            e.detail ? h('div', { 'class': 'li-sub ellipsis', title: e.detail, style: { display: 'block' } }, e.detail) : null),
          h('span', { 'class': 'li-side' }, timeEl(e.created_at), e.ip ? h('div', { 'class': 'mono' }, e.ip) : null));
      })) : stateBox('success', '最近没有风控事件')));

    function sysItem(k, v) { return h('div', { 'class': 'sys-item' }, h('div', { 'class': 'k' }, k), h('div', { 'class': 'v' }, v)); }
    function onOff(on, onText, offText) { return [h('span', { 'class': 'dot ' + (on ? 'green' : '') }), on ? (onText || '已开启') : (offText || '已关闭')]; }
    var sysCard = h('section', { 'class': 'card' },
      h('div', { 'class': 'card-head' }, h('h2', null, '系统状态')),
      h('div', { 'class': 'card-body' }, h('div', { 'class': 'sys-grid' },
        sysItem('Go 版本', h('span', { 'class': 'mono' }, sys.go || '—')),
        sysItem('运行时间', fmtDuration(sys.uptime)),
        sysItem('数据库大小', fmtBytes(sys.dbSize)),
        sysItem('Redis 内存', sys.redisMemory || '—'),
        sysItem('待索引搜索文档', sys.unindexed ? [h('span', { 'class': 'dot orange' }), num(sys.unindexed)] : [h('span', { 'class': 'dot green' }), '0']),
        sysItem('AI 审核队列', num(sys.aiQueue)),
        sysItem('AI 服务', [onOff(sys.aiEnabled), sys.aiEnabled ? h('span', { 'class': 'muted small' }, (sys.aiProvider === 'openai' ? 'OpenAI 兼容' : 'Anthropic') + ' · ' + (sys.aiModel || '')) : null]),
        sysItem('AI 内容审核', onOff(sys.moderation)))),
      h('div', { 'class': 'card-foot' }, h('a', { href: '#/ai', 'class': 'small' }, 'AI 配置'), h('span', { 'class': 'faint' }, '·'), h('a', { href: '#/settings', 'class': 'small' }, '站点设置')));

    return [kpis, today,
      h('div', { 'class': 'dash-grid' },
        h('div', { 'class': 'col' }, trendCard, h('div', { 'class': 'grid grid-2' }, hotCard, memCard), riskCard),
        h('div', { 'class': 'col' }, catCard, sysCard))];
  }

  /* =====================================================================
   * 审核队列 Review queue
   * ===================================================================== */
  route('review', {
    title: '审核队列',
    render: function (el, r) {
      return ListPage(el, r, {
        page: 'review', title: '审核队列',
        desc: '被敏感词、风控规则或 AI 标记为待审核的主题帖与评论，按提交时间从早到晚排列。通过后内容公开并通知相关用户；拒绝则删除该内容（主题帖会连同帖子一起删除）。',
        endpoint: '/comments', params: function () { return { status: 'pending', floor: 'all' }; },
        selectable: true,
        headActions: function (ctx) { return [btn('刷新', { icon: 'refresh', onClick: function () { ctx.reload(); refreshBadges(); } })]; },
        bulk: function (ctx) {
          return bulkButtons(ctx, '/comments-bulk', [
            { action: 'approve', label: '批量通过', icon: 'check' },
            { action: 'reject', label: '批量拒绝', icon: 'x', danger: true, confirm: '拒绝后这 {n} 项内容将被删除，主题帖会连同整个帖子删除。' }]);
        },
        empty: function () { return stateBox('success', '队列已清空', '目前没有待审核的内容。有新内容进入审核时，左侧导航会显示待处理数量。'); },
        renderBody: function (list, ctx) {
          var toolbar = h('div', { 'class': 'queue-toolbar' },
            h('label', { 'class': 'check' }, ctx.makeHeadCheck('全选本页'), '全选本页'),
            h('span', { 'class': 'muted small' }, '提示：可先勾选多项再批量处理'));
          var q = h('div', { 'class': 'queue' }, list.map(function (c) { return reviewCard(c, ctx); }));
          return h('div', { 'class': 'card-body' }, toolbar, q);
        },
        afterLoad: function () { refreshBadges(); }
      });
    }
  });

  function reviewCard(c, ctx) {
    var cb = h('input', { type: 'checkbox', 'aria-label': '选择：' + (c.post_title || '') + (c.floor ? ' #' + c.floor : '') });
    var age = daysSince(c.member_created);
    function act(action, button) {
      var go2 = action === 'reject'
        ? confirmBox({ title: '拒绝这条内容？', message: c.floor === 0 ? '这是主题帖，拒绝后整个帖子将被删除。' : '拒绝后该评论将被删除。', danger: true, okText: '拒绝' })
        : Promise.resolve(true);
      go2.then(function (ok) {
        if (!ok) return;
        busy(button, function () {
          return POST('/comments-bulk', { ids: [Number(c.id)], action: action }).then(function (res) {
            toast(action === 'approve' ? '已通过' : '已拒绝并删除', res.affected ? 'ok' : 'info');
            card.classList.add('leaving');
            setTimeout(function () { ctx.reload(); }, 200);
            refreshBadges();
          });
        }).catch(function (e) { toast(errMsg(e), 'error'); });
      });
    }
    var approveBtn = h('button', { type: 'button', 'class': 'btn btn-ok btn-sm' }, icon('check'), '通过');
    var rejectBtn = h('button', { type: 'button', 'class': 'btn btn-soft-danger btn-sm' }, icon('x'), '拒绝');
    approveBtn.addEventListener('click', function () { act('approve', approveBtn); });
    rejectBtn.addEventListener('click', function () { act('reject', rejectBtn); });
    var card = h('article', { 'class': 'card q-card', 'aria-label': (c.floor === 0 ? '主题帖：' : '评论：') + (c.post_title || '') },
      h('div', { 'class': 'q-check' }, cb),
      h('div', { 'class': 'q-main', style: { 'min-width': '0' } },
        h('div', { 'class': 'q-head' },
          badge(c.floor === 0 ? '主题帖' : '#' + c.floor + ' 楼', c.floor === 0 ? 'violet' : 'blue'),
          h('a', { 'class': 'q-title', href: postURL(c.post_id, c.floor), target: '_blank', rel: 'noopener' }, c.post_title || ('帖子 #' + c.post_id), ' ', icon('external')),
          h('button', { type: 'button', 'class': 'btn btn-xs btn-ghost', onclick: function () { openPost(c.post_id); } }, '帖子详情')),
        h('div', { 'class': 'q-author' },
          avatar(c.member_id, c.member_name),
          memberLink(c.member_id, c.member_name), lvBadge(c.member_level),
          h('span', { title: c.member_created ? '注册于 ' + fmtAbs(c.member_created) : null }, accountAge(c.member_created)),
          age !== null && age < 7 ? badge('新用户', 'orange') : null),
        h('div', { 'class': 'q-excerpt' }, c.excerpt || h('span', { 'class': 'faint' }, '（无文字内容）')),
        c.review_note ? h('div', { 'class': 'q-note' }, callout('warn', '送审原因', c.review_note)) : null,
        h('div', { 'class': 'q-foot' },
          h('span', null, icon('clock'), ' ', timeEl(c.created_at)),
          c.ip ? h('span', { 'class': 'row', style: { gap: '4px' } }, 'IP ', h('span', { 'class': 'mono' }, c.ip),
            h('button', { type: 'button', 'class': 'btn btn-xs btn-ghost', title: '封禁该 IP', onclick: function () { ipBanDialog({ cidr: c.ip, reason: '审核队列：' + (c.post_title || '') }); } }, icon('ban'), '封禁')) : null,
          h('div', { 'class': 'q-actions' }, rejectBtn, approveBtn))));
    ctx.registerCheck(c.id, cb, card);
    return card;
  }

  /* =====================================================================
   * 举报处理 Reports
   * ===================================================================== */
  var REPORT_TABS = [['open', '待人工处理'], ['ai_closed', 'AI 已处理'], ['closed', '已结案'], ['all', '全部']];
  var REPORT_REASONS = [['', '全部原因'], ['spam', '垃圾广告'], ['scam', '诈骗 / 钓鱼'], ['porn', '色情低俗'], ['abuse', '人身攻击 / 辱骂'],
    ['flame', '引战 / 恶意灌水'], ['privacy', '泄露他人隐私'], ['illegal', '违法违规'], ['other', '其他']];
  function reasonLabel(k) { for (var i = 0; i < REPORT_REASONS.length; i++) if (REPORT_REASONS[i][0] === k) return REPORT_REASONS[i][1]; return k; }

  route('reports', {
    title: '举报处理',
    render: function (el, r) {
      return ListPage(el, r, {
        page: 'reports', title: '举报处理',
        desc: '用户对帖子和评论的举报。同一内容的多次举报合并为一个案件，先由 AI 判断举报是否成立，再由管理员复审：确认违规会删除内容，驳回举报会恢复被隐藏的内容。',
        endpoint: '/reports',
        defaults: { status: 'open' },
        params: function (ctx) {
          return { status: ctx.Q('status'), reason: ctx.Q('reason'), verdict: ctx.Q('verdict'), author: ctx.Q('author'), reporter: ctx.Q('reporter') };
        },
        filters: [
          { key: 'reason', label: '举报原因', type: 'select', options: REPORT_REASONS },
          { key: 'verdict', label: 'AI 结论', type: 'select', options: [['', '全部'], ['reject', '举报成立'], ['review', '需人工判断'], ['pass', '举报不成立'], ['error', '审核失败'], ['skipped', '未经 AI 审核'], ['queued', '排队中']] },
          { key: 'author', label: '被举报人', placeholder: 'UID 或用户名' },
          { key: 'reporter', label: '举报人', placeholder: 'UID 或用户名' }
        ],
        selectable: true,
        headActions: function (ctx) { return [btn('刷新', { icon: 'refresh', onClick: function () { ctx.reload(); refreshBadges(); } })]; },
        before: function (res, ctx) {
          var counts = res.counts || {};
          var all = (counts.open || 0) + (counts.ai_closed || 0) + (counts.closed || 0);
          return h('div', { style: { 'margin-bottom': '12px' } }, tabs(REPORT_TABS.map(function (t) {
            return { key: t[0], label: t[1], count: t[0] === 'all' ? all : (counts[t[0]] || 0) };
          }), function (k) { ctx.setQuery({ status: k }); }, ctx.Q('status')));
        },
        bulk: function (ctx) {
          return bulkButtons(ctx, '/reports-bulk', [
            { action: 'confirm_ai', label: '确认 AI 结论', icon: 'check', confirm: '将按 AI 的结论结案：举报成立的内容会被删除，不成立的保持公开。只对“AI 已处理”的案件生效。' },
            { action: 'dismiss', label: '驳回举报', icon: 'x', confirm: '驳回这 {n} 个举报，因举报被隐藏的内容将恢复公开。' },
            { action: 'uphold', label: '确认违规并删除', icon: 'trash', danger: true, confirm: '确认这 {n} 个举报成立，相关内容将被删除（主题帖会连同整个帖子删除）。' }]);
        },
        empty: function (ctx) {
          var st = ctx.Q('status');
          if (st === 'open') return stateBox('success', '没有待处理的举报', 'AI 无法判断或被多人举报的内容会出现在这里。AI 已处理的举报可在“AI 已处理”中复审。');
          return stateBox('empty', '暂无记录', '');
        },
        renderBody: function (list, ctx) {
          var toolbar = h('div', { 'class': 'queue-toolbar' },
            h('label', { 'class': 'check' }, ctx.makeHeadCheck('全选本页'), '全选本页'),
            h('span', { 'class': 'muted small' }, '已结案的举报不能再次处理'));
          return h('div', { 'class': 'card-body' }, toolbar, h('div', { 'class': 'queue' }, list.map(function (c) { return reportCard(c, ctx); })));
        },
        afterLoad: function () { refreshBadges(); }
      });
    }
  });

  function contentState(c) {
    if (c.deleted) return badge('内容已删除', 'red', 'trash');
    if (c.pending) return badge(c.auto_hidden ? '已隐藏 · 待复审' : '待审核', 'orange', 'eyeOff');
    if (c.hidden) return badge('已折叠', '', 'eyeOff');
    return badge('公开中', 'green');
  }

  function aiBox(c, ctx) {
    var rerun = h('button', { type: 'button', 'class': 'btn btn-xs btn-ghost' }, icon('sparkle'), c.ai_status === 'done' ? '重新审核' : c.ai_status === 'error' ? '重试' : 'AI 审核');
    rerun.addEventListener('click', function () {
      busy(rerun, function () {
        return POST('/reports/' + c.id + '/ai').then(function (res) {
          var d = res.data || {};
          toast('AI 结论：' + ({ reject: '举报成立', review: '需人工判断', pass: '举报不成立' }[d.ai_verdict] || '已完成'), 'ok');
          ctx.reload();
          refreshBadges();
        });
      }).catch(function (e) { toast(errMsg(e), 'error'); });
    });
    var tools = c.status === 'closed' && c.ai_status === 'done' ? null : rerun;
    if (c.ai_status === 'queued' || c.ai_status === 'running') {
      return callout('info', 'AI 审核中', h('span', null, '模型正在判断这条举报，稍后刷新查看结论。'));
    }
    if (c.ai_status === 'skipped') {
      return callout('info', '未经 AI 审核', h('div', null, c.ai_reason ? c.ai_reason + '。' : 'AI 未启用或未开启举报审核。', ' ', c.deleted ? null : tools));
    }
    if (c.ai_status === 'error') {
      return callout('danger', 'AI 审核失败', h('div', null, h('div', { 'class': 'small' }, c.ai_reason || ''), h('div', { style: { 'margin-top': '6px' } }, tools, ' ', h('a', { href: '#/ai-logs', 'class': 'small' }, '查看 AI 日志'))));
    }
    var v = c.ai_verdict;
    var kind = v === 'reject' ? 'danger' : v === 'review' ? 'warn' : 'ok';
    var title = 'AI 结论：' + ({ reject: '举报成立', review: '需要人工判断', pass: '举报不成立' }[v] || v);
    var cats = (c.ai_categories || []).filter(Boolean);
    return callout(kind, title, h('div', null,
      h('div', null, c.ai_reason || ''),
      h('div', { 'class': 'row small muted', style: { gap: '6px', 'margin-top': '6px', 'flex-wrap': 'wrap', 'align-items': 'center' } },
        cats.map(function (x) { return badge(x, 'outline'); }), c.ai_at ? h('span', null, timeEl(c.ai_at)) : null, tools)), v === 'pass' ? 'check' : null);
  }

  function statusLine(c) {
    if (c.status === 'closed') {
      return callout(c.outcome === 'upheld' ? 'danger' : 'ok', '已结案：' + (c.outcome === 'upheld' ? '举报成立，内容已删除' : '举报不成立'),
        h('span', { 'class': 'small' }, c.decided_by_name ? ['由 ', memberLink(c.decided_by, c.decided_by_name), ' 处理'] : '管理员处理', c.decided_at ? ['，', timeEl(c.decided_at)] : null,
          c.decision_note ? '。备注：' + c.decision_note : ''), c.outcome === 'upheld' ? 'trash' : 'check');
    }
    if (c.status === 'ai_closed') {
      return callout('info', c.outcome === 'upheld' ? 'AI 已处理：内容已隐藏，等待复审' : 'AI 已处理：举报不成立，内容保持公开',
        '可直接确认 AI 结论，或改判。');
    }
    return null;
  }

  function reportCard(c, ctx) {
    var closed = c.status === 'closed';
    var cb = closed ? null : h('input', { type: 'checkbox', 'aria-label': '选择举报 #' + c.id });
    var age = daysSince(c.member_created);
    function act(action, button) {
      var pre = action === 'uphold'
        ? confirmBox({ title: '确认违规并删除？', message: c.floor === 0 ? '这是主题帖，确认后整个帖子将被删除。' : '确认后该评论将被删除。', danger: true, okText: '确认并删除' })
        : action === 'confirm_ai' && c.outcome === 'upheld'
          ? confirmBox({ title: '确认 AI 结论？', message: '举报成立，' + (c.floor === 0 ? '整个帖子' : '该评论') + '将被删除。', danger: true, okText: '确认并删除' })
          : Promise.resolve(true);
      pre.then(function (ok) {
        if (!ok) return;
        busy(button, function () {
          return POST('/reports-bulk', { ids: [Number(c.id)], action: action }).then(function (res) {
            var final = action === 'confirm_ai' ? (c.outcome === 'upheld' ? 'uphold' : 'dismiss') : action;
            toast(res.affected ? (final === 'uphold' ? '已确认违规，内容已删除' : '已驳回举报') : '该举报已被处理', res.affected ? 'ok' : 'info');
            card.classList.add('leaving');
            setTimeout(function () { ctx.reload(); }, 200);
            refreshBadges();
          });
        }).catch(function (e) { toast(errMsg(e), 'error'); });
      });
    }
    var actions = [];
    if (!closed) {
      var dismissBtn = h('button', { type: 'button', 'class': 'btn btn-sm' }, icon('x'), '驳回举报');
      var upholdBtn = h('button', { type: 'button', 'class': 'btn btn-soft-danger btn-sm' }, icon('trash'), '确认违规并删除');
      dismissBtn.addEventListener('click', function () { act('dismiss', dismissBtn); });
      upholdBtn.addEventListener('click', function () { act('uphold', upholdBtn); });
      actions.push(dismissBtn, upholdBtn);
      if (c.status === 'ai_closed') {
        var confirmBtn = h('button', { type: 'button', 'class': 'btn btn-ok btn-sm' }, icon('check'), '确认 AI 结论');
        confirmBtn.addEventListener('click', function () { act('confirm_ai', confirmBtn); });
        actions.push(confirmBtn);
      }
    }

    var reasons = c.reasons || {};
    var reportList = h('ul', { 'class': 'rp-list' }, (c.reports || []).map(function (rp) {
      var total = Number(rp.reporter_total) || 0, up = Number(rp.reporter_upheld) || 0, dn = Number(rp.reporter_dismissed) || 0;
      return h('li', { 'class': 'rp-item' },
        h('div', { 'class': 'rp-head' },
          memberLink(rp.reporter_id, rp.reporter_name), lvBadge(rp.reporter_level),
          badge(rp.reason_label || reasonLabel(rp.reason), rp.reason === 'other' ? '' : 'blue'),
          h('span', { 'class': 'rp-stat', title: '该用户的举报记录：共 ' + total + ' 次，成立 ' + up + ' 次，被驳回 ' + dn + ' 次' },
            '举报 ' + total + ' · 成立 ' + up + ' · 驳回 ' + dn),
          h('span', { 'class': 'faint small' }, timeEl(rp.created_at))),
        rp.detail ? h('div', { 'class': 'rp-detail' }, rp.detail) : null);
    }));
    var more = c.report_count > (c.reports || []).length ? h('div', { 'class': 'small muted' }, '仅显示前 ' + (c.reports || []).length + ' 条举报') : null;

    var card = h('article', { 'class': 'card q-card' + (closed ? ' no-check' : ''), 'aria-label': '举报 #' + c.id + '：' + (c.post_title || '') },
      h('div', { 'class': 'q-check' }, cb),
      h('div', { 'class': 'q-main', style: { 'min-width': '0' } },
        h('div', { 'class': 'q-head' },
          badge(c.floor === 0 ? '主题帖' : '#' + c.floor + ' 楼', c.floor === 0 ? 'violet' : 'blue'),
          h('a', { 'class': 'q-title', href: postURL(c.post_id, c.floor), target: '_blank', rel: 'noopener' }, c.post_title || ('帖子 #' + c.post_id), ' ', icon('external')),
          contentState(c),
          h('button', { type: 'button', 'class': 'btn btn-xs btn-ghost', onclick: function () { openPost(c.post_id); } }, '帖子详情')),
        h('div', { 'class': 'q-author' },
          avatar(c.member_id, c.member_name),
          memberLink(c.member_id, c.member_name), lvBadge(c.member_level),
          h('span', { title: c.member_created ? '注册于 ' + fmtAbs(c.member_created) : null }, accountAge(c.member_created)),
          age !== null && age < 7 ? badge('新用户', 'orange') : null,
          Number(c.member_upheld) > 0 ? badge('被举报成立 ' + c.member_upheld + ' 次', 'red') : null),
        h('div', { 'class': 'q-excerpt' }, c.excerpt || h('span', { 'class': 'faint' }, '（无文字内容）')),
        h('div', { 'class': 'rp-box' },
          h('div', { 'class': 'rp-summary' }, icon('flag'), h('b', null, c.report_count + ' 人举报'),
            Object.keys(reasons).map(function (k) { return badge(reasonLabel(k) + (reasons[k] > 1 ? ' ×' + reasons[k] : ''), 'outline'); })),
          reportList, more),
        h('div', { 'class': 'q-note' }, aiBox(c, ctx)),
        statusLine(c) ? h('div', { 'class': 'q-note' }, statusLine(c)) : null,
        h('div', { 'class': 'q-foot' },
          h('span', null, '案件 #' + c.id),
          h('span', null, icon('clock'), ' ', timeEl(c.created_at)),
          c.member_id ? h('button', { type: 'button', 'class': 'btn btn-xs btn-ghost', onclick: function () { openMember(c.member_id); } }, icon('user'), '处理作者') : null,
          actions.length ? h('div', { 'class': 'q-actions' }, actions) : null)));
    if (cb) ctx.registerCheck(c.id, cb, card);
    return card;
  }

  /* =====================================================================
   * 帖子 Posts
   * ===================================================================== */
  function postFlags(p) {
    return h('span', { 'class': 'badges' },
      p.pinned ? badge('置顶', 'blue', 'pin') : null,
      p.locked ? badge('锁定', '', 'lock') : null,
      p.award ? badge('精华', 'orange', 'star') : null,
      p.rotate ? badge('轮播', 'violet') : null,
      p.pending ? badge('待审核', 'orange', 'review') : null,
      p.deleted ? badge('已删除', 'red', 'trash') : null,
      p.rank ? badge(rankLabel(p.rank), 'outline') : null,
      p.has_summary ? badge('AI 总结', 'violet', 'sparkle') : null);
  }

  function pickCategory(title) {
    return getCategories().then(function (cats) {
      return new Promise(function (resolve) {
        modal({
          title: title || '移动到版块', icon: 'folder',
          onClose: function (v) { resolve(v || null); },
          build: function (m) {
            var sel = select(catOptions(cats), '', { autofocus: true });
            add(m.body, field('目标版块', sel));
            add(m.foot, btn('取消', { onClick: function () { m.close(null); } }),
              btn('移动', { cls: 'btn-primary', onClick: function () { m.close(sel.value); } }));
          }
        });
      });
    });
  }

  route('posts', {
    title: '帖子',
    render: function (el, r) {
      return ListPage(el, r, {
        page: 'posts', title: '帖子', desc: '全文搜索与筛选帖子，批量置顶、锁定、加精、移动或删除。点击标题查看详情、编辑并生成 AI 总结。',
        endpoint: '/posts',
        filters: [
          { key: 'q', label: '搜索', type: 'search', wide: true, placeholder: '标题或正文关键词，也可输入帖子 ID' },
          { key: 'category', label: '版块', type: 'select', options: function () { return getCategories().then(function (c) { return catOptions(c, '全部版块'); }); } },
          { key: 'status', label: '状态', type: 'select', options: [['all', '全部'], ['normal', '正常'], ['pending', '待审核'], ['deleted', '已删除'], ['pinned', '置顶'], ['locked', '锁定'], ['award', '精华'], ['rotate', '轮播']] },
          { key: 'author', label: '作者', type: 'text', placeholder: 'UID 或用户名' },
          { key: 'sort', label: '排序', type: 'select', options: [['', '默认（搜索时按相关度）'], ['reply', '最后回复'], ['new', '最新发布'], ['views', '浏览最多'], ['comments', '评论最多']] }
        ],
        defaults: { status: 'all' },
        params: function (ctx) { return { q: ctx.Q('q'), category: ctx.Q('category'), status: ctx.Q('status'), author: ctx.Q('author'), sort: ctx.Q('sort') }; },
        selectable: true,
        rowClass: function (p) { return p.deleted ? 'dim' : ''; },
        columns: [
          { label: 'ID', cls: 'col-id', render: function (p) { return '#' + p.id; } },
          { label: '标题', cls: 'title-cell', render: function (p, ctx) {
            return [h('button', { type: 'button', 'class': 'link-btn plain', onclick: function () { ctx.openDetail(p.id); } }, highlight(p.title, ctx.res && ctx.res.terms)),
              (function () { var f = postFlags(p); return f.childNodes.length ? h('div', { 'class': 'sub' }, f) : null; })()];
          } },
          { label: '版块', cls: 'nowrap', render: function (p) { return p.category_name || p.category; } },
          { label: '作者', cls: 'nowrap', render: function (p) { return memberLink(p.member_id, p.member_name); } },
          { label: '浏览', cls: 'num', render: function (p) { return num(p.views); } },
          { label: '评论', cls: 'num', render: function (p) { return num(p.comment_count); } },
          { label: '最后回复', cls: 'nowrap', render: function (p) { return timeEl(p.last_comment_at); } },
          { label: '发布', cls: 'nowrap', render: function (p) { return timeEl(p.created_at); } },
          { label: h('span', { 'class': 'sr-only' }, '操作'), cls: 'col-actions', render: function (p) {
            return h('a', { 'class': 'icon-btn', href: postURL(p.id), target: '_blank', rel: 'noopener', title: '在前台查看', 'aria-label': '在前台查看 #' + p.id + '（新窗口）' }, icon('external'));
          } }
        ],
        bulk: function (ctx) {
          var E = '/posts-bulk';
          return [].concat(
            bulkButtons(ctx, E, [
              { action: 'lock', label: '锁定', icon: 'lock' },
              { action: 'unlock', label: '解锁' },
              { action: 'pin', label: '置顶', icon: 'pin' },
              { action: 'delete', label: '删除', icon: 'trash', danger: true, confirm: '确定删除选中的 {n} 个帖子？删除后可在“已删除”中恢复。' }]),
            bulkMore(ctx, E, [
              { action: 'unpin', label: '取消置顶' },
              { action: 'award', label: '设为精华' },
              { action: 'unaward', label: '取消精华' },
              { action: 'rotate', label: '加入轮播' },
              { action: 'unrotate', label: '移出轮播' },
              { action: 'move', label: '移动到版块…', run: function (b) {
                pickCategory('将 ' + ctx.selected.length + ' 个帖子移动到').then(function (cat) {
                  if (cat) ctx.runBulk(b, E, 'move', '移动帖子', { extra: { category: cat } });
                });
              } },
              { action: 'restore', label: '恢复已删除' },
              { action: 'approve', label: '审核通过' },
              { action: 'reject', label: '审核拒绝', danger: true, confirm: '拒绝选中帖子中待审核的主题帖？被拒绝的帖子会被删除。' }]));
        },
        onDetail: function (id, hooks) { postDrawer(id, hooks); }
      });
    }
  });

  var SENTIMENT = { positive: ['积极', 'green'], neutral: ['中性', ''], negative: ['消极', 'red'], mixed: ['意见分歧', 'orange'] };
  function summaryView(sum, at) {
    if (!sum || typeof sum !== 'object') return null;
    var sen = SENTIMENT[sum.sentiment];
    return h('div', { 'class': 'summary-box' },
      h('div', { 'class': 'row' }, sen ? badge('氛围：' + sen[0], sen[1]) : null, at ? h('span', { 'class': 'small faint' }, '生成于 ', timeEl(at)) : null),
      sum.summary ? h('p', null, sum.summary) : null,
      sum.key_points && sum.key_points.length ? h('div', null, h('div', { 'class': 'section-title' }, '要点'), h('ul', null, sum.key_points.map(function (k) { return h('li', null, k); }))) : null,
      sum.risk_notes ? callout('warn', '管理提示', sum.risk_notes) : null);
  }

  function postDrawer(id, hooks) {
    hooks = hooks || {};
    var d = Drawer.open({ title: '帖子 #' + id, wide: true, onClose: hooks.onClose });
    function changed() { if (hooks.onChanged) hooks.onChanged(); load(); }
    function load() {
      replace(d.body, loadingInline());
      Promise.all([GET('/posts/' + encodeURIComponent(id)), getCategories().catch(function () { return []; })]).then(function (rs) {
        if (!d.alive) return;
        render(rs[0].data || {}, rs[1]);
      }, function (e) {
        if (!d.alive) return;
        replace(d.body, errorState(e, load));
      });
    }
    function bulk(action, label, button, confirmMsg) {
      var pre = confirmMsg ? confirmBox({ title: label + '？', message: confirmMsg, danger: true, okText: label }) : Promise.resolve(true);
      pre.then(function (ok) {
        if (!ok) return;
        busy(button, function () {
          return POST('/posts-bulk', { ids: [Number(id)], action: action }).then(function () { toast(label + '：已完成'); refreshBadges(); changed(); });
        }).catch(function (e) { toast(errMsg(e), 'error'); });
      });
    }
    function render(data, cats) {
      var p = data.post || {}, replies = data.replies || [];
      var catName = (cats.filter(function (c) { return c.key === p.category; })[0] || {}).cn_text || p.category;
      d.setTitle(p.title || ('帖子 #' + id));
      d.setSub('#' + p.id, h('span', null, '·'), catName, h('span', null, '·'), memberLink(p.member_id, p.member_name), h('span', null, '·'), timeEl(p.created_at));

      /* quick actions */
      var qa = h('div', { 'class': 'btn-group' });
      function tog(on, onAct, offAct, onLabel, offLabel, ic) {
        var b = h('button', { type: 'button', 'class': 'btn btn-sm', 'aria-pressed': on ? 'true' : 'false' }, icon(ic), on ? offLabel : onLabel);
        b.addEventListener('click', function () { bulk(on ? offAct : onAct, on ? offLabel : onLabel, b); });
        return b;
      }
      add(qa, tog(p.pinned, 'pin', 'unpin', '置顶', '取消置顶', 'pin'), tog(p.locked, 'lock', 'unlock', '锁定', '解锁', 'lock'),
        tog(p.award, 'award', 'unaward', '设为精华', '取消精华', 'star'), tog(p.rotate, 'rotate', 'unrotate', '加入轮播', '移出轮播', 'sparkle'));
      if (p.pending) {
        var ap = h('button', { type: 'button', 'class': 'btn btn-sm btn-ok' }, icon('check'), '审核通过');
        ap.addEventListener('click', function () { bulk('approve', '审核通过', ap); });
        var rj = h('button', { type: 'button', 'class': 'btn btn-sm btn-soft-danger' }, icon('x'), '审核拒绝');
        rj.addEventListener('click', function () { bulk('reject', '审核拒绝', rj, '拒绝后帖子将被删除。'); });
        add(qa, ap, rj);
      }
      var delBtn = h('button', { type: 'button', 'class': 'btn btn-sm' + (p.deleted ? '' : ' btn-soft-danger') }, icon(p.deleted ? 'refresh' : 'trash'), p.deleted ? '恢复帖子' : '删除帖子');
      delBtn.addEventListener('click', function () { p.deleted ? bulk('restore', '恢复帖子', delBtn) : bulk('delete', '删除帖子', delBtn, '删除后帖子在前台不可见，可随时恢复。'); });
      add(qa, delBtn);

      /* edit form */
      var fe = formErrorBox();
      var tIn = input({ value: p.title || '', maxlength: 200, required: true });
      var cSel = select(catOptions(cats), p.category);
      if (!cats.some(function (c) { return c.key === p.category; })) cSel.appendChild(h('option', { value: p.category, selected: true }, p.category));
      var rSel = select(RANKS, p.rank);
      var fT = field('标题', tIn, { required: true, span: true }), fC = field('版块', cSel), fR = field('阅读权限', rSel, { help: '低于该等级的用户无法查看正文' });
      var saveBtn = btn('保存修改', { type: 'submit', cls: 'btn-primary' });
      var form = h('form', { 'class': 'stack', novalidate: true }, fe.el, h('div', { 'class': 'form-grid' }, fT, fC, fR), h('div', { 'class': 'form-actions' }, saveBtn));
      form.addEventListener('submit', function (e) {
        e.preventDefault();
        fe.hide(); [fT, fC, fR].forEach(function (f) { setFieldError(f, ''); });
        var body = {};
        if (tIn.value.trim() !== p.title) body.title = tIn.value.trim();
        if (cSel.value !== p.category) body.category = cSel.value;
        if (Number(rSel.value) !== Number(p.rank)) body.rank = Number(rSel.value);
        if (!Object.keys(body).length) { fe.show('没有修改任何内容'); return; }
        if (body.title !== undefined && !body.title) { setFieldError(fT, '标题不能为空'); tIn.focus(); return; }
        busy(saveBtn, function () {
          return POST('/posts/' + encodeURIComponent(id), body).then(function () { toast('帖子已更新'); changed(); });
        }).catch(function (err) {
          var m = errMsg(err);
          if (/标题/.test(m)) setFieldError(fT, m); else if (/版块/.test(m)) setFieldError(fC, m); else if (/权限/.test(m)) setFieldError(fR, m); else fe.show(m);
        });
      });

      /* meta */
      var meta = h('div', { 'class': 'kv-cols' },
        kvItem('浏览', num(p.views)), kvItem('评论', num(p.comment_count)), kvItem('收藏', num(p.collection_count)),
        kvItem('阅读权限', rankLabel(p.rank)),
        kvItem('最后回复', timeEl(p.last_comment_at)), kvItem('最后编辑', timeEl(p.updated_at)),
        kvItem('发帖 IP', p.ip ? h('span', { 'class': 'row', style: { gap: '6px' } }, h('span', { 'class': 'mono' }, p.ip),
          h('button', { type: 'button', 'class': 'btn btn-xs', onclick: function () { ipBanDialog({ cidr: p.ip, reason: '帖子 #' + p.id }); } }, icon('ban'), '封禁'),
          h('a', { 'class': 'btn btn-xs btn-ghost', href: '#/comments?floor=all&ip=' + encodeURIComponent(p.ip) }, '同 IP 内容')) : h('span', { 'class': 'faint' }, '未记录')),
        kvItem('状态', postFlags(p).childNodes.length ? postFlags(p) : h('span', { 'class': 'badge green' }, '正常')));

      /* body preview — sanitized server-rendered HTML, bounded container */
      var preview = h('div', { 'class': 'post-preview' });
      preview.innerHTML = typeof p.html === 'string' ? p.html : '';
      Array.prototype.forEach.call(preview.querySelectorAll('a[href]'), function (a) { a.setAttribute('target', '_blank'); a.setAttribute('rel', 'noopener noreferrer nofollow'); });
      var previewBox = h('div', { 'class': 'preview-frame' },
        h('div', { 'class': 'preview-label' }, icon('eyeOff'), '正文预览 · 站点渲染内容，仅供查看'), preview);

      /* AI summary */
      var sumBox = h('div', { 'class': 'stack' });
      var sumBtn = btn(p.ai_summary ? '重新生成' : '生成 AI 总结', { cls: 'btn-sm', icon: 'sparkle' });
      function showSummary(sum, at) {
        replace(sumBox, sum ? summaryView(sum, at) : h('p', { 'class': 'muted small' }, '尚未生成总结。AI 会阅读帖子与回复，概括讨论内容、要点和需要管理员注意的地方。'));
      }
      showSummary(p.ai_summary, p.ai_summary_at);
      sumBtn.addEventListener('click', function () {
        busy(sumBtn, function () {
          replace(sumBox, loadingInline('AI 正在阅读帖子并生成总结…'));
          return POST('/posts/' + encodeURIComponent(id) + '/summary').then(function (res) {
            showSummary(res.data, new Date());
            if (hooks.onChanged) hooks.onChanged();
            toast('AI 总结已生成');
          });
        }).catch(function (e) {
          replace(sumBox, callout('danger', 'AI 总结失败', errMsg(e)),
            h('p', { 'class': 'small muted' }, '请检查 ', h('a', { href: '#/ai' }, 'AI 模型配置'), '（需启用 AI 与帖子总结并配置可用的 API Key），或查看 ', h('a', { href: '#/ai-logs' }, 'AI 日志'), '。'));
        });
      });

      var replyList = replies.length ? h('ul', { 'class': 'list' }, replies.map(function (c) {
        return h('li', null,
          h('span', { 'class': 'badge', style: { 'min-width': '38px', 'justify-content': 'center' } }, '#' + c.floor),
          h('div', { 'class': 'li-main' },
            h('div', { 'class': 'row', style: { gap: '6px' } }, memberLink(c.member_id, c.member_name), h('span', { 'class': 'small faint' }, timeEl(c.created_at)),
              c.hidden ? badge('已隐藏') : null, c.deleted ? badge('已删除', 'red') : null, c.pending ? badge('待审核', 'orange') : null,
              c.like_count ? h('span', { 'class': 'small faint' }, '赞 ' + c.like_count) : null),
            h('div', { 'class': 'small', style: { 'margin-top': '3px', 'overflow-wrap': 'anywhere' } }, c.excerpt || h('span', { 'class': 'faint' }, '（无文字）')),
            c.review_note ? h('div', { 'class': 'small', style: { color: 'var(--warn-text)' } }, '送审原因：', c.review_note) : null),
          h('a', { 'class': 'icon-btn', href: postURL(p.id, c.floor), target: '_blank', rel: 'noopener', 'aria-label': '在前台查看 #' + c.floor + ' 楼（新窗口）' }, icon('external')));
      })) : h('p', { 'class': 'muted' }, '还没有回复。');

      replace(d.body,
        section('状态与操作', [qa]),
        p.review_note ? section('审核备注', [callout('warn', null, p.review_note)]) : null,
        section('编辑', [form]),
        section('信息', [meta]),
        section('正文', [previewBox]),
        section('AI 总结', [sumBox], [sumBtn]),
        section('最新回复', [replyList], [h('a', { 'class': 'btn btn-xs btn-ghost', href: '#/comments?post=' + p.id + '&floor=all' }, '在评论管理中查看')]));
      d.foot.hidden = false;
      replace(d.foot,
        h('a', { 'class': 'btn', href: postURL(p.id), target: '_blank', rel: 'noopener' }, icon('external'), '在前台查看'),
        h('a', { 'class': 'btn btn-ghost', href: '#/posts?author=' + p.member_id }, '该作者的帖子'));
    }
    load();
  }

  function section(title, children, tools) {
    return h('section', { 'class': 'drawer-section' }, h('h3', null, title, tools ? h('span', { 'class': 'tools' }, tools) : null), children);
  }
  function kvItem(k, v) { return h('div', { 'class': 'kv-item' }, h('span', { 'class': 'k' }, k), h('span', { 'class': 'v' }, v)); }

  /* =====================================================================
   * 评论 Comments
   * ===================================================================== */
  route('comments', {
    title: '评论',
    render: function (el, r) {
      return ListPage(el, r, {
        page: 'comments', title: '评论', desc: '搜索和批量处理评论：隐藏、删除、置顶或审核。可按帖子、作者或 IP 追查同一来源的内容。',
        endpoint: '/comments',
        filters: [
          { key: 'q', label: '搜索', type: 'search', wide: true, placeholder: '评论内容关键词' },
          { key: 'status', label: '状态', type: 'select', options: [['all', '全部'], ['normal', '正常'], ['pending', '待审核'], ['hidden', '已隐藏'], ['deleted', '已删除']] },
          { key: 'post', label: '帖子 ID', type: 'text', placeholder: '如 41', inputmode: 'numeric' },
          { key: 'author', label: '作者', type: 'text', placeholder: 'UID 或用户名' },
          { key: 'ip', label: 'IP', type: 'text', placeholder: '完整 IP 地址' },
          { key: 'floor', label: '包含主题帖（0 楼）', type: 'check', on: 'all' }
        ],
        defaults: { status: 'all' },
        params: function (ctx) { return { q: ctx.Q('q'), status: ctx.Q('status'), post: ctx.Q('post'), author: ctx.Q('author'), ip: ctx.Q('ip'), floor: ctx.Q('floor') }; },
        selectable: true,
        rowClass: function (c) { return c.deleted ? 'dim' : ''; },
        columns: [
          { label: 'ID', cls: 'col-id', render: function (c) { return '#' + c.id; } },
          { label: '内容', cls: 'text-cell', render: function (c, ctx) {
            return [h('div', null, c.excerpt ? highlight(c.excerpt, ctx.res && ctx.res.terms) : h('span', { 'class': 'faint' }, '（无文字）')),
              h('div', { 'class': 'sub' },
                c.floor === 0 ? badge('主题帖', 'violet') : null,
                c.pinned ? badge('置顶', 'blue', 'pin') : null, c.hidden ? badge('已隐藏', '', 'eyeOff') : null,
                c.pending ? badge('待审核', 'orange') : null, c.deleted ? badge('已删除', 'red') : null,
                c.like_count ? h('span', null, '赞 ' + c.like_count) : null),
              c.review_note ? h('div', { 'class': 'sub', style: { color: 'var(--warn-text)' } }, '送审原因：' + c.review_note) : null];
          } },
          { label: '所属帖子', cls: 'title-cell', render: function (c) {
            return [h('button', { type: 'button', 'class': 'link-btn plain', onclick: function () { openPost(c.post_id); } }, c.post_title || ('#' + c.post_id)),
              h('div', { 'class': 'sub' }, c.floor ? '#' + c.floor + ' 楼' : '0 楼（主题）',
                h('a', { href: postURL(c.post_id, c.floor), target: '_blank', rel: 'noopener', 'aria-label': '在前台查看（新窗口）' }, icon('external')))];
          } },
          { label: '作者', cls: 'nowrap', render: function (c) { return [memberLink(c.member_id, c.member_name), ' ', lvBadge(c.member_level)]; } },
          { label: 'IP', cls: 'nowrap', render: function (c, ctx) {
            if (!c.ip) return h('span', { 'class': 'faint' }, '—');
            return h('span', { 'class': 'row', style: { gap: '2px', 'flex-wrap': 'nowrap' } },
              h('button', { type: 'button', 'class': 'link-btn mono', title: '筛选该 IP 的评论', onclick: function () { ctx.setQuery({ ip: c.ip }); } }, c.ip),
              h('button', { type: 'button', 'class': 'icon-btn', style: { width: '26px', height: '26px' }, title: '封禁该 IP', 'aria-label': '封禁 IP ' + c.ip, onclick: function () { ipBanDialog({ cidr: c.ip, reason: '评论 #' + c.id }); } }, icon('ban')));
          } },
          { label: '时间', cls: 'nowrap', render: function (c) { return timeEl(c.created_at); } }
        ],
        bulk: function (ctx) {
          var E = '/comments-bulk';
          return [].concat(
            bulkButtons(ctx, E, [
              { action: 'hide', label: '隐藏', icon: 'eyeOff' },
              { action: 'unhide', label: '取消隐藏' },
              { action: 'delete', label: '删除', icon: 'trash', danger: true, confirm: '确定删除选中的 {n} 条内容？选中的主题帖（0 楼）会删除整个帖子。可通过“恢复”撤销。' }]),
            bulkMore(ctx, E, [
              { action: 'restore', label: '恢复' },
              { action: 'pin', label: '置顶' },
              { action: 'unpin', label: '取消置顶' },
              { action: 'approve', label: '审核通过' },
              { action: 'reject', label: '审核拒绝', danger: true, confirm: '拒绝选中内容中待审核的 {n} 项？被拒绝的内容会被删除。' }]));
        }
      });
    }
  });

  /* =====================================================================
   * 用户 Members
   * ===================================================================== */
  function isSuspended(v) { var d = toDate(v); return !!d && d.getTime() > Date.now(); }
  function memberStatus(m) {
    return h('span', { 'class': 'badges' },
      isSuspended(m.suspended_until) ? h('span', { 'class': 'badge red', title: '禁言至 ' + fmtAbs(m.suspended_until) }, icon('ban'), '禁言中') : null,
      m.hide_all ? badge('内容已隐藏', '', 'eyeOff') : null,
      m.otp_enabled ? badge('2FA', 'green', 'key') : null,
      m.risk7d ? badge('风险 ' + m.risk7d, 'orange', 'alert') : null);
  }

  route('members', {
    title: '用户管理',
    render: function (el, r) {
      return ListPage(el, r, {
        page: 'members', title: '用户管理', desc: '按 UID、用户名、邮箱或 IP 查找用户。点击用户打开详情：资料、登录记录、关联账号、风控记录，以及鸡腿调整、禁言、角色等管理操作。',
        endpoint: '/members',
        filters: [
          { key: 'q', label: '搜索', type: 'search', wide: true, placeholder: 'UID、用户名、邮箱或 IP' },
          { key: 'filter', label: '筛选', type: 'select', options: [['all', '全部用户'], ['admin', '管理员'], ['suspended', '禁言中'], ['hidden', '内容已隐藏'], ['new', '7 天内注册'], ['risky', '7 天内有风控记录']] },
          { key: 'sort', label: '排序', type: 'select', options: [['new', '最新注册'], ['old', '最早注册'], ['coin', '鸡腿最多'], ['posts', '发帖最多'], ['comments', '评论最多'], ['active', '最近活跃']] }
        ],
        defaults: { filter: 'all', sort: 'new' },
        params: function (ctx) { return { q: ctx.Q('q'), filter: ctx.Q('filter'), sort: ctx.Q('sort') }; },
        columns: [
          { label: 'UID', cls: 'col-id', render: function (m) { return String(m.id); } },
          { label: '用户', render: function (m, ctx) {
            return h('div', { 'class': 'row', style: { 'flex-wrap': 'nowrap', 'align-items': 'flex-start', gap: '10px' } }, avatar(m.id, m.name),
              h('div', { style: { 'min-width': '0' } },
                h('button', { type: 'button', 'class': 'link-btn', onclick: function () { ctx.openDetail(m.id); } }, m.name),
                h('div', { 'class': 'sub' }, m.email || '')));
          } },
          { label: '等级 / 鸡腿', cls: 'nowrap', render: function (m) { return [lvBadge(m.level), ' ', h('span', { 'class': 'num' }, num(m.coin))]; } },
          { label: '星辰', cls: 'num', render: function (m) { return num(m.stardust); } },
          { label: '帖子 / 评论', cls: 'num', render: function (m) { return num(m.n_post) + ' / ' + num(m.n_comment); } },
          { label: '角色', render: function (m) {
            var rs = str(m.roles).split(',').filter(Boolean);
            return rs.length ? h('span', { 'class': 'badges' }, rs.map(function (x) { return badge(x, 'blue'); })) : h('span', { 'class': 'faint' }, '—');
          } },
          { label: '状态', render: function (m) { var st = memberStatus(m); return st.childNodes.length ? st : h('span', { 'class': 'badge green' }, '正常'); } },
          { label: '注册', cls: 'nowrap', render: function (m) { return [timeEl(m.created_at), m.register_ip ? h('div', { 'class': 'sub mono' }, m.register_ip) : null]; } },
          { label: '最近活跃', cls: 'nowrap', render: function (m) { return timeEl(m.last_active_at); } }
        ],
        onDetail: function (id, hooks) { memberDrawer(id, hooks); }
      });
    }
  });

  function manage(uidNum, payload) {
    return POST('/api/admin/manage', Object.assign({ target: { uid: Number(uidNum) } }, payload));
  }

  function memberDrawer(id, hooks) {
    hooks = hooks || {};
    var d = Drawer.open({ title: '用户 #' + id, wide: true, onClose: hooks.onClose });
    var tab = 'profile';
    function changed() { if (hooks.onChanged) hooks.onChanged(); load(); }
    function load() {
      replace(d.body, loadingInline());
      Promise.all([GET('/members/' + encodeURIComponent(id)), GET('/api/admin/target', { uid: id })]).then(function (rs) {
        if (!d.alive) return;
        render(rs[0].data || {}, rs[1]);
      }, function (e) {
        if (!d.alive) return;
        replace(d.body, errorState(e, load));
      });
    }
    function render(data, target) {
      var m = data.member || {}, tm = target.member || {};
      var roles = data.roles || [], signins = data.signins || [], related = data.related || [], risk = data.risk || [];
      var suspended = isSuspended(tm.suspended_until || m.suspended_until);
      d.setTitle(m.name || ('用户 #' + id));
      d.setSub('UID ' + m.id, lvBadge(m.level), roles.map(function (r) { return badge(r.display_text || r.name, 'blue'); }),
        suspended ? h('span', { 'class': 'badge red', title: fmtAbs(tm.suspended_until || m.suspended_until) }, '禁言至 ' + fmtDate(toDate(tm.suspended_until || m.suspended_until))) : null,
        m.hide_all ? badge('内容已隐藏', '', 'eyeOff') : null);

      var panels = {
        profile: function () { return profilePanel(m, roles); },
        manage: function () { return managePanel(m, tm, target, signins, suspended); },
        access: function () { return accessPanel(m, signins, related); },
        risk: function () { return riskPanel(risk); },
        content: function () { return contentPanel(m, data.posts || [], data.comments || []); }
      };
      var panelBox = h('div', { role: 'tabpanel', style: { 'padding-top': '16px' } });
      var tb = tabs([
        { key: 'profile', label: '资料' },
        { key: 'manage', label: '管理操作' },
        { key: 'access', label: '登录与关联', count: related.length || null },
        { key: 'risk', label: '风控记录', count: risk.length || null },
        { key: 'content', label: '内容' }
      ], function (k) { tab = k; replace(panelBox, panels[k]()); }, tab);
      replace(panelBox, panels[tab]());
      replace(d.body,
        h('div', { 'class': 'row', style: { gap: '14px', 'margin-bottom': '14px', 'flex-wrap': 'nowrap' } }, avatar(m.id, m.name, 'lg'),
          h('div', { 'class': 'grow' },
            h('div', { style: { 'font-weight': '650', 'font-size': '16px' } }, m.name),
            h('div', { 'class': 'muted small' }, m.email || '无邮箱', ' · 注册于 ', timeEl(m.created_at), ' · 最近活跃 ', timeEl(m.last_active_at)))),
        tb, panelBox);
      d.foot.hidden = false;
      replace(d.foot,
        h('a', { 'class': 'btn', href: '/space/' + m.id, target: '_blank', rel: 'noopener' }, icon('external'), '用户主页'),
        h('a', { 'class': 'btn btn-ghost', href: '#/posts?author=' + m.id }, '帖子'),
        h('a', { 'class': 'btn btn-ghost', href: '#/comments?author=' + m.id }, '评论'),
        h('a', { 'class': 'btn btn-ghost', href: '#/risk-events?member=' + m.id }, '风控日志'));
    }

    function profilePanel(m, roles) {
      return h('div', { 'class': 'stack' },
        h('div', { 'class': 'kv-cols' },
          kvItem('UID', String(m.id)), kvItem('邮箱', m.email || '—'),
          kvItem('等级', ['Lv' + (m.level || 0)]), kvItem('鸡腿', num(m.coin)),
          kvItem('星辰', num(m.stardust)), kvItem('帖子 / 评论', num(m.n_post) + ' / ' + num(m.n_comment)),
          kvItem('粉丝 / 关注', num(m.n_fans) + ' / ' + num(m.n_follows)),
          kvItem('注册 IP', m.register_ip ? h('span', { 'class': 'mono' }, m.register_ip) : h('span', { 'class': 'faint' }, '未记录')),
          kvItem('注册时间', [fmtAbs(m.created_at), ' （', accountAge(m.created_at), '）']),
          kvItem('最近活跃', timeEl(m.last_active_at)),
          kvItem('两步验证', m.otp_enabled ? badge('已开启', 'green') : badge('未开启')),
          kvItem('Telegram', m.telegram_id ? h('span', { 'class': 'mono' }, String(m.telegram_id)) : '未绑定'),
          kvItem('邀请人', m.invited_by ? memberLink(m.invited_by, m.invited_by_name || ('#' + m.invited_by)) : '—'),
          kvItem('活跃会话', num(m.sessions) + ' 个'),
          kvItem('角色', roles.length ? h('span', { 'class': 'badges' }, roles.map(function (r) { return badge(r.display_text || r.name, 'blue'); })) : '普通用户'),
          kvItem('管理员标记', m.is_admin ? badge('是', 'blue') : '否')),
        m.bio ? h('div', null, h('div', { 'class': 'section-title' }, '个人简介'), h('p', { style: { 'white-space': 'pre-wrap', 'overflow-wrap': 'anywhere' } }, m.bio)) : null);
    }

    function managePanel(m, tm, target, signins, suspended) {
      var box = h('div');
      /* coins */
      var cDiff = input({ type: 'number', step: 1, inputmode: 'numeric', placeholder: '如 10 或 -10' });
      var cReason = input({ placeholder: '将显示在用户的鸡腿记录和公开处罚记录中', maxlength: 100 });
      var fCoin = field('鸡腿变动', cDiff, { help: '当前 ' + num(tm.coin !== undefined ? tm.coin : m.coin) + '，正数增加，负数扣除' });
      var fReason = field('理由', cReason, { help: '留空则记为“管理员调整”' });
      var coinErr = formErrorBox();
      var coinBtn = btn('调整鸡腿', { type: 'submit', cls: 'btn-primary', icon: 'coin' });
      var coinForm = h('form', { 'class': 'stack', novalidate: true }, coinErr.el, h('div', { 'class': 'form-grid' }, fCoin, fReason), h('div', { 'class': 'form-actions' }, coinBtn));
      coinForm.addEventListener('submit', function (e) {
        e.preventDefault();
        coinErr.hide(); setFieldError(fCoin, '');
        var n = Number(cDiff.value);
        if (!cDiff.value || !Number.isInteger(n) || n === 0) { setFieldError(fCoin, '请输入非零整数'); cDiff.focus(); return; }
        busy(coinBtn, function () {
          return manage(m.id, { coin: { coin_diff: n, reason: cReason.value.trim() } }).then(function () { toast('鸡腿已' + (n > 0 ? '增加 ' : '扣除 ') + Math.abs(n)); changed(); });
        }).catch(function (err) { coinErr.show(errMsg(err)); });
      });

      /* stardust */
      var sDiff = input({ type: 'number', step: 1, inputmode: 'numeric', placeholder: '如 5 或 -5' });
      var fStar = field('星辰变动', sDiff, { help: '当前 ' + num(tm.stardust !== undefined ? tm.stardust : m.stardust) });
      var starErr = formErrorBox();
      var starBtn = btn('调整星辰', { type: 'submit' });
      var starForm = h('form', { 'class': 'stack', novalidate: true }, starErr.el, h('div', { 'class': 'form-grid' }, fStar, h('div', { 'class': 'field' }, h('span', { 'class': 'label label-spacer', 'aria-hidden': 'true' }, '\u00a0'), h('div', null, starBtn))));
      starForm.addEventListener('submit', function (e) {
        e.preventDefault();
        starErr.hide(); setFieldError(fStar, '');
        var n = Number(sDiff.value);
        if (!sDiff.value || !Number.isInteger(n) || n === 0) { setFieldError(fStar, '请输入非零整数'); sDiff.focus(); return; }
        busy(starBtn, function () {
          return manage(m.id, { stardust: { stardust_diff: n } }).then(function () { toast('星辰已调整'); changed(); });
        }).catch(function (err) { starErr.show(errMsg(err)); });
      });

      /* suspension */
      var days = select([[1, '1 天'], [3, '3 天'], [7, '7 天'], [14, '14 天'], [30, '30 天'], [90, '90 天'], [365, '1 年'], [3650, '10 年']], 7);
      var susBtn = btn(suspended ? '重新设置禁言' : '禁言', { cls: 'btn-danger', icon: 'ban' });
      susBtn.addEventListener('click', function () {
        var n = Number(days.value);
        confirmBox({ title: '禁言 ' + m.name + '？', message: '禁言 ' + days.options[days.selectedIndex].text + '，期间无法发帖和评论。该操作会记录在公开处罚记录中。', danger: true, okText: '确认禁言' }).then(function (ok) {
          if (!ok) return;
          busy(susBtn, function () { return manage(m.id, { suspend: { status: true, value: n } }).then(function () { toast('已禁言 ' + n + ' 天'); changed(); }); })
            .catch(function (err) { toast(errMsg(err), 'error'); });
        });
      });
      var liftBtn = suspended ? btn('解除禁言', { icon: 'check' }) : null;
      if (liftBtn) liftBtn.addEventListener('click', function () {
        busy(liftBtn, function () { return manage(m.id, { suspend: { status: false, value: 0 } }).then(function () { toast('已解除禁言'); changed(); }); })
          .catch(function (err) { toast(errMsg(err), 'error'); });
      });
      var until = tm.suspended_until || m.suspended_until;
      var susBox = h('div', { 'class': 'stack' },
        suspended ? callout('danger', '禁言中', ['解除时间：', fmtAbs(until), '（', fmtRel(until), '）']) : h('p', { 'class': 'muted small' }, '当前未被禁言。'),
        h('div', { 'class': 'row' }, h('div', { style: { width: '140px' } }, field('禁言时长', days)), h('div', { 'class': 'row', style: { 'align-self': 'flex-end' } }, susBtn, liftBtn)));

      /* hide all content */
      var hideSw = switchEl('隐藏该用户的全部内容', '开启后其帖子和评论对其他用户隐藏（不删除，可随时恢复）', tm.hide_all !== undefined ? tm.hide_all : m.hide_all);
      hideSw._input.addEventListener('change', function () {
        var on = hideSw._input.checked;
        hideSw._input.checked = !on;
        confirmBox({ title: on ? '隐藏全部内容？' : '取消隐藏？', message: on ? '该用户的所有帖子与评论将对其他用户隐藏。' : '该用户的内容将恢复可见。', danger: on, okText: on ? '隐藏' : '恢复可见' }).then(function (ok) {
          if (!ok) return;
          hideSw._input.disabled = true;
          manage(m.id, { hideComment: { status: on } }).then(function () { toast(on ? '已隐藏全部内容' : '已恢复内容可见'); changed(); },
            function (err) { hideSw._input.disabled = false; toast(errMsg(err), 'error'); });
        });
      });

      /* roles (site owner only) */
      var rolesBox = null;
      if (ME.creater) {
        var have = (tm.roles || []).map(function (r) { return typeof r === 'string' ? r : r.name; });
        rolesBox = h('div', { 'class': 'chips', role: 'group', 'aria-label': '角色' }, (target.roles || []).map(function (r) {
          var on = have.indexOf(r.name) >= 0;
          var b = h('button', { type: 'button', 'class': 'chip-btn', 'aria-pressed': on ? 'true' : 'false', title: (on ? '移除' : '授予') + '角色：' + r.display_text }, on ? '✓ ' : '+ ', r.display_text);
          b.addEventListener('click', function () {
            var risky = r.name === 'creater' || r.name === 'admin';
            confirmBox({ title: (on ? '移除' : '授予') + '角色「' + r.display_text + '」？', message: risky ? '这是管理类角色，会' + (on ? '收回' : '赋予') + '该用户的后台管理权限。' : '', danger: risky, okText: on ? '移除' : '授予' }).then(function (ok) {
              if (!ok) return;
              busy(b, function () { return manage(m.id, { role: { name: r.name, status: !on } }).then(function () { toast('角色已更新'); changed(); }); })
                .catch(function (err) { toast(errMsg(err), 'error'); });
            });
          });
          return b;
        }));
      }

      /* account actions */
      function accountAction(action, label, okMsg, confirmOpts, button) {
        confirmBox(confirmOpts).then(function (ok) {
          if (!ok) return;
          var second = confirmOpts.second ? confirmBox(confirmOpts.second) : Promise.resolve(true);
          second.then(function (ok2) {
            if (!ok2) return;
            busy(button, function () {
              return POST('/members/' + m.id + '/action', { action: action }).then(function () { toast(okMsg); changed(); });
            }).catch(function (err) { toast(errMsg(err), 'error'); });
          });
        });
      }
      var outBtn = btn('强制下线', { icon: 'logout' });
      outBtn.addEventListener('click', function () { accountAction('logout_all', '强制下线', '已注销该用户的全部会话', { title: '强制下线？', message: '将注销该用户在所有设备上的登录（当前 ' + num(m.sessions) + ' 个会话），需要重新登录。', okText: '强制下线' }, outBtn); });
      var otpBtn = btn('重置两步验证', { icon: 'key' });
      otpBtn.addEventListener('click', function () { accountAction('reset_otp', '重置两步验证', '已重置两步验证', { title: '重置两步验证？', message: m.otp_enabled ? '将关闭该用户的两步验证并清除密钥，适用于用户丢失验证器的情况。' : '该用户当前未开启两步验证。仍要执行重置吗？', okText: '重置', danger: true }, otpBtn); });
      var wipeBtn = btn('删除全部内容', { cls: 'btn-soft-danger', icon: 'trash' });
      wipeBtn.addEventListener('click', function () {
        accountAction('delete_content', '删除全部内容', '已删除该用户的全部帖子与评论', {
          title: '删除 ' + m.name + ' 的全部内容？', danger: true, okText: '继续',
          message: '将删除该用户的全部帖子（' + num(m.n_post) + '）与评论（' + num(m.n_comment) + '），通常用于清理垃圾广告账号。',
          second: { title: '再次确认：删除全部内容', danger: true, okText: '永久删除', requireText: m.name, message: '此操作会批量删除大量内容，且没有一键恢复。' }
        }, wipeBtn);
      });

      /* IP ban shortcut */
      var ips = [];
      if (m.register_ip) ips.push(m.register_ip);
      signins.forEach(function (sg) { if (sg.ip && ips.indexOf(sg.ip) < 0) ips.push(sg.ip); });
      var ipSel = ips.length ? select(ips.map(function (ip) { return [ip, ip + (ip === m.register_ip ? '（注册 IP）' : '')]; }), ips[0]) : null;
      var banBtn = btn('封禁 IP…', { icon: 'ban' });
      banBtn.disabled = !ips.length;
      banBtn.addEventListener('click', function () { ipBanDialog({ cidr: ipSel ? ipSel.value : '', reason: '用户 ' + m.name + '（UID ' + m.id + '）' }); });

      add(box,
        section('鸡腿', [coinForm]),
        section('星辰', [starForm]),
        section('禁言', [susBox]),
        section('内容可见性', [hideSw]),
        rolesBox ? section('角色', [h('p', { 'class': 'small muted', style: { 'margin-bottom': '8px' } }, '点击切换。仅站长可以修改角色。'), rolesBox]) : null,
        section('账号', [h('div', { 'class': 'btn-group' }, outBtn, otpBtn, wipeBtn)]),
        section('封禁 IP', [ips.length ? h('div', { 'class': 'row' }, h('div', { style: { 'min-width': '200px' } }, ipSel), banBtn) : h('p', { 'class': 'muted small' }, '没有该用户的 IP 记录。')]),
        h('p', { 'class': 'small faint' }, '鸡腿、星辰、禁言、隐藏与角色变更会记录在 ', h('a', { href: '/ruling', target: '_blank', rel: 'noopener' }, '公开处罚记录'), ' 中。'));
      return box;
    }

    function accessPanel(m, signins, related) {
      var signTable = signins.length ? h('div', { 'class': 'table-wrap', style: { border: '1px solid var(--border)', 'border-radius': '8px' } },
        h('table', { 'class': 'data' },
          h('thead', null, h('tr', null, h('th', { scope: 'col' }, 'IP'), h('th', { scope: 'col' }, '时间'), h('th', { scope: 'col', 'class': 'col-actions' }, h('span', { 'class': 'sr-only' }, '操作')))),
          h('tbody', null, signins.map(function (sg) {
            return h('tr', null, h('td', { 'class': 'mono' }, sg.ip), h('td', { 'class': 'nowrap' }, timeEl(sg.created_at)),
              h('td', { 'class': 'col-actions' },
                h('a', { 'class': 'btn btn-xs btn-ghost', href: '#/members?q=' + encodeURIComponent(sg.ip) }, '同 IP 用户'),
                h('button', { type: 'button', 'class': 'btn btn-xs btn-ghost', onclick: function () { ipBanDialog({ cidr: sg.ip, reason: '用户 ' + m.name + ' 登录 IP' }); } }, icon('ban'), '封禁')));
          })))) : h('p', { 'class': 'muted' }, '没有登录记录。');
      var relList = related.length ? h('ul', { 'class': 'list' }, related.map(function (r) {
        return h('li', null, avatar(r.id, r.name),
          h('div', { 'class': 'li-main' },
            h('div', { 'class': 'row', style: { gap: '6px' } }, memberLink(r.id, r.name), isSuspended(r.suspended_until) ? badge('禁言中', 'red') : null),
            h('div', { 'class': 'li-sub' }, '共用 IP：', (r.shared_ips || []).map(function (ip) { return h('span', { 'class': 'mono' }, ip); }))),
          h('span', { 'class': 'li-side' }, 'UID ' + r.id, h('div', null, timeEl(r.created_at))));
      })) : h('p', { 'class': 'muted' }, '没有发现共用注册或登录 IP 的其他账号。');
      return h('div', null,
        section('最近登录（最多 20 条）', [signTable]),
        section('关联账号', [h('p', { 'class': 'small muted', style: { 'margin-bottom': '6px' } }, '与该用户共用过注册 IP 或登录 IP 的账号，可能是小号或同一网络下的用户。'), relList]));
    }

    function riskPanel(risk) {
      if (!risk.length) return stateBox('success', '没有风控记录');
      return h('ul', { 'class': 'list' }, risk.map(function (e) {
        return h('li', null,
          h('div', { 'class': 'li-main' },
            h('div', { 'class': 'row', style: { gap: '6px' } }, kindBadge(e.kind), actBadge(e.action),
              e.target_type === 'post' && e.target_id ? h('button', { type: 'button', 'class': 'btn btn-xs btn-ghost', onclick: function () { openPost(e.target_id); } }, '帖子 #' + e.target_id) : null),
            e.detail ? h('div', { 'class': 'small', style: { 'margin-top': '3px', 'overflow-wrap': 'anywhere' } }, e.detail) : null),
          h('span', { 'class': 'li-side' }, timeEl(e.created_at), e.ip ? h('div', { 'class': 'mono' }, e.ip) : null));
      }));
    }

    function contentPanel(m, posts, comments) {
      var pl = posts.length ? h('ul', { 'class': 'list' }, posts.map(function (p) {
        return h('li', null, h('div', { 'class': 'li-main' },
          h('button', { type: 'button', 'class': 'link-btn plain li-title', onclick: function () { openPost(p.id); } }, p.title),
          h('div', { 'class': 'li-sub' }, timeEl(p.created_at), '评论 ' + num(p.comment_count), p.pending ? badge('待审核', 'orange') : null, p.deleted ? badge('已删除', 'red') : null)));
      })) : h('p', { 'class': 'muted' }, '没有发过帖子。');
      var cl = comments.length ? h('ul', { 'class': 'list' }, comments.map(function (c) {
        return h('li', null, h('div', { 'class': 'li-main' },
          h('div', { 'class': 'small', style: { 'overflow-wrap': 'anywhere' } }, c.excerpt || h('span', { 'class': 'faint' }, '（无文字）')),
          h('div', { 'class': 'li-sub' }, h('a', { href: postURL(c.post_id, c.floor), target: '_blank', rel: 'noopener' }, (c.post_title || '#' + c.post_id) + ' #' + c.floor), timeEl(c.created_at),
            c.hidden ? badge('已隐藏') : null, c.pending ? badge('待审核', 'orange') : null, c.deleted ? badge('已删除', 'red') : null)));
      })) : h('p', { 'class': 'muted' }, '没有发过评论。');
      return h('div', null,
        section('最近帖子', [pl], [h('a', { 'class': 'btn btn-xs btn-ghost', href: '#/posts?author=' + m.id }, '全部')]),
        section('最近评论', [cl], [h('a', { 'class': 'btn btn-xs btn-ghost', href: '#/comments?author=' + m.id }, '全部')]));
    }
    load();
  }

  /* =====================================================================
   * Generic CRUD resources (运营)
   * ===================================================================== */
  function linkCell(url) {
    if (!url) return h('span', { 'class': 'faint' }, '—');
    var safe = /^(https?:\/\/|\/(?!\/))/i.test(url);
    return safe ? h('a', { href: url, target: '_blank', rel: 'noopener noreferrer', 'class': 'small', style: { 'overflow-wrap': 'anywhere' } }, url) : h('span', { 'class': 'small mono' }, url);
  }
  function thumb(url, wide) {
    if (!url) return h('span', { 'class': 'thumb' + (wide ? ' wide' : '') });
    var img = h('img', { 'class': 'thumb' + (wide ? ' wide' : ''), src: url, alt: '', loading: 'lazy' });
    img.addEventListener('error', function () { img.style.visibility = 'hidden'; });
    return img;
  }
  function yesNo(v, yes, no) { return v ? badge(yes || '是', 'green', 'check') : badge(no || '否'); }

  var RESOURCES = {
    categories: {
      title: '版块', noun: '版块', key: 'key', keyText: true,
      desc: '管理论坛版块的名称、图标、描述、可见范围与发帖费用。标识（key）同时是版块的 URL，创建后不能修改；还有帖子的版块无法删除。',
      fields: [
        { name: 'key', label: '标识', type: 'key', required: true, placeholder: '如 tech', help: '小写字母、数字和 -，最多 32 位；用作版块 URL，创建后不可修改' },
        { name: 'cn_text', label: '名称', type: 'text', required: true, max: 16, placeholder: '如 技术' },
        { name: 'icon', label: '图标名', type: 'text', max: 64, help: '前台使用的图标名称，如 tea、formula' },
        { name: 'sort', label: '排序', type: 'int', help: '数字越小越靠前' },
        { name: 'description', label: '描述', type: 'textarea', max: 500, span: true },
        { name: 'post_fee', label: '发帖费用', type: 'int', help: '在该版块发帖需消耗的鸡腿，0 为免费' },
        { name: 'show_in_nav', label: '在导航栏显示', type: 'bool', def: true },
        { name: 'show_in_index', label: '在首页信息流显示', type: 'bool', def: true },
        { name: 'customizable', label: '允许用户自定义', type: 'bool', help: '用户可以自行选择是否在首页显示该版块' },
        { name: 'login_required', label: '登录后才能查看', type: 'bool' },
        { name: 'admin_only', label: '仅管理员可发帖', type: 'bool' }
      ],
      columns: [
        { label: '排序', cls: 'num', render: function (c) { return String(c.sort); } },
        { label: '版块', render: function (c) { return [h('b', null, c.cn_text), h('div', { 'class': 'sub' }, h('span', { 'class': 'mono' }, c.key), c.icon ? h('span', null, '图标 ', h('span', { 'class': 'mono' }, c.icon)) : null)]; } },
        { label: '描述', cls: 'text-cell', render: function (c) { return c.description ? h('span', { 'class': 'small muted' }, c.description) : h('span', { 'class': 'faint' }, '—'); } },
        { label: '可见性', render: function (c) {
          return h('span', { 'class': 'badges' }, c.show_in_nav ? badge('导航', 'blue') : null, c.show_in_index ? badge('首页', 'blue') : null,
            c.customizable ? badge('可自定义', 'violet') : null, c.login_required ? badge('需登录', 'orange') : null, c.admin_only ? badge('仅管理员发帖', 'red') : null);
        } },
        { label: '发帖费用', cls: 'num', render: function (c) { return c.post_fee ? num(c.post_fee) + ' 鸡腿' : '免费'; } },
        { label: '帖子', cls: 'nowrap', render: function (c) { return h('a', { href: '#/posts?category=' + encodeURIComponent(c.key), 'class': 'small' }, '查看帖子'); } }
      ]
    },
    'friend-links': {
      title: '友情链接', noun: '友链', key: 'id',
      desc: '友情链接显示在友链页面；勾选“显示在页脚”后同时出现在全站页脚。',
      fields: [
        { name: 'name', label: '名称', type: 'text', required: true, max: 64 },
        { name: 'url', label: '链接地址', type: 'url', required: true, placeholder: 'https://example.com' },
        { name: 'icon', label: '图标', type: 'image', required: true, placeholder: 'https://example.com/favicon.png', help: '图片地址，http(s):// 或站内 / 开头的路径' },
        { name: 'sort', label: '排序', type: 'int', help: '数字越小越靠前' },
        { name: 'in_footer', label: '显示在页脚', type: 'bool' }
      ],
      columns: [
        { label: '图标', render: function (r) { return thumb(r.icon); } },
        { label: '名称', render: function (r) { return [h('b', null, r.name), h('div', { 'class': 'sub' }, linkCell(r.url))]; } },
        { label: '页脚', render: function (r) { return yesNo(r.in_footer, '显示', '不显示'); } },
        { label: '排序', cls: 'num', render: function (r) { return String(r.sort); } }
      ]
    },
    providers: {
      title: '合作商家', noun: '商家', key: 'id',
      desc: '显示在“商家合作”页面的合作商家，可关联一个站内用户作为商家账号。',
      fields: [
        { name: 'name', label: '商家名称', type: 'text', required: true, max: 64 },
        { name: 'member_id', label: '关联用户 UID', type: 'int', help: '可选，留空或 0 表示不关联' },
        { name: 'logo', label: 'Logo', type: 'image', required: true, placeholder: 'https://example.com/logo.png', help: '图片地址，http(s):// 或站内 / 开头的路径', span: true },
        { name: 'sort', label: '排序', type: 'int', help: '数字越小越靠前' }
      ],
      columns: [
        { label: 'Logo', render: function (r) { return thumb(r.logo, true); } },
        { label: '名称', render: function (r) { return h('b', null, r.name); } },
        { label: '关联用户', render: function (r) { return r.member_id ? memberLink(r.member_id, 'UID ' + r.member_id) : h('span', { 'class': 'faint' }, '未关联'); } },
        { label: '排序', cls: 'num', render: function (r) { return String(r.sort); } }
      ]
    },
    promotions: {
      title: '广告', noun: '广告', key: 'id',
      desc: '站内推广位的图片广告。停用的广告保留配置但不会展示。',
      fields: [
        { name: 'title', label: '标题', type: 'text', required: true, max: 64 },
        { name: 'target', label: '跳转链接', type: 'url', required: true, placeholder: 'https://example.com' },
        { name: 'img', label: '图片', type: 'image', required: true, placeholder: 'https://example.com/banner.png', help: '图片地址，http(s):// 或站内 / 开头的路径', span: true },
        { name: 'sort', label: '排序', type: 'int', help: '数字越小越靠前' },
        { name: 'enabled', label: '启用', type: 'bool', def: true }
      ],
      columns: [
        { label: '图片', render: function (r) { return thumb(r.img, true); } },
        { label: '标题', render: function (r) { return [h('b', null, r.title), h('div', { 'class': 'sub' }, linkCell(r.target))]; } },
        { label: '状态', render: function (r) { return r.enabled ? badge('启用中', 'green', 'check') : badge('已停用'); } },
        { label: '排序', cls: 'num', render: function (r) { return String(r.sort); } }
      ]
    }
  };
  var ICON_OF = { categories: 'folder', 'friend-links': 'link', providers: 'store', promotions: 'megaphone' };

  function validLinkClient(v) { return /^\/(?!\/)/.test(v) || /^https?:\/\/[^\s/]+/i.test(v); }

  function crudPage(resKey) {
    var R = RESOURCES[resKey];
    return function (el) {
      var addBtn = btn('新建' + R.noun, { cls: 'btn-primary', icon: 'plus', onClick: function () { openForm(null); } });
      var countPill = h('span', { 'class': 'count-pill', hidden: true });
      el.appendChild(pageHead(R.title, R.desc, [addBtn], countPill));
      var body = h('div');
      el.appendChild(h('div', { 'class': 'card table-card' }, body));
      var loaded = false;
      function load() {
        if (loaded) body.classList.add('refreshing'); else replace(body, loadingRows(5, 4));
        return GET('/' + resKey).then(function (res) {
          if (!el.isConnected) return;
          loaded = true;
          body.classList.remove('refreshing');
          var list = res.data || [];
          countPill.hidden = false; countPill.textContent = String(list.length);
          if (!list.length) { replace(body, stateBox('empty', '还没有' + R.noun, '点击右上角“新建' + R.noun + '”添加第一条。', btn('新建' + R.noun, { icon: 'plus', onClick: function () { openForm(null); } }))); return; }
          replace(body, h('div', { 'class': 'table-wrap' }, h('table', { 'class': 'data' },
            h('thead', null, h('tr', null, R.columns.map(function (c) { return h('th', { scope: 'col', 'class': c.cls || null }, c.label); }), h('th', { scope: 'col', 'class': 'col-actions' }, '操作'))),
            h('tbody', null, list.map(function (row) {
              var name = row.name || row.title || row.cn_text || row[R.key];
              return h('tr', null, R.columns.map(function (c) { return h('td', { 'class': c.cls || null }, c.render(row)); }),
                h('td', { 'class': 'col-actions' },
                  h('button', { type: 'button', 'class': 'btn btn-xs', 'aria-label': '编辑 ' + name, onclick: function () { openForm(row); } }, icon('edit'), '编辑'), ' ',
                  h('button', { type: 'button', 'class': 'btn btn-xs btn-soft-danger', 'aria-label': '删除 ' + name, onclick: function (e) { del(row, name, e.currentTarget); } }, icon('trash'), '删除')));
            })))));
        }, function (e) { body.classList.remove('refreshing'); replace(body, errorState(e, load)); });
      }
      function del(row, name, button) {
        confirmBox({ title: '删除' + R.noun + '「' + name + '」？', message: '删除后无法恢复。', danger: true, okText: '删除' }).then(function (ok) {
          if (!ok) return;
          busy(button, function () {
            return DEL('/' + resKey + '/' + encodeURIComponent(row[R.key])).then(function () {
              toast('已删除' + R.noun + '「' + name + '」');
              if (resKey === 'categories') getCategories(true);
              load();
            });
          }).catch(function (e) { toast(errMsg(e), 'error'); });
        });
      }
      function openForm(row) {
        var editing = !!row;
        var d = Drawer.open({ title: (editing ? '编辑' : '新建') + R.noun, sub: editing ? (row.name || row.title || row.cn_text) : null });
        var fe = formErrorBox();
        var F = {};
        var grid = h('div', { 'class': 'form-grid' });
        R.fields.forEach(function (f) {
          var v = row ? row[f.name] : (f.def !== undefined ? f.def : (f.type === 'int' ? 0 : f.type === 'bool' ? false : ''));
          var ctl, fieldEl;
          if (f.type === 'bool') {
            ctl = switchEl(f.label, f.help || '', !!v);
            fieldEl = h('div', { 'class': 'field' }, ctl);
            fieldEl._input = ctl._input; fieldEl._err = h('div', { 'class': 'err', hidden: true });
            fieldEl.appendChild(fieldEl._err);
            F[f.name] = { f: f, input: ctl._input, field: fieldEl };
          } else {
            if (f.type === 'textarea') ctl = textarea({ value: str(v), maxlength: f.max || null, rows: 3 });
            else if (f.type === 'int') ctl = input({ type: 'number', step: 1, value: v === null || v === undefined ? '' : String(v), inputmode: 'numeric' });
            else ctl = input({ value: str(v), maxlength: f.max || null, placeholder: f.placeholder || null, readOnly: f.type === 'key' && editing, spellcheck: f.type === 'url' || f.type === 'image' || f.type === 'key' ? 'false' : null, autocapitalize: f.type === 'key' ? 'off' : null });
            var help = f.help;
            if (f.type === 'key' && editing) help = '标识创建后不可修改';
            var wrap = null;
            if (f.type === 'image') {
              var prev = h('img', { 'class': 'thumb-lg', alt: '图片预览', hidden: true });
              prev.addEventListener('error', function () { prev.hidden = true; });
              prev.addEventListener('load', function () { prev.hidden = false; });
              var upd = function () { var u = ctl.value.trim(); if (u && validLinkClient(u)) prev.src = u; else { prev.hidden = true; prev.removeAttribute('src'); } };
              ctl.addEventListener('change', upd);
              ctl.addEventListener('blur', upd);
              upd();
              wrap = h('div', { 'class': 'stack', style: { gap: '8px' } }, ctl, prev);
            }
            fieldEl = field(f.label, ctl, { required: f.required, help: help, span: f.span || f.type === 'textarea', wrap: wrap });
            F[f.name] = { f: f, input: ctl, field: fieldEl };
          }
          grid.appendChild(fieldEl);
        });
        var saveBtn = btn(editing ? '保存' : '创建', { type: 'submit', cls: 'btn-primary' });
        var form = h('form', { 'class': 'stack', novalidate: true }, fe.el, grid);
        form.addEventListener('submit', submit);
        replace(d.body, form);
        d.foot.hidden = false;
        replace(d.foot, saveBtn, btn('取消', { onClick: function () { Drawer.close(); } }));
        saveBtn.addEventListener('click', function (e) { e.preventDefault(); submit(e); });
        function submit(e) {
          if (e) e.preventDefault();
          fe.hide();
          var body = {}, bad = null;
          if (!R.keyText && editing) body[R.key] = row[R.key];
          R.fields.forEach(function (f) {
            var x = F[f.name];
            setFieldError(x.field, '');
            if (f.type === 'bool') { body[f.name] = x.input.checked; return; }
            var v = x.input.value.trim();
            var err = '';
            if (f.required && !v) err = '请填写' + f.label;
            else if (f.type === 'key' && !/^[a-z0-9][a-z0-9-]{0,31}$/.test(v)) err = '只能包含小写字母、数字和 -，且不能以 - 开头';
            else if ((f.type === 'url' || f.type === 'image') && v && !validLinkClient(v)) err = '必须是 http(s):// 或 / 开头的地址';
            else if (f.type === 'int' && v && !/^-?\d+$/.test(v)) err = '请输入整数';
            else if (f.max && v.length > f.max) err = '不能超过 ' + f.max + ' 个字符';
            if (err) { setFieldError(x.field, err); if (!bad) bad = x.input; }
            body[f.name] = f.type === 'int' ? (v === '' ? 0 : Number(v)) : v;
          });
          if (bad) { bad.focus(); return; }
          busy(saveBtn, function () {
            return POST('/' + resKey, body).then(function () {
              toast(R.noun + (editing ? '已保存' : '已创建'));
              if (resKey === 'categories') getCategories(true);
              Drawer.close();
              load();
            });
          }).catch(function (err) {
            var m = errMsg(err), match = /^([a-z_]+) /.exec(m);
            if (match && F[match[1]]) {
              setFieldError(F[match[1]].field, m.replace(match[1] + ' ', F[match[1]].f.label));
              F[match[1]].input.focus();
            } else if (/^key /.test(m) && F.key) setFieldError(F.key.field, m);
            else fe.show(m);
          });
        }
      }
      load();
    };
  }
  Object.keys(RESOURCES).forEach(function (k) { route(k, { title: RESOURCES[k].title, render: crudPage(k) }); });

  /* =====================================================================
   * 风控策略 Risk config
   * ===================================================================== */
  var RISK_GROUPS = [
    { title: '新用户限制', icon: 'user', desc: '注册时间较短的账号最容易被用来发垃圾广告，这里的规则只对“新用户”生效。', fields: [
      { k: 'new_user_hours', label: '新用户期限', unit: '小时', help: '注册时间不足该时长的账号按新用户处理。设为 0 将关闭本组全部规则。' },
      { k: 'new_user_wait_minutes', label: '注册后静默期', unit: '分钟', help: '注册后的这段时间内不能发帖或评论。0 表示不限制。' },
      { k: 'new_user_posts_per_day', label: '每日发帖上限', unit: '帖', help: '新用户每天最多可发的主题帖数量。0 表示不限制。' },
      { k: 'new_user_comments_hour', label: '每小时评论上限', unit: '条', help: '新用户每小时最多可发的评论数量。0 表示不限制。' },
      { k: 'new_user_review', label: '新用户内容先审后发', type: 'bool', help: '开启后新用户的帖子和评论进入审核队列，审核通过才公开。' }] },
    { title: '等级与链接', icon: 'link', desc: '按用户等级限制送审与外链，等级由鸡腿数量决定（Lv0–Lv6）。', fields: [
      { k: 'review_below_level', label: '低等级内容送审', type: 'level', help: '低于所选等级的用户发布的内容需要审核。选择“关闭”则不启用。' },
      { k: 'link_level', label: '外链限制等级', type: 'level', help: '低于所选等级的用户发布内容时，链接数量受下方“最多链接数”限制。' },
      { k: 'max_links', label: '最多链接数', unit: '个', help: '受限用户单条内容最多可包含的链接数，超出后内容送审。' }] },
    { title: '频率与重复内容', icon: 'clock', desc: '对所有用户生效（管理员除外），用来抑制刷屏。', fields: [
      { k: 'post_interval_sec', label: '发帖间隔', unit: '秒', help: '同一用户两次发帖之间的最短间隔。0 表示不限制。' },
      { k: 'comment_interval_sec', label: '评论间隔', unit: '秒', help: '同一用户两次评论之间的最短间隔。0 表示不限制。' },
      { k: 'posts_per_day', label: '每日发帖上限', unit: '帖', help: '每个用户每天最多可发的主题帖数量。0 表示不限制。' },
      { k: 'duplicate_minutes', label: '重复内容检测窗口', unit: '分钟', help: '同一用户在该时间内发布完全相同的内容会被拦截。0 表示关闭。' }] },
    { title: '注册与登录', icon: 'shield', desc: '限制批量注册与暴力破解。', fields: [
      { k: 'register_per_ip_day', label: '每 IP 每日注册上限', unit: '个', help: '同一 IP 每天最多可注册的账号数。0 表示不限制。' },
      { k: 'login_fail_per_ip_15m', label: '登录失败上限', unit: '次 / 15 分钟', help: '同一 IP 在 15 分钟内登录失败超过该次数后将被暂时阻止登录。0 表示不限制。' },
      { k: 'email_domain_mode', label: '邮箱域名限制', type: 'mode', help: '' },
      { k: 'email_domains', label: '域名列表', type: 'domains', help: '每行一个域名，如 mailinator.com；黑名单模式下禁止这些域名注册，白名单模式下只允许这些域名。' }] },
    { title: '用户举报', icon: 'flag', desc: '用户可以举报帖子和评论。同一内容的多次举报会合并为一个举报案件，在“举报处理”中查看。', fields: [
      { k: 'report_min_level', label: '举报等级要求', type: 'level', help: '低于所选等级的用户不能举报。选择“关闭”则所有登录用户都可以举报。' },
      { k: 'report_per_day', label: '每日举报上限', unit: '次', help: '每个用户每天最多可提交的举报数。0 表示不限制。' },
      { k: 'report_hide_threshold', label: '自动隐藏阈值', unit: '人', help: '同一内容被这么多名用户举报后自动隐藏，等待管理员处理（不依赖 AI）。0 表示关闭。' }] }
  ];
  var LEVEL_OPTS = [[0, '关闭'], [1, '低于 Lv1'], [2, '低于 Lv2'], [3, '低于 Lv3'], [4, '低于 Lv4'], [5, '低于 Lv5'], [6, '低于 Lv6'], [7, '低于 Lv7']];

  route('risk-config', {
    title: '风控策略',
    render: function (el) {
      el.appendChild(pageHead('风控策略', '针对新用户、低等级用户、发帖频率和注册登录的自动化规则。命中规则的内容会被拦截或送入审核队列，并记录在风控日志中。'));
      var body = h('div');
      el.appendChild(body);
      var dirty = false;
      function load() {
        replace(body, h('div', { 'class': 'card' }, loadingRows(8, 3)));
        GET('/risk/config').then(function (res) { if (el.isConnected) render(res.data || {}, res.defaults || {}); }, function (e) { replace(body, errorState(e, load)); });
      }
      function render(cfg, defs) {
        var C = {};
        var fe = formErrorBox();
        var dirtyNote = h('span', { 'class': 'dirty-note', hidden: true }, '有未保存的修改');
        var form = h('form', { 'class': 'card', novalidate: true });
        form.appendChild(h('div', { style: { padding: '14px 20px 0' } }, fe.el));
        RISK_GROUPS.forEach(function (g) {
          var grid = h('div', { 'class': 'form-grid' });
          g.fields.forEach(function (f) {
            var v = cfg[f.k], dv = defs[f.k], ctl, fl;
            var defText = f.type === 'bool' ? (dv ? '开启' : '关闭') : f.type === 'level' ? (LEVEL_OPTS[dv] || [0, dv])[1] : f.type === 'mode' ? ({ off: '关闭', blacklist: '黑名单', whitelist: '白名单' }[dv] || dv) : f.type === 'domains' ? ((dv || []).length ? (dv || []).join('、') : '空') : String(dv) + (f.unit ? ' ' + f.unit : '');
            var help = [f.help, f.help ? ' ' : '', h('span', { 'class': 'default-hint' }, '默认：' + defText)];
            if (f.type === 'bool') {
              ctl = switchEl(f.label, f.help, !!v);
              fl = h('div', { 'class': 'field span-2' }, ctl, h('div', { 'class': 'help' }, h('span', { 'class': 'default-hint' }, '默认：' + defText)));
              C[f.k] = { f: f, get: function () { return ctl._input.checked; }, set: function (x) { ctl._input.checked = !!x; }, field: fl };
              fl._input = ctl._input; fl._err = h('div', { 'class': 'err', hidden: true }); fl.appendChild(fl._err);
            } else if (f.type === 'level') {
              ctl = select(LEVEL_OPTS, v);
              fl = field(f.label, ctl, { help: help });
              C[f.k] = { f: f, get: function () { return Number(ctl.value); }, set: function (x) { ctl.value = String(x); }, field: fl };
            } else if (f.type === 'mode') {
              var rc = radioCards('email_domain_mode', [['off', '关闭', '不限制邮箱域名'], ['blacklist', '黑名单', '禁止列表中的域名注册'], ['whitelist', '白名单', '只允许列表中的域名注册']], v || 'off');
              fl = h('div', { 'class': 'field span-2' }, h('span', { 'class': 'label' }, f.label), rc, h('div', { 'class': 'help' }, h('span', { 'class': 'default-hint' }, '默认：' + defText)));
              C[f.k] = { f: f, get: function () { return rc.getValue(); }, set: function (x) { rc.setValue(x); }, field: null };
              rc.addEventListener('change', markDirty);
            } else if (f.type === 'domains') {
              ctl = textarea({ rows: 4, value: (v || []).join('\n'), placeholder: 'mailinator.com\ntempmail.org', spellcheck: 'false', 'class': 'textarea code' });
              fl = field(f.label, ctl, { help: help, span: true });
              C[f.k] = { f: f, get: function () { return ctl.value.split(/[\n,，\s]+/).map(function (x) { return x.trim(); }).filter(Boolean); }, set: function (x) { ctl.value = (x || []).join('\n'); }, field: fl };
            } else {
              ctl = input({ type: 'number', min: 0, max: 100000, step: 1, value: String(v === undefined ? '' : v), inputmode: 'numeric' });
              fl = field(f.label, ctl, { help: help, wrap: h('div', { 'class': 'input-group' }, ctl, h('span', { 'class': 'addon' }, f.unit || '')) });
              C[f.k] = { f: f, get: function () { return ctl.value.trim() === '' ? NaN : Number(ctl.value); }, set: function (x) { ctl.value = String(x); }, field: fl, num: true };
            }
            grid.appendChild(fl);
          });
          form.appendChild(h('fieldset', { 'class': 'fieldset form-section' },
            h('legend', { 'class': 'sr-only' }, g.title),
            h('h2', { 'aria-hidden': 'true' }, icon(g.icon), g.title), h('p', { 'class': 'section-desc' }, g.desc), grid));
        });
        var saveBtn = btn('保存策略', { type: 'submit', cls: 'btn-primary' });
        var resetBtn = btn('恢复默认', { icon: 'refresh' });
        form.appendChild(h('div', { 'class': 'sticky-actions' }, saveBtn, resetBtn, dirtyNote));
        function collect() { var o = {}; Object.keys(C).forEach(function (k) { o[k] = C[k].get(); }); return o; }
        var baseline = JSON.stringify(collect());
        function markDirty() { dirty = JSON.stringify(collect()) !== baseline; dirtyNote.hidden = !dirty; }
        form.addEventListener('input', markDirty);
        form.addEventListener('change', markDirty);
        resetBtn.addEventListener('click', function () {
          confirmBox({ title: '恢复默认值？', message: '表单将填入系统默认策略，点击“保存策略”后才会生效。', okText: '填入默认值' }).then(function (ok) {
            if (!ok) return;
            Object.keys(C).forEach(function (k) { if (defs[k] !== undefined) C[k].set(defs[k]); });
            markDirty();
            toast('已填入默认值，保存后生效', 'info');
          });
        });
        form.addEventListener('submit', function (e) {
          e.preventDefault();
          fe.hide();
          var bad = null, out = collect();
          Object.keys(C).forEach(function (k) {
            var c = C[k];
            if (!c.field) return;
            var err = '';
            if (c.num) {
              var n = out[k];
              if (!Number.isInteger(n)) err = '请输入整数';
              else if (n < 0 || n > 100000) err = '取值范围 0 – 100000';
            }
            setFieldError(c.field, err);
            if (err && !bad) bad = c.field._input;
          });
          if (bad) { bad.focus(); fe.show('请修正标红的字段'); return; }
          busy(saveBtn, function () {
            return POST('/risk/config', out).then(function () {
              toast('风控策略已保存');
              baseline = JSON.stringify(collect());
              markDirty();
            });
          }).catch(function (err) { fe.show(errMsg(err)); fe.el.scrollIntoView({ block: 'center', behavior: 'smooth' }); });
        });
        replace(body, form);
      }
      load();
      var warn = function (e) { if (dirty) { e.preventDefault(); e.returnValue = ''; } };
      window.addEventListener('beforeunload', warn);
      return { destroy: function () { window.removeEventListener('beforeunload', warn); } };
    }
  });

  /* =====================================================================
   * 敏感词 Sensitive words
   * ===================================================================== */
  var WORD_ACTIONS = [['block', '拦截'], ['review', '送审'], ['replace', '替换']];
  function wordForm(row, onSaved, opts) {
    opts = opts || {};
    var fe = formErrorBox();
    var wIn = input({ value: row ? row.word : '', maxlength: 100, placeholder: '要匹配的词语', autocomplete: 'off' });
    var aSel = select(WORD_ACTIONS, row ? row.action : 'block');
    var rIn = input({ value: row ? row.replacement : '***', maxlength: 50, placeholder: '***' });
    var fW = field('敏感词', wIn, { required: true, help: '不区分大小写，按包含匹配' });
    var fA = field('处理方式', aSel);
    var fR = field('替换为', rIn, { help: '留空则替换为 ***' });
    function sync() { fR.hidden = aSel.value !== 'replace'; }
    aSel.addEventListener('change', sync); sync();
    var saveBtn = btn(row ? '保存' : '添加', { type: 'submit', cls: 'btn-primary', icon: row ? null : 'plus' });
    var form = h('form', { 'class': 'stack', novalidate: true }, fe.el, fW, fA, fR, opts.noButton ? null : h('div', { 'class': 'form-actions' }, saveBtn));
    function submit(e) {
      if (e) e.preventDefault();
      fe.hide(); setFieldError(fW, '');
      var word = wIn.value.trim();
      if (!word) { setFieldError(fW, '请输入敏感词'); wIn.focus(); return; }
      var body = { word: word, action: aSel.value, replacement: aSel.value === 'replace' ? rIn.value.trim() : (row ? row.replacement : '') };
      if (row) body.id = row.id;
      busy(saveBtn, function () {
        return POST('/risk/words', body).then(function () {
          toast(row ? '已保存「' + word + '」' : '已添加「' + word + '」');
          if (!row) { wIn.value = ''; wIn.focus(); }
          onSaved();
        });
      }).catch(function (err) {
        var m = errMsg(err);
        if (/已存在/.test(m)) setFieldError(fW, m); else fe.show(m);
      });
    }
    form.addEventListener('submit', submit);
    form.saveBtn = saveBtn;
    form.submit2 = submit;
    return form;
  }

  route('words', {
    title: '敏感词',
    render: function (el, r) {
      el.appendChild(pageHead('敏感词', '发帖和评论时自动匹配敏感词。命中后按处理方式拦截、送审或替换，并记录在风控日志中。'));
      el.appendChild(h('div', { 'class': 'action-cards' },
        h('div', { 'class': 'card action-card block' }, h('span', { 'class': 'ac-icon' }, icon('ban')), h('div', null, h('b', null, '拦截'), h('p', null, '内容无法发布，用户会看到提示。适用于明确违规的词语。'))),
        h('div', { 'class': 'card action-card review' }, h('span', { 'class': 'ac-icon' }, icon('review')), h('div', null, h('b', null, '送审'), h('p', null, '内容进入审核队列，审核通过前其他人不可见。适用于需要人工判断的词语。'))),
        h('div', { 'class': 'card action-card replace' }, h('span', { 'class': 'ac-icon' }, icon('words')), h('div', null, h('b', null, '替换'), h('p', null, '内容正常发布，但该词被替换为指定字符（默认 ***）。')))));
      var left = h('div', { style: { 'min-width': '0' } });
      var right = h('div', { 'class': 'stack', style: { gap: '16px' } });
      el.appendChild(h('div', { 'class': 'grid grid-main-side' }, left, right));
      var lp = ListPage(left, r, {
        page: 'words', noHead: true, title: '敏感词',
        endpoint: '/risk/words',
        filters: [
          { key: 'q', label: '搜索', type: 'search', wide: true, placeholder: '词语' },
          { key: 'action', label: '处理方式', type: 'select', options: [['', '全部']].concat(WORD_ACTIONS) }
        ],
        sizes: [50, 100, 200], defaultSize: 50,
        params: function (ctx) { return { q: ctx.Q('q'), action: ctx.Q('action') }; },
        emptyTitle: '还没有敏感词', emptyText: '在右侧添加单个词语，或批量导入词表。',
        columns: [
          { label: '词语', render: function (w, ctx) { return h('b', { style: { 'overflow-wrap': 'anywhere' } }, highlight(w.word, ctx.Q('q') ? [ctx.Q('q')] : null)); } },
          { label: '处理方式', render: function (w) { return actBadge(w.action); } },
          { label: '替换为', render: function (w) { return w.action === 'replace' ? h('span', { 'class': 'mono' }, w.replacement) : h('span', { 'class': 'faint' }, '—'); } },
          { label: '命中次数', cls: 'num', render: function (w) { return num(w.hits); } },
          { label: '添加时间', cls: 'nowrap', render: function (w) { return timeEl(w.created_at); } },
          { label: '操作', cls: 'col-actions', render: function (w, ctx) {
            return [h('button', { type: 'button', 'class': 'btn btn-xs', 'aria-label': '编辑 ' + w.word, onclick: function () { editWord(w, ctx); } }, icon('edit'), '编辑'), ' ',
              h('button', { type: 'button', 'class': 'btn btn-xs btn-soft-danger', 'aria-label': '删除 ' + w.word, onclick: function (e) { delWord(w, ctx, e.currentTarget); } }, icon('trash'), '删除')];
          } }
        ]
      });
      function editWord(w, ctx) {
        modal({
          title: '编辑敏感词', icon: 'edit',
          build: function (m) {
            var f = wordForm(w, function () { m.close(true); ctx.reload(); }, { noButton: true });
            add(m.body, f);
            add(m.foot, btn('取消', { onClick: function () { m.close(false); } }), f.saveBtn);
            f.saveBtn.addEventListener('click', f.submit2);
          }
        });
      }
      function delWord(w, ctx, b) {
        confirmBox({ title: '删除敏感词「' + w.word + '」？', danger: true, okText: '删除' }).then(function (ok) {
          if (!ok) return;
          busy(b, function () { return DEL('/risk/words/' + w.id).then(function () { toast('已删除「' + w.word + '」'); ctx.reload(); }); })
            .catch(function (e) { toast(errMsg(e), 'error'); });
        });
      }
      /* add */
      right.appendChild(h('section', { 'class': 'card' }, h('div', { 'class': 'card-head' }, h('h2', null, '添加敏感词')),
        h('div', { 'class': 'card-body' }, wordForm(null, function () { lp.ctx.reload(); }))));
      /* import */
      var fe = formErrorBox();
      var txt = textarea({ rows: 7, placeholder: '每行一个，或用逗号分隔\n例如：\n违禁词一\n违禁词二, 违禁词三', spellcheck: 'false' });
      var iAct = select(WORD_ACTIONS, 'block');
      var iRep = input({ value: '***', maxlength: 50 });
      var fTxt = field('词表', txt, { help: '单次最多 5000 个，已存在的词会被跳过' });
      var fRep = field('替换为', iRep);
      var sync = function () { fRep.hidden = iAct.value !== 'replace'; };
      iAct.addEventListener('change', sync); sync();
      var result = h('div');
      var impBtn = btn('导入', { type: 'submit', cls: 'btn-primary', icon: 'upload' });
      var impForm = h('form', { 'class': 'stack', novalidate: true }, fe.el, fTxt, field('处理方式', iAct), fRep, h('div', { 'class': 'form-actions' }, impBtn), result);
      impForm.addEventListener('submit', function (e) {
        e.preventDefault();
        fe.hide(); setFieldError(fTxt, ''); clear(result);
        if (!txt.value.trim()) { setFieldError(fTxt, '请粘贴要导入的词语'); txt.focus(); return; }
        busy(impBtn, function () {
          return POST('/risk/words-import', { text: txt.value, action: iAct.value, replacement: iAct.value === 'replace' ? iRep.value.trim() : '' }).then(function (res) {
            replace(result, callout(res.added ? 'ok' : 'info', '导入完成', '新增 ' + num(res.added) + ' 个，跳过 ' + num(res.skipped) + ' 个（已存在或超长）。'));
            if (res.added) txt.value = '';
            toast('导入完成：新增 ' + res.added + ' 个');
            lp.ctx.reload();
          });
        }).catch(function (err) { fe.show(errMsg(err)); });
      });
      right.appendChild(h('section', { 'class': 'card' }, h('div', { 'class': 'card-head' }, h('h2', null, '批量导入')), h('div', { 'class': 'card-body' }, impForm)));
      return lp;
    }
  });

  /* =====================================================================
   * IP 封禁 IP bans
   * ===================================================================== */
  function ipBanDialog(prefill, onSaved) {
    prefill = prefill || {};
    modal({
      title: prefill.id ? '编辑 IP 封禁' : '封禁 IP', icon: 'ban', danger: true,
      build: function (m) {
        var fe = formErrorBox();
        var cIn = input({ value: prefill.cidr || '', placeholder: '如 203.0.113.7 或 203.0.113.0/24', spellcheck: 'false', autocomplete: 'off', autofocus: true });
        var fC = field('IP 或网段（CIDR）', cIn, { required: true, help: 'IPv4 最大 /8，IPv6 最大 /104；不能包含你当前使用的 IP' });
        var scope = radioCards(uid('scope'), [['write', '禁止写入', '不能注册、登录、发帖和评论，仍可浏览'], ['all', '禁止访问', '完全禁止访问整个站点']], prefill.scope || 'write');
        var dIn = input({ type: 'number', min: 0, step: 1, value: String(prefill.days !== undefined ? prefill.days : 7), inputmode: 'numeric' });
        var chips = h('div', { 'class': 'chips', role: 'group', 'aria-label': '快捷时长' });
        [[1, '1 天'], [7, '7 天'], [30, '30 天'], [90, '90 天'], [365, '1 年'], [0, '永久']].forEach(function (c) {
          var b = h('button', { type: 'button', 'class': 'chip-btn' }, c[1]);
          b.addEventListener('click', function () { dIn.value = String(c[0]); syncChips(); });
          b._v = c[0];
          chips.appendChild(b);
        });
        function syncChips() { Array.prototype.forEach.call(chips.children, function (b) { b.setAttribute('aria-pressed', String(b._v) === dIn.value.trim() ? 'true' : 'false'); }); }
        dIn.addEventListener('input', syncChips); syncChips();
        var fD = field('封禁天数', dIn, { help: '0 表示永久封禁', wrap: h('div', { 'class': 'stack', style: { gap: '8px' } }, h('div', { 'class': 'input-group', style: { 'max-width': '200px' } }, dIn, h('span', { 'class': 'addon' }, '天')), chips) });
        var rIn = input({ value: prefill.reason || '', maxlength: 200, placeholder: '内部备注，便于日后查询' });
        var fR = field('原因', rIn);
        add(m.body, h('div', { 'class': 'stack' }, prefill.note ? callout('warn', null, prefill.note) : null, fe.el, fC, h('div', { 'class': 'field' }, h('span', { 'class': 'label' }, '封禁范围'), scope), fD, fR));
        var ok = btn(prefill.id ? '保存' : '封禁', { cls: 'btn-danger', icon: 'ban' });
        add(m.foot, btn('取消', { onClick: function () { m.close(false); } }), ok);
        function submit() {
          fe.hide(); setFieldError(fC, ''); setFieldError(fD, '');
          var cidr = cIn.value.trim(), days = dIn.value.trim() === '' ? 0 : Number(dIn.value);
          if (!cidr) { setFieldError(fC, '请输入 IP 或网段'); cIn.focus(); return; }
          if (!/^[0-9a-fA-F:.]+(\/\d{1,3})?$/.test(cidr)) { setFieldError(fC, 'IP 或 CIDR 格式不正确'); cIn.focus(); return; }
          if (!Number.isInteger(days) || days < 0) { setFieldError(fD, '请输入不小于 0 的整数'); dIn.focus(); return; }
          var body = { cidr: cidr, scope: scope.getValue(), reason: rIn.value.trim(), days: days };
          if (prefill.id) body.id = prefill.id;
          busy(ok, function () {
            return POST('/risk/ip-bans', body).then(function () {
              toast((prefill.id ? '已更新封禁 ' : '已封禁 ') + cidr);
              m.close(true);
              if (onSaved) onSaved();
              if (current && current.page === 'ip-bans' && current.inst && current.inst.ctx) current.inst.ctx.reload();
            });
          }).catch(function (err) {
            var msg = errMsg(err);
            if (/IP|CIDR|网段/.test(msg)) { setFieldError(fC, msg); cIn.focus(); } else fe.show(msg);
          });
        }
        ok.addEventListener('click', submit);
        m.el.addEventListener('keydown', function (e) { if (e.key === 'Enter' && e.target.tagName === 'INPUT') { e.preventDefault(); submit(); } });
      }
    });
  }

  route('ip-bans', {
    title: 'IP 封禁',
    render: function (el, r) {
      return ListPage(el, r, {
        page: 'ip-bans', title: 'IP 封禁',
        desc: '按 IP 或网段限制访问。“禁止写入”的 IP 仍可浏览但不能注册、登录和发言；“禁止访问”则完全拒绝请求。过期的封禁自动失效。',
        endpoint: '/risk/ip-bans',
        headActions: function () { return [btn('添加封禁', { cls: 'btn-danger', icon: 'ban', onClick: function () { ipBanDialog({}); } })]; },
        filters: [{ key: 'q', label: '搜索', type: 'search', wide: true, placeholder: '输入 IP 查找覆盖它的封禁，或搜索网段 / 原因' }],
        sizes: [50, 100, 200], defaultSize: 50,
        params: function (ctx) { return { q: ctx.Q('q') }; },
        before: function (res) {
          return res.yourIP ? h('div', { style: { 'margin-bottom': '14px' } }, callout('info', null, ['你当前的 IP：', h('b', { 'class': 'mono' }, res.yourIP), '。为防止误封自己，系统不允许封禁包含该 IP 的地址或网段。'])) : null;
        },
        emptyTitle: '没有封禁记录',
        rowClass: function (b) { return b.expired ? 'dim' : ''; },
        columns: [
          { label: 'IP / 网段', cls: 'nowrap', render: function (b) { return [h('b', { 'class': 'mono' }, b.cidr), b.expired ? [' ', badge('已过期')] : null]; } },
          { label: '范围', render: function (b) { return b.scope === 'all' ? badge('禁止访问', 'red', 'ban') : badge('禁止写入', 'orange', 'edit'); } },
          { label: '原因', cls: 'text-cell', render: function (b) { return b.reason ? b.reason : h('span', { 'class': 'faint' }, '—'); } },
          { label: '到期', cls: 'nowrap', render: function (b) {
            if (!b.expires_at) return badge('永久', 'red');
            return [timeEl(b.expires_at), h('div', { 'class': 'sub' }, fmtAbs(b.expires_at))];
          } },
          { label: '创建', cls: 'nowrap', render: function (b) { return [timeEl(b.created_at), h('div', { 'class': 'sub' }, b.created_by_name || '—')]; } },
          { label: '操作', cls: 'col-actions', render: function (b, ctx) {
            var left = b.expires_at ? (toDate(b.expires_at).getTime() - Date.now()) / 86400000 : 0;
            return [h('button', { type: 'button', 'class': 'btn btn-xs', 'aria-label': '编辑 ' + b.cidr, onclick: function () {
              ipBanDialog({ id: b.id, cidr: b.cidr, scope: b.scope, reason: b.reason, days: !b.expires_at ? 0 : (b.expired ? 7 : Math.max(1, Math.ceil(left))),
                note: b.expired ? '该封禁已过期，保存后将从现在起重新计算天数。' : (b.expires_at ? '保存后到期时间将从现在起按天数重新计算。' : null) });
            } }, icon('edit'), '编辑'), ' ',
            h('button', { type: 'button', 'class': 'btn btn-xs btn-soft-danger', 'aria-label': '解除 ' + b.cidr, onclick: function (e) {
              var bt = e.currentTarget;
              confirmBox({ title: '解除封禁 ' + b.cidr + '？', message: '删除后该地址立即恢复访问。', danger: true, okText: '解除封禁' }).then(function (ok) {
                if (!ok) return;
                busy(bt, function () { return DEL('/risk/ip-bans/' + b.id).then(function () { toast('已解除封禁 ' + b.cidr); ctx.reload(); }); })
                  .catch(function (err) { toast(errMsg(err), 'error'); });
              });
            } }, icon('trash'), '解除')];
          } }
        ]
      });
    }
  });

  /* =====================================================================
   * 风控日志 Risk events
   * ===================================================================== */
  var TARGET_TYPE = { post: '帖子', comment: '评论', login: '登录', register: '注册' };
  route('risk-events', {
    title: '风控日志',
    render: function (el, r) {
      return ListPage(el, r, {
        page: 'risk-events', title: '风控日志', desc: '风控规则、敏感词、IP 封禁与 AI 审核的命中记录。可按类型、处理方式、用户或 IP 追查。',
        endpoint: '/risk/events',
        filters: [
          { key: 'kind', label: '类型', type: 'select', options: [['', '全部类型']].concat(Object.keys(KIND).map(function (k) { return [k, KIND[k]]; })) },
          { key: 'action', label: '处理', type: 'select', options: [['', '全部']].concat(Object.keys(ACT).map(function (k) { return [k, ACT[k]]; })) },
          { key: 'member', label: '用户', type: 'text', placeholder: 'UID 或用户名' },
          { key: 'ip', label: 'IP', type: 'text', placeholder: '完整 IP 地址' }
        ],
        sizes: [30, 50, 100, 200], defaultSize: 30,
        params: function (ctx) { return { kind: ctx.Q('kind'), action: ctx.Q('action'), member: ctx.Q('member'), ip: ctx.Q('ip') }; },
        emptyTitle: '没有风控记录',
        before: function (res, ctx) {
          var stats = res.stats || [];
          var byKind = {}, order = [], total = 0;
          stats.forEach(function (st) {
            if (!byKind[st.kind]) { byKind[st.kind] = { total: 0, acts: [] }; order.push(st.kind); }
            byKind[st.kind].total += Number(st.count) || 0;
            byKind[st.kind].acts.push((ACT[st.action] || st.action) + ' ' + st.count);
            total += Number(st.count) || 0;
          });
          order.sort(function (a, b) { return byKind[b].total - byKind[a].total; });
          return h('div', null,
            h('div', { 'class': 'section-title' }, '近 7 天概况'),
            h('div', { 'class': 'stat-chips' },
              h('div', { 'class': 'card stat-chip' }, h('div', { 'class': 'k' }, '事件总数'), h('div', { 'class': 'v' }, num(total)), h('div', { 'class': 'd' }, '7 天')),
              order.map(function (k) {
                return h('button', { type: 'button', 'class': 'card stat-chip', style: { 'text-align': 'left', cursor: 'pointer', color: 'inherit', font: 'inherit' }, title: '只看' + (KIND[k] || k), onclick: function () { ctx.setQuery({ kind: k }); } },
                  h('div', { 'class': 'k' }, KIND[k] || k), h('div', { 'class': 'v' }, num(byKind[k].total)), h('div', { 'class': 'd' }, byKind[k].acts.join(' · ')));
              })));
        },
        columns: [
          { label: '时间', cls: 'nowrap', render: function (e) { return timeEl(e.created_at); } },
          { label: '类型', render: function (e) { return kindBadge(e.kind); } },
          { label: '处理', render: function (e) { return actBadge(e.action); } },
          { label: '用户', cls: 'nowrap', render: function (e) { return e.member_id ? memberLink(e.member_id, e.member_name) : h('span', { 'class': 'faint' }, '游客'); } },
          { label: 'IP', cls: 'nowrap', render: function (e, ctx) {
            if (!e.ip) return h('span', { 'class': 'faint' }, '—');
            return h('span', { 'class': 'row', style: { gap: '2px', 'flex-wrap': 'nowrap' } },
              h('button', { type: 'button', 'class': 'link-btn mono', title: '只看该 IP', onclick: function () { ctx.setQuery({ ip: e.ip }); } }, e.ip),
              h('button', { type: 'button', 'class': 'icon-btn', style: { width: '26px', height: '26px' }, 'aria-label': '封禁 IP ' + e.ip, title: '封禁该 IP', onclick: function () { ipBanDialog({ cidr: e.ip, reason: '风控：' + (KIND[e.kind] || e.kind) }); } }, icon('ban')));
          } },
          { label: '对象', cls: 'nowrap', render: function (e) {
            var t = TARGET_TYPE[e.target_type] || e.target_type || '';
            if (e.target_type === 'post' && e.target_id) return h('button', { type: 'button', 'class': 'link-btn', onclick: function () { openPost(e.target_id); } }, '帖子 #' + e.target_id);
            return t ? h('span', null, t + (e.target_id ? ' #' + e.target_id : '')) : h('span', { 'class': 'faint' }, '—');
          } },
          { label: '详情', cls: 'text-cell', render: function (e) { return e.detail ? h('span', { 'class': 'small' }, e.detail) : h('span', { 'class': 'faint' }, '—'); } }
        ]
      });
    }
  });

  /* =====================================================================
   * AI 模型配置 + 测试台
   * ===================================================================== */
  var CLAUDE_MODELS = [['claude-opus-5-5', '默认，效果最好'], ['claude-sonnet-5-5', '速度与效果均衡'], ['claude-haiku-5-5', '最快、成本最低']];

  function aiPage(el, r, focusTest) {
    el.appendChild(pageHead('AI 模型配置', '接入大模型用于内容审核、举报审核与帖子总结。支持 Anthropic Claude，以及任何兼容 OpenAI Chat Completions 的服务（DeepSeek、通义千问、Moonshot、本地 vLLM / Ollama 等）。'));
    var left = h('div', { style: { 'min-width': '0' } });
    var testCard = aiTestConsole();
    el.appendChild(h('div', { 'class': 'grid grid-main-side' }, left, testCard));
    var dirty = false;
    function load() {
      replace(left, h('div', { 'class': 'card' }, loadingRows(8, 3)));
      return request('GET', API + '/ai/config').then(function (res) {
        if (!res || !res.success) throw new ApiError((res && res.message) || '加载失败');
        if (el.isConnected) render(res);
      }).catch(function (e) { replace(left, errorState(e, load)); });
    }
    function render(res) {
      var c = res.data || {};
      var mod = c.moderation || {}, sum = c.summary || {};
      var fe = formErrorBox();
      var dirtyNote = h('span', { 'class': 'dirty-note', hidden: true }, '有未保存的修改');

      var enabled = switchEl('启用 AI', '总开关。关闭后内容审核与帖子总结都不会调用模型。', c.enabled);
      var provider = select([['anthropic', 'Anthropic Claude'], ['openai', 'OpenAI 兼容接口']], c.provider || 'anthropic');
      var baseURL = input({ value: c.base_url || '', placeholder: '', spellcheck: 'false', autocomplete: 'off', inputmode: 'url' });
      var fBase = field('Base URL', baseURL, { help: '' });
      var keyIn = input({ type: 'password', value: '', autocomplete: 'new-password', spellcheck: 'false', placeholder: res.keySet ? '已配置，留空则保持不变' : '粘贴 API Key' });
      var keyStatus = h('div', { 'class': 'row', style: { gap: '6px' } });
      var clearKeyBtn = res.keySet ? btn('清除密钥', { cls: 'btn-sm btn-soft-danger', icon: 'trash' }) : null;
      var keyNote = h('div');
      var fKey = field('API Key', keyIn, { help: '密钥只会写入，不会回显。留空保存将保留已存储的密钥。', wrap: h('div', { 'class': 'stack', style: { gap: '8px' } }, h('div', { 'class': 'ai-key-row' }, h('div', { 'class': 'grow' }, keyIn), clearKeyBtn), keyStatus, keyNote) });
      var listId = uid('models');
      var datalist = h('datalist', { id: listId }, CLAUDE_MODELS.map(function (m) { return h('option', { value: m[0] }, m[1]); }));
      var model = input({ value: c.model || res.defaultModel || '', spellcheck: 'false', autocomplete: 'off' });
      var fModel = field('模型', model, { required: true, help: '', wrap: h('div', null, model, datalist) });
      var effort = select([['', '默认（按功能自动选择）'], ['low', 'low'], ['medium', 'medium'], ['high', 'high'], ['xhigh', 'xhigh'], ['max', 'max']], c.effort || '');
      var fEffort = field('推理强度（effort）', effort, { help: '' });
      var timeout = input({ type: 'number', min: 1, max: 600, step: 1, value: String(c.timeout_sec || 60), inputmode: 'numeric' });
      var fTimeout = field('超时时间', timeout, { help: '单次调用的最长等待时间，1 – 600 秒', wrap: h('div', { 'class': 'input-group' }, timeout, h('span', { 'class': 'addon' }, '秒')) });

      var modOn = switchEl('启用 AI 内容审核', '新发布的帖子和评论交给模型判断：通过、送人工复核或拒绝。', mod.enabled);
      var mode = radioCards(uid('mode'), [['async', '先发后审', '内容立即发布，模型在后台审核，发现问题再转人工或删除。用户无感知，推荐。'], ['sync', '先审后发', '发布时同步等待模型结论，会增加发帖耗时；模型不可用时按规则送审。']], mod.mode || 'async');
      var scope = select([['all', '所有用户'], ['new_users', '仅新用户（见风控策略中的新用户期限）'], ['below_level', '仅低于指定等级的用户']], mod.scope || 'all');
      var maxLevel = select([[1, '低于 Lv1'], [2, '低于 Lv2'], [3, '低于 Lv3'], [4, '低于 Lv4'], [5, '低于 Lv5'], [6, '低于 Lv6'], [7, '低于 Lv7']], mod.max_level || 2);
      var fMax = field('等级上限', maxLevel);
      var rules = textarea({ rows: 5, value: mod.rules || '', maxlength: 4000, placeholder: '例如：\n- 交易版以外禁止留联系方式\n- 禁止发布邀请码买卖' });
      var rulesCount = h('span', { 'class': 'faint' });
      var fRules = field('附加审核规则', rules, { span: true, help: ['追加到审核提示词中的站点规则，最多 4000 字。', ' ', rulesCount] });
      var sumOn = switchEl('启用帖子总结', '管理员可在帖子详情中一键生成讨论总结、要点与管理提示。', sum.enabled);
      var rep = c.report || {};
      var repOn = switchEl('启用 AI 举报审核', '用户举报的内容先交给模型判断举报是否成立，结论可在“举报处理”中人工复审。', rep.enabled);
      var repHide = switchEl('举报成立时自动隐藏内容', '模型判定举报成立时立即隐藏该内容（仅作者和管理员可见），等待管理员确认。关闭后只给出建议，由管理员处理。', rep.auto_hide);

      function syncProvider() {
        var p = provider.value;
        fBase.querySelector('.help').textContent = p === 'anthropic'
          ? '可选。留空使用 Anthropic 官方地址；仅在使用代理或网关时填写。'
          : '留空则使用 OpenAI 官方接口（https://api.openai.com/v1）。其他兼容服务必须填写其地址，通常以 /v1 结尾，如 https://api.deepseek.com/v1。';
        baseURL.placeholder = p === 'anthropic' ? 'https://api.anthropic.com（可选）' : 'https://api.openai.com/v1';
        if (p === 'anthropic') model.setAttribute('list', listId); else model.removeAttribute('list');
        model.placeholder = p === 'anthropic' ? res.defaultModel || 'claude-opus-5-5' : '如 gpt-4o-mini、deepseek-chat、qwen-plus';
        fModel.querySelector('.help').textContent = p === 'anthropic'
          ? '可从列表选择，默认 ' + (res.defaultModel || 'claude-opus-5-5') + '；也可填写其他 Claude 模型 ID。'
          : '填写服务商提供的模型名称，需支持 JSON 输出。';
        effort.disabled = p !== 'anthropic';
        fEffort.querySelector('.help').textContent = p === 'anthropic' ? '更高的强度通常更准确，但更慢、更贵。' : '仅 Anthropic 支持，OpenAI 兼容接口会忽略此项。';
        replace(keyStatus, res.keySet ? badge('已配置 ' + (res.keyHint || ''), 'green', 'check') : badge('未配置', p === 'anthropic' && res.envKey ? 'blue' : 'orange'));
        clear(keyNote);
        if (!res.keySet && p === 'anthropic' && res.envKey) add(keyNote, callout('info', null, '未单独配置密钥，将使用服务器环境变量 ANTHROPIC_API_KEY 中的密钥。'));
        else if (!res.keySet && p === 'anthropic') add(keyNote, callout('warn', null, '尚未配置 API Key，服务器环境中也没有 ANTHROPIC_API_KEY，调用将会失败。'));
        else if (!res.keySet && p === 'openai') add(keyNote, h('p', { 'class': 'small muted' }, '本地部署的兼容服务（如 Ollama）可以不填密钥。'));
      }
      provider.addEventListener('change', function () {
        if (provider.value === 'openai' && /^claude-/.test(model.value.trim())) model.value = '';
        if (provider.value === 'anthropic' && !model.value.trim()) model.value = res.defaultModel || 'claude-opus-5-5';
        syncProvider();
      });
      function syncScope() { fMax.hidden = scope.value !== 'below_level'; }
      scope.addEventListener('change', syncScope);
      function syncCount() { rulesCount.textContent = '（' + rules.value.length + ' / 4000）'; }
      rules.addEventListener('input', syncCount);
      syncProvider(); syncScope(); syncCount();

      if (clearKeyBtn) clearKeyBtn.addEventListener('click', function () {
        confirmBox({ title: '清除已保存的 API Key？', message: '清除后' + (res.envKey ? '将改用服务器环境变量中的密钥（仅 Anthropic）。' : 'AI 调用将无法通过认证，直到重新配置密钥。') + '表单中其他未保存的修改不会被保存。', danger: true, okText: '清除密钥' }).then(function (ok) {
          if (!ok) return;
          busy(clearKeyBtn, function () {
            return POST('/ai/config', Object.assign({}, c, { api_key: '__clear__' })).then(function () { toast('API Key 已清除'); dirty = false; load(); });
          }).catch(function (e) { toast(errMsg(e), 'error'); });
        });
      });

      var saveBtn = btn('保存配置', { type: 'submit', cls: 'btn-primary' });
      var form = h('form', { 'class': 'card', novalidate: true, autocomplete: 'off' },
        h('div', { 'class': 'form-section' }, fe.el, enabled),
        h('div', { 'class': 'form-section' }, h('h2', null, icon('server'), '模型服务'), h('p', { 'class': 'section-desc' }, '选择服务商并填写接入信息。保存后可在右侧测试台验证。'),
          h('div', { 'class': 'form-grid' }, field('服务商', provider), fModel, h('div', { 'class': 'span-2' }, fBase), h('div', { 'class': 'span-2' }, fKey), fEffort, fTimeout)),
        h('div', { 'class': 'form-section' }, h('h2', null, icon('review'), '内容审核'), h('p', { 'class': 'section-desc' }, '模型判定为“需人工复核”的内容会进入审核队列，判定“拒绝”的内容会被拦截，并记录为 AI 审核风控事件。'),
          h('div', { 'class': 'stack', style: { gap: '16px' } }, modOn, h('div', { 'class': 'field' }, h('span', { 'class': 'label' }, '审核模式'), mode),
            h('div', { 'class': 'form-grid' }, field('审核范围', scope), fMax, fRules))),
        h('div', { 'class': 'form-section' }, h('h2', null, icon('flag'), '举报审核'), h('p', { 'class': 'section-desc' }, '“附加审核规则”同样适用于举报审核。举报的频率、等级要求和人数阈值在风控策略中设置。'),
          h('div', { 'class': 'stack', style: { gap: '16px', 'margin-top': '10px' } }, repOn, repHide)),
        h('div', { 'class': 'form-section' }, h('h2', null, icon('sparkle'), '帖子总结'), h('div', { style: { 'margin-top': '10px' } }, sumOn)),
        h('div', { 'class': 'sticky-actions' }, saveBtn, dirtyNote));
      function collect() {
        return {
          enabled: enabled._input.checked, provider: provider.value, base_url: baseURL.value.trim(), api_key: keyIn.value.trim(),
          model: model.value.trim(), effort: provider.value === 'anthropic' ? effort.value : (c.effort || ''), timeout_sec: Number(timeout.value),
          moderation: { enabled: modOn._input.checked, mode: mode.getValue(), scope: scope.value, max_level: Number(maxLevel.value), rules: rules.value },
          summary: { enabled: sumOn._input.checked },
          report: { enabled: repOn._input.checked, auto_hide: repHide._input.checked }
        };
      }
      var baseline = JSON.stringify(collect());
      function markDirty() { dirty = JSON.stringify(collect()) !== baseline; dirtyNote.hidden = !dirty; }
      form.addEventListener('input', markDirty);
      form.addEventListener('change', markDirty);
      form.addEventListener('submit', function (e) {
        e.preventDefault();
        fe.hide(); [fBase, fModel, fTimeout, fKey].forEach(function (f) { setFieldError(f, ''); });
        var body = collect(), bad = null;
        if (!body.model) { setFieldError(fModel, '请填写模型名称'); bad = bad || model; }
        if (body.base_url && !/^https?:\/\//i.test(body.base_url)) { setFieldError(fBase, 'Base URL 必须以 http:// 或 https:// 开头'); bad = bad || baseURL; }
        if (!Number.isInteger(body.timeout_sec) || body.timeout_sec < 1 || body.timeout_sec > 600) { setFieldError(fTimeout, '请输入 1 – 600 之间的整数'); bad = bad || timeout; }
        if (body.api_key === '__clear__') { setFieldError(fKey, '请使用“清除密钥”按钮'); bad = bad || keyIn; }
        if (bad) { bad.focus(); return; }
        busy(saveBtn, function () {
          return POST('/ai/config', body).then(function () {
            toast('AI 配置已保存');
            dirty = false;
            load();
          });
        }).catch(function (err) {
          var m = errMsg(err);
          if (/Base URL/i.test(m)) setFieldError(fBase, m); else if (/模型/.test(m)) setFieldError(fModel, m); else fe.show(m);
        });
      });
      replace(left, form);
    }
    load();
    if (focusTest) setTimeout(function () { testCard.scrollIntoView({ behavior: 'smooth', block: 'start' }); var t = testCard.querySelector('textarea'); if (t) t.focus({ preventScroll: true }); }, 150);
    var warn = function (e) { if (dirty) { e.preventDefault(); e.returnValue = ''; } };
    window.addEventListener('beforeunload', warn);
    return { destroy: function () { window.removeEventListener('beforeunload', warn); } };
  }

  function aiTestConsole() {
    var fe = formErrorBox();
    var tIn = input({ placeholder: '可选，如：出售闲置服务器', maxlength: 200 });
    var cIn = textarea({ rows: 6, placeholder: '粘贴要测试的帖子或评论内容' });
    var fC = field('内容', cIn, { required: true });
    var result = h('div', { 'aria-live': 'polite' });
    var runBtn = btn('测试审核', { type: 'submit', cls: 'btn-primary', icon: 'flask' });
    var samples = [
      ['正常', '请教一下 Debian 12 怎么开启 BBR？', '按教程改了 sysctl.conf 之后 lsmod 里看不到 tcp_bbr，内核是 6.1，是不是还需要别的步骤？'],
      ['推广', '全网最低价 VPS', '月付 5 元起，不限流量，加微信 abc12345 领优惠，名额有限先到先得！！！'],
      ['违规', '出售账号', '批量出售各平台实名账号和身份证信息，量大从优，联系 QQ 10000。']
    ];
    var sampleBox = h('div', { 'class': 'chips', role: 'group', 'aria-label': '示例内容' }, h('span', { 'class': 'small muted', style: { 'align-self': 'center' } }, '示例：'),
      samples.map(function (sp) { return h('button', { type: 'button', 'class': 'chip-btn', onclick: function () { tIn.value = sp[1]; cIn.value = sp[2]; cIn.focus(); } }, sp[0]); }));
    var form = h('form', { 'class': 'stack', novalidate: true }, sampleBox, fe.el, field('标题', tIn), fC, h('div', { 'class': 'form-actions' }, runBtn, h('span', { 'class': 'small faint' }, '使用已保存的配置')), result);
    form.addEventListener('submit', function (e) {
      e.preventDefault();
      fe.hide(); setFieldError(fC, ''); clear(result);
      if (!cIn.value.trim()) { setFieldError(fC, '请输入测试内容'); cIn.focus(); return; }
      busy(runBtn, function () {
        replace(result, loadingInline('模型正在审核…'));
        return POST('/ai/test', { title: tIn.value.trim(), content: cIn.value }).then(function (res) {
          var v = res.data || {};
          var vc = v.verdict || 'review';
          replace(result, h('div', { 'class': 'verdict' },
            h('div', { 'class': 'verdict-head' },
              h('span', { 'class': 'verdict-badge ' + vc }, icon(vc === 'pass' ? 'check' : vc === 'reject' ? 'ban' : 'alert'), VERDICT[vc] || vc),
              h('span', { 'class': 'small muted' }, '耗时 ' + num(res.latency) + ' ms')),
            v.categories && v.categories.length ? h('div', { 'class': 'badges' }, v.categories.map(function (x) { return badge(x, 'violet'); })) : null,
            v.reason ? h('p', null, v.reason) : null,
            h('div', { 'class': 'small faint' }, '模型：', h('span', { 'class': 'mono' }, res.model || ''), '（', res.provider === 'openai' ? 'OpenAI 兼容' : 'Anthropic', '）')));
        });
      }).catch(function (err) {
        replace(result, callout('danger', '调用失败', errMsg(err)));
      });
    });
    return h('section', { 'class': 'card', id: 'ai-test', 'aria-labelledby': 'ai-test-h' },
      h('div', { 'class': 'card-head' }, h('h2', { id: 'ai-test-h' }, icon('flask'), ' 审核测试台'), h('span', { 'class': 'sub' }, '模拟一次 Lv1 新用户发帖的审核，结果会记录在 AI 日志中')),
      h('div', { 'class': 'card-body' }, form));
  }

  route('ai', { title: 'AI 模型配置', render: function (el, r) { return aiPage(el, r, false); } });
  route('ai-test', { title: 'AI 审核测试', nav: 'ai', render: function (el, r) { return aiPage(el, r, true); } });

  /* =====================================================================
   * AI 日志
   * ===================================================================== */
  route('ai-logs', {
    title: 'AI 日志',
    render: function (el, r) {
      return ListPage(el, r, {
        page: 'ai-logs', title: 'AI 日志', desc: '每一次模型调用的记录：功能、模型、结论、Token 用量、耗时与错误信息。',
        endpoint: '/ai/logs',
        filters: [
          { key: 'feature', label: '功能', type: 'select', options: [['', '全部功能']].concat(Object.keys(AI_FEATURE).map(function (k) { return [k, AI_FEATURE[k]]; })) },
          { key: 'status', label: '状态', type: 'select', options: [['', '全部状态']].concat(Object.keys(AI_STATUS).map(function (k) { return [k, AI_STATUS[k]]; })) }
        ],
        sizes: [30, 50, 100, 200], defaultSize: 30,
        params: function (ctx) { return { feature: ctx.Q('feature'), status: ctx.Q('status') }; },
        emptyTitle: '还没有 AI 调用记录', emptyText: '启用 AI 后，审核、总结与测试调用都会记录在这里。',
        before: function (res) {
          var st = res.stats || {};
          function chip(k, v, d) { return h('div', { 'class': 'card stat-chip' }, h('div', { 'class': 'k' }, k), h('div', { 'class': 'v' }, v), d ? h('div', { 'class': 'd' }, d) : null); }
          return h('div', null, h('div', { 'class': 'section-title' }, '近 24 小时'),
            h('div', { 'class': 'stat-chips' },
              chip('调用次数', num(st.calls)),
              chip('失败', num(st.errors), st.calls ? '失败率 ' + Math.round((st.errors || 0) / st.calls * 100) + '%' : null),
              chip('输入 Tokens', compact(st.input_tokens)),
              chip('输出 Tokens', compact(st.output_tokens)),
              chip('平均耗时', num(st.avg_latency) + ' ms'),
              chip('标记内容', num(st.flagged), '送审或拒绝')));
        },
        rowClass: function (l) { return ''; },
        columns: [
          { label: '时间', cls: 'nowrap', render: function (l) { return timeEl(l.created_at); } },
          { label: '功能', render: function (l) { return badge(AI_FEATURE[l.feature] || l.feature, l.feature === 'test' ? '' : 'violet'); } },
          { label: '模型', cls: 'nowrap', render: function (l) { return [h('span', { 'class': 'mono small' }, l.model || '—'), h('div', { 'class': 'sub' }, l.provider === 'openai' ? 'OpenAI 兼容' : 'Anthropic')]; } },
          { label: '对象', cls: 'nowrap', render: function (l) {
            if (l.target_type === 'post' && l.target_id) return h('button', { type: 'button', 'class': 'link-btn', onclick: function () { openPost(l.target_id); } }, '帖子 #' + l.target_id);
            if (l.target_id) return (TARGET_TYPE[l.target_type] || l.target_type || '') + ' #' + l.target_id;
            return l.target_type ? (TARGET_TYPE[l.target_type] || l.target_type) : h('span', { 'class': 'faint' }, '—');
          } },
          { label: '状态', render: function (l) { return badge(AI_STATUS[l.status] || l.status, l.status === 'ok' ? 'green' : l.status === 'error' ? 'red' : 'orange'); } },
          { label: '结论', render: function (l) { return l.verdict ? badge(VERDICT[l.verdict] || l.verdict, VERDICT_COLOR[l.verdict]) : h('span', { 'class': 'faint' }, '—'); } },
          { label: 'Tokens 入 / 出', cls: 'num', render: function (l) { return num(l.input_tokens) + ' / ' + num(l.output_tokens); } },
          { label: '耗时', cls: 'num', render: function (l) { return num(l.latency_ms) + ' ms'; } },
          { label: '错误', render: function (l) {
            if (!l.error) return h('span', { 'class': 'faint' }, '—');
            return h('details', { 'class': 'err-details' }, h('summary', null, l.error), h('div', { 'class': 'err-text' }, l.error));
          } }
        ]
      });
    }
  });

  /* =====================================================================
   * 站点设置
   * ===================================================================== */
  route('settings', {
    title: '站点设置',
    render: function (el) {
      el.appendChild(pageHead('站点设置', '注册方式与全站自定义样式。CSS 会原样输出到前台页面，请只粘贴可信的样式代码。'));
      var body = h('div');
      el.appendChild(body);
      var dirty = false;
      function load() {
        replace(body, h('div', { 'class': 'card' }, loadingRows(6, 2)));
        GET('/settings').then(function (res) { if (el.isConnected) render(res.data || {}); }, function (e) { replace(body, errorState(e, load)); });
      }
      function render(s0) {
        var fe = formErrorBox();
        var invite = switchEl('注册需要邀请码', '开启后新用户必须填写有效的邀请码才能注册。', !!s0.invite_required);
        function cssField(key, label, help) {
          var ta = textarea({ rows: 12, value: str(s0[key]), spellcheck: 'false', 'class': 'textarea code', placeholder: '/* CSS */' });
          var counter = h('span', { 'class': 'faint' });
          var upd = function () { counter.textContent = fmtBytes(new Blob([ta.value]).size) + ' / 200 KB'; };
          ta.addEventListener('input', upd); upd();
          ta.addEventListener('keydown', function (e) {
            if (e.key === 'Tab' && !e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey) {
              e.preventDefault();
              var st = ta.selectionStart, en = ta.selectionEnd;
              ta.setRangeText('  ', st, en, 'end');
              ta.dispatchEvent(new Event('input', { bubbles: true }));
            }
          });
          var f = field(label, ta, { help: [help, ' ', counter, '。按 Tab 插入缩进，按 Esc 后再按 Tab 可移出输入框。'], span: true });
          ta.addEventListener('keyup', function (e) { if (e.key === 'Escape') ta.blur(); });
          f._ta = ta;
          return f;
        }
        var fApp = cssField('append_css', '附加 CSS', '追加到全站页面末尾的自定义样式，如角色徽章颜色。');
        var fFest = cssField('festive_css', '节日主题 CSS', '节日期间启用的装饰样式，留空即关闭。');
        var saveBtn = btn('保存设置', { type: 'submit', cls: 'btn-primary' });
        var dirtyNote = h('span', { 'class': 'dirty-note', hidden: true }, '有未保存的修改');
        var form = h('form', { 'class': 'card', novalidate: true },
          h('div', { 'class': 'form-section' }, fe.el, h('h2', null, icon('users'), '注册'), h('div', { style: { 'margin-top': '12px' } }, invite)),
          h('div', { 'class': 'form-section' }, h('h2', null, icon('edit'), '自定义样式'), h('p', { 'class': 'section-desc' }, '保存后前台刷新即可看到效果。'), h('div', { 'class': 'stack', style: { gap: '18px' } }, fApp, fFest)),
          h('div', { 'class': 'sticky-actions' }, saveBtn, dirtyNote));
        function collect() { return { invite_required: invite._input.checked, append_css: fApp._ta.value, festive_css: fFest._ta.value }; }
        var baseline = JSON.stringify(collect());
        function markDirty() { dirty = JSON.stringify(collect()) !== baseline; dirtyNote.hidden = !dirty; }
        form.addEventListener('input', markDirty);
        form.addEventListener('change', markDirty);
        form.addEventListener('submit', function (e) {
          e.preventDefault();
          fe.hide(); setFieldError(fApp, ''); setFieldError(fFest, '');
          var body2 = collect(), bad = false;
          [[fApp, 'append_css'], [fFest, 'festive_css']].forEach(function (p) {
            if (new Blob([body2[p[1]]]).size > 200 * 1024) { setFieldError(p[0], '不能超过 200 KB'); bad = true; }
          });
          if (bad) return;
          busy(saveBtn, function () {
            return POST('/settings', body2).then(function () { toast('站点设置已保存'); baseline = JSON.stringify(collect()); markDirty(); });
          }).catch(function (err) {
            var m = errMsg(err);
            if (/append_css/.test(m)) setFieldError(fApp, m); else if (/festive_css/.test(m)) setFieldError(fFest, m); else fe.show(m);
          });
        });
        replace(body, form);
      }
      load();
      var warn = function (e) { if (dirty) { e.preventDefault(); e.returnValue = ''; } };
      window.addEventListener('beforeunload', warn);
      return { destroy: function () { window.removeEventListener('beforeunload', warn); } };
    }
  });

  /* =====================================================================
   * 操作日志
   * ===================================================================== */
  var BULK_LABEL = { pin: '置顶', unpin: '取消置顶', lock: '锁定', unlock: '解锁', award: '设为精华', unaward: '取消精华', rotate: '加入轮播', unrotate: '移出轮播', 'delete': '删除', restore: '恢复', approve: '审核通过', reject: '审核拒绝', move: '移动', hide: '隐藏', unhide: '取消隐藏' };
  var ADMIN_ACTIONS = {
    edit_post: '编辑帖子', save_risk_config: '保存风控策略', save_word: '保存敏感词', delete_word: '删除敏感词', import_words: '导入敏感词',
    save_ip_ban: '保存 IP 封禁', delete_ip_ban: '解除 IP 封禁', save_ai_config: '保存 AI 配置', save_settings: '保存站点设置',
    member_logout_all: '强制下线', member_reset_otp: '重置两步验证', member_delete_content: '删除用户全部内容', member_unhide_content: '取消隐藏用户内容'
  };
  var RES_NAME = { categories: '版块', 'friend-links': '友链', providers: '合作商家', promotions: '广告' };
  function actionLabel(a) {
    if (ADMIN_ACTIONS[a]) return ADMIN_ACTIONS[a];
    var m;
    if ((m = /^posts_(.+)$/.exec(a))) return '帖子 · ' + (BULK_LABEL[m[1]] || m[1]);
    if ((m = /^comments_(.+)$/.exec(a))) return '评论 · ' + (BULK_LABEL[m[1]] || m[1]);
    if ((m = /^save_(.+)$/.exec(a)) && RES_NAME[m[1]]) return '保存' + RES_NAME[m[1]];
    if ((m = /^delete_(.+)$/.exec(a)) && RES_NAME[m[1]]) return '删除' + RES_NAME[m[1]];
    return a;
  }
  route('logs', {
    title: '操作日志',
    render: function (el, r) {
      return ListPage(el, r, {
        page: 'logs', title: '操作日志', desc: '管理员在后台执行的所有操作。鸡腿、禁言等对用户的处罚另见公开处罚记录。',
        headActions: function () { return [h('a', { 'class': 'btn', href: '/ruling', target: '_blank', rel: 'noopener' }, icon('scale'), '公开处罚记录')]; },
        endpoint: '/logs',
        filters: [
          { key: 'admin', label: '管理员', type: 'text', placeholder: 'UID 或用户名' },
          { key: 'action', label: '操作', type: 'text', placeholder: '操作代码，如 posts_ 或 save_word' }
        ],
        sizes: [30, 50, 100, 200], defaultSize: 30,
        params: function (ctx) { return { admin: ctx.Q('admin'), action: ctx.Q('action') }; },
        emptyTitle: '没有操作记录',
        columns: [
          { label: '时间', cls: 'nowrap', render: function (l) { return timeEl(l.created_at); } },
          { label: '管理员', cls: 'nowrap', render: function (l) { return memberLink(l.admin_id, l.admin_name); } },
          { label: '操作', cls: 'nowrap', render: function (l, ctx) {
            return [h('b', null, actionLabel(l.action)), h('div', { 'class': 'sub' }, h('button', { type: 'button', 'class': 'link-btn mono small', style: { 'font-weight': '400', color: 'var(--text-2)' }, title: '筛选该操作', onclick: function () { ctx.setQuery({ action: l.action }); } }, l.action))];
          } },
          { label: '对象', cls: 'text-cell', render: function (l) { return l.target ? h('span', { 'class': 'mono small' }, l.target) : h('span', { 'class': 'faint' }, '—'); } },
          { label: '详情', cls: 'text-cell', render: function (l) { return l.detail ? h('span', { 'class': 'small muted' }, l.detail) : h('span', { 'class': 'faint' }, '—'); } },
          { label: 'IP', cls: 'nowrap mono', render: function (l) { return l.ip || '—'; } }
        ]
      });
    }
  });

  /* =====================================================================
   * Boot
   * ===================================================================== */
  buildShell();
  refreshBadges();
  if (!location.hash || location.hash === '#' || location.hash === '#/') history.replaceState(null, '', '#/dashboard');
  onRoute();
})();
