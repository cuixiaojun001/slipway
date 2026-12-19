# Slipway 到底是个什么东西：一份从零讲起的图文说明

> 这份文档给没有运维背景的读者。读完你应该能回答：Slipway 由哪些部分组成、一次"部署"背后发生了什么、KubeVela / BuildKit / 镜像 / CNB 这些词各指什么、代码放在哪里、怎么在本地把它跑起来。

## 0. 一句话版本

Slipway 是一个**装在你自己服务器上的"上线按钮"**。你把 AI 写出来的代码（一个文件夹、一个 zip）交给它，它在服务器上完成"打包 → 构建 → 发布"，几分钟后给你一个可以发给别人打开的网址。它自己不发明容器和编排技术，而是把几款成熟的开源件（Kubernetes 发行版 k3s、KubeVela、BuildKit、Postgres、Traefik）拼成一条顺滑的流水线，并在上面包了一层面向普通人的产品：命令行、网页面板、给 AI agent 用的 MCP 接口。

## 1. 先认识几个名词

| 名词 | 它是什么 | 在 Slipway 里扮演的角色 |
|---|---|---|
| **容器 / 镜像（Docker）** | 把程序和它需要的一切（运行时、依赖、配置）打成一个"盒子"，在任何 Linux 机器上都能原样运行。镜像就是盒子的只读模板，容器是跑起来的实例。 | 每个部署的项目最终都会变成一个镜像，再在集群里以容器运行。 |
| **Dockerfile** | 描述"怎么把源码做成镜像"的脚本：从哪个基础镜像开始、装哪些依赖、怎么启动。 | Slipway 会**根据项目类型自动生成**一份，用户不需要自己写。 |
| **Kubernetes（K8s）** | 容器的"操作系统"：负责把容器调度到机器上、挂载存储、做服务发现、失败重启、滚动更新。 | 底座。为了轻量，用的是单文件发行版 **k3s**。 |
| **KubeVela** | 建在 Kubernetes 之上的"应用交付平台"。你用一份叫 `Application` 的声明描述"我要一个这样的应用"，它负责翻译成底层资源并持续维护。 | Slipway 不直接操作 Deployment，而是生成 KubeVela Application 交给它。 |
| **OAM** | KubeVela 遵循的应用模型（Open Application Model）。核心思想：**组件**（跑什么）与 **运维特征**（怎么暴露、怎么扩缩）分开写。 | `webservice` 就是一种内置组件类型。 |
| **BuildKit** | Docker 官方的构建引擎，可以独立成一个服务运行，接收"上下文 + Dockerfile"输出镜像。支持缓存、并行、流式日志。 | 在集群里作为一个常驻服务（Pod）运行，Slipway 的 server 远程调用它来构建。 |
| **镜像仓库（registry）** | 存放镜像的地方，Docker Hub 是公共的。 | 集群内自带一个私有 registry，构建完的镜像推到这里，节点再从这里拉取运行。 |
| **Ingress / Traefik** | 把"域名 + 路径"转发到集群内某个服务的网关。Traefik 是 k3s 自带的实现。 | `next-app.<域名>` 能打开，就是因为 Ingress 把请求转到了项目的 Service。 |
| **addon（KubeVela 插件包）** | KubeVela 的扩展机制：一个目录里放若干 YAML，`vela addon enable` 一键装进集群。 | Slipway 自己的所有集群内组件被打成一个 addon。 |
| **Dex / OIDC** | Dex 是一个开源的"身份提供方"，实现 OpenID Connect（OIDC）这套标准登录协议：它负责保管账号、校验密码、给应用颁发"这个人已登录"的凭证。 | 集群里自带一个 Dex。面板把浏览器重定向到 Dex 登录，再拿着凭证换回用户的邮箱。 |
| **MCP** | Model Context Protocol，让 AI 应用（Claude Code、Cursor 等）调用外部工具的标准协议。 | `slipway mcp` 把"部署、查状态、看日志"变成 agent 可调用的工具。 |
| **CNB（Cloud Native Buildpacks）** | 见第 4 节，我们评估过但**没有采用**。 | — |

## 2. 全貌：Slipway 由哪些部分组成

