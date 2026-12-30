<p align="center">
  <img src="web/public/favicon.svg" width="64" height="64" alt="">
</p>
<h1 align="center">自托管文件互传与临时聊天</h1>
<p align="center">
  <a href="README.md">English</a> · <strong>简体中文</strong> · <a href="https://hub.docker.com/r/wkcv5/quick-delivery">Docker Hub</a> · <a href="LICENSE">MIT</a>
</p>

用浏览器在手机和电脑之间传文件、分享链接或临时聊天。创建房间后，另一台设备扫码或输入六位配对码，再输入房间密码即可加入。无需注册或安装客户端。

| 房间类型 | 参与人数 | 数据如何传输 |
| --- | --- | --- |
| **中继聊天**，可发送文字、链接和附件 | 最多 6 人，含房主 | 选择在线成员发送。消息暂存在服务器内存中，文件临时写入服务器磁盘 |
| **设备直连**，仅传文件 | 2 台设备 | 通过 WebSocket 协商连接，再由 WebRTC 在浏览器之间传输文件。直连失败不会自动切换到中继 |

一个 Linux 容器同时运行 Go 服务端、内嵌的 SQLite 和网页界面。界面支持中文、英语、法语、日语和俄语，可切换深浅主题。

[快速启动](#快速启动) · [使用限制](#默认限制与计量方式) · [Compose 部署](#docker-compose) · [数据目录](#数据目录和备份) · [HTTPS](#https-部署) · [二次开发](#开发与验证)

## 快速启动

在已安装 Docker 的主机上用 Bash 执行以下命令。镜像支持 Linux `amd64` 和 `arm64`。Windows 请使用 Docker Desktop 的 Linux 容器模式。

```sh
docker pull wkcv5/quick-delivery:latest
docker run -d --name file-transfer --restart unless-stopped \
  -p 127.0.0.1:18088:8080 \
  -v transfer-state:/data/state -v transfer-relay:/data/relay \
  --read-only --tmpfs /tmp:size=8m,mode=1777 \
  --cap-drop ALL --security-opt no-new-privileges \
  --memory 256m --pids-limit 100 \
  wkcv5/quick-delivery:latest
```

<details>
<summary>展开 PowerShell 命令</summary>

```powershell
docker pull wkcv5/quick-delivery:latest
docker run -d --name file-transfer --restart unless-stopped -p 127.0.0.1:18088:8080 -v transfer-state:/data/state -v transfer-relay:/data/relay --read-only --tmpfs /tmp:size=8m,mode=1777 --cap-drop ALL --security-opt no-new-privileges --memory 256m --pids-limit 100 wkcv5/quick-delivery:latest
```

</details>

1. 在运行 Docker 的主机上打开[中文首页](http://127.0.0.1:18088/zh/)。[健康检查](http://127.0.0.1:18088/healthz) 应返回 `{"ok":true}`。
2. 创建一个中继房间。另开隐私窗口或换一个浏览器，用配对码和密码加入，试发一个小文件。
3. 用 `docker stop file-transfer` 停止容器，用 `docker start file-transfer` 再次启动。重启后，原有房间会关闭。

> [!IMPORTANT]
> 此示例只允许本机访问。要让手机或其他设备加入，请先[配置 HTTPS](#https-部署)。房间成员可查看临时密码，请使用独立密码，并将密码与邀请链接分开发送。

需要固定版本时，将两条命令中的镜像名都改为 `wkcv5/quick-delivery:1.0.0`。如需改用 `18188` 端口，将端口参数替换为 `-p 127.0.0.1:18188:8080 -e APP_PORT=18188`。

## 默认限制与计量方式

以下为新建状态卷的默认值。复用旧数据库时，部分设置会沿用原值。MB、GB 和 TB 均按十进制计算，1 MB 等于 1,000,000 字节。

| 项目 | 默认限制 | 说明 |
| --- | --- | --- |
| 中继上传 | 单文件 **40 MB**，每房合计 **80 MB** | 尚未写完的上传也会预留容量。超限可清理文件、等待到期或改用直连 |
| 文件保留时间 | 上传完成后最长 **10 分钟** | 房间提前关闭时随即清理 |
| 中继速率 | 全站上传、下载各共享 **1 MB/s** | 以满速传输 40 MB，上传和下载各约 40 秒。最多 3 个并发下载，每个浏览器同时占 1 个名额，队列最多 128 项。上传不占下载名额 |
| 直连文件 | 接收端用内存暂存时，单文件上限 **40 MB** | 支持 `showSaveFilePicker` 的浏览器可将更大的文件直接写入磁盘。传输过程中两端需保持连接 |
| 房间时间 | 默认 10 分钟，可选 1–60 分钟 | 连续空房满 5 分钟提前解散。每个浏览器同时只能创建 1 个活动房间。创建者离线时保留其位置 |
| 站点容量 | 临时内容共 20 GB，含中继文件、预留上传和聊天 | 中继所在文件系统另需保留 5 GB 空闲空间 |
| 月度中继流量 | **2 TB**，每月 4 日 00:00（UTC+8）重置 | 已用流量达 80% 时，单文件上限降至 **5 MB**、每房降至 **10 MB**。用尽后关闭活动房间并暂停新建，直到下一周期 |

上传 10 MB 再完整下载一次，共计约 20 MB。申请上传时会先预留两倍文件大小的流量。预览、重试和重复下载也可能消耗流量。云服务商的计费口径可能不同。

<details>
<summary>查看文件数量、配对码、聊天记录和请求频率限制</summary>

| 项目 | 默认限制 |
| --- | --- |
| 文件数量 | 中继每房最多 128 个，全站最多 2,048 个，含正在上传的文件。网页一次最多选择 20 个文件。直连接收页面最多同时接收 3 个 |
| 邀请与密码 | 配对码区分大小写，包含大小写字母和数字。昵称最多 32 个字符。密码至少 8 个字符且不超过 1,024 个 UTF-8 字节，不能全为空白 |
| 聊天 | 每条最多 8,192 个 UTF-8 字节。每房最多 100 条、64 KiB，计入昵称。达到任一上限时先淘汰最早的消息。每名成员每分钟最多发送 50 条 |
| 连接 | 全站最多 256 个房间和 256 个 WebSocket 连接 |
| 每分钟请求 | 每个 IP 最多 18 次建房、30 次加入尝试。每名成员最多申请 25 次中继上传、30 次下载 |

</details>

## 低配设备怎么部署

小型云主机、家用服务器和 NAS 可以直接运行预构建镜像，无需单独部署数据库、Node.js 或 Go。编译比运行更耗资源，建议在开发机上构建。

- **CPU 和内存**　容器限制为 0.5 个 CPU 核、256 MiB 内存时，两端可完成建房、聊天、中继收发和 WebRTC 直传。ARM64 在模拟环境验证。宿主机还需给操作系统和容器引擎留出资源。实测只覆盖小规模使用，不能据此推算满载并发。
- **磁盘**　中继所在文件系统需保留 5 GB 空闲空间，另加待写入文件的容量。20 GB 是全站内容上限，启动时不会预分配。空间紧张时，优先使用直连。
- **运行配置**　Compose 限制内存为 256 MiB、进程数为 100，Go 运行时的内存软目标为 160 MiB。默认没有 CPU 硬限制。可用 `docker stats` 观察负载。只运行一个实例，避免同时使用同一份 SQLite 或临时文件。

## Docker Compose

以下方式与上面的 `docker run` 任选一种。先下载并解压源码，进入 [compose.yaml](compose.yaml) 所在目录。也可以使用 Git 获取源码。

```sh
git clone https://github.com/zhsi7/quick-delivery.git transfer
cd transfer
```

**使用预构建镜像。** 复制 [.env.example](.env.example) 为 `.env`，设置 `APP_IMAGE=wkcv5/quick-delivery:1.0.0`。项目默认不自动拉取镜像，请显式执行拉取命令。

```sh
docker compose config --quiet
docker compose pull --policy always app
docker compose up -d --no-build --wait
docker compose ps
```

**从源码构建。** 保持 `APP_IMAGE` 为空，以免本地构建覆盖已下载的同名镜像标签。第一次构建需要联网下载基础镜像和依赖。

```sh
docker compose config --quiet
docker compose up -d --build --wait
docker compose ps
```

两种方式都使用[本机首页](http://127.0.0.1:18088/zh/)。使用 Compose 时，只需在 `.env` 修改 `APP_PORT` 即可更改端口。可用 `docker compose logs --tail 80 app` 查看日志。`docker compose down` 会移除容器并保留命名卷，增加 `-v` 则会删除项目命名卷。

## 数据目录和备份

| 容器目录 | `docker run` 卷名 | Compose 卷键 | 内容与生命周期 |
| --- | --- | --- | --- |
| `/data/state` | `transfer-state` | `state` | 首次启动自动创建 SQLite `app.db`。偏好、流量账本和结算记录跨重启保留 |
| `/data/relay` | `transfer-relay` | `relay` | 临时中继文件。房间结束、文件到期或服务重启后会清理。不要在这里放个人文件或备份 |

**首次部署推荐使用默认命名卷**，无需手动建目录。两个卷互相独立。Compose 默认会在卷名前添加项目名前缀。切换部署方式前先核对实际卷名。不要把同一目录同时挂到两个位置。

**备份状态目录。** 通知用户完成下载，停止服务后备份整个状态目录，包含可能存在的 `app.db-wal` 和 `app.db-shm`。更换映射不会自动迁移旧数据。重启不会恢复活动房间、聊天或中继文件。

<details>
<summary>将数据绑定到 Linux 或 Windows 宿主机目录</summary>

如需直接在宿主机查看文件，先准备两个专用的空目录，再复制 [.env.example](.env.example) 为 `.env` 并设置以下两项。相对路径以 Compose 文件所在目录为基准，也可填写绝对路径。

```dotenv
STATE_DIR=./data/state
RELAY_DIR=./data/relay
```

- **Linux**　容器以 `10001:10001` 运行。在新部署目录执行 `sudo install -d -o 10001 -g 10001 -m 0700 ./data/state ./data/relay`。默认 `APP_DATA_PERMISSIONS=private`，程序会把目录权限设置为 `0700`。
- **Windows**　在 PowerShell 中执行 `New-Item -ItemType Directory -Force -Path .\data\state,.\data\relay`。通过宿主机权限限制访问，然后在 `.env` 中加上 `APP_DATA_PERMISSIONS=host`。该模式由宿主机管理权限，容器仍会检查两个目录能否创建并删除文件。

</details>

## HTTPS 部署

1. 在部署主机上准备本项目的源码和 Docker Compose。为要使用的主机名配置 DNS，并准备覆盖所有入口的有效 TLS 证书。
2. 复制 [.env.example](.env.example) 为 `.env`，设置 `APP_MODE=production`，再把 `APP_ORIGINS` 设为你控制的 HTTPS 来源。每个来源包含协议，末尾不带斜杠或路径。不要把 `.env` 提交到仓库。
3. 运行 `docker compose config --quiet` 检查配置，按所选的启动方式部署。先在主机上检查 `http://127.0.0.1:18088/healthz`。
4. 把 [nginx.conf](nginx.conf) 作为 Nginx 的**站点配置**放入 `http` 上下文，将 `server_name _;` 中的 `_` 换成实际主机名，核对证书路径和所有反代端口。示例适用于 Nginx 1.25.1 及以上，假设 Nginx 与应用宿主机共用网络命名空间，直接监听 HTTPS。使用面板时只替换对应站点的配置，保留适合本机的监听方式，避免重复添加 `location /`。
5. 执行 `nginx -t`，通过后重载 Nginx。分别检查各域名的首页、`/sitemap.xml` 和建房流程。加入房间后，浏览器网络面板中 `/api/socket` 应完成 WebSocket 升级。用两个窗口双向发送消息、下载文件并核对内容。

| 配置 | 作用 |
| --- | --- |
| `APP_MODE` | 默认 `development`，只用于本机。公网使用 `production`，必须显式配置 HTTPS 来源 |
| `APP_ORIGINS` | 允许的完整来源，以英文逗号分隔。单域名时只填一个 |
| `APP_CANONICAL` | 公开页面和站点地图采用的主站来源。留空时使用第一个来源。生产环境应为上面列出的一个来源 |
| `APP_SITE_DOMAIN` | 默认为空，各入口相互独立。若明确填写父域，且仅配置了该父域下两个直接子域的 HTTPS 来源（无显式端口），仅共享创建房间的名额。访客身份仍按主机隔离。请确保所有子域均受信任 |
| `APP_STUN_SERVER` | 可选的公共 STUN 服务，使用 `主机名:端口` 或 `IP:端口`，IPv6 地址加方括号。此值会发送给直连房间的浏览器，请勿填写账号、密码、密钥或 URL |
| `APP_PORT` | 宿主机回环端口，默认 `18088`。容器内服务使用 `8080` |
| `APP_TRUSTED_PROXY_IPS` | 只信任实际连接应用的反向代理 IP。Docker 网桥下可能是网关地址，按环境核对。只接受逗号分隔的独立 IP。代理必须覆盖客户端传来的 `X-Real-IP` |

不要把开发模式直接暴露到公网。若反向代理运行在单独的容器网络中，容器内的 `127.0.0.1` 指向该容器本身。应先规划与应用相通的私有网络，再调整反代目标和受信任代理地址。

默认不配置外部 STUN 服务。跨网络直连时可以设置 `APP_STUN_SERVER`。即便如此，NAT 或防火墙仍可能阻止直连。项目没有 TURN 回退，直连失败时可另建中继房间，注意文件大小和房间剩余时间。

## 开发与验证

| 目录或文件 | 说明 |
| --- | --- |
| [server/](server/) | Go 1.26、标准库 HTTP、coder/websocket、modernc.org/sqlite。房间权限、配额、清理与页面渲染 |
| [web/](web/) | Node.js 24 构建环境、TypeScript、Vite、Motion、QRCode 和原生 WebRTC。五语文案在 [content.json](web/content.json) |
| [Dockerfile](Dockerfile) | 多阶段构建，前端资源嵌入 Go 程序。最终使用非 root 用户运行 |
| [compose.yaml](compose.yaml) | 从本地源码构建，定义回环端口、持久卷、只读根文件系统和资源限制 |

在具备 Go 1.26、C 编译器和 Node.js 24 的 Linux 环境下，可从项目根目录执行以下检查。Docker 构建也会执行 TypeScript 类型检查、前端构建和嵌入资源后的 Go 测试。

```sh
go vet ./...
go test -count=1 -race ./...
(cd web && npm ci --ignore-scripts --no-audit --no-fund && npm run build)
go test -tags bundled ./...
```

提交前检查暂存区。只提交占位配置。请将 `.env`、证书和私钥、数据库、用户文件、日志、备份和镜像归档保留在仓库之外。

### 下载后如何修改

1. 在新工作目录中解压源码或克隆仓库，使用独立的 Compose 项目名、测试端口和空数据卷。不要直接挂载使用中的状态卷。修改本地源码时让 `APP_IMAGE` 保持为空。
2. 调整参数前先查下表。部分设置会从 SQLite 载入。用空状态卷验证新默认值，再单独测试旧卷迁移。当前版本没有在线修改额度的管理接口。
3. 运行上面的测试。在独立工作目录创建 `.env`，设置 `APP_PORT=18188`，执行 `docker compose -p transfer-dev up -d --build --wait`。访问 [测试首页](http://127.0.0.1:18188/zh/)。如果单独修改 `APP_PORT`，同时核对反代端口及允许来源。
4. 测试恰好达到上限和多 1 字节的情况。再测试两台设备互传、访客权限、关闭房间后清理、重启后流量记录。完成后执行 `docker compose -p transfer-dev down`。对外发布时使用自己的镜像标签。

| 要改的内容 | 主要位置 | 需要同步检查 |
| --- | --- | --- |
| 文件上限、房间容量、磁盘余量 | [server/main.go](server/main.go)、[server/ledger.go](server/ledger.go)、[server/relay.go](server/relay.go) | 保证单文件上限不超过房间上限。检查 [nginx.conf](nginx.conf) 的 `client_max_body_size`、超时和上游网关限制 |
| 中继上下行速率和下载并发 | [server/ledger.go](server/ledger.go)、[server/relay.go](server/relay.go) | 旧配置、速率上下界、可用带宽及排队时间 |
| 月度流量、降额阈值和重置时间 | [server/billing.go](server/billing.go) | UTC+8 的账期切换和旧账本迁移 |
| 房间人数、时长、聊天、限频 | [server/rooms.go](server/rooms.go) | 前端时长选择、成员列表、服务端校验和相关测试 |
| 直连保存和浏览器内存上限 | [web/src/direct.ts](web/src/direct.ts)、[web/src/main.ts](web/src/main.ts) | 手机浏览器的内存占用、文件保存权限及断线行为 |
| 页面与五语文案 | [web/index.html](web/index.html)、[web/content.json](web/content.json)、[web/src/style.css](web/src/style.css) | 五种语言使用相同键，更新容量说明并测试窄屏布局 |

项目代码以 [MIT 许可证](LICENSE) 发布。修改或再分发时请保留版权与许可声明。第三方依赖适用各自的许可证。镜像中的许可文件位于 `/usr/share/licenses/`。
