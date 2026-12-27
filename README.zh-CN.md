[![CI](https://github.com/cuixiaojun001/slipway/actions/workflows/ci.yml/badge.svg)](https://github.com/cuixiaojun001/slipway/actions/workflows/ci.yml) [![Release](https://img.shields.io/github/v/release/cuixiaojun001/slipway)](https://github.com/cuixiaojun001/slipway/releases/latest) [![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

[English](README.md) | 简体中文

# Slipway

**在自己的服务器上运行网站、后端 API 和静态页面。** 提供一个目录、ZIP 压缩包或 Git 仓库，Slipway 会构建镜像、部署应用并返回访问地址。可通过控制台、命令行或 MCP 客户端操作。

<img src="docs/images/dashboard.zh-CN.png" alt="团队空间中的项目状态、访问地址和最近部署记录" width="100%">

[登录](docs/images/login.png) · [项目概览](docs/images/project-overview.png) · [环境变量](docs/images/project-env.png) · [日志](docs/images/project-logs.png) · [移动端](docs/images/mobile.png)

## 一条命令试试看

本机需要装好 Docker（macOS 或 Windows 用 Docker Desktop）。Kubernetes 运行在容器里，所以要加 `--privileged`。

```bash
docker run -d --name slipway --hostname slipway --privileged \
  -p 127.0.0.1:8080:80 -p 127.0.0.1:80:80 \
  -v slipway-data:/var/lib/rancher/k3s \
  ghcr.io/cuixiaojun001/slipway/all-in-one:latest
```

首次启动需要联网下载镜像，本机使用无需公网 IP 或域名。用 `docker logs -f slipway` 查看进度，看到 `Slipway is ready` 后，打开 <http://localhost:8080> 创建管理员账号。以后启动已停止的容器，用 `docker start slipway`。

在左上角选择工作空间，点击 **新建 → 上传 ZIP**。点击左下角头像，进入 **个人设置 → 语言与外观**，可切换简体中文或英文，主题支持浅色、深色和跟随系统。

也可以下载 [CLI](https://github.com/cuixiaojun001/slipway/releases/latest)，将 `slipway` 放入 PATH 目录。运行 `slipway version` 确认版本为 v0.1.1 或更高，按提示在浏览器确认设备码后部署静态页面。

```bash
slipway login http://localhost:8080
mkdir hello-world && (cd hello-world && printf '<h1>Hello World</h1>\n' > index.html && slipway deploy)
```

应用通过 `http://<项目名>.localhost` 访问。所有数据都保存在 `slipway-data` 这个卷里。中国大陆网络可以在 `docker run` 命令里加 `-e SLIPWAY_DOCKER_MIRROR=https://docker.1ms.run`。

## 装到你的服务器上

准备一台全新的 Ubuntu 22.04 或 24.04 服务器，至少 2 核、4 GB 内存。

```bash
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh | sudo bash

# 用自己的域名，自动配好 HTTPS
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh \
  | sudo bash -s -- --domain apps.example.com --email you@example.com

# 中国大陆网络，在任一条命令后加 --mirror https://docker.1ms.run
```

安装脚本会打印控制台地址 `http://slipway.<服务器IP>.nip.io`。使用上面的 HTTPS 参数后，地址为 `https://slipway.<域名>`。首次访问时创建管理员账号，在 **成员** 中邀请同事，在 **集成** 中配置 GitHub 登录。

## 用命令行部署

如果服务器上没有 `slipway`，安装脚本会尝试下载最新发布版。[下载页面](https://github.com/cuixiaojun001/slipway/releases/latest) 提供 Linux 和 macOS 的 amd64、arm64 版本。进入已有应用目录，换成自己的服务器地址后执行以下命令。

```bash
slipway login https://api.apps.example.com
slipway deploy
slipway env set LOG_LEVEL=info
slipway db create                 # 可选，为项目创建 Postgres 数据库
slipway deploy                    # 应用环境变量并注入 DATABASE_URL
slipway status
```

用 `slipway logs <部署编号>` 查看构建日志，`slipway rollback` 可恢复上一次成功部署的镜像。

### 选择工作空间

CLI v0.1.0 登录时必须传入 `--token`。升级后即可使用浏览器授权和工作空间选择。安装脚本会保留已有的 CLI，请替换旧二进制文件，或在仓库根目录运行 `make cli` 编译 `./bin/slipway`。

```bash
slipway deploy ./my-app --workspace personal
slipway deploy --repo https://github.com/you/your-app --workspace team
slipway status --workspace team
```

项目名默认取自传入的目录名或仓库名，也可以用 `--name` 指定。项目名在整台服务器上唯一。如果同名项目已存在且与指定的空间不符，CLI 会在上传前停止。

首次部署时，登录用户可以在终端选择个人空间或团队空间。脚本可用 `slipway login <url> --token <token>` 登录。非交互模式下，个人账号默认在个人空间创建项目，服务器自动化令牌默认使用团队空间。已有项目保留原空间。

## 它能做什么

| 操作 | 在哪里完成 |
|---|---|
| 构建应用 | 自动识别 Next.js、Vite、Node、FastAPI、Flask、Streamlit、Go、PHP、Rust 和纯 HTML。项目自带的 `Dockerfile` 优先。 |
| 排查部署 | 项目概览显示运行状态和最近部署。点击部署记录查看详情，在 **日志** 中分别查看构建输出和运行时日志。 |
| 配置应用 | 在项目内编辑 **环境变量** 和 **域名**。通过 **设置** 管理副本数、CPU、内存、端口、配置文件、Secret 挂载、持久卷、标签、注解和 HTTP 启动探针。 |
| 应用修改 | 核对待生效的修改，点击 **重新部署** 即可复用当前镜像。回滚会恢复旧镜像，并保留未生效的修改。 |
| 授予访问权限 | 团队空间中的项目也默认私有。创建者和站点管理员可在 **成员 → 项目授权** 中添加成员。 |
| 连接 GitHub | [GitHub 登录和仓库访问](docs/GITHUB.md) 可独立配置。公开仓库可直接通过 Git 地址部署。私有仓库和推送自动部署需要 GitHub App。 |
| 启用 HTTPS | 安装时传入 `--domain` 和 `--email`，为控制台和项目默认域名申请 Let's Encrypt 证书。 |

## 工作原理

<img src="docs/images/architecture.svg" alt="架构图：浏览器、命令行和 AI 助手访问 Slipway server；同一个 k3s 集群里还运行着 Dex、BuildKit、镜像仓库、Postgres、KubeVela 和应用容器，由 Traefik 转发请求" width="100%">

服务器上的单个 k3s 集群运行 Go 服务、控制台和用户应用。BuildKit 构建镜像，KubeVela 根据 `Application` 创建并维护应用，Traefik 将 `<项目名>.<域名>` 的请求转发到运行中的容器。存储、部署检查和权限设计见 [架构文档](docs/ARCHITECTURE.md)。

## 让 AI 助手来部署

```bash
claude mcp add slipway -- slipway mcp
```

先用 CLI 登录。`slipway mcp` 提供 `list_projects`、`deploy`、`project_status`、`deployment_logs`、`database_create`、`env_set` 和 `rollback` 工具。`deploy` 工具可指定 `workspace` 为 `personal` 或 `team`。

## 当前状态

目前为单机自托管预览版。从 v0.1.1 开始，每个[发布版本](https://github.com/cuixiaojun001/slipway/releases)均提供 CLI、校验和与同版本的 Docker 镜像标签。要固定镜像版本，Docker 使用 `ghcr.io/cuixiaojun001/slipway/all-in-one:v0.1.1`，安装脚本传入 `--image ghcr.io/cuixiaojun001/slipway/server:v0.1.1`。`all-in-one:latest` 和 `server:dev` 随 `main` 构建更新。

[安装测试](.github/workflows/installer.yml) 覆盖重复安装和命令行部署。真实证书签发和 GitHub 推送回调需要在公网环境单独验证。

## 参与贡献

参阅 [贡献指南](CONTRIBUTING.md) 和 [示例项目](examples/README.md)。本地检查用 `make check`。`make dev-up` 启动的开发集群与一体化容器占用相同端口。

## 许可证

[Apache-2.0](LICENSE)
