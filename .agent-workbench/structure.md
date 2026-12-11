# 目录导航

| 目录 | 用途 |
| --- | --- |
| `web/` | 工坊前端、组件和前端测试 |
| `maintenance/reference-python/python/` | Python 业务后端 |
| `internal/` | 已有的 Go 内部实现与测试（迁移进度见工作区迁移记录） |
| `cmd/fpl-galgame/` | Go 独立服务显式初始化与启动入口；正式默认入口尚未切换 |
| `engines/rendering/` | 独立像素/视频专用引擎、固定依赖和来源摘要 |
| `desktop/` | Electron 桌面入口 |
| `src/` | DSH 连接层及生成的工具定义 |
| `locale/` | DSH 本地化文案 |
| `contracts/` | 接口 Schema 与机器可读协议，供生成、校验或运行包使用 |
| `scripts/` | 安装、启动、构建和协议生成脚本 |
| `tests/` | 后端及连接层测试；前端测试仍跟随前端源码 |
| `docs/` | 使用说明、接口与架构文档 |
| `.agent-workbench/` | 给开发代理阅读的协作规则与项目约束 |
| `.runtime/` | 本机环境、构建产物及运行控制，保留现有数据位置 |
| `.local/` | 可再生成的临时任务与验证材料 |

## 文档归档

- [设计验收记录](verification/design-qa.md)：历史设计、实页验证和截图依据。
- `maintenance/extraction/`：迁入来源、文件摘要及提取范围清单，保留原始内容。
- `verification/README.md`：已有的总体验证记录。
- [实现决定](verification/legacy-decisions.md)：重要实现决定。
- [Go 剧情服务](../docs/go-service.md)与[迁移验证](verification/go-service.md)：已迁功能、运行边界和剩余范围。

`contracts/` 是程序使用的接口定义；代理协作规则放在 `.agent-workbench/rules/`，两者分开维护。

根目录保留工具直接识别的 `package.json`、锁文件、`pyproject.toml`、`go.mod`、Core 固定版本和服务配置。源码入口保持现有路径，工坊仍可独立克隆开发。

编辑器默认隐藏依赖、缓存、环境和临时材料；需要检查时可关闭资源管理器的排除规则。

Go 内部分工：`internal/contracts/` 保存本提供方结构声明，`internal/document/` 实现剧情语义，`internal/assetmeta/` 管理素材命名规则，`internal/packaging/` 计算打包和完成检查，`internal/snapshot/` 校验可移植工程包业务值，`internal/storage/` 持有本应用事务，`internal/httpapi/` 提供鉴权后的公开路由，`internal/transcription/` 通过 Core 公共任务协议处理本应用识别队列。`internal/video/` 持有路线预检、专用引擎调用及本地结果回执，`internal/exporting/` 协调任务授权、编码和素材结算。历史服务登记仍由 `internal/schema/` 校验。

当前业务入口位于 `cmd/` 与 `internal/`，只运行 Go 业务后端和进程内 Core。公共库使用 Core 的 `packages/go/*`、`packages/js/*` 真实路径；`web/` 使用当前公共 UI 与原生文件浏览适配。`src/` 是 DSH 注册与传输连接器，插件启用不自动启动、解绑不停止应用。`maintenance/reference-python/` 不属于运行、安装和发布输入。
