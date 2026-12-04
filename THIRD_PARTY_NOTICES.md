# 第三方许可声明

根目录 `LICENSE` 中的 MIT 许可适用于本项目原创代码与文档，不会重新许可第三方作品。
修改、再分发或销售本项目时，必须同时保留相关原始版权声明和许可证。

## 内嵌字体

| 资源 | 上游 | 许可与本地副本 |
| --- | --- | --- |
| `assets/fonts/NotoSansCJKsc-Regular.otf`、`NotoSansCJKsc-Bold.otf` | notofonts/noto-cjk，Sans 系列 | SIL Open Font License 1.1；`assets/fonts/NotoSansCJK-LICENSE.txt` |
| `assets/fonts/NotoEmoji-VariableFont_wght.ttf` | googlefonts/noto-emoji | SIL Open Font License 1.1；`assets/fonts/NotoEmoji-LICENSE.txt` |

字体版权与商标声明保留在字体文件及许可副本中。字体没有改用 MIT，不能作为独立字体产品销售。
字体许可证随 Go embed 保留在二进制内，也单独放入 Release 的 `licenses/fonts/`。

## Go 与 Web 依赖

依赖及精确版本以 `go.mod`、`go.sum`、`web/package-lock.json` 为准；其许可证由各自作者指定。
例如 Gin、gg、Vue、Element Plus 等使用 MIT，Go 标准库和部分 Go 依赖使用 BSD 类许可证，
SQLite 及其 Go 适配器的声明分别保留，不统一替换为本项目 MIT 文本。

Release 打包从已解析的 Go 依赖模块目录和锁文件对应的已安装 Web 依赖中收集
LICENSE / LICENCE / COPYING / NOTICE / COPYRIGHT / AUTHORS 文件，同时保存模块标识、版本
和 npm 包元数据；结果位于 `licenses/go/`、`licenses/web/`，Go 工具链许可位于 `licenses/toolchain/`。
收集基于 Go 依赖图（覆盖两个目标架构的并集）和 Web 生产依赖；这是随包的许可副本，不是将依赖再许可为 MIT。
依赖升级时必须重新运行完整检查与本地打包，核对新增依赖的许可及随附通知。

### lodash-unified 的上游缺漏

`lodash-unified@1.0.3` 的 npm 包只在 `package.json` 声明作者 Jack Works 和 MIT，
没有独立许可正文。`assets/licenses/lodash-unified-1.0.3.txt` 保留该归属信息并补充标准 MIT
许可正文，不杜撰上游版权声明；发布包同时保留原 `package.json`。
此例外仅匹配该精确版本、作者和许可。其他缺少许可文件的依赖会阻止打包，需要维护者审查。
