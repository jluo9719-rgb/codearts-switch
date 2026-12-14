<div align="center">

# 码道 Switch · CodeArts Switch

**把华为云 CodeArts（码道）免费积分与主力大模型，一键接入 Claude Code、Codex 与 DeepSeek Harness 的 Windows 独立桌面客户端**

[![License](https://img.shields.io/badge/License-Apache--2.0-blue.svg)](./LICENSE)
[![Tauri v2](https://img.shields.io/badge/Desktop-Tauri%20v2-24C8D8?logo=tauri&logoColor=white)](./src-tauri)
[![Go 1.24](https://img.shields.io/badge/Gateway-Go%201.24-00ADD8?logo=go&logoColor=white)](./gateway)
[![React 19](https://img.shields.io/badge/Console-React%2019%20%2B%20Tailwind-61DAFB?logo=react&logoColor=black)](./src)
[![Windows Cloud Build](https://img.shields.io/badge/CI-GitHub%20Actions%20Auto%20Release-2088FF?logo=githubactions&logoColor=white)](./.github/workflows/release.yml)
[![LINUX DO 社区](https://img.shields.io/badge/Community-LINUX%20DO-1C1C1E?logo=linux&logoColor=white)](https://linux.do)

</div>

---

## 简介

**码道 Switch（CodeArts Switch）** 是一款专为 **华为云码道（CodeArts）** 打造的桌面端本地网关与多智能体可视化切换工具。

如果你手里有华为云码道的体验版/免费积分（可使用 `kimi-k3.1-pro`、`glm-5.3`、`deepseek-v4.1-flash`、`openpangu-2.1-pro` 等模型），想把它们接入日常主力工具 **Claude Code**、**Codex CLI / Codex 桌面软件 / VS Code 插件** 或 **DeepSeek Harness (`dsh`)**，又不想折腾黑框命令行、不想覆盖掉原本配置好的 **CC Switch** 与历史聊天记录，那么直接安装 **码道 Switch** 即可开箱即用。

<p align="center">
  <img src="docs/images/01-home-light.png" alt="码道 Switch 主界面（浅色模式）" width="100%" />
</p>

<details>
<summary>点击查看深色模式界面预览</summary>
<p align="center">
  <img src="docs/images/02-home-dark.png" alt="码道 Switch 主界面（深色模式）" width="100%" />
</p>
</details>

---

## 核心特性

- **开箱即用的 Windows 独立桌面客户端**：基于 Tauri v2 + 无黑框 Go Sidecar 构建，双击桌面图标即自动在后台启动本地网关（`127.0.0.1:10087`）；点击关闭自动最小化至系统托盘常驻，不占任务栏，支持开机/日常静默挂后台。
- **华为云浏览器 OAuth 一键登录与多账号池**：无需手动抓包填 Token，点击按钮拉起系统浏览器完成登录即自动入库、自动续期；控制台直接查看剩余积分、单模型探活测试，并一键设为默认模型。
- **与 CC Switch 零冲突 & 100% 共享 `/resume` 历史记录**：内置 **模式 A（零侵入接力）** 与 **模式 B（全局无损合并）**。模式 A 完全不改写 `~/.claude/settings.json` 与 `~/.codex/config.toml`，还能顺手创建 `claude-md` 快捷命令（敲 `claude` 走原配置，敲 `claude-md` 走码道），两条路线共享同一份会话历史，随时 `/resume` 无缝续聊。
- **完整支持 Codex 桌面软件 & VS Code 插件**：内置 OpenAI Responses API（`/v1/responses`）协议桥接与免环境变量直连格式；提供 **「Codex 桌面端未知模型自动映射」** 开关，桌面端下发的内置模型名（如 `gpt-6.2-sol`、`gpt-5.6-sol`）会自动路由到你在 Codex 卡片选定的码道模型，无需开启全局强制模型，完全不干扰 Claude Code 与 `dsh`。
- **Claude Code 多轮工具调用协议加固**：针对 Kimi（`kimi-k3.1-pro`）等严格校验 OpenAI 协议的模型，自动重排混合 `tool_result` 与文本块顺序、自动修复中断或重试遗留的缺失 `tool_call_id` 回应、修复 SSE 流式连续多工具块切换，避免多轮写代码时出现 `HTTP 400` 报错。
- **写入前 Diff 预览 & 一键快照还原**：模式 B 修改本地配置前先展示清晰 Diff，只合并必要路由字段，完整保留原有 `hooks`、`permissions`、`mcp_servers` 与 `projects`，并自动留存 SHA-256 备份快照，随时一键还原到接管前。
- **内置版本更新检查 & 覆盖升级不丢数据**：自动检测 GitHub Releases 新版本；账号、密钥、切换偏好与快照全部保存在 `%APPDATA%\com.codearts.switch\`，下载新版安装包直接覆盖安装即可。

---

## 一、下载与安装（30 秒上手）

> 无需在本地安装 Rust、Go 或 Node.js 环境，直接下载打包好的安装包即可。

1. 前往本仓库右侧 **[Releases](https://github.com/jluo9719-rgb/codearts-switch/releases)** 页面，下载最新版本对应的文件：
   - **`CodeArts-Switch_*_x64-setup.exe`**（**强烈推荐**：Windows 独立窗口桌面客户端安装包，安装最省心；后续更新直接下载新版覆盖安装，所有数据自动保留）
   - **`CodeArts-Switch_*_x64_en-US.msi`**（Windows MSI 安装包）
   - **`codearts-switch-gateway-windows-amd64.exe`**（纯 Go 轻量命令行单文件版，无独立桌面窗口，适合只需要命令行挂后台的进阶用户）
2. 双击 `setup.exe` 完成安装并启动 **码道 Switch**。
   > 若 Windows Defender 首次弹出「Windows 已保护你的电脑」提示，点击 **「更多信息」→「仍要运行」** 即可（开源自编译程序未购买商业代码签名证书，属于正常现象）。

---

## 二、登录华为云码道 & 查看可用模型

### 1. 浏览器一键登录华为云
打开 **码道 Switch**，切换到左侧 **「账号与积分」**，点击 **「浏览器 OAuth」** 一键拉起系统浏览器登录你的华为云账号（需已开通华为云 CodeArts 码道体验版/服务），登录完成后会自动回调并入库，无需手动复制粘贴 Cookie 或 Token。

![账号与积分 · 浏览器 OAuth 一键登录](docs/images/03-accounts-oauth.png)

### 2. 查看上游模型目录 & 测试连通性
切换到 **「模型目录」**，点击刷新即可拉取当前账号实际可用的所有码道模型（例如 `kimi-k3.1-pro`、`glm-5.3`、`deepseek-v4.1-flash`、`openpangu-2.1-pro` 等），可对单个模型点击 **探活测试**，或直接一键设为全局默认模型。

![上游实时模型目录](docs/images/04-models-catalog.png)

<details>
<summary>点击查看华为云码道体验版可用模型倍率与积分扣费实拍</summary>

![华为云码道体验版可用模型与倍率](docs/images/12-codearts-models.png)
![华为云码道体验版积分余额与调用扣费明细](docs/images/13-codearts-credits.png)

</details>

---

## 三、模式 A 与模式 B 怎么选？

在 **「智能体切换」** 页面中，每个工具都提供 **模式 A** 和 **模式 B** 两种切换方案，按你的使用习惯任选其一即可：

| 对比维度 | 模式 A · 零侵入接力（推荐 CLI & CC Switch 老用户） | 模式 B · 全局无损合并（推荐桌面软件 & VS Code 插件） |
| :--- | :--- | :--- |
| **是否改动本机配置文件** | **完全不改动** `~/.claude/settings.json` 与 `~/.codex/config.toml` | 精准合并路由字段，保留原有 `hooks` / `mcp` / `projects` |
| **与 CC Switch 关系** | **100% 零冲突**，原本怎么用 CC Switch 现在照常怎么用 | 写入前提供 Diff 预览，自动备份快照，随时一键还原 |
| **历史会话共享** | 完整共享 `/resume` 历史记录 | 完整共享 `/resume` 历史记录 |
| **最适合场景** | Claude Code CLI、Codex CLI、DeepSeek Harness (`dsh`) | Codex 桌面软件、VS Code 插件、不想每次敲额外参数的场景 |

---

## 四、Claude Code 接入指南 & 无缝衔接聊天记录

### 方式 1：模式 A · 零侵入接力（推荐）

1. 在主界面 **Claude Code** 卡片选择你喜欢的码道模型（如 `kimi-k3.1-pro`、`glm-5.3`），切换到 **「模式 A · 零侵入接力」**。
2. 码道 Switch 会将配置写入独立隔离文件 `~/.codearts-switch/claude-override.json`（不触碰原有 `~/.claude/settings.json`）。
3. 选择你的终端类型（**PowerShell** / **CMD** / **Bash / Zsh**），复制启动命令到项目目录粘贴回车即可启动；或者直接点下面的 **「一键生成 `claude-md.cmd` 快捷命令」**：
   - 以后在终端敲 **`claude`** → 走你原本的官方 / CC Switch 渠道；
   - 在终端敲 **`claude-md`** → 自动走华为云码道渠道；
   - **两边 100% 共享聊天记录与 MCP！**

![Claude Code 模式 A · 零侵入接力与 claude-md 快捷命令](docs/images/05-claude-mode-a.png)

### 方式 2：模式 B · 全局无损合并

如果你希望直接输入 `claude` 就默认走码道，切到 **「模式 B · 全局无损合并」**，先点击 **「预览 Diff」** 确认无误后点击 **「应用合并」**。系统会自动留存接管前快照，随时可点击 **「一键还原到接管前」**。

![Claude Code 模式 B · 无损合并与 Diff 预览](docs/images/06-claude-mode-b.png)

### 实测：用 `/resume` 无缝衔接原有聊天记录

很多同学担心换了模型渠道以后，之前跟 Claude 聊了一半的上下文就没了。用码道 Switch 完全不会：

1. 在项目目录打开 CMD / PowerShell，粘贴模式 A 启动命令（或直接运行 `claude-md`）启动 Claude Code：

![CMD 启动 Claude Code](docs/images/14-demo-claude-launch.png)

2. 进入后直接输入 `/resume`，即可看到你之前在同一个项目下的**全部历史会话**，选中回车即可接着刚才的进度继续聊：

![输入 /resume 读取全部历史会话](docs/images/15-demo-claude-resume.png)

3. 实测切换为 `kimi-k3.1-pro` 后，Thinking 深度思考过程与多轮工具调用均正常输出，无 `HTTP 400` 报错：

![实测 kimi-k3.1-pro 输出 Thinking 深度思考过程](docs/images/16-demo-kimi-thinking.png)

![最终回复成功，底层由 kimi-k3.1-pro 驱动](docs/images/17-demo-kimi-reply.png)

---

## 五、Codex（CLI / 桌面软件 / VS Code 插件）接入指南

### 方式 1：Codex CLI — 模式 A（零侵入命令行启动）

在主界面 **Codex** 卡片中选好模型，切换到 **「模式 A · 零侵入接力」**，根据终端类型（CMD / PowerShell / Bash）复制命令粘贴运行即可，完全不修改 `~/.codex/config.toml`。

![Codex 模式 A · 命令行零侵入启动](docs/images/07-codex-mode-a.png)

### 方式 2：Codex 桌面软件 / VS Code 插件 — 模式 B（免环境变量直连）

1. 在 **Codex** 卡片选择想要使用的码道模型，切到 **「模式 B · 全局无损合并」**。
2. 保持 **「Codex 桌面端未知模型自动映射」** 处于开启状态（默认开启）：
   - Codex 桌面端经常会固定请求内置模型名（例如 `gpt-6.2-sol`、`gpt-5.6-sol`、`gpt-5.4` 等），开启此开关后，网关会自动把 `/v1/responses` 上未识别的模型名路由到你在 Codex 卡片选好的码道模型；
   - **它只作用于 Codex 路由**，不会开启全局强制模型，完全不影响 Claude Code 与 `dsh` 同时使用其他模型。
3. 点击 **「预览 Diff」→「应用合并」**，然后完全关闭并重开 Codex 桌面软件（或重载 VS Code 窗口）即可开始对话。

![Codex 模式 B · 桌面端直连与未知模型自动映射](docs/images/08-codex-mode-b-fallback.png)

### 方式 3：直接配合 CC Switch 使用（强烈推荐给 CC Switch 重度用户）

如果你平时习惯在 **CC Switch** 里统一切换所有 Codex 供应商，不需要让码道 Switch 改写你的 `config.toml`：
1. 在 **Codex** 卡片下方找到 **「配合 CC Switch 使用」** 参数卡片；
2. 点击复制 `Base URL`、`API Key`、模型名或完整 `TOML` 配置片段，直接粘贴到 **CC Switch → Codex → 新增供应商** 中即可随时切过去用（保持码道 Switch 在系统托盘运行即可）。

![Codex 模式 B · 应用合并与配合 CC Switch 使用参数卡片](docs/images/09-codex-mode-b-ccswitch.png)

### 一键快照还原

每次执行模式 B 合并前，软件都会自动保存一份配置快照。用完想切回官方配置时，只需点击卡片底部的 **「一键还原到接管前」** 即可完整复原。

![自动留存快照，支持一键还原到接管前](docs/images/10-codex-snapshot-restore.png)

---

## 六、DeepSeek Harness (`dsh`) 与进阶设置

- **DeepSeek Harness (`dsh`)**：同样在主界面提供模式 A（临时环境变量启动）与模式 B（写入配置文件 + 快照回滚），按界面提示选模型复制或一键应用即可。
- **自定义模型别名 (`model_aliases`) & 版本更新检查**：在左侧 **「网关设置」** 中，可以可视化新增/删除任意自定义模型别名映射（例如把第三方客户端写死的模型名映射到指定的码道模型），也可一键检查 GitHub Releases 最新版本。

![网关设置 · 自定义模型别名映射与版本更新检查](docs/images/11-settings-aliases-update.png)

---

## 七、常见问题排查（FAQ）

<details>
<summary><strong>Q1：Windows 安装时提示「Windows 已保护你的电脑」能运行吗？</strong></summary>

可以。这是因为个人开源项目未购买商业代码签名证书，Windows SmartScreen 会对新发布的 `.exe` 做默认提醒。本项目全部源码公开，且安装包均由本仓库 [`.github/workflows/release.yml`](./.github/workflows/release.yml) 通过 GitHub Actions 云端透明编译产出，点击 **「更多信息」→「仍要运行」** 即可。
</details>

<details>
<summary><strong>Q2：我已经在用 CC Switch 了，装码道 Switch 会不会把原配置搞乱？</strong></summary>

不会。你有两种完全无冲突的用法：
1. **Claude Code**：直接使用 **模式 A**（并创建 `claude-md` 快捷命令），完全不改 `~/.claude/settings.json`，敲 `claude` 走 CC Switch，敲 `claude-md` 走码道，且共用 `/resume` 历史记录。
2. **Codex**：直接使用页面内置的 **「配合 CC Switch 使用」** 卡片，把码道本地网关作为一个普通供应商加进 CC Switch 里统一切换即可。
</details>

<details>
<summary><strong>Q3：为什么 Codex 桌面端连上以后会提示找不到模型（比如 <code>gpt-6.2-sol</code>）？</strong></summary>

因为 Codex 桌面端会下发其内置模型标识。请确认 **Codex 卡片 →「Codex 桌面端未知模型自动映射」** 开关已打开（默认开启），并在 Codex 卡片选中一个你在「模型目录」里探活通过的码道模型即可。**不要**去网关设置里开启全局强制模型，否则会把 Claude Code 的模型也一起覆盖掉。
</details>

<details>
<summary><strong>Q4：为什么之前用 Claude Code 调 Kimi 容易报 <code>HTTP 400 (tool_call_ids did not have response messages)</code>？</strong></summary>

Kimi 等模型对 OpenAI 工具调用消息序列校验极其严格。从 `v1.0.2` 开始，码道 Switch 已经在本地 Go 网关层自动修复了混合 `tool_result` 顺序、中断/重试遗留的缺失工具回应以及流式连续多 `tool_use` 块切换问题。如果你遇到该报错，请先在 **「网关设置」** 检查并升级到 `v1.0.2` 或以上版本。
</details>

<details>
<summary><strong>Q5：点右上角关闭窗口后，Claude Code / Codex 还能继续用吗？如何彻底退出？</strong></summary>

能继续用！点击窗口右上角 `×` 会自动最小化到 Windows 右下角**系统托盘**，本地网关继续在后台静默提供服务。如果要彻底关闭软件和后台网关，右键点击右下角托盘图标，选择 **「退出」** 即可优雅停止进程。
</details>

<details>
<summary><strong>Q6：后续升级新版本，已登录的华为云账号和配置会丢失吗？</strong></summary>

不会丢失。所有持久化数据（登录凭据、本机 API Key、模型偏好、切换快照）都保存在独立目录 `%APPDATA%\com.codearts.switch\` 下，下载新版 `setup.exe` 直接覆盖安装即可无缝升级。
</details>

<details>
<summary><strong>Q7：macOS 或 Linux 用户怎么使用？</strong></summary>

目前 Releases 默认提供 Windows 桌面安装包；macOS / Linux 同学可以直接克隆本仓库，本地运行 `npm run build:gateway` 编译单文件 Go 网关（自带完整中文 Web 控制台），启动后在浏览器访问 `http://127.0.0.1:10087` 即可享受同样的登录、切换与模式 A 接力体验。
</details>

---

## 八、版本更新记录

- **`v1.0.3`**：修复 Codex 桌面端与新版 CLI 仅回复文字不执行工具的问题——完整打通 `custom`（如 `apply_patch`）、`local_shell`、`shell` 工具转换与回传，支持数组形态 `function_call_output`、透传 `tool_choice` / `parallel_tool_calls`、合并多段 `developer` 技能消息，并将 `/v1/responses` 升级为实时真流式 SSE 转发（带推理与工具参数流式输出）。
- **`v1.0.2`**：修复 Claude Code 使用 `kimi-k3.1-pro` 等严格校验模型时的 `HTTP 400 (tool_call_ids did not have response messages)`；修复混合 `tool_result` + 文本块顺序、自动补齐中断遗留工具回应、修复流式连续多 `tool_use` 块切换，并为 `/v1/responses` 同步接入消息序列校验与 Go 协议单测。
- **`v1.0.1`**：新增 Codex 桌面端未知模型自动回落（与 Claude Code / `dsh` 隔离）与配置持久化；新增 `model_aliases` 可视化编辑与 GitHub Releases 版本更新检查；修复日志/密钥时间戳显示及登录端口保存问题。
- **`v1.0.0`**：首个 Tauri v2 + Go Sidecar 独立窗口桌面版，支持华为云浏览器 OAuth 一键登录、Claude Code / Codex / DeepSeek Harness 双模式切换与 GitHub Actions 云端自动打包发布。

---

## 九、开发与云端自动打包（可选）

<details>
<summary>展开查看仓库目录结构、GitHub Actions 自动发版与本地编译命令</summary>

### 仓库目录结构

```text
.
├── gateway/               # Go 网关核心（华为云鉴权、多账号池、/v1/responses、Switch API 与协议加固）
├── src/                   # React 19 + TypeScript + Tailwind v4 中文可视化控制台
├── src-tauri/             # Tauri v2 Rust 原生独立窗口外壳、系统托盘与 Sidecar 守护进程
├── docs/images/           # README 图文教程截图
├── scripts/               # Windows / 跨平台本地一键构建脚本
├── .github/workflows/     # GitHub Actions 云端自动构建与 Release 发布流水线
└── LICENSE                # Apache License 2.0
```

### 触发 GitHub 云端自动打包（无需本地安装 Rust / Go）

仓库内置 [`.github/workflows/release.yml`](./.github/workflows/release.yml)（打包前自动运行 Go 协议单元测试）：
- **网页一键触发**：进入 GitHub 仓库 → **Actions** → 选中 **Build & Release Windows Desktop App** → 点击 **Run workflow**，等待约 3–5 分钟即可在 **Releases** 页面下载安装包。
- **Git 标签触发**：
  ```bash
  git tag v1.0.2
  git push origin v1.0.2
  ```

### 本地开发与手动打包

```powershell
# 1. 启动前端与本地预览服务
npm install
npm run dev

# 2. 仅使用 Go 编译单文件网关（跨平台，无需 Rust）
npm run build:gateway

# 3. 本地打包 Tauri v2 独立窗口安装包（需 Node 20+ / Go 1.24+ / Rust）
npm run build:desktop
```

</details>

---

## 十、社区交流与开源协议

- **社区交流**：欢迎前往 **[LINUX DO 社区](https://linux.do)** 交流使用心得、分享玩法与反馈建议，感谢社区与各位佬友的支持。
- **开源协议与致谢**：本项目遵循 **[Apache License 2.0](./LICENSE)** 开源协议，基于开源项目 [`2951461586/CodeArts2API`](https://github.com/2951461586/CodeArts2API)（Apache-2.0）进行桌面化与多智能体切换扩展，并对网关协议转换与流式处理模块做了适配性修改（详见仓库 Git 提交记录），特此向原作者致谢。
