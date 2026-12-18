# Slipway

**几分钟内把 AI 写出来的应用上线。** Slipway 是一个自托管的开源平台：把一个代码目录——比如 Claude Code、Cursor、Bolt、Lovable 生成的那种——变成一个可以通过 URL 访问的运行中应用。底层以 [KubeVela](https://kubevela.io) 作为交付控制平面。

> 当前状态：早期开发中。v1 的目标是 CLI 优先的核心闭环：安装、部署、状态、日志、数据库。

## 为什么做这个

AI 编程工具让任何人都能写出能跑的代码，但"在我电脑上能跑"不等于"能分享给别人"。Slipway 就是替没有运维背景的人补上这一段：服务器上一条命令装好平台，笔记本上一条命令把应用发上线。

## 工作原理

```
安装脚本 ─▶ k3s ─▶ KubeVela ─▶ Slipway addon（server、Postgres、BuildKit、registry）

CLI ──HTTP + token──▶ server ──client-go──▶ OAM Application、Ingress、Secret
```

- **识别**：自动识别 Next.js、Vite、Node、FastAPI/Flask、Streamlit 项目；如果有自己的 `Dockerfile` 就优先使用。
- **构建**：在集群内用 BuildKit 构建，笔记本上除了 CLI 什么都不用装。
- **交付**：每个项目对应一个 KubeVela `Application`，运行时状态以集群为准。
- **数据**：一条命令创建 Postgres 数据库，并把 `DATABASE_URL` 注入应用。

## 快速开始（v1，开发中）

```bash
# 在一台全新的 Ubuntu 22.04 / 24.04 服务器上
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh | bash

# 在你的笔记本上
slipway login https://<服务器地址> --token <token>
cd my-app && slipway deploy
slipway db create
```

## 本地开发

需要先安装 Docker、[k3d](https://k3d.io)、`kubectl`、`vela` CLI 和 Go：

```bash
hack/dev/up.sh                      # 创建 k3d 集群、安装 KubeVela、启用 addon、构建本地 server 镜像
./bin/slipway login http://api.127.0.0.1.nip.io --token devtoken
cd examples/next-app && ../../bin/slipway deploy
curl http://next-app.127.0.0.1.nip.io/
```

国内网络下，先给 BuildKit 配一个 Docker Hub 镜像源：`DOCKER_MIRROR=docker.1ms.run hack/dev/up.sh`。

## 路线图

- [ ] v1 核心闭环：安装、部署、状态、日志、数据库
- [ ] Web 界面
- [ ] 导入 Bolt / Lovable 导出包；MCP server，让 AI agent 直接部署
- [ ] 多集群、团队协作、自定义域名

## 许可证

Apache-2.0
