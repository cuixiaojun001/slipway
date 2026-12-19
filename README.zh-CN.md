# Slipway

**几分钟内把 AI 写出来的应用上线。** Slipway 是一个自托管的开源平台：把一个代码目录，或者 Bolt、Lovable 导出的 zip，变成一个可以通过 URL 访问的运行中应用。底层以 [KubeVela](https://kubevela.io) 作为交付控制平面。

> 当前状态：早期。v1 核心闭环已端到端验证：在全新的 Ubuntu 服务器上一条命令安装，通过命令行或网页面板部署，挂载数据库、回滚、删除。

> 第一次接触这个项目？先读 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)：一份从零讲起的图文说明——它由哪些部分组成、一次部署背后发生了什么、KubeVela / BuildKit / CNB 各指什么。

## 为什么做这个

AI 编程工具让任何人都能写出能跑的代码，但"在我电脑上能跑"不等于"能分享给别人"。Slipway 替没有运维背景的人补上这一段：服务器上一条命令装好平台，部署只是拖一个 zip 或者一句 `slipway deploy`。

## 功能

- **网页面板**（仿 Vercel）：项目列表、拖拽 zip 部署、实时构建日志、回滚、环境变量、一键数据库、删除项目。
- **命令行**：`login`、`deploy`、`status`、`logs`、`db create`、`env`、`rollback`、`delete`。
- **AI agent**：`slipway mcp` 把同样的能力以 [Model Context Protocol](https://modelcontextprotocol) 工具的形式开放，Claude Code、Cursor 可以直接替你上线。
- **框架识别**：Next.js、Vite、Node、FastAPI、Flask、Streamlit、Go、PHP、Rust 和纯 HTML 站点自动识别；项目里有 `Dockerfile` 则优先使用。
- **数据**：一条命令为项目创建独立的 Postgres 数据库，并注入 `DATABASE_URL`。
- **账号与团队**：内置 Dex 身份服务，首次打开面板创建管理员，之后邀请成员，也可以在面板里配置"使用 GitHub 登录"（可限制到某个组织）。CLI 与 MCP 用设备码登录，脚本可以使用个人令牌。
- **按项目授权**：新项目默认只有创建者和站点管理员可见；在项目的 Access 页添加成员并分配管理员/成员角色。
- **GitHub 集成**：面板上一键创建 GitHub App，然后选择自己的仓库（含私有仓库）部署，并开启"推送时自动部署"（需要一个带域名的 https 服务器）。
- **HTTPS**：安装时提供邮箱，每个应用自动获得 Let's Encrypt 证书。

## 工作原理

```
安装脚本 ─▶ k3s ─▶ KubeVela ─▶ Slipway addon（server + 面板、Postgres、带 registry sidecar 的 BuildKit）

CLI / 面板 / MCP ──HTTP + token──▶ server ──client-go──▶ Ingress、Secret、KubeVela Application
                                        └──BuildKit──▶ 镜像 ──▶ 集群内 registry
```

运行时状态以集群为准；server 只在 SQLite 里保存产品记录（项目、部署、变量）。

## 快速开始

```bash
# 在一台全新的 Ubuntu 22.04 / 24.04 服务器上（2 核 4G）
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh | sudo bash

# 使用自己的域名并自动 HTTPS
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh \
  | sudo bash -s -- --domain slipway.example.com --email you@example.com

# 国内网络，加一个 Docker Hub 镜像源
  ... | sudo bash -s -- --mirror https://docker.1ms.run
```

安装脚本会打印面板地址（`http://slipway.<host>`）和 API 地址。首次打开面板时创建第一个管理员账号（之后可在 Team 页开启 GitHub 登录），然后在 **Add Project** 里拖入 zip 或填写公开 Git 仓库地址即可。命令行用浏览器授权的方式登录（会打开面板让你输入一个验证码）：

```bash
slipway login http://api.<host>  # 打开面板输入验证码，完成登录
cd my-app && slipway deploy      # 上传目录、在集群内构建、打印 URL
slipway deploy --repo https://github.com/you/your-app   # 或从公开 Git 仓库部署
slipway env set OPENAI_API_KEY=sk-...   # 下次部署时注入
slipway db create                # 为这个项目创建 Postgres，并注入 DATABASE_URL
slipway rollback                 # 回到上一次成功的构建
slipway delete my-app            # 删除应用、历史和数据库
```

没有域名时，应用通过 `http://<项目名>.<服务器IP>.nip.io` 访问，试用足够。

## 让 AI agent 来部署

```bash
claude mcp add slipway -- slipway mcp
```

工具包括 `list_projects`、`deploy`、`project_status`、`deployment_logs`、`database_create`、`env_set`、`rollback`。让 agent"用 Slipway 把这个目录上线"，它会完成部署、等待滚动结束并返回 URL。

## 本地开发

需要先安装 Docker、[k3d](https://k3d.io)、`kubectl`、`vela` CLI 和 Go：

```bash
DOCKER_MIRROR=docker.1ms.run hack/dev/up.sh   # 创建 k3d 集群、安装 KubeVela、启用 addon、构建本地 server
./bin/slipway login http://localhost:8080      # 浏览器里登录并输入验证码
cd examples/next-app && ../../bin/slipway deploy
open http://localhost:8080                       # 面板；账号在首次打开时创建
```

设置 `BASE_DOMAIN=<局域网IP>.nip.io` 后，同一 Wi-Fi 下的手机也能访问应用。脚本和 CI 可以用 `slipway login <url> --token <个人令牌>`（在面板的个人令牌页创建），安装脚本的 `--automation-token` 则提供一个管理员级的静态令牌。面板代码在 `web/`（Vite + React），会内嵌进 server 二进制；修改后在 `web/` 里执行 `npm run build`。

## 路线图

- [ ] 通过 KubeVela 策略实现多集群交付
- [ ] Linux / macOS 的 CLI 安装包

## 许可证

Apache-2.0
