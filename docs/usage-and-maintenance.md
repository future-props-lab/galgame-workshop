<!-- Original operational documentation retained during the README showcase refresh. -->

[← 返回项目首页](../README.md)

# Galgame 工坊

独立应用服务、迁入的 FPL 界面和 DeepSeek Harness 插件。默认端口 **9364**，交付分支 **main**。结构化剧情、分支、角色、舞台、对话、配音、识别、预览与视频渲染和交接。

应用拥有业务、素材与任务；**未来道具研究所（Core 0.5.0+）**统一管理账号和公共模型能力。运行不依赖 FPL 源码或其他应用的私有数据库。

## 独立源码安装与联合开发

只克隆本仓库即可。准备 Git、Python 3.11+、Node.js 22.12+、pnpm、uv 和 FFmpeg/ffprobe 后执行：

```sh
pnpm run setup --desktop
pnpm --dir desktop start
```

安装脚本自动获取 `fpl-core.lock.json` 指定的完整提交（当前为 `63018dae000da4b498fa91998ed4466f0bd14224`），安装 Core Python 包并构建公共 UI，无需手动克隆 Core。省略 `--desktop` 可只准备后端和 Web 构建；下面的旧独立服务入口仍需要连接外部 Core。

联合开发显式使用 `pnpm run setup --desktop --core-source ../fpl-core`；重新执行不带 `--core-source` 的 setup 即切回固定版本。来源选择位于忽略的 `.runtime/`，不会改写仓库依赖锁。更多说明见[桌面开发与构建](desktop.md)。

## 兼容独立服务安装与启动

需要 Node.js 22+、pnpm、uv 和 FFmpeg/ffprobe。

```sh
pnpm run setup
pnpm start
```

首次连接：在 Core 仓库运行 `pnpm dashboard --no-open --output /安全目录/core-login.json` 获取一次性登录文件；在本仓库运行：

```sh
.runtime/venv/bin/python -m fpl_galgame.cli connect-core --launch-file /安全目录/core-login.json
pnpm open
```

登录文件必须为仅所有者可读的普通文件。每次连接另一个应用前重新生成一次登录文件。应用登录使用 Core 账号，不建立另一套密码。Core 的“账号与授权”可设置初始账号密码、创建账号、重置密码及撤销授权。

