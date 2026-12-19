[![CI](https://github.com/cuixiaojun001/slipway/actions/workflows/ci.yml/badge.svg)](https://github.com/cuixiaojun001/slipway/actions/workflows/ci.yml) [![Release](https://img.shields.io/github/v/release/cuixiaojun001/slipway)](https://github.com/cuixiaojun001/slipway/releases/latest) [![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

[English](README.md) | 简体中文

# Slipway

**几分钟内，把 AI 写的应用放到你自己的服务器上。** 一个 zip（比如 Bolt 或 Lovable 的导出包），或者一个 Git 仓库，交给 Slipway 就行：它负责构建，并给应用一个能打开的网址。部署时你的电脑上只需要浏览器，或者 9 MB 的 `slipway` 命令行工具。

<img src="docs/images/dashboard.png" alt="Slipway 面板：项目卡片显示状态、访问地址和框架，下方是最近的部署记录" width="100%">

## 一条命令试试看

本机需要装好 Docker（macOS 或 Windows 用 Docker Desktop）。Kubernetes 运行在容器里，所以要加 `--privileged`。

```bash
docker run -d --name slipway --hostname slipway --privileged -p 8080:80 -p 80:80 \
  -v slipway-data:/var/lib/rancher/k3s \
  ghcr.io/cuixiaojun001/slipway/all-in-one:latest
```

打开 <http://localhost:8080>，创建第一个账号。首次启动要下载镜像，得等几分钟，准备好之后面板才会出现（`docker logs -f slipway` 可以看进度）。接着把 zip 拖进 **Add Project**，或者用命令行：

```bash
slipway login http://localhost:8080   # 终端显示一个验证码和输入它的页面地址
cd my-app && slipway deploy           # 上传目录，在服务器上构建，打印访问地址
```

应用通过 `http://<项目名>.localhost` 访问。所有数据都保存在 `slipway-data` 这个卷里。中国大陆网络可以在 `docker run` 命令里加 `-e SLIPWAY_DOCKER_MIRROR=https://docker.1ms.run`。

## 装到你的服务器上

这是它真正的用途：用一台机器跑整个团队的应用。从一台全新的 Ubuntu 22.04 或 24.04 开始，至少 2 核、4 GB 内存。

```bash
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh | sudo bash

# 用自己的域名，自动配好 HTTPS
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh \
  | sudo bash -s -- --domain apps.example.com --email you@example.com

# 中国大陆网络，在任一条命令后加 --mirror https://docker.1ms.run
```

安装脚本会打印面板地址：`http://slipway.<服务器IP>.nip.io`；传了 `--domain` 则是 `https://slipway.<域名>`。打开一次，创建第一个管理员账号，在 **Team** 页邀请同事，需要的话再打开 **GitHub 登录**。

脚本会顺手在服务器上装好 `slipway` 命令行。自己电脑上用的，到 [releases 页面](https://github.com/cuixiaojun001/slipway/releases/latest) 下载（Linux 和 macOS，amd64 和 arm64）。

```bash
slipway login https://api.apps.example.com      # 终端显示验证码，到面板里输入
cd my-app && slipway deploy
slipway deploy --repo https://github.com/you/your-app   # 也可以部署公开的 Git 仓库
slipway db create                 # 给这个项目建一个 Postgres 数据库，下次部署时注入 DATABASE_URL
slipway env set OPENAI_API_KEY=sk-...
slipway rollback                  # 回到上一次成功的构建
slipway status                    # 列出项目及其访问地址
slipway logs <deployment-id>
slipway delete my-app
```

脚本和 CI 可以用个人令牌代替验证码登录：`slipway login <url> --token <token>`。

## 它能做什么

| 方面 | 内容 |
|---|---|
| 框架识别 | Next.js、Vite、Node、FastAPI、Flask、Streamlit、Go、PHP、Rust 和纯 HTML 自动识别；项目里自带 `Dockerfile` 就直接用它。 |
| 部署 | 面板里拖入 zip、执行 `slipway deploy`，或者填一个公开 Git 地址。构建日志实时显示；构建失败时会把关键的几行和一句通俗的解释一起给你。 |
| 数据库 | `slipway db create` 为每个项目创建独立的 Postgres 数据库，并注入 `DATABASE_URL`。 |
| 配置 | 每个项目有自己的环境变量，下次部署时生效。 |
| 历史 | 每次构建都保留。`slipway rollback` 回到之前的版本；`slipway delete` 连同应用、历史和数据库一起删除。 |
| 账号与团队 | 内置 Dex 身份服务，支持邮箱密码或"使用 GitHub 登录"。管理员管理账号，成员使用项目。 |
| 权限 | 项目默认私有。创建者是项目管理员，在项目的 **Access** 页添加成员。 |
| HTTPS | 有域名的服务器上，面板和每个应用自动获得 Let's Encrypt 证书。 |
| GitHub | 面板上一键创建 GitHub App，就能部署私有仓库，并在每次推送后自动重新部署。需要一个公网 https 地址，见 [docs/GITHUB.md](docs/GITHUB.md)。 |

## 工作原理

<img src="docs/images/architecture.svg" alt="架构图：浏览器、命令行和 AI 助手访问 Slipway server；同一个 k3s 集群里还运行着 Dex、BuildKit、镜像仓库、Postgres、KubeVela 和应用容器，由 Traefik 转发请求" width="100%">

所有东西都跑在你服务器上的一个 k3s 集群（轻量级 Kubernetes）里。`slipway server`（Go 编写）提供面板和 API，用一个小小的 SQLite 文件记账。每次部署，它用 BuildKit 构建镜像，写一份 KubeVela `Application`，再由 Traefik 把 `<项目名>.<域名>` 的请求转到应用容器。KubeVela 是应用交付层：把这份声明变成运行中的容器，并持续保持。细节见 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)（英文）。

## 让 AI 助手来部署

```bash
claude mcp add slipway -- slipway mcp
```

`slipway mcp` 是一个 Model Context Protocol 服务。对 Claude Code 或 Cursor 说"用 Slipway 把这个目录上线"，它会完成上传、等应用跑起来，然后把地址告诉你。可用工具：`list_projects`、`deploy`、`project_status`、`deployment_logs`、`database_create`、`env_set`、`rollback`。

## 当前状态

早期预览。已在 CI 中验证：在全新的 Ubuntu 上安装（装两遍），然后用命令行完成部署、建数据库、回滚和删除。Linux 和 macOS 的命令行二进制已发布到 releases 页面（v0.1.0）。CI 没有覆盖：Let's Encrypt 证书签发，因为它需要真实域名。暂不提供：托管版本。GitHub 推送后自动部署需要公网 https 地址，所以只在有域名的服务器上可用，localhost 上不行。

## 参与贡献

见 [CONTRIBUTING.md](CONTRIBUTING.md)。`make dev-up` 会启动一个开发用集群，面板在 <http://localhost:8080>。

## 许可证

[Apache-2.0](LICENSE)
