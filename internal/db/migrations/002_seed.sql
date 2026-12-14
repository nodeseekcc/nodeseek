-- Default data

INSERT INTO categories (key, cn_text, icon, description, show_in_nav, admin_only, customizable, show_in_index, login_required, post_fee, sort) VALUES
 ('daily',       '日常',   'tea',              '日常交流板块，通用话题分区', TRUE,  FALSE, FALSE, TRUE,  FALSE, 0, 1),
 ('tech',        '技术',   'formula',          '分享交流技术相关，比如技术方案分享，科技新闻，技术咨询与交流', TRUE, FALSE, FALSE, TRUE, FALSE, 0, 2),
 ('info',        '情报',   'receiver',         '传递行业新闻，推广好项目好软件，推广个人开发者的创意作品', TRUE, FALSE, FALSE, TRUE, FALSE, 0, 3),
 ('review',      '测评',   'dashboard-one',    '服务器测评，欢迎分享测试跑分及个人评价', TRUE, FALSE, FALSE, TRUE, FALSE, 0, 4),
 ('trade',       '交易',   'dollar',           '二手物品交易板块，交易内容不限于vps、电子设备等；禁止打广告；禁止非法交易', TRUE, FALSE, TRUE, TRUE, FALSE, 0, 5),
 ('carpool',     '拼车',   'car',              '拼车拼团板块，包括但不限于Netflix，Office 365，Google One，YouTube，Spotify等等', TRUE, FALSE, FALSE, TRUE, FALSE, 0, 6),
 ('promotion',   '推广',   'hold-interface',   '广告推广专区，禁止在本区外发布推广内容', TRUE, FALSE, FALSE, FALSE, FALSE, 0, 7),
 ('life',        '生活',   'oval-love-two',    '聊聊工作、生活、感情，不要阴阳怪气', FALSE, FALSE, TRUE, FALSE, FALSE, 0, 8),
 ('dev',         'Dev',    'terminal',         '论坛开发及bug反馈区', FALSE, FALSE, FALSE, TRUE, FALSE, 0, 9),
 ('photo-share', '贴图',   'pic-one',          '贴图板块，一般发布日常图片/沙雕图/帅哥美女，禁止NSFW', FALSE, FALSE, TRUE, TRUE, FALSE, 0, 10),
 ('expose',      '曝光',   'face-recognition', '曝光板块，仅用于反馈诈骗行为', FALSE, FALSE, FALSE, TRUE, FALSE, 0, 11),
 ('inside',      '内版',   'open-one',         '内版，帖子仅登录可见', FALSE, FALSE, FALSE, TRUE, TRUE, 5, 12),
 ('meaningless', '无意义', 'texture',          '无意义内容回收站', FALSE, TRUE, FALSE, FALSE, FALSE, 0, 13),
 ('sandbox',     '沙盒',   'experiment',       '沙盒主要用来测试发帖', FALSE, FALSE, FALSE, FALSE, FALSE, 0, 14)
ON CONFLICT (key) DO NOTHING;

INSERT INTO roles (id, name, display_text) VALUES
 (1, 'creater',   '站长'),
 (2, 'admin',     '管理'),
 (3, 'detective', '侦探'),
 (4, 'agency',    '交易中介'),
 (5, 'partner',   '合作商家'),
 (6, 'recycler',  '回收'),
 (7, 'dev',       '开发者')
ON CONFLICT DO NOTHING;
SELECT setval('roles_id_seq', GREATEST((SELECT max(id) FROM roles), 1));

INSERT INTO site_settings (key, value) VALUES
 ('append_css', '.role-partner {
    background-color: #338fc6;
    border-color: #338fc6;
    color: white;
}

.role-recycler {
    display: inline-block;
    border-radius: 25px;
    font-weight: bold;
    color: white;
    border: none;
}

.role-recycler {
    position: relative;
    padding-left:26px;
    padding-right:10px;
    background: linear-gradient(135deg, #3e4e3e, #2f3a2f);
}

.role-recycler span::before {
  content: "♻";
  position: absolute;
  left: 6px;
  top: 50%;
  transform: translateY(-55%);
  font-size: 16px;
  color: #76ff03;
  opacity: 0.7;
  vertical-align: middle;
}

#nsk-left-panel-container .category-list li:not(.current-category) {
    opacity:0.5;
}
'),
 ('invite_required', 'false'),
 ('festive_css', '')
ON CONFLICT (key) DO NOTHING;