```mermaid
flowchart LR
  subgraph users["你的设备"]
    CLI["slipway CLI"]
    UI["浏览器面板"]
    MCP["AI agent（MCP）"]
  end

  subgraph server["你的服务器：一个 k3s 集群"]
    direction TB
    API["slipway server<br/>Go，内嵌面板 + SQLite"]
    DEX["Dex<br/>账号与登录（OIDC）"]
    BK["BuildKit<br/>构建引擎"]
    REG["registry sidecar<br/>集群内镜像仓库"]
    PG[("Postgres<br/>每项目一个库")]
    VELA["KubeVela 控制器<br/>把 Application 翻译成底层资源"]
    APPS["项目容器<br/>next-app / fastapi-app ..."]
    TRAEFIK["Traefik Ingress<br/>按域名转发"]
  end

  CLI -- "HTTPS + token" --> TRAEFIK
  UI -- "HTTPS + token" --> TRAEFIK
  MCP -- "HTTPS + token" --> TRAEFIK
  TRAEFIK --> API
  TRAEFIK --> DEX
  UI -. "登录时重定向到 Dex，再回到 server" .-> DEX
  DEX --> API
  API -- "上传源码、下构建指令" --> BK
  BK -- "推送镜像" --> REG
  API -- "创建 Application / Ingress / Secret" --> VELA
  VELA --> APPS
  APPS -- "拉取镜像" --> REG
  APPS -- "DATABASE_URL" --> PG
```

分成三层来理解：

1. **入口层（你的电脑）**：CLI、浏览器面板、MCP 三者只是"壳"。面板用浏览器会话（登录后 server 下发的 Cookie）访问 `slipway server`；CLI 和 MCP 用**个人令牌**（在面板的个人令牌页创建，或由 `slipway login` 的设备码流程签发）。面板本身是静态网页，被编译进了 server 二进制，所以部署 server 一个镜像就够了。
2. **控制层（slipway server）**：项目的"账本"（SQLite：有哪些项目、每次部署的状态、环境变量），以及三个执行器：**构建器**（调用 BuildKit）、**部署器**（通过 client-go 写 Kubernetes 资源和 KubeVela Application）、**数据库供应器**（在共享 Postgres 里给每个项目建库建账号）。
3. **运行层（集群）**：KubeVela 负责把 Application 变成真正跑着的容器；Traefik 负责把访问请求送到正确的容器；Postgres 提供数据库。

## 3. 一次"部署"背后发生了什么

代码可以来自三种地方：面板拖入的 zip、CLI 打包的当前目录、或一个**公开 Git 仓库地址**（面板的"Git repository"模式和 `slipway deploy --repo` 都走这条路：server 用 `git clone --depth 1` 拉取默认分支后，后续流程与上传完全相同）。私有仓库和"推送即部署"在路线图中。

以 `cd my-app && slipway deploy` 为例：

```mermaid
sequenceDiagram
  participant U as 你的电脑（CLI / 面板）
  participant S as slipway server
  participant B as BuildKit
  participant R as registry
  participant K as KubeVela / K8s
  participant T as Traefik

  U->>S: 打包当前目录为 tar.gz 上传（排除 node_modules 等）
  S->>S: 解压到临时目录，识别框架（Next.js / Vite / FastAPI / 纯 HTML…）
  S->>S: 生成 Dockerfile（若项目自带则直接用）
  S->>B: 发送源码 + Dockerfile，开始构建，日志实时回传给 U
  B->>B: 拉取基础镜像（如 node:22-alpine）、安装依赖、构建
  B->>R: 推送镜像 localhost:5000/slipway/prj-1:d3
  S->>K: 创建命名空间 prj-1、Secret（环境变量、DATABASE_URL）
  S->>K: 创建 Ingress：next-app.<域名> → Service main
  S->>K: 创建/更新 KubeVela Application（webservice 组件）
  K->>R: 拉取镜像，启动容器
  K-->>S: Application 状态 running，新 Pod 就绪，Service 有端点
  S-->>U: 打印 live at http://next-app.<域名>
  T->>K: 之后用户访问该域名，请求被转发到容器
```

几个关键点：

- **源码是在集群里构建的**，你的电脑不需要 Docker、Node 或 Python；CLI 只负责打包上传。
- **构建日志实时流式回传**（Server-Sent Events），所以 CLI 和面板都能看到 `#5 [2/4] RUN npm install` 这样的进度。
- **集群是事实来源**：应用是否真的在跑，以 KubeVela Application 的状态和 Service 端点为准，数据库里只是记录和展示。
- **同一个项目同一时间只允许一个部署在进行**，避免两个构建互相覆盖。

