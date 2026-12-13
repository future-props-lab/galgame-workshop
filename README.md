<div align="center">

# Galgame 工坊

**让角色开口，让选择长出不同的故事。**

<sub>Galgame Workshop · Future Props Lab</sub>

<p>
  <a href="#quick-start">快速开始</a> ·
  <a href="#showcase">功能展示</a> ·
  <a href="#documentation">使用文档</a> ·
  <a href="#ecosystem">更多工坊</a>
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/readme/cover-dark.webp" />
  <img src="docs/images/readme/cover.webp" alt="Galgame 工坊首页：标题、操作入口与演示项目（已脱敏）" width="100%" />
</picture>

</div>

把角色、场景、对白与分支组织成结构化剧情。在编辑器里查看舞台和叙事关系，运行故事、检查演出，再把剧情渲染为视频。

## 创作亮点

| 能力 | 你可以做什么 |
| --- | --- |
| **结构化剧情** | 章节、片段与剧情指令组合编写。 |
| **叙事分支** | 选择与片段连接组成不同路线。 |
| **角色与舞台** | 角色、场景、对白及声音集中维护。 |
| **演出与交接** | 实时预览、视频渲染与剪辑工坊交接。 |

**使用流程**：建立角色与场景 → 编写对白与分支 → 检查叙事地图 → 预览演出 → 渲染视频。

<a id="showcase"></a>

## 看看实际工作界面

### 故事怎么发生，边写边看

用剧情卡片编排场景、旁白、对白和选择，结合实时舞台预览，检查当前片段的演出。

<a href="docs/images/readme/story.webp"><img src="docs/images/readme/story.webp" alt="Galgame 工坊：故事怎么发生，边写边看" width="100%" /></a>

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>每一个选择，都有清楚的去向</strong><br /><br />
      <a href="docs/images/readme/branches.webp"><img src="docs/images/readme/branches.webp" alt="每一个选择，都有清楚的去向" width="100%" /></a>
      <p>在叙事地图里查看章节和片段之间的连接，把分支结构展开来看。</p>
    </td>
    <td width="50%" valign="top">
      <strong>让故事中的素材各有所属</strong><br /><br />
      <a href="docs/images/readme/assets.webp"><img src="docs/images/readme/assets.webp" alt="让故事中的素材各有所属" width="100%" /></a>
      <p>集中维护角色、场景、图像和声音，为剧情中的引用提供明确的素材来源。</p>
    </td>
  </tr>
</table>

### 走进故事，看看演出是否成立

运行结构化剧情，检查画面、对白和分支选择；确认后继续完成配音与视频渲染。

<a href="docs/images/readme/preview.webp"><img src="docs/images/readme/preview.webp" alt="Galgame 工坊：走进故事，看看演出是否成立" width="100%" /></a>

配图来自公开演示项目「海风书屋」。封面为已脱敏的实际首页，功能图为实际界面；模型能力需配置对应服务。

<a id="quick-start"></a>

## 开始你的第一次创作

准备 Git、Python 3.11+、Node.js 22.12+、pnpm、uv 和 FFmpeg/ffprobe，然后执行：

```sh
git clone https://github.com/future-props-lab/galgame-workshop.git
cd galgame-workshop
pnpm run setup --desktop
pnpm --dir desktop start
```

安装脚本会按 `fpl-core.lock.json` 获取固定版本的公共 Core，并准备依赖和界面，无需手动克隆 Core。桌面入口将公共能力内嵌运行。当前桌面支持范围、构建说明与验收状态见[桌面文档](docs/desktop.md)。

<a id="documentation"></a>

## 使用与开发文档

批量导入后若看不到结果，请点「核对素材」刷新资源总览，对照文件名和目录，只补充确实缺少的文件。上传期间切换了角色或离开编辑页，文件仍可能已经保存。请先在资源总览核对，再检查原位置是否已绑定。[了解导入与恢复规则](docs/go-service.md)。

| 入口 | 内容 |
| --- | --- |
| [使用、运行与维护](docs/usage-and-maintenance.md) | 源码安装、兼容服务、账号、存储、迁移与恢复 |
| [桌面开发与构建](docs/desktop.md) | 桌面运行、支持范围与当前交付状态 |
| [DSH 插件接入](docs/PLUGIN.zh.md) | 通过 DeepSeek Harness 连接与使用 |
| [验证记录](.agent-workbench/verification/README.md) | 已验证能力与实际验收边界 |
| [展示素材说明](docs/readme-media.md) | 封面来源、示例内容和功能图对应关系 |


<a id="ecosystem"></a>

## 让创作继续

[视觉创作工坊](https://github.com/future-props-lab/visual-workshop) · [视频剪辑工坊](https://github.com/future-props-lab/video-editor) · [演示工坊](https://github.com/future-props-lab/presentation-workshop) · [思绪工坊](https://github.com/future-props-lab/thought-workshop) · [录音标注工坊](https://github.com/future-props-lab/audio-annotation)

公共能力：[FPL Core](https://github.com/future-props-lab/fpl-core) · 整套项目：[未来道具研究所](https://github.com/future-props-lab/fpl-workspace)


目录与文件归档说明见[目录导航](.agent-workbench/structure.md)。
