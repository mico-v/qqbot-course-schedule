# 部署说明

目标形态：`/opt/qqbot-course-schedule` + systemd + Caddy 反代（TLS 由 Caddy 提供，机器人只监听 `127.0.0.1`）。

## 从 GitHub Release 安装或升级

可直接使用 Release 提供的 Linux amd64/arm64 静态运行包，先按 [RELEASE.md](../RELEASE.md)
验证 `SHA256SUMS` 并解压。包内已嵌入 WebUI、字体及时区数据，服务器无需 Go 或 Node。

首次安装：创建下面“手动步骤”中的服务用户和目录，把包内 `bin/qqbot-course-schedule` 安装到
`/opt/qqbot-course-schedule/bin/`，从 `config.example.json` 复制并填写真实配置（权限 600），
安装服务和反代配置后启动。`deploy/deploy.sh` 是源码构建部署工具，不是 Release 安装器。

升级时先备份配置和 SQLite，停止服务，再替换二进制；不要用配置样例覆盖已有 `config.json`，
也不要删除 `data/`。启动后检查 `/healthz` 与日志中的版本。失败时停服恢复旧二进制；
若新版本做过数据迁移，回滚前同时核对数据库兼容性，必要时在停服状态下恢复对应备份。

GitHub 工作流只发布 Release，不会上传生产配置、连接服务器或自动重启服务。

## 从源码一键部署

```bash
# 本地准备：填写 config.json（可从 config.example.json 复制）
./deploy/deploy.sh                 # 测试 → 构建 → 上传 → 重启 → 健康检查
./deploy/deploy.sh --skip-tests    # 跳过 go test
./deploy/deploy.sh --web           # 先用 npm 重新构建 web/dist（需要 Node）
./deploy/deploy.sh --caddy         # 同时安装/更新 Caddy 反代，需 CADDY_DOMAIN
HOST=myserver ./deploy/deploy.sh   # 指定 SSH 主机别名（默认 as）
```

可覆盖的环境变量：`HOST`、`REMOTE_DIR`、`SERVICE`、`RUN_USER`、`LOCAL_PORT`、
`CADDY_DOMAIN`（站点域名，回调与管理台同域）。

例如：`CADDY_DOMAIN=kb.example.com ./deploy/deploy.sh --caddy`

脚本会：

1. 架构检查、`gofmt`、`go test ./...`；
2. 构建 `linux/amd64` 静态二进制（版本号取 `git describe`）；
3. 首次部署时创建 `qqbot` 用户、`/opt/qqbot-course-schedule/{bin,data}`，上传 `config.json`（600 权限）与 systemd unit；
4. 二进制先传 `/tmp` 再 `install` 原子替换，随后 `systemctl restart`；
5. 轮询 `/healthz`，失败时自动打印 `journalctl` 最近日志。

Caddy 反代只装一次即可（`--caddy` 会覆盖生成 `/etc/caddy/Caddyfile.d/qqbot.caddy` 并 reload）。
生成的配置只有一个站点：`/webhook`、`/healthz`、`/images/*`、`/files/*` 与
管理台（`/admin`、`/login`、`/api/*`）同域反代，管理台由登录页 + 会话 Cookie 保护。

## 手动步骤（备用）

```bash
# 构建
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
  -ldflags "-s -w -X main.version=$(git rev-parse --short HEAD)" \
  -o bin/qqbot-course-schedule ./cmd/bot

# 远端准备（root）
useradd -r -m -d /opt/qqbot-course-schedule -s /sbin/nologin qqbot
mkdir -p /opt/qqbot-course-schedule/{bin,data}

# 上传
scp bin/qqbot-course-schedule <host>:/opt/qqbot-course-schedule/bin/
scp config.json <host>:/opt/qqbot-course-schedule/
ssh <host> 'chown -R qqbot:qqbot /opt/qqbot-course-schedule && chmod 600 /opt/qqbot-course-schedule/config.json'

# systemd
scp deploy/qqbot-course-schedule.service <host>:/etc/systemd/system/
ssh <host> 'systemctl daemon-reload && systemctl enable --now qqbot-course-schedule'

# Caddy
scp deploy/qqbot.caddy <host>:/etc/caddy/Caddyfile.d/qqbot.caddy
ssh <host> 'caddy validate --config /etc/caddy/Caddyfile && systemctl reload caddy'

# 验证
ssh <host> 'curl -s 127.0.0.1:18080/healthz'
curl -s https://<你的域名>/healthz
# event_mode 为 webhook/both 时期望 401；为纯 websocket 时期望 404
curl -s -o /dev/null -w '%{http_code}\n' -X POST https://<你的域名>/webhook -d '{}'
```

## 配置要点

- `bind=127.0.0.1`、`port=18080`：不直接对外，回环监听时端口不受平台 80/443/8080/8443 限制。
- `event_mode=websocket` 时服务主动连接平台网关，`/webhook` 返回 404；
  `event_mode=webhook` 或 `both` 时，平台回调填 `https://<你的域名>/webhook`
  （Caddy 443，符合平台要求）。
- `public_base_url` 可选，仅公开编辑链接和 Markdown 图片嵌入依赖它；群卡片图片、
  时间线、榜单和导出文件使用 QQ 官方本地文件分片上传，不需要域名或图床。

## 运维

```bash
systemctl status qqbot-course-schedule
journalctl -u qqbot-course-schedule -f
systemctl restart qqbot-course-schedule
```

- 数据目录：`/opt/qqbot-course-schedule/data`（SQLite、图片缓存，需可写）
- 备份：`sqlite3 /opt/qqbot-course-schedule/data/course_schedule.sqlite3 ".backup '<目标路径>'"`
- v6 → v7 首次启动会额外生成 `course_schedule.sqlite3.v6.<timestamp>.bak`

- 图片缓存：启动时和每小时自动分批清理超过 24h 的 JPEG；停机期间不执行清理，下次启动恢复。头像缓存保存有界缩略图，升级不需要迁移课表数据库或新增配置。