## 4. 构建是怎么做的，以及 CNB 是什么

### 4.1 CNB（Cloud Native Buildpacks）是什么

CNB 是一个由 Heroku / Google / VMware 等共同推动的开放标准，目标是**不用写 Dockerfile 也能把源码变成镜像**。它的思路是"构建包"（buildpack）：一堆按顺序执行的检测和构建脚本，例如"Paketo Node.js buildpack"会自动认出 Node 项目、选择 Node 版本、安装 npm 依赖、设置启动命令。你平时可能见过的 `pack build` 命令，以及 Heroku、Google Cloud Run 的"直接推源码就能跑"，背后都是这类技术。

它很好，但在我们的场景里有一个工程上的麻烦：`pack` 这个工具默认需要一个 **Docker 守护进程**来运行构建。而 Slipway 的服务器上跑的是 k3s，只有 containerd，没有 Docker。要在没有 Docker 的 Kubernetes 里使用 CNB，就得自己实现一个"CNB 平台"——以特定方式把生命周期、构建包、缓存挂载编排成一串容器，这是 Tekton 等项目里上千行配置才做完的事。对于 v1 来说投入产出比不合适。

### 4.2 Slipway 现在的做法：识别 → 生成 Dockerfile → BuildKit 构建

| 步骤 | 做什么 | 代码位置 |
|---|---|---|
| 识别 | 看文件判断类型：有 `Dockerfile` 就用它；有 `package.json` 看 Next.js / Vite / 普通 Node；有 `requirements.txt` 看 FastAPI / Flask / Streamlit；有 `go.mod` 是 Go；有 `composer.json` 或 `index.php` 是 PHP；有 `Cargo.toml` 是 Rust；只有 `index.html` 就是纯静态站 | `internal/detect` |
| 生成 Dockerfile | 为每种类型写一份可读的 Dockerfile：多阶段构建、依赖用缓存挂载加速、以非 root 运行、暴露正确端口 | `internal/build` |
| 构建 | server 通过 gRPC 把**源码目录流式传给 BuildKit**，指定 Dockerfile 前端和输出方式为"推送镜像" | `internal/deployer/buildkit.go` |
| 推送 | BuildKit 把结果推到 `localhost:5000`——这是与 BuildKit **同一个 Pod 里的 registry sidecar** | 见下文"为什么 registry 是 sidecar" |

以 Next.js 为例，生成出来的 Dockerfile 长这样（已简化）：

```dockerfile
FROM node:22-alpine
WORKDIR /app
ENV NEXT_TELEMETRY_DISABLED=1
COPY package.json package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci     # npm 缓存放在挂载里，重复构建更快
COPY . .
RUN npm run build
ENV NODE_ENV=production PORT=3000 HOSTNAME=0.0.0.0
RUN chown -R node /app
USER node                                           # 不用 root 跑应用
EXPOSE 3000
CMD npm run start
```

纯静态站点则是 `nginx:alpine` + `COPY . /usr/share/nginx/html`，并附带一份支持前端路由回退的 nginx 配置，所以 React Router 这类"深链接直接刷新"也能正常打开。

### 4.3 为什么 registry 是 BuildKit 的 sidecar

构建出的镜像必须放到某个地方让节点拉取。我们试过把它作为一个独立服务并用 BuildKit 的 `mirrors` 配置指过去，结果发现 BuildKit 的 `mirrors` **只对拉取生效，推送时仍会直接访问镜像名里的主机**。最终方案更简单：把 registry 作为**同一个 Pod 里的第二个容器**，这样：

- BuildKit 推送 `localhost:5000/...`——BuildKit 对 localhost 自动走明文 HTTP，**不需要任何 registry 配置**；
- 这个 Pod 同时把 5000 端口开在节点上（hostPort），节点上的 containerd 通过安装脚本写好的 `registries.yaml` 把 `localhost:5000` 映射到 `http://127.0.0.1:5000`，于是也能拉取；
- 这正是安装脚本里 `REGISTRY_REF="localhost:5000"` 的来历。

## 5. KubeVela 在这里扮演什么角色

Slipway 的部署器**不直接创建 Deployment**，而是写一份 KubeVela `Application`：

