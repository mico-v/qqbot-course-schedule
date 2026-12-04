# 版本发布

本项目使用 MIT 许可证；第三方字体、Go 和 Web 依赖继续遵循各自许可证。
发布包保留项目许可证、第三方声明以及依赖的许可证文件。

## CI 与 CD 边界

- `.github/workflows/ci.yml` 在 `main` 推送、Pull Request 和手动运行时检查 Go 与 Web，也可由发布工作流复用。
- Go 门禁使用 `scripts/test-all.sh`：格式、架构、发布脚本契约、vet、race/shuffle、覆盖率、无 CGO 构建、日卡/时间线预览。
- Web 门禁：锁文件安装、lint、单测、类型检查、构建、已提交 `web/dist` 一致性。
- `.github/workflows/release.yml` 在推送版本标签时，先确认标签提交属于 `main`，再运行同一套 CI，打包并发布 GitHub Release。
- **CD 仅交付 GitHub Release，不连接 SSH、不读取生产配置、不自动部署或重启服务器。**
- Actions 固定到完整提交 SHA；Dependabot 每周提出依赖更新 PR，不自动合并。更新时核对上游版本、权限与 Node 运行环境。
- 默认只读仓库权限，仅最终上传/发布 job 获得 `contents: write`，使用内置 `GITHUB_TOKEN`，不需要额外 PAT。

## 版本约定

- 正式版本：`v主版本.次版本.修订号`，例如 `v1.2.3`。
- 预发布：`v1.2.3-alpha.1`、`v1.2.3-beta.1`、`v1.2.3-rc.1`。
- 数字不允许前导零，预发布序号从 1 开始，不支持 build metadata 或其他后缀。
- 预发布标记为 Prerelease，不更新 Latest；正式版本由 GitHub 自动按版本确定 Latest，补发旧版本不强制覆盖最新版本。
- 已公开发布的版本不可覆盖。失败时可以重跑工作流；同版本只允许继续完成尚未发布的 Draft。
- 不自动递增版本、不自动创建标签。版本由维护者确定。

## 发布步骤

1. 完成文档与代码变更，合并到 `main`，确认 CI 通过。
2. 更新本地分支并确认工作区干净，再选择一个**未使用**的版本：

   ```bash
   git switch main
   git pull --ff-only origin main
   git status --short
   # 以下版本仅为示例，请替换为实际计划发布的版本。
   VERSION=v1.2.3
   git tag -a "$VERSION" -m "Release $VERSION"
   git push origin "$VERSION"
   ```

3. 在 GitHub Actions 查看 Release 工作流。校验/测试/打包任一步失败，都不会公开 Release。
4. 工作流先创建 Draft，上传全部附件和校验和，通过分页 Release 列表按版本定位唯一草稿的数字 ID，
   再公开发布并自动生成发布说明；不使用仅面向已发布版本的按标签 REST 查询来定位 Draft。
5. 需要回滚时重新部署经过验证的旧版本，不移动或复用已有版本标签。

需要仓库启用 GitHub Actions，并允许发布 job 申请 `contents: write`。建议用仓库规则保护
`main` 和 `v*` 标签，仅允许维护者创建版本标签；不要为工作流配置生产 SSH 密钥。

## 发布附件

当前发布支持 Linux `amd64`、`arm64`，适用于仓库现有 systemd/Caddy 部署形态：

```text
qqbot-course-schedule_v1.2.3_linux_amd64.tar.gz
qqbot-course-schedule_v1.2.3_linux_arm64.tar.gz
SHA256SUMS
```

每个压缩包只有一个同名顶层目录，其中包含：

- `bin/qqbot-course-schedule`：`CGO_ENABLED=0` 构建，版本通过 `main.version` 注入。
- `config.example.json`：配置样例，**没有**真实 `config.json`、数据库或缓存。
- README、接入/部署/发布文档，以及 `deploy/` 下的服务与 Caddy 样例。
- `LICENSE`、`THIRD_PARTY_NOTICES.md`、字体及 Go/Web 依赖许可副本。
- `BUILD_INFO`：版本、完整 Git 提交、工作区是否有未提交变更及 Go 工具链，便于定位与回滚。

Web 静态文件、字体和时区数据已嵌入二进制，服务器不需要 Go、Node 或外部字体。
GitHub 自动生成的 Source code 附件不是编译好的运行包。

下载后先验证所有运行包，再解压匹配服务器架构的附件：

```bash
sha256sum -c SHA256SUMS
# amd64 为 x86-64；ARM64 服务器改用 arm64。
tar -xzf qqbot-course-schedule_v1.2.3_linux_amd64.tar.gz
```

升级前备份数据库与配置；停止服务后替换 `bin/` 内二进制，保留现有 `config.json` 和 `data/`，
再启动并检查 `/healthz`。首次安装和完整运维说明见 [deploy/README.md](deploy/README.md)。

## 本地打包与验证

在 Linux 安装 Go（版本以 `go.mod` 为准）、Node 22、npm、Python 3、GNU tar/gzip/coreutils。
先执行完整门禁，再打包预检（`BUILD_INFO` 会记录工作区状态；正式打包应在干净工作区运行）：

```bash
RUN_WEB=1 COVERAGE_STAGE=p2 bash scripts/test-all.sh
bash scripts/test-release.sh
bash scripts/package-release.sh v1.2.3 /tmp/qqbot-release
(cd /tmp/qqbot-release && sha256sum -c SHA256SUMS)
```

本地打包允许尚未创建的版本标签，以便预检；正式发布工作流额外保证提交与远端标签一致、
属于 `main` 且全部 CI 通过。打包脚本不访问生产机器、不发布远端 Release。

## 草稿阶段故障恢复

如果测试、打包和附件校验通过，但公开发布步骤失败，应保留已有标签与构建，先核对草稿附件、
校验和及 `BUILD_INFO`，再定位该版本唯一的草稿数字 ID 完成发布。不要移动标签，也不要把未经
校验的本地构建替换到该版本。`gh release view --json id` 返回的是 GraphQL ID，不能直接用于
REST 的 `releases/{release_id}`；应从有权限访问的分页 Release 列表读取数字 `id`。
