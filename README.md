# NodeSeek（原版前端分支）

> 这是 `classic` 分支：保持原站的界面，使用原站前端打包文件。仓库默认的 [`main`](../../tree/main) 分支是重写的新版前端（服务端渲染 + TypeScript），不需要任何原站文件。两个分支的接口和数据库一致，可以共用同一个数据库，也可以同时部署、让每个用户自己选择界面（见 `main` 分支的 [deploy/README.md](../../blob/main/deploy/README.md#同时提供两套界面)）。

NodeSeek 风格论坛的服务端，使用 Go、PostgreSQL 和 Redis 重写。服务端按原站前端的要求输出同样的 HTML 骨架、`window.__config__` 和 JSON 接口，原站前端打包文件（Vue 2 / Vite）不做修改即可运行。

## 功能

- **社区**：版块、主题与楼层、点赞与点踩、收藏、关注、屏蔽、私信、回复和 @ 提醒、投票、抽奖楼层、签到、等级、鸡腿与星辰经济体系、邀请码。
- **Markdown**：纯 Go 实现（goldmark + chroma），兼容原站语法：表情贴纸、@ 提及、站内链接改写、提示块和代码高亮。所有输出经过 XSS 测试，不允许原始 HTML。
- **全文搜索**：基于 PostgreSQL 全文检索，不依赖扩展。服务端自行分词（中日韩文字按单字和双字切分），支持 `a b`、`a OR b`、`-a`。
- **管理控制台**（`/control`）：概览、审核队列、帖子和评论管理、用户管理、版块、友链、商家、广告、操作日志。版主在帖子内另有「管理」菜单，所有操作都写入公开的处理记录（`/ruling`）。
- **风控**：敏感词（拦截、送审、替换）、链接数量限制、重复内容、发帖间隔、新账户限制、注册频率、邮箱域名黑白名单、登录失败限制、IP 和 CIDR 封禁。
- **举报**：用户举报先交给 AI 初审，达到人数阈值自动隐藏，最后由版主复核。
- **AI**（可选）：支持 Anthropic Claude 和 OpenAI 兼容接口，用于内容审核、举报初审和主题摘要，并记录每次调用。
- **迁移**：`cmd/import-discourse` 从 Discourse 导入用户、主题、回复和附件。用户保留原密码，旧链接自动跳转。

## 前端资源

本分支已包含原站的前端资源，放在 `web/public` 下与原站相同的路径：JS 和 CSS 打包文件、表情贴纸、图标和字体，克隆后即可构建运行。这些文件取自原站，未做修改，其 SHA-256 列在 [`web/frontend-assets.sha256`](web/frontend-assets.sha256)：

```bash
make check-assets   # 核对文件是否齐全且未被改动
```

表情贴纸放在 `web/public/static/image/sticker/<分组>/` 下，例如 `xhj/001.png` 对应 `:xhj001:`。缺少某个贴纸时，对应代码按原文显示。

本项目自己编写的前端文件：管理控制台（`web/public/static/admin/`）、帖内管理菜单（`static/js/admin-panel.js`）、举报（`static/js/report.js`）、站点图标（`static/image/brand/`）。另有开源的 Pure CSS 和 markdown-it。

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

不用 Docker 运行应用（需要 Go 1.25 及以上）：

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
| `CONTACT_EMAIL`、`TELEGRAM_*`、`TWITTER`、`FRIEND_SITE_*` | 空 | 页脚的联系方式和友站链接。友站链接为空时不显示 |
| `ABOUT_POST`、`TERMS_POST` 等 `*_POST` | 原站帖子编号 | 页脚「关于」「条款」等链接指向的帖子 |
| `PAYMENT_ORIGINS` | 空 | 允许打开星辰支付弹窗的其他来源 |
| `UI_SWITCH` | `false` | 同时部署新版和经典界面时设为 `true`，页面上会显示切换入口，见 [`main` 分支的 deploy/README.md](../../blob/main/deploy/README.md#同时提供两套界面) |
| `BACKGROUND_JOBS` | `true` | 是否运行后台任务（浏览量写回、搜索索引、AI 审核队列、NodeSeek 同步）。同时部署两套界面时，第二个容器设为 `false` |

站点级设置（自定义 CSS、节日 CSS、是否仅限邀请注册、风控和 AI 配置）保存在数据库中，在控制台修改。

## 开发

```bash
make test   # 单元测试
make vet
```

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
| `web/public` | 静态文件，包括原站前端资源 |
| `deploy` | 生产环境的 Compose、Caddy 和 WARP 配置 |

## 许可证

本项目代码以 [MIT](LICENSE) 许可证发布。仓库内的 markdown-it（MIT）和 Pure CSS（BSD）沿用各自的许可证。`web/frontend-assets.sha256` 所列的原站前端资源（JS、CSS、贴纸、图片和字体）来自 NodeSeek 原站，版权归原作者所有，不在本许可证范围内。