启动后打开 [本机应用](http://127.0.0.1:9364/apps/galgame-workshop)，并会在该账号的 Core 应用目录登记。另一个账号首次使用时，通过 Core 登录本应用，保存与前一个账号隔离的状态。`pnpm status` 查看状态，`pnpm stop` 优雅停止；未启用插件托管时使用 pnpm stop 停止应用。

## DSH 插件与发布包

```sh
pnpm pack:plugin
pnpm release:service
```

产物在 `.runtime/packages/`。在 DSH 中安装插件 tarball，配置 `endpoint` 和初始化生成的 `.runtime/application/plugin.json` **绝对路径**。详见 [插件安装](PLUGIN.zh.md)。插件通过本应用公开启动器管理启停，并登记入口与工具。

`src/icon.svg` 是可分发的通用回退。此机器的应用头像放 `.runtime/assets/brand/galgame-workshop-mark.png`，本地打包器会使用它；头像不提交到 Git。服务页面、Core 卡片和浏览器 favicon 使用同一个应用头像入口。

## 账号、状态与恢复

`.runtime/` 保存正式环境、构建、密钥、配置、素材和数据库；`.local/` 只保存可重建的验收产物。新应用从空状态启动，不自动读取旧 FPL 数据或改写原文档中心。

账号 ID 由 Core 验证后确定，普通账号与管理员都不能读取其他账号的私人资源。

长任务保留 CAS、幂等请求和持久回执。Core 提交结果未知时不自动重发付费请求；写作/识别适配回执可通过 `/v1/app/core-reconcile/{原请求ID}` 核对。未安装的目标应用会明确返回暂不可用。跨应用使用同一个 Core 账号，源和目标均需获得该账号授权。

## 开发与验证

```sh
pnpm test
pnpm test:go
pnpm --dir web test
pnpm build
```

这些入口分别检查 DSH 插件、Go 业务、前端和通用构建，`pnpm test` 不包含 Go 或前端测试。本机已有品牌资源时，将构建命令换为 `pnpm build:local`。按改动选择相关检查，报告实际运行的命令、结果和未覆盖部分；历史 Python 来源测试数量不作为当前 Go 应用的验收结果。

专用画面/视频测试还需按[引擎说明](../engines/rendering/README.md)准备隔离环境，并设置 `FPL_TEST_GALGAME_ENGINE_PYTHON`、`FPL_TEST_GALGAME_ENGINE_SCRIPT`；未配置时这类测试会跳过，不能据此报告引擎验证通过。

源码来源、SHA256 和迁入范围见 [迁移说明](../.agent-workbench/requirements/%E8%BF%9B%E8%A1%8C%E4%B8%AD/migration.md)、[source-extraction.json](../.agent-workbench/maintenance/extraction/source-extraction.json)、[web-extraction.json](../.agent-workbench/maintenance/extraction/web-extraction.json) 和 [unit-test-extraction.json](../.agent-workbench/maintenance/extraction/unit-test-extraction.json)。接口归本仓库所有；通过公开 Core HTTP/WS 使用基础能力，不导入 Core 私有实现。

## 配对恢复

在原 Core 账号下重新生成一次性登录文件，再运行 `connect-core --renew-identity --launch-file ...` 可显式撤销旧应用身份并重新登记。该动作保留业务数据，并将旧身份配置留在状态目录的 `identity-recovery/`。不会自动把私人数据移交给另一个 Core 账号或新的空 Core 配置；这种情况应恢复原配置。普通的“撤销授权”只需再次用该账号登录应用即可重新授权。


## 统一存储与显式旧数据导入

本插件的 DSH 列表标题为 `dsh-fpl-galgame-workshop`。Core 配置统一存储后，服务默认使用根目录下 `workshops/dsh-galgame-workshop/`；显式 `--state-root` 保留隔离用途。代码、环境与构建仍在安装目录 `.runtime/`，未找到已配置磁盘时拒绝创建空库替代。

公开维护命令为 `.runtime/venv/bin/python -m fpl_galgame.cli storage-location|storage-info|storage-check|storage-export|storage-import`。导出明确提供 `--state-root`、`--storage-output`、`--storage-receipt`，先正常停服务。导入明确提供 `--storage-bundle`、`--storage-owners`、`--transfer-key-file`；通过所属服务锁、字段检查、稳定冲突映射、原件摘要和外键检查合并，保留原有项目。回执绑定不可变快照，支持中断恢复与幂等重复导入。来源账号映射由 Core 的受保护维护步骤提供。

服务切换期间拒绝业务写入。DSH 连接器使用公开路径定位合同解析当前凭据文件，不持有业务库。迁移后继续通过 Core 核验账号与授权；原站不双向同步，旧历史不自动重放付费或外部写入。


## 插件连接、就绪与解绑

`manageService` 默认 `false`，连接已启动的本工坊。启用插件仅登记能力并观察 `/ready`，不启动应用；服务不可用时保留未就绪登记，恢复就绪后更新页面入口。就绪观察核对本应用标识，不替代业务请求的账号与授权检查。

高级启停须显式选择本工坊已安装的 `goExecutable` 与既有 `goDataRoot`，按需提供 `goWebRoot` 和 `goEnvironment`，并设置 `manageService: true`；首次业务请求才按公开入口请求启动。启动不初始化或迁入账号和数据，不重放结果未知的任务。`credentialFile` 指向本工坊初始化生成的私有 `plugin.json`。

关闭、卸载插件仅取消本次就绪观察、解绑能力与服务句柄，不停止工坊进程，不取消已提交任务。应用启停仍通过所属工坊公开入口管理。公共观察机制和重试边界见 [Core 应用就绪观察](https://github.com/future-props-lab/fpl-core/blob/main/packages/js/runtime/dsh/README.md#应用就绪观察)。

## DSH 托管安装与原生工具（候选）

> 以下保留旧 Python 托管候选的历史记录，不适用于当前 Go 工坊，不作为安装、配对或启停步骤；当前流程见本文「独立源码安装与联合开发」及「插件连接、就绪与解绑」。

macOS 用户可在 DSH `0.2.2-rc.1` 或 `0.2.2-rc.5` 中启用 Core 和本插件，进入设置 → **FPL 安装与连接**，依次安装 Core、本工坊并授权当前账号。请使用同一批包含托管安装与原生工具接口的 Core 候选包；旧 Core 0.5 包不包含这些新接口。安装会准备固定 Python 3.13.15 和锁定依赖；媒体操作另需 FFmpeg / ffprobe。

`pnpm pack:plugin` 生成自带服务源码与已编译界面的 `.runtime/packages/*.tgz`，不再写入本机服务路径。代码环境与业务数据分开；原来的独立服务启动、`serviceDirectory`、`manageService=false` 和手动配对继续可用。安装授权通过本工坊公开 `connect-core --authorization-file` CLI 接收私有回执，不迁移旧账号数据。

原生工具由提供方 `native-tools.config.json` 白名单选择，通过 `pnpm tools:generate` 从本工坊公开契约生成；`src/workflow.md` 随插件登记为可选 DSH Skill。通用 request 工具继续保留。先读当前 revision，编辑时传版本与请求 ID，长任务凭回执查询；未知结果不自动重提。文件通过 Core 资源交接，传输有摘要和 256 MiB 上限。

本次为未发布候选，源码暂保留现有版本号；正式发布前须分配新版本、提高最小 Core 依赖并复验包摘要。

## 角色表情的独立对白头像

在编辑器打开「资产 → 角色」，选中角色后进入「表情资源」并选择一个表情。开启该角色的「对白头像」，将表情设置中的「头像来源」切为「独立头像」；当前表情需已有图片立绘。也可在「独立头像素材」中改选已有图片。

独立头像复用所选图片的原文件，保留该表情已有的头像裁剪；没有裁剪设置时使用默认裁剪。绑定不替换舞台立绘，也不修改其他角色或表情。修改自动保存，重新打开可核对来源、素材与裁剪。切回「跟随当前皮肤立绘」后恢复随立绘显示，已有图片文件仍保留。

## 声音指令的淡入与淡出

在剧本中选择声音指令，打开「属性」。「播放 / 切换」显示淡入时长，「停止通道」显示淡出时长；使用数字框或滑杆编辑毫秒值，范围为 0–10000，步长为 100。修改后等自动保存完成，再重新打开指令核对。

播放动作的音量、循环和声音素材保持各自设置；淡入淡出时长不会切换通道或替换素材。听感、试玩和视频导出仍需按具体工程另行核对。

## 本机原版加载动画

`pnpm build:local` 使用 `.runtime/assets/brand/loading/` 中完整的 12 个原 FPL 加载素材，显示红莉栖跑步与八件悬浮道具。素材缺失时构建停止；安装原品牌包后再构建。整页连接、打开工坊使用 page 加载状态，页面内部跳转使用 region；延迟显示、后台暂停和减少动态效果沿用原版组件。

素材只用于本机，来源与 SHA256 记录在 `.runtime/assets/brand/loading-source.json`。运行与构建不依赖原 FPL 目录；通用分发继续使用 `pnpm build`，不包含个人角色素材。

浏览器刷新也使用原 FPL 的 HTML 首屏加载动画：在 React 与工坊代码下载前即可展示，加载完成后自然交给应用；快速刷新不人为延长等待。


桌面模式使用同进程公共 Core 库，安装后无需单独启动 Core；开发、打包与旧状态导入见[桌面入口](desktop.md)。


## 音频读取失败后的显式重试

在试玩或时间轴中没有听到预期声音时，先暂停，核对所选声音指令、素材、通道静音和音量，并确认当前账号仍能读取素材。连接恢复后，再主动播放同一片段，或使用「重新开始试玩」重新核对声音。

重新试听使用已有音频素材；切换剧情或结束试玩后，再进入目标片段核对。配音生成与读取已有音频分别处理，生成结果尚未确认时先查询原任务，不通过反复生成配音来恢复试听。接缝听感与声画同步仍需直接试听。


## 切换素材试听并核对状态

在「资产」→「资源总览」中选中音频，点击「试听」；要换另一段声音，直接选择另一素材。新素材就绪后应显示自己的时长与「试听」按钮，上一段尚未完成的播放结果不应改变新素材的状态。再次点击可暂停；关闭资源详情后试听停止。

若当前素材提示浏览器阻止播放，请再次主动点击试听。此提示只针对当前试听，不代表配音生成失败；生成结果未确认时仍先查询原任务。


## 切换对白并返回编辑

试玩时点击对话继续；若文字尚未显示完，先显示全文，再次点击进入下一句。切换对白后，上一句的配音应停止，只播放当前句已绑定的声音。返回「编辑」后配音停止，不应在稍后恢复旧声音。

如果浏览器提示启用音频，请主动恢复当前播放；已经离开的对白不应重新加入待播放列表。核对绑定素材和账号权限，生成结果未确认时仍先查询原任务。


## 定位主音频并核对暂停

试玩带主音轨的剧情时间轴时，可用进度条连续定位，以最后一次位置为准。读取尚未完成时再次定位，不应叠加同一主音轨；暂停后，迟到的读取或恢复结果不应自行开始播放。准备好后再主动点击「播放时间轴」，确认声音从当前进度开始，再点击「暂停时间轴」核对声音与进度都已停止。

定位和试听不会重新生成配音或修改原音频。无声时先核对所绑定主音轨、音量及读取权限；生成任务结果未知时仍先核对原任务。


## 核对背景音定位与停止

试玩时间轴里的背景音乐或环境音时，定位后以当前进度为准。素材仍在加载时暂停、切换声音或停止通道，迟到的加载结果不应恢复旧播放；再主动播放时核对声音来自当前指令。淡出用于逐渐停止正在播放的声音，不应让尚未开始的旧声音突然启动。

音效也应在停止后保持停止。核对已有素材和通道音量即可，不通过重复生成恢复试听；新生成结果未知时先核对原任务。
