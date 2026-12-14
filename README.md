# NodeSeek

NodeSeek 风格的论坛，使用 Go、PostgreSQL 和 Redis 编写。页面由服务端渲染（`html/template`），前端是少量按页面加载的 TypeScript 模块，用 Vite 构建，不依赖前端框架。

> 想保持原站界面，可以使用 [`classic`](../../tree/classic) 分支：它自带原站的前端打包文件（不在 MIT 许可范围内），接口和数据库与本分支一致，两个分支可以共用同一个数据库，也可以同时部署、让用户自己选择界面（见 [deploy/README.md](deploy/README.md#同时提供两套界面)）。

## 功能

- **社区**：版块、主题与楼层、点赞与点踩、收藏、关注、屏蔽、私信、回复和 @ 提醒、投票、抽奖楼层、签到、等级、鸡腿与星辰经济体系、邀请码。
- **页面**：服务端直接输出完整 HTML，未登录用户和搜索引擎不需要执行 JavaScript 就能看到内容。每个页面带标题、描述、canonical、分页链接、Open Graph 和 JSON-LD 结构化数据，并提供 `sitemap.xml` 和 RSS。支持浅色和深色主题，适配手机。
- **Markdown**：纯 Go 实现（goldmark + chroma），支持表情贴纸、@ 提及、站内链接改写、提示块和代码高亮。所有输出经过 XSS 测试，不允许原始 HTML。
- **全文搜索**：基于 PostgreSQL 全文检索，不依赖扩展。服务端自行分词（中日韩文字按单字和双字切分），支持 `a b`、`a OR b`、`-a`。
- **管理控制台**（`/control`）：概览、审核队列、帖子和评论管理、用户管理、版块、友链、商家、广告、操作日志。版主在帖子内另有「管理」菜单，所有操作都写入公开的处理记录（`/ruling`）。
- **风控**：敏感词（拦截、送审、替换）、链接数量限制、重复内容、发帖间隔、新账户限制、注册频率、邮箱域名黑白名单、登录失败限制、IP 和 CIDR 封禁。
- **举报**：用户举报先交给 AI 初审，达到人数阈值自动隐藏，最后由版主复核。
- **AI**（可选）：支持 Anthropic Claude 和 OpenAI 兼容接口，用于内容审核、举报初审和主题摘要，并记录每次调用。
- **迁移**：`cmd/import-discourse` 从 Discourse 导入用户、主题、回复和附件。用户保留原密码，旧链接自动跳转。

## 前端

前端源码在 `web/frontend`（TypeScript + Vite），构建结果输出到 `web/public/static/next`。Docker 镜像构建时会自动完成这一步；不用 Docker 时执行：

```bash
make frontend   # 需要 Node.js 20 及以上
```

**表情贴纸**不随仓库分发。需要时放在 `web/public/static/image/sticker/<分组>/` 下，例如 `xhj/001.png` 对应 `:xhj001:`，编辑器的贴纸面板会自动列出这些文件。缺少某个贴纸时，对应代码按原文显示。

仓库中的其他静态文件：管理控制台（`web/public/static/admin/`）、帖内和用户主页的管理面板（`static/js/admin-panel.js`）和站点图标（`static/image/brand/`）。

## 本地运行

需要 Docker：

```bash
cp .env.example .env
docker compose --profile app up -d --build
```

打开 <http://localhost:8090>。**第一个注册的账户自动成为站长。** 未配置 `SMTP_HOST` 时，邮件验证码会打印在日志里：

```bash
docker compose logs app | grep '\[mail\]'
```

不用 Docker 运行应用（需要 Go 1.25 及以上，并先执行一次 `make frontend`）：

```bash
make up    # 只启动 PostgreSQL（127.0.0.1:5551）和 Redis（127.0.0.1:6393）
export DATABASE_URL='postgres://nodeseek:nodeseek@127.0.0.1:5551/nodeseek?sslmode=disable'
export REDIS_ADDR=127.0.0.1:6393 LISTEN=127.0.0.1:8090 SITE_URL=http://localhost:8090
make run   # 模板从 web/templates 读取，重启即生效
```

需要演示数据时执行 `make seed`，会生成 20 个模拟用户（邮箱 `mockNN@mock.local`，密码 `mockpass`）、约 40 个主题和 400 条回复。`make seed-clean` 删除这些数据。

数据库迁移（`internal/db/migrations/*.sql`）在启动时自动执行。

## 生产部署

推荐的架构如下，全部运行在一台装有 Docker 的服务器上：

```
Caddy（HTTPS，自动申请证书）→ app → PostgreSQL + Redis
                                 └→ WARP 网关（应用的唯一出站通道）
```

1. **构建镜像**：

   ```bash
   docker build -t nodeseek:latest .
   ```

   没有镜像仓库时，可以直接传到服务器：

   ```bash
   docker save nodeseek:latest | gzip | ssh root@服务器 'gunzip -c | docker load'
   ```

2. **准备目录**。把 `deploy/` 下的文件复制到服务器，例如 `/srv/nodeseek`：

   ```
   /srv/nodeseek
   ├── docker-compose.yml           # deploy/docker-compose.yml
   ├── docker-compose.override.yml  # deploy/docker-compose.override.yml（WARP 和内部网络）
   ├── warp/                        # deploy/warp/
   ├── Caddyfile                    # deploy/Caddyfile
   └── .env                         # 见下一步，权限设为 600
   ```

3. **编写 `.env`**：

   ```dotenv
   SITE_HOST=forum.example.com
   SITE_URL=https://forum.example.com
   SITE_NAME=NodeSeek
   ACME_EMAIL=admin@example.com      # 申请 HTTPS 证书用的邮箱
   COOKIE_SECURE=true
   POSTGRES_PASSWORD=换成随机长密码
   WARP_PROXY=socks5h://warp:40001

   SMTP_HOST=smtp.example.com
   SMTP_PORT=587
   SMTP_USER=noreply@example.com
   SMTP_PASSWORD=...
   SMTP_FROM=noreply@example.com

   # 可选
   TURNSTILE_SITEKEY=
   TURNSTILE_SECRET=
   CONTACT_EMAIL=
   ```

4. **启动**：

   ```bash
   cd /srv/nodeseek
   docker compose build warp
   docker compose up -d
   ```

   域名解析到服务器后，Caddy 会自动申请证书。用浏览器打开站点，注册第一个账户作为站长。

5. **更新**：传入新镜像后执行 `docker compose up -d --no-deps app`，只重启应用。

应用只连接内部网络，没有公网出口。发邮件、Turnstile 校验、AI 调用等出站请求都经由 WARP 网关；未设置 `WARP_PROXY` 时，这些请求一律被拒绝。WARP 的工作方式、真实客户端 IP、备份和 Discourse 导入见 [deploy/README.md](deploy/README.md)。

## 配置

全部配置通过环境变量设置，完整列表见 `internal/config/config.go`。

| 变量 | 默认值 | 说明 |
|---|---|---|
| `DATABASE_URL` | `postgres://nodeseek:nodeseek@127.0.0.1:5432/nodeseek` | PostgreSQL 连接串 |
| `REDIS_ADDR` / `REDIS_PASSWORD` / `REDIS_DB` | `127.0.0.1:6379` | Redis 连接 |
| `SITE_URL` / `SITE_NAME` | `http://localhost:8080` / `NodeSeek` | 站点地址和名称，用于绝对链接、分享卡片和站点地图 |
| `COOKIE_SECURE` | `false` | 使用 HTTPS 时设为 `true` |
| `WARP_PROXY` | 空 | 出站 SOCKS5 代理，例如 `socks5h://warp:40001`。为空时禁止应用访问公网 |
| `SMTP_HOST` / `SMTP_PORT` / `SMTP_USER` / `SMTP_PASSWORD` / `SMTP_FROM` | 空 / `465` | 验证码邮件。端口 465 使用 TLS，其他端口使用 STARTTLS |
| `TURNSTILE_SITEKEY` / `TURNSTILE_SECRET` | 空 | Cloudflare Turnstile 人机验证，需同时设置；都为空时不验证 |
| `ANTHROPIC_API_KEY` | 空 | Claude API 密钥，也可以在控制台中设置 |
| `TELEGRAM_BOT_TOKEN` / `TELEGRAM_BOT_ID` | 空 | Telegram 账户绑定 |
| `HEAD_EXTRA` / `BODY_EXTRA` | 空 | 插入每个页面的 HTML，例如统计代码 |
| `CONTACT_EMAIL`、`TELEGRAM_CHANNEL`、`TELEGRAM_GROUP`、`TELEGRAM_CONTACT`、`TWITTER` | 空 | 页脚的联系方式，为空的项不显示 |
| `FRIEND_SITE_NAME` / `FRIEND_SITE_SHORT` / `FRIEND_SITE_URL` | 空 | 版块导航末尾的友站链接 |
| `ABOUT_POST`、`TERMS_POST`、`PROVIDER_RULE_POST`、`PREMIUM_POST`、`AD_POST` | 原站帖子编号 | 页脚「关于」「服务条款」「商家申请规则」等链接指向的帖子，设为 0 隐藏后三项 |
| `PAYMENT_ORIGINS` | 空 | 允许打开星辰付款弹窗（`/stardust/payment`）的其他网站，例如 `https://shop.example.com` |
| `UI_SWITCH` | `false` | 同时部署新版和经典界面时设为 `true`，页面上会显示切换入口，见 [deploy/README.md](deploy/README.md#同时提供两套界面) |
| `BACKGROUND_JOBS` | `true` | 是否运行后台任务（浏览量写回、搜索索引、AI 审核队列、NodeSeek 同步）。同时部署两套界面时，第二个容器设为 `false` |

站点级设置（附加 CSS、节日 CSS、是否仅限邀请注册、风控和 AI 配置）保存在数据库中，在控制台修改。用户可以在「设置 → 外观」中关闭节日装饰；Lv2 及以上的用户可以添加只对自己生效的自定义 CSS。

## 开发

```bash
make test   # 单元测试
make vet
cd web/frontend && npm run typecheck
```

`make run` 从 `web/templates` 读取模板，改模板后重启即可；前端可以用 `cd web/frontend && npm run watch` 边改边构建。

修改 Markdown 渲染相关代码后，可以用 `go test ./internal/markdown -run TestGolden -update` 重新生成 `testdata/golden.json` 中的期望输出。

| 目录 | 内容 |
|---|---|
| `cmd/server` | 程序入口 |
| `cmd/seed` | 演示数据生成 |
| `cmd/import-discourse` | Discourse 导入工具 |
| `internal/config` | 环境变量配置 |
| `internal/db` | 连接池和内嵌的数据库迁移 |
| `internal/markdown` | Markdown 渲染器（goldmark + chroma） |
| `internal/app` | 页面、接口、会话、经济体系、控制台、搜索、风控、举报和 AI |
| `web/templates` | 页面模板（`html/template`） |
| `web/frontend` | 前端 TypeScript 和 CSS（Vite） |
| `web/public` | 静态文件（贴纸需自行放入） |
| `deploy` | 生产环境的 Compose、Caddy 和 WARP 配置 |

## 许可证

本项目代码以 [MIT](LICENSE) 许可证发布。表情贴纸不属于本项目，也不在本许可证范围内。
