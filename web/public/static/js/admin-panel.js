/*
 * Admin moderation panel.
 *
 * The legacy bundles call window.adminPanel.manage({commentId, floorIndex,
 * postId, poster:{name, uid}, ...}) from the comment menu, the user space and
 * the ruling log. This file provides that object. It talks to
 *   GET  /api/admin/target?commentId=&uid=
 *   POST /api/admin/manage   (body = ruling "request" JSON)
 */
(function () {
  if (window.adminPanel) return;

  var css = '' +
    '.nsk-admin-mask{position:fixed;inset:0;background:rgba(0,0,0,.45);z-index:9998;display:flex;align-items:center;justify-content:center}' +
    '.nsk-admin{background:#fff;color:#222;width:min(520px,94vw);max-height:90vh;overflow:auto;border-radius:10px;padding:16px 20px;box-shadow:0 8px 30px rgba(0,0,0,.3);font-size:14px}' +
    '.dark-layout .nsk-admin{background:#2b2b2b;color:#ddd}' +
    '.nsk-admin h3{margin:0 0 10px;font-size:18px}' +
    '.nsk-admin fieldset{border:1px solid #ccc;border-radius:6px;margin:10px 0;padding:8px 12px}' +
    '.nsk-admin legend{padding:0 4px;font-weight:bold}' +
    '.nsk-admin label{display:flex;align-items:center;gap:8px;margin:6px 0}' +
    '.nsk-admin label>span{min-width:84px}' +
    '.nsk-admin input[type=text],.nsk-admin input[type=number],.nsk-admin select{flex:1;padding:4px 6px;border:1px solid #bbb;border-radius:4px;background:inherit;color:inherit}' +
    '.nsk-admin .ops{display:flex;justify-content:flex-end;gap:10px;margin-top:12px}' +
    '.nsk-admin .ops button{padding:6px 16px;border-radius:5px;border:1px solid #888;background:#f5f5f5;cursor:pointer}' +
    '.nsk-admin .ops button.primary{background:#2ea44f;border-color:#2ea44f;color:#fff}' +
    '.nsk-admin .muted{color:#888;font-size:12px}';

  function el(tag, attrs, children) {
    var e = document.createElement(tag);
    attrs = attrs || {};
    for (var k in attrs) {
      if (k === 'text') e.textContent = attrs[k];
      else if (k === 'checked') e.checked = !!attrs[k];
      else if (k === 'value') e.value = attrs[k];
      else e.setAttribute(k, attrs[k]);
    }
    (children || []).forEach(function (c) { if (c) e.appendChild(c); });
    return e;
  }

  function row(label, input) { return el('label', {}, [el('span', { text: label }), input]); }

  function alertMsg(msg) { (window.mscAlert || window.alert)(msg); }

  function manage(info) {
    info = info || {};
    var poster = info.poster || {};
    var commentId = info.commentId;
    var uid = poster.uid;
    var q = [];
    if (commentId && commentId > 0) q.push('commentId=' + encodeURIComponent(commentId));
    if (uid) q.push('uid=' + encodeURIComponent(uid));
    fetch('/api/admin/target?' + q.join('&')).then(function (r) { return r.json(); }).then(function (t) {
      if (!t.success) { alertMsg(t.message || '获取信息失败'); return; }
      open(info, t);
    }).catch(function () { alertMsg('网络错误'); });
  }

  function open(info, t) {
    if (!document.getElementById('nsk-admin-style')) {
      var st = el('style', { id: 'nsk-admin-style' });
      st.textContent = css;
      document.head.appendChild(st);
    }
    var c = t.comment, p = t.post, m = t.member || {};
    var isComment = !!c;
    var isPost = isComment && c.floor === 0 && p;
    var me = (window.__config__ && __config__.user) || {};
    var isCreater = (me.roles || []).some(function (r) { return r.name === 'creater'; });

    var f = {};
    var box = el('div', { class: 'nsk-admin' });
    var title = isPost ? '管理帖子' : isComment ? '管理评论 #' + c.floor : '管理用户';
    box.appendChild(el('h3', { text: title }));
    box.appendChild(el('div', { class: 'muted', text: '用户：' + (m.name || '') + ' (uid:' + (m.id || '') + ')  鸡腿 ' + (m.coin || 0) + '  星辰 ' + (m.stardust || 0) + (m.suspended_until ? '  禁言至 ' + new Date(m.suspended_until).toLocaleString() : '') }));

    // coin / stardust
    f.coin = el('input', { type: 'number', value: '0' });
    f.reason = el('input', { type: 'text', placeholder: '理由' });
    f.stardust = el('input', { type: 'number', value: '0' });
    box.appendChild(el('fieldset', {}, [el('legend', { text: '奖惩' }), row('鸡腿变动', f.coin), row('理由', f.reason), row('星辰变动', f.stardust)]));

    if (isPost) {
      f.title = el('input', { type: 'text', value: p.title });
      f.category = el('select');
      (t.categories || []).forEach(function (cat) {
        var o = el('option', { value: cat.key, text: cat.cn_text });
        if (cat.key === p.category) o.selected = true;
        f.category.appendChild(o);
      });
      f.rank = el('input', { type: 'number', value: String(p.rank), min: '0', max: '255' });
      f.locked = el('input', { type: 'checkbox', checked: p.locked });
      f.award = el('input', { type: 'checkbox', checked: p.award });
      f.pinned = el('input', { type: 'checkbox', checked: p.pinned });
      f.rotate = el('input', { type: 'checkbox', checked: p.rotate });
      box.appendChild(el('fieldset', {}, [el('legend', { text: '帖子' }), row('标题', f.title), row('版块', f.category),
        row('阅读权限', f.rank), row('锁定', f.locked), row('推荐阅读', f.award), row('列表置顶', f.pinned), row('首页轮播', f.rotate)]));
    }
    if (isComment) {
      f.hide = el('input', { type: 'checkbox', checked: c.hidden });
      f.pin = el('input', { type: 'checkbox', checked: c.pinned });
      f.del = el('input', { type: 'checkbox', checked: c.deleted || (isPost && p.deleted) });
      var items = [el('legend', { text: isPost ? '主楼' : '评论' }), row('隐藏内容', f.hide)];
      if (!isPost) items.push(row('置顶评论', f.pin));
      items.push(row(isPost ? '删除帖子' : '删除评论', f.del));
      box.appendChild(el('fieldset', {}, items));
    }
    f.suspend = el('input', { type: 'number', value: '', placeholder: '天数，0为解除，留空不变' });
    var userItems = [el('legend', { text: '用户' }), row('禁言', f.suspend)];
    if (!isComment) {
      f.hideAll = el('input', { type: 'checkbox', checked: m.hide_all });
      userItems.push(row('隐藏全部内容', f.hideAll));
    }
    if (isCreater) {
      f.role = el('select');
      f.role.appendChild(el('option', { value: '', text: '不修改角色' }));
      (t.roles || []).forEach(function (r) {
        var has = (m.roles || []).some(function (x) { return x.name === r.name; });
        f.role.appendChild(el('option', { value: (has ? '-' : '+') + r.name, text: (has ? '移除 ' : '授予 ') + r.display_text }));
      });
      userItems.push(row('角色', f.role));
    }
    box.appendChild(el('fieldset', {}, userItems));

    var mask = el('div', { class: 'nsk-admin-mask' }, [box]);
    var cancel = el('button', { type: 'button', text: '取消' });
    var submit = el('button', { type: 'button', class: 'primary', text: '提交' });
    box.appendChild(el('div', { class: 'ops' }, [cancel, submit]));
    cancel.onclick = function () { mask.remove(); };
    mask.addEventListener('click', function (e) { if (e.target === mask) mask.remove(); });

    submit.onclick = function () {
      var req = { target: isComment ? { id: c.id } : { uid: m.id } };
      var coin = parseInt(f.coin.value, 10) || 0;
      if (coin) req.coin = { coin_diff: coin, reason: f.reason.value.trim() || '管理员调整' };
      var sd = parseInt(f.stardust.value, 10) || 0;
      if (sd) req.stardust = { stardust_diff: sd };
      if (isPost) {
        var ps = {};
        if (f.title.value.trim() && f.title.value.trim() !== p.title) ps.title = f.title.value.trim();
        if (f.category.value !== p.category) ps.category = f.category.value;
        var rk = parseInt(f.rank.value, 10);
        if (!isNaN(rk) && rk !== p.rank) ps.rank = rk;
        if (f.locked.checked !== p.locked) ps.locked = f.locked.checked;
        if (f.award.checked !== p.award) ps.award = f.award.checked;
        if (f.pinned.checked !== p.pinned) ps.pinned = f.pinned.checked;
        if (f.rotate.checked !== p.rotate) ps.rotate = f.rotate.checked;
        if (Object.keys(ps).length) req.postSummary = ps;
      }
      if (isComment) {
        if (f.hide.checked !== c.hidden) req.hideComment = { status: f.hide.checked };
        if (!isPost && f.pin.checked !== c.pinned) req.pinComment = { status: f.pin.checked };
        var wasDeleted = c.deleted || (isPost && p.deleted);
        if (f.del.checked !== wasDeleted) req.deleteComment = { status: f.del.checked };
      } else if (f.hideAll && f.hideAll.checked !== m.hide_all) {
        req.hideComment = { status: f.hideAll.checked };
      }
      if (f.suspend.value !== '') {
        var days = parseInt(f.suspend.value, 10) || 0;
        req.suspend = days > 0 ? { status: true, value: days } : { status: false };
      }
      if (f.role && f.role.value) req.role = { name: f.role.value.slice(1), status: f.role.value[0] === '+' };
      if (Object.keys(req).length === 1) { alertMsg('没有任何修改'); return; }
      submit.disabled = true;
      fetch('/api/admin/manage', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(req) })
        .then(function (r) { return r.json(); })
        .then(function (r) {
          submit.disabled = false;
          if (!r.success) { alertMsg(r.message || '操作失败'); return; }
          mask.remove();
          alertMsg('操作成功');
          setTimeout(function () { location.reload(); }, 600);
        }).catch(function () { submit.disabled = false; alertMsg('网络错误'); });
    };
    document.body.appendChild(mask);
  }

  window.adminPanel = { manage: manage };
})();