```yaml
apiVersion: core.oam.dev/v1beta1
kind: Application
metadata:
  name: app-next-app
  namespace: prj-1
spec:
  components:
    - name: main
      type: webservice
      properties:
        image: localhost:5000/slipway/prj-1:d3
        ports:
          - port: 3000
            expose: true          # 不写这个，webservice 不会创建 Service
        exposeType: ClusterIP
        env:
          - name: DATABASE_URL
            valueFrom:
              secretKeyRef: { name: prj-1-env, key: DATABASE_URL }
```

KubeVela 的控制器拿到它之后，负责渲染出底层的 Deployment、Service，并在状态变化时持续对齐。这样做而不是"直接建 Deployment"的原因：

1. **声明的是"应用"而不是"资源"**：以后要加"副本数""健康检查""多集群分发"等能力，只需在 Application 上追加运维特征或策略，不用重写部署逻辑。
2. **状态有统一的读取口径**：`status.status` 从 `runningWorkflow` 变为 `running`，Slipway 据此判断是否成功，再把错误原因带回到 CLI。
3. **这是你公司里在用的东西**：Slipway 的 addon 本身也是通过 KubeVela 的 addon 机制装进集群的，整条链路都在 KubeVela 的体系里。

Ingress（域名转发）由 Slipway 自己用 client-go 创建，因为 KubeVela 1.12 里把原生资源挂到组件上的 `k8s-objects` **trait 并非内置**，需要额外装插件；为了少一个外部依赖，直接创建更稳。

### 3.1 登录是怎么工作的

```mermaid
sequenceDiagram
  participant U as 浏览器
  participant S as slipway server
  participant D as Dex
  U->>S: 打开面板，未登录
  S-->>U: 跳转到 Dex 登录页
  U->>D: 输入邮箱和密码
  D-->>U: 带着一次性凭证跳回 server
  U->>S: 凭证换会话
  S->>D: 校验凭证（取回邮箱）
  S-->>U: 设置会话 Cookie，之后请求都带着它
```

- **账号存在 Dex 里**（密码以 bcrypt 哈希保存），**角色存在 Slipway 的数据库里**（管理员 / 成员）。面板上邀请成员，就是 server 去改 Dex 的配置并让它重新加载。
- **首个账号是管理员**：安装后没有任何账号时，面板只显示"创建第一个账号"的页面。
- **可以用 GitHub 登录**：在 Team 页填一个 GitHub OAuth App 的 Client ID/Secret（可选限定到某个组织），server 把它写进 Dex 的 connector 配置；登录页会出现"Continue with GitHub"。首次用 GitHub 登录的人自动成为成员。
- **按项目授权**：每个项目有成员列表（`project_members` 表），角色为管理员/成员；站点管理员能看到所有项目。创建项目的人自动成为该项目的管理员；其他成员需要在项目的 Access 页被添加后才能看到它。管理员才能改环境变量、建数据库、管理成员和删除项目；成员可以部署、回滚、看日志。
- **CLI 登录不用输密码**：`slipway login` 让 server 生成一个验证码，CLI 打印它并等待；你在已登录的面板里输入验证码，CLI 就拿到一个属于你的个人令牌。
- **自动化**：安装脚本的 `--automation-token` 提供一个管理员级的静态令牌，供 CI 或脚本使用；也可以在面板为某个账号创建个人令牌。

### 5.1 GitHub 集成是怎么工作的

面板左侧的 **GitHub** 页面对应一套 GitHub App 集成（可选功能，安装时提供 App 参数即启用）：

```mermaid
sequenceDiagram
  participant U as 你
  participant GH as GitHub
  participant S as slipway server

  Note over S,GH: 一次性配置：安装脚本把 App ID、私钥、webhook 密钥存进集群 Secret
  U->>GH: 在 GitHub 上安装 Slipway App，勾选允许部署的仓库
  U->>S: 面板里选择仓库并关联到项目（勾选"推送时部署"）
  S->>GH: 用私钥签一个短期 JWT，换取该安装的访问令牌
  S->>GH: 列出可访问的仓库；之后用令牌 clone（私有仓库也可以）
  GH-->>S: 每次有代码推送，GitHub 向 api.<域名>/webhooks/github 发送 push 事件
  S->>S: 校验 HMAC 签名 → 找到关联了该仓库且开启自动部署的项目 → 自动部署
```

> 前提：GitHub 要求回跳地址和 Webhook 地址都是**公网可访问的 https 地址**（`http://localhost` 也不接受）。装在有域名的服务器上时安装脚本会自动配置；纯本地开发需要借助 https 隧道。

