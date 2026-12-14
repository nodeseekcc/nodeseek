# 生产部署参考

部署步骤见 [README](../README.md#生产部署)。本文说明 `deploy/` 中各文件的作用，以及运维时需要了解的细节。

| 文件 | 作用 |
|---|---|
| `docker-compose.yml` | Caddy → app → PostgreSQL + Redis。必须在 `.env` 中设置 `SITE_HOST`、`ACME_EMAIL` 和 `POSTGRES_PASSWORD` |
| `docker-compose.override.yml` | WARP 网关和内部网络 `forum`。与 `docker-compose.yml` 放在同一目录时，`docker compose` 会自动加载 |
| `warp/` | WARP 网关镜像（`Dockerfile`）和启动脚本（`start.sh`） |
| `Caddyfile` | 自动 HTTPS、`/uploads/*` 静态文件、真实客户端 IP |
| `import-discourse.sh` | 导入 Discourse 数据库备份 |

## 出站网络与 WARP

应用容器只加入内部网络 `forum`，这个网络没有通往公网的默认路由。所有出站连接（SMTP、Turnstile、AI 接口等）都通过 `WARP_PROXY` 指定的 SOCKS5 代理发出。每次新建连接前，应用会先通过代理请求 `https://www.cloudflare.com/cdn-cgi/trace`，确认结果为 `warp=on` 后才放行；确认失败时拒绝连接。

WARP 网关从 Cloudflare 官方签名的 APT 源安装 `cloudflare-warp`。首次启动时执行 `warp-cli --accept-tos registration new` 完成注册，注册信息保存在 `warp_state` 卷中。网关只在 `172.28.64.2:40001` 上提供转发；WARP 断开时，脚本关闭转发并退出，由 Docker 重启。

网关容器需要 `/dev/net/tun` 和 `NET_ADMIN` 权限。部署前请确认 `172.28.64.0/24` 与服务器上的其他网络不冲突；如需更换网段，同时修改 `docker-compose.override.yml` 和 `warp/start.sh` 中的 IP。

检查 WARP 状态：

```bash
docker compose exec warp warp-cli --accept-tos status
docker compose exec warp sh -c 'curl -fsS --proxy socks5h://127.0.0.1:40000 https://www.cloudflare.com/cdn-cgi/trace | grep "^warp="'
```

应用连接内部网络后，Docker 可能不发布它的主机端口。在服务器上检查应用时，请在容器内访问：

```bash
docker compose exec app wget -qO- http://127.0.0.1:8080/ >/dev/null && echo ok
```

Caddy 同时连接两个网络，负责入站流量。它通过 `HTTP_PROXY` / `HTTPS_PROXY` 环境变量使用同一个代理。宿主机上的服务、镜像拉取以及不读取代理变量的程序，都不受上述出站策略约束。

## 真实客户端 IP

应用信任 `True-Client-IP` 和 `X-Real-IP` 请求头。Caddyfile 对每个请求都会改写它们：来自 Cloudflare IP 段的请求取 `CF-Connecting-IP`，其他请求取 TCP 对端地址。站点不经过 Cloudflare 时同样适用。

应用端口只绑定在 `127.0.0.1` 上，外部只能经由 Caddy 访问它，客户端无法伪造这些请求头。

## 更新与迁移

```bash
docker save nodeseek:latest | gzip | ssh root@服务器 'gunzip -c | docker load'
ssh root@服务器 'cd /srv/nodeseek && docker compose up -d --no-deps app'
```

数据库迁移在应用启动时自动执行。更新前建议备份数据库，并给当前镜像打一个标签以便回滚：

```bash
docker tag nodeseek:latest nodeseek:rollback
```

## 备份

每天用 `pg_dump` 备份数据库。例如，写入 `/etc/cron.d/nodeseek-backup`：

```cron
30 4 * * * root cd /srv/nodeseek && docker compose exec -T postgres pg_dump -U nodeseek nodeseek | gzip > backup/$(date +\%F).sql.gz && find backup -name '*.sql.gz' -mtime +14 -delete
```

`docker-compose.yml` 已将 `./backup` 挂载到 PostgreSQL 容器的 `/backup`。从 Discourse 导入的附件位于 `./uploads`，也需要一并备份。

## 从 Discourse 迁移

1. 在 Discourse 服务器上导出所需的表（命令见 `import-discourse.sh` 开头的注释），并把 `shared/standalone/uploads` 复制到 `/srv/nodeseek/uploads`。
2. 首次导入时目标库必须为空：

   ```bash
   ./import-discourse.sh import/discourse.sql.gz
   ```

   加上 `-reset` 参数会**清空现有的全部用户和内容**后重新导入。

导入后，用户保留原 ID 和 Discourse 密码（PBKDF2 哈希，首次登录时转换为 bcrypt）；没有密码的账户使用邮箱验证码登录。主题保留原 ID，`/t/...`、`/u/...`、`/c/...` 等旧链接会跳转到新地址。附件由 Caddy 在 `/uploads/*` 提供。
