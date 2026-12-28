# qqbot-course-schedule

基于 QQ 官方机器人 API v2 + Go 的群聊课表机器人。

项目只支持 QQ 群聊。成员身份始终是 `(group_openid, member_openid)`；
`member_openid` 是平台签发的群内标识，不是昵称或 QQ 号。

## 文档

| 文档 | 内容 |
| --- | --- |
| [CONTRIBUTING.md](CONTRIBUTING.md) | 强制变更流程、文档映射、验证和推送规则 |
| [ARCHITECTURE.md](ARCHITECTURE.md) | 当前架构、身份、端口、SQLite v7、测试和 CI |
| [PLAN.md](PLAN.md) | 当前功能规格、边界和决策 |
| [DEV-GUIDE.md](DEV-GUIDE.md) | 本地开发、调试、测试和部署流程 |
| [RELEASE.md](RELEASE.md) | CI/CD、版本标签、Release 附件与发布步骤 |
| [deploy/README.md](deploy/README.md) | 服务器安装、升级与运维 |
| [CONNECT.md](CONNECT.md) | QQ 平台接入与验收 |
| [REFACTOR-GUIDE.md](REFACTOR-GUIDE.md) | 已结束重构的历史归档 |
| [COVERAGE-AstrBot.md](COVERAGE-AstrBot.md) | AstrBot 适配度研究 |

`docs/` 只保存 QQ 官方文档快照。

## 能力

| 类别 | 功能 |
| --- | --- |
| 课表 | `/课表 [日期/时间] [第N页]`，图片卡片或 Markdown |
| 时间线 | `/时间课表 [日期/时间] [第N页]`，每人一行的全天时间轴 |
| ICS | 群内 `.ics` 自动导入，管理台批量/单人导入导出 |
| WakeUp | `/wakeup`、分享链接/口令/文案导入 |
| 榜单 | `/上课时长榜 [范围] [第N页]` 及别名，群内隔离 |
| 标记 | `/休假`、`/调休`、`/销假`、`/假期` |
| 编辑 | WebUI、revision CAS、成员课表删除确认、公开 token 编辑页 |
| 成员 | 群内昵称、可选 QQ 头像绑定、seen/roster |
| 设置 | 总开关、隔离/全局模式、回复策略、图片/Markdown、昵称、管理员 |
| 平台 | Webhook、互动 ACK、群指令面板、卡片按钮 |

单聊、主动推送和 AI 工具不在当前范围。课表支持隔离模式与显式全局模式；
全局模式会优先按 `union_openid`、缺少 union 时按 `member_openid` 查找成员已有课表。

## 快速开始

```bash
cp config.example.json config.json
$EDITOR config.json
go run ./cmd/bot
```

默认监听 `127.0.0.1:18080`，Webhook 路径 `/webhook`；`event_mode` 设为 `websocket` 时改由长连接接收平台事件，不需要公网回调。群图片和文件通过 QQ 官方分片上传发送，不依赖公网图床。

```bash
curl -s http://127.0.0.1:18080/healthz
```

平台接入见 [CONNECT.md](CONNECT.md)。

## 开发检查

```bash
bash scripts/check-architecture.sh
gofmt -l .
go vet ./cmd/... ./internal/... ./tests/... ./web
go test ./internal/... ./tests/...
```

完整门禁：

```bash
COVERAGE_STAGE=p2 bash scripts/test-all.sh
RUN_WEB=1 COVERAGE_STAGE=p2 bash scripts/test-all.sh
```

当前 Go 总覆盖率 77.8%，CI 强制 75% 下限。后续覆盖率阶梯记录在
[ARCHITECTURE.md](ARCHITECTURE.md#83-必须通过的检查)。

## CI/CD 与 Release

Pull Request 和 `main` 推送自动检查 Go 与 Web；推送 `v*` 版本标签时，复用完整门禁，
构建 Linux amd64/arm64 静态运行包，附 SHA-256 校验和并发布 GitHub Release。
正式版本与预发布分开标记，先完成草稿附件校验再公开发布，不自动部署服务器。详见 [RELEASE.md](RELEASE.md)。

## 部署

```bash
./deploy/deploy.sh
./deploy/deploy.sh --web
```

部署目标默认是 `as:/opt/qqbot-course-schedule`，详见 [deploy/README.md](deploy/README.md)。

![课表卡片预览](assets/preview/card-preview.jpg)

![上课时长榜预览](assets/preview/rank-preview.jpg)

## 全天时间线

- `/时间课表`：直接输出今天的时间线图片，不附加日期文字或按钮；每位成员一个区域，显示全部课程。
- 日期/时间查询才附加说明，只有页码时仍直接发图片；日期回调与命令共用相同规则。
- `/时间课表 明天`、`/时间课表 12-04 14:00 第2页`：指定日期、查看时刻或页码。
- 时间轴按全体成员当天最早上课、最晚下课自动缩放，课程名在框内自动换行/调整字号，不重复显示明细；全天事件不影响缩放。
- 时间线始终输出图片；原 `/课表` 维持已有图片/Markdown 设置，图片支持 `第N页`。大群按高度分页；日期卡片统一在未指定日期时不带按钮（仅时间/页码也不带）；显式日期（含“今天”）时，时间线仅显示上一天/下一天，翻页发送文字 `第N页`，日卡图片可额外显示翻页按钮。
- 本地预览：`go run ./cmd/cardpreview -timeline -members 40 -page 2 -o /tmp/timeline.jpg`。

![全天时间线预览](assets/preview/timeline-preview.jpg)

## 许可证

本项目使用 [MIT 许可证](LICENSE)。字体及第三方依赖保留各自许可证，
见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