创建这个 App 不需要手填十几项：面板 GitHub 页的 **Create GitHub App** 按钮会把一份预填好的清单（名称、权限、事件、Webhook 地址）提交到 GitHub，你只需在 GitHub 上点"Create"；GitHub 随即把 App ID 和私钥回传给 server 保存（存进数据库的 settings 表，立即生效，不用重启），并顺手通过 API 设置 webhook 密钥。

几个设计点：

- **用 GitHub App 而不是个人令牌**：令牌是账号级别的长期凭据；App 的权限可以精确到仓库，且访问令牌短期有效、自动轮换。
- **webhook 必须带密钥**：每个请求都用共享密钥做 HMAC-SHA256 签名校验，伪造的推送会被拒绝。
- **只在关联了仓库、且开启"推送时部署"、且分支匹配时才触发**；同一项目同时只允许一个部署，推送太密集时多余的会被忽略。
- 没有配置 App 时，仍然可以用公开仓库地址部署，只是不能访问私有仓库、也不会自动部署。

## 6. 数据模型

数据库是 server 本地的一个 SQLite 文件（挂在持久卷上），非常小，只记"产品层"的信息：

```mermaid
erDiagram
  projects ||--o{ deployments : has
  projects ||--o| domains : has
  projects ||--o| services : has
  projects ||--o{ env_bindings : has
  users ||--o{ sessions : has
  users ||--o{ personal_tokens : has
  projects ||--o{ project_members : has
  project_members {
    string email "团队成员"
    string role "admin / member"
  }

  projects {
    int id PK
    string name UK "DNS 风格，如 next-app"
    string repo "关联的 GitHub 仓库 owner/name（可空）"
    string branch "跟踪的分支"
    bool auto_deploy "推送时是否自动部署"
  }
  deployments {
    int id PK
    string status "building / deploying / running / failed"
    string framework "next / vite / python-web / static ..."
    string image "localhost:5000/slipway/prj-1:d3"
    int port
    string error_summary
  }
  domains {
    string host "next-app.example.com"
    bool tls
  }
  services {
    string kind "postgres"
    string db_name "prj_1"
    string secret_ref "prj-1-db"
  }
  env_bindings {
    string key "OPENAI_API_KEY / DATABASE_URL"
    string source "literal（用户设置）/ service（数据库注入）"
  }
  users {
    string email PK
    string role "admin / member"
  }
  sessions {
    string token_hash PK "浏览器会话，只存哈希"
  }
  personal_tokens {
    string token_hash UK "CLI / MCP 用的个人令牌，只存哈希"
  }
```

环境变量分两类：用户用 `slipway env set` 设置的是**字面值**；`slipway db create` 会往里加一条 `DATABASE_URL`，它的值来自 Kubernetes Secret。部署时 server 把这些合并成一个 Secret `prj-<id>-env`，Application 再以 `secretKeyRef` 引用，所以密码类信息不会出现在数据库里。

## 7. 网页面板长什么样

登录后是项目面板：左侧导航，中间是项目卡片，下方是全局最近部署。

![面板首页](images/dashboard.png)

点进项目后，左侧变成该项目的导航：概览、部署记录、日志、环境变量、数据库、危险操作。

![项目概览](images/project-overview.png)

日志页实时显示构建和发布过程，构建完成后能直接看到 `live at ...`。

![构建日志](images/project-logs.png)

环境变量页区分"你设置的变量"和"数据库自动注入的变量"。

![环境变量](images/project-env.png)

手机上也能用（导航自动折叠到顶部）。

![手机尺寸](images/mobile.png)

登录页：

![登录](images/login.png)

## 8. 安装脚本做了什么

```mermaid
flowchart TD
  A["install.sh 在全新 Ubuntu 上运行"] --> B["写入 k3s 的 registries.yaml<br/>（localhost:5000 → 127.0.0.1:5000）"]
  B --> C["安装 k3s（单文件 Kubernetes）"]
  C --> D["安装 vela CLI 并安装 KubeVela core"]
  D --> E["创建命名空间 slipway、token、数据库密码、配置"]
  E --> F{"传了 --email？"}
  F -- 是 --> G["启用 cert-manager 插件，创建 Let's Encrypt 签发器"]
  F -- 否 --> H["跳过 HTTPS"]
  G --> I["创建 API / 面板的 Ingress：api.<域名>、slipway.<域名>"]
  H --> I
  I --> J["vela addon enable ./addon：装入 server、Postgres、BuildKit+registry"]
  J --> K["等待全部就绪，打印面板地址和 token"]
```

安装脚本在 GitHub Actions 的全新 Ubuntu 上被反复验证：安装 → **再安装一次确认幂等** → 用 CLI 部署示例 → 访问应用 → 建库、回滚、删除。

## 9. 代码地图

```
cmd/
  server/          server 入口：读环境变量，装配存储、部署器、数据库供应器
  cli/             slipway 命令：login / deploy / status / logs / db / env / rollback / delete / mcp
internal/
  api/             HTTP 接口、token 鉴权、SSE 日志流、CORS、项目/部署/环境变量/回滚/删除
  store/           SQLite 表结构与访问层
  detect/          框架识别
  build/           Dockerfile 生成（含 nginx 配置）
  deploy/          KubeVela Application 清单生成
  deployer/        真正执行：调用 BuildKit、写 Kubernetes 资源、等待就绪、建库删库
  intake/          接收 tar.gz / zip / git 源码，防路径穿越
  naming/          项目名到 Kubernetes 资源名的映射与校验
  ui/              把内嵌的面板静态文件提供给浏览器
web/               面板源码（Vite + React），构建产物内嵌进 server
addon/             KubeVela 插件包：server、Postgres、BuildKit+registry 的清单
install/           一键安装脚本
hack/dev/          本地开发环境脚本（k3d）
examples/          四种示例项目：Next.js、Vite、FastAPI、纯静态站
.github/workflows  CI（vet+测试）、installer（全新 Ubuntu 全流程）、release（发布镜像）
```

## 10. 怎么在本地把它跑起来

```bash
# 前提：Docker Desktop 已启动；已安装 go、kubectl、k3d、vela
DOCKER_MIRROR=docker.1ms.run hack/dev/up.sh
# 国内网络建议带 DOCKER_MIRROR，否则 BuildKit 拉 node/python 基础镜像可能超时

./bin/slipway login http://api.127.0.0.1.nip.io --token devtoken
cd examples/next-app && ../../bin/slipway deploy
```

然后打开面板 <http://slipway.localhost>（Chrome 下 `*.localhost` 直接可用；`slipway.127.0.0.1.nip.io` 需要浏览器不走代理）。

调试时常用的命令：

```bash
kubectl -n slipway get pods                         # 平台自身的四个组件
kubectl -n slipway logs deploy/slipway-server -f    # server 日志（部署失败的原因在这里）
kubectl -n prj-1 get application,deploy,svc,ingress # 某个项目在集群里长什么样
```

## 11. 已经验证了什么，还没验证什么

已验证（都有自动化）：

- 全新 Ubuntu 上一键安装，重复安装不出错；
- CLI 与面板两种方式部署；Next.js、Vite、FastAPI、纯静态站四种项目；
- 一键建库后应用真的能连上 Postgres；回滚；删除并清理命名空间与数据库；
- 单元测试与竞态检测；面板用无头 Chrome 走完登录 → 部署 → 日志 → 环境变量 → 建库的完整流程。

尚未验证 / 已知边界：

- **HTTPS 签发**需要真实域名，只验证了 cert-manager 的安装路径；
- 面板只在 Chrome 里自动化验证过，Safari / Firefox 未测；
- 单节点设计（registry 的 hostPort、SQLite 单文件），多节点需要改造；
- 外部账号源目前只做了 GitHub（Dex connector）；LDAP、企业 OIDC 等可以按同样方式往 Dex 配置里加 connector，但还没有面板表单。

## 12. 接下来可以做什么

按价值排序：

1. **推送代码自动部署**（接 GitHub / Gitee webhook）；
2. **多用户与团队**，把 token 换成登录；
3. **CLI 安装包**（Linux / macOS 二进制），让安装脚本的 `slipway` 下载真正可用；
4. **多集群**：借助 KubeVela 的策略把应用分发到多个集群；
5. **真正的 CNB**：如果将来希望支持更多语言而不用手写 Dockerfile，可以接入 CNB 作为第二种构建后端。

---

想从代码对照着读，建议顺序：`internal/detect` → `internal/build` → `internal/deploy` → `internal/deployer` → `internal/api`。
