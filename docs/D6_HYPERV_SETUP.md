# D6 本机 Hyper-V 第二节点搭建与部署记录

> 后续按 [D6 分级门槛](plans/2026-12-20-d6-gates.md)与[最新交接](handoffs/2026-12-20-d6-gates.md)推进。当前会话 Hyper-V 管理查询权限拒绝，未新验物理机；业务复审通过、生产边界待验，不清理已有环境。

2026-12-19 · [D6 计划](plans/2026-12-19-d6.md) · [Windows 第二主机手册](D6_SECOND_HOST_SETUP.md) · [验证记录](VALIDATION.md)

> 后续 [Broker 积压恢复](D6_BROKER_BACKLOG.md)在同宿主进程强退范围按原消息 ID 通过；ACK 后不重投的强条件失败。原存储与主题/订阅保留、Worker 已恢复，最新状态见 [交接](handoffs/2026-12-20-d6-broker-backlog.md)，不自动清理或重建。

> D6.5 当前状态见 [最新交接](handoffs/2026-12-20-d6-closure.md)：原测试环境保持运行，原库 51 单/64 城完整只读核验通过；同实例另有保留的服务层回归库及预期负例，不要混用数据库 receipt 或应用配置。整体 D6 未关闭，未清理。

> 2026-12-20 当前状态以 [新交接](handoffs/2026-12-20.md) 和 [D6.4 报告](D6_ROLLING.md) 为准：Default Switch 已为 172.27.160.1/20，本轮通过 ActiveStore 临时别名保留旧测试段；原 Broker 内存元数据恢复失败，授权后改用回环 ZooKeeper 持久化新存储。四角色滚动和回退已通过，故障世界 28 单，原世界 23 单。下文 12 月 19 日的网段、memory 元数据和计数保留为历史，不可直接重跑初始化或恢复脚本。

## 1. 已部署结果

宿主 Windows A 和 Ubuntu 虚拟机 B 已同时运行 API、Worker，共享本轮脚本新建的独立 MySQL 和 Pulsar。B 的两个应用已安装为 systemd 服务并启用开机启动。初始单笔与后续 D6.2 的 22 笔真实工期建造、跨节点原号重放、自然完工和只读对账通过。修正网络配置后，来宾重启恢复通过。

本轮使用同一物理宿主，尚未验收完整 D6。物理机掉电会同时影响 A/B，不能据此宣称通过跨物理机故障或容量验证。[Nginx 双上游、无粘性与健康摘流](D6_NGINX_ENTRY.md)已验证。[D6.3 故障窗口、双向联合退出与来宾断电](D6_FAULTS.md)已完成虚拟节点范围验证，19 笔故障单及原世界审计通过，普通构建已恢复。滚动替换仍待 D6.4。

| 项目 | 本轮实际值 |
|---|---|
| 构建基线 | 84b6840 加当时的工作区脚本与文档变更，随本次部署提交归档 |
| 宿主 | Windows 11 专业版，9800X3D，32 GB RAM |
| 虚拟机 | slg-d6-app-b，第 2 代，4 vCPU，4 GiB 固定 RAM |
| 来宾 | Ubuntu 24.04.5 LTS amd64 通用云镜像 |
| 磁盘 | .local/d6-vm/guest/generic.vhdx，60 GiB 虚拟容量，根分区约 58 GiB |
| 交换机 | Windows 管理的 Default Switch，未创建自定义 NAT |
| A 内部地址 | 172.20.176.1 |
| B 固定地址 | 172.20.178.134/20，网关与 DNS 172.20.176.1 |
| A API / Worker 监控 | 127.0.0.1:18081 / 127.0.0.1:18082 |
| B API / Worker 监控 | 172.20.178.134:18081 / B 内 127.0.0.1:18082 |
| 独立 MySQL | A 的 13326，仅回环与内部地址绑定，随机 slg_test_ 库 |
| 独立 Pulsar | A 的 16650，管理端 18080，随机主题和共享订阅 |
| 应用版本 | 2026.12.19-d6-vm，Windows amd64 与 Linux amd64 分别构建 |

Default Switch 网段可能随宿主重启变化。再次启动整套环境前必须核对其实际地址、路由和来宾可达性，不可把此表当作长期固定基础设施。来宾静态地址只在当前网段有效。

## 2. 本轮验收清单

每项依据实际结果勾选。

- [x] Windows 重启后确认 HypervisorPresent=true、vmms 运行、Hyper-V 模块可用。
- [x] 创建第 2 代 VM，配置资源、挂载初始化 ISO，启动系统。
- [x] 通用镜像初始化完成，SSH 主机密钥与串口输出指纹一致，公钥登录成功。
- [x] 确认根分区扩展，保留原始镜像与失败来宾盘。
- [x] 独立脚本新建 MySQL 实例、随机库、临时业务账号，迁移 1–8，并准备 32 个玩家和城市及旧规则世界。
- [x] 独立 Pulsar 实例启动，两端使用同一随机主题与订阅。
- [x] 从同一源码分别构建 Windows/Linux 应用，核对 B 上可执行文件摘要。
- [x] B 的 API、Worker 安装为 systemd 服务，配置与身份文件就位，健康检查通过。
- [x] A 的 API、Worker 启动，订阅确认两个消费者，观察时积压和未确认消息均为 0。
- [x] 双 API 的 401、越权 403、同号不同载荷 409 通过。
- [x] 向 B 下单，经 A 原号重试得到同一订单。原工期 150 秒，B Worker 独立完成，对账通过。
- [x] 来宾首次重启暴露 DHCP 变化，改用静态地址后再次重启，两个服务自动恢复且仍 ready。
- [ ] 独立授时长期稳定性。相对数据库的 D5 检查通过，NTP 状态需持续观察。
- [x] Nginx 双节点无粘性入口与 API 健康摘流，详见入口专项记录。
- [x] [D6.2](D6_MIXED_LOAD.md) 的 60 秒预热、180 秒混合负载、双节点幂等及 22 城对账。
- [ ] 滚动替换、Worker 故障窗口与完整 D6 故障演练。

## 3. 实际遇到的问题和修正

1. 首次 New-VMSwitch 创建内部交换机失败，错误 0x800700B7。未重置宿主网络，改用已存在的 Default Switch。
2. Azure VHD 不适合本轮 NoCloud 初始化，它等待 Azure 元数据，SSH 用户未就绪。保留原盘，改用 Ubuntu 通用 QCOW2 镜像。
3. 第 2 代 VM 不支持直接挂载原 VHD。转换为 VHDX 后，QEMU 输出带稀疏属性，Hyper-V 启动返回 0xC03A001A。清除本轮磁盘稀疏标志后成功启动。
4. 初始 SSH 密钥命令因 Windows 引号传参误设了字面引号口令。已用原已知口令修正本轮私钥文件，不修改公钥或服务端鉴权配置。
5. B 首次检查比 MySQL 快约 11.9 秒，D5 正确返回 503，未承担写入和结算。启动宿主 W32Time 后相对偏差恢复至毫秒级。一次显式 resync 返回无可用时间数据，不能据此宣称独立授时完全通过。
6. DHCP 首次为 172.20.178.134，来宾重启后变为 172.20.183.212，导致 API 绑定与 MySQL 来源授权失效。通过当前地址登录，备份 Netplan 后固定回 172.20.178.134，并禁用 cloud-init 后续重写网络。再次重启恢复成功。
7. 新对账工具首次错误引用不存在的订单列，已按当前模型修正。原工期未到时无完成记录属于预期；到期后核对通过。

所有失败均保留本机记录。上述基础设施问题没有通过重建存档或修改订单到期时间处理。

## 4. 镜像、密钥和创建 VM

所有下载、原盘、SSH 私钥、运行清单及凭据都位于 backend/.local/d6-vm，不提交 Git。

通用镜像来源为 [Ubuntu 官方目录](https://cloud-images.ubuntu.com/noble/current/)。本轮校验 HTTPS SHA256SUMS，未单独验 GPG 签名。QEMU 包取自 [QEMU 官网链接的 Windows 构建](https://www.qemu.org/download/)，版本 11.1.0，核对发布站点 SHA-512，仅使用 qemu-img 转盘，未运行 QEMU VM。7-Zip MSI 采用管理解包方式提取工具。

初始化生成脚本为 [d6-hyperv-seed.py](../scripts/d6-hyperv-seed.py)，依赖放在本机 pydeps 的 pycdlib。脚本的 --default-switch 生成 DHCP 初始 ISO，拒绝覆盖已有 ISO。只放 SSH 公钥，密码和 root SSH 禁用。SSH 账号 d6 可 sudo，必须限制宿主私钥的读取权限。

本轮已生成镜像与 ISO，无需重复执行。以下为管理员 PowerShell 中的重建命令要点，新轮次应另行规划目录与对象名称。

~~~powershell
Import-Module Hyper-V
Get-VM
Get-VMSwitch
Get-NetNat
.\scripts\d6-hyperv-create.ps1 -UseDefaultSwitch
~~~

[创建脚本](../scripts/d6-hyperv-create.ps1)优先使用 base/generic.vhdx 和 generic-base-sha256.json。当前对象已存在时拒绝覆盖。新建时复制原盘、清除稀疏标志、配置 VM、挂载 seed-default.iso、扩展容量后启动。支持的 -ResumeOwnedDisk 只适用于识别出的磁盘复制阶段，不是任意失败后的通用重试。

实际转换与修正步骤如下，路径均限定在本轮目录。

~~~powershell
.\.local\d6-vm\qemu\qemu-img.exe convert -f qcow2 -O vhdx .local/d6-vm/downloads/ubuntu.img .local/d6-vm/base/generic.vhdx
fsutil.exe sparse setflag D:\projects\my-clan-wars\backend\.local\d6-vm\guest\generic.vhdx 0
~~~

已有文件不得用这些命令覆盖。实际恢复是在 VM 关闭时替换本轮系统盘，并保留 Azure 失败盘。当前创建脚本的新建完整路径经修正后只做语法核对，尚未另建第二台 VM 重跑。

## 5. 来宾网络和登录

宿主与来宾的虚拟 MAC 为本轮指定值 00:15:5d:24:70:02。通过 Get-VMNetworkAdapter 及邻居表定位地址，SSH 主机指纹与 Hyper-V 串口输出对照后写入专用 known_hosts。

~~~powershell
ssh -i .local/d6-vm/ssh/id_ed25519 -o UserKnownHostsFile=.local/d6-vm/ssh/known_hosts -o StrictHostKeyChecking=yes d6@172.20.178.134
~~~

来宾最终 /etc/netplan/50-cloud-init.yaml 如下。原配置备份为同目录的 .d6-backup 文件。

~~~yaml
network:
  version: 2
  ethernets:
    eth0:
      match:
        macaddress: '00:15:5d:24:70:02'
      set-name: eth0
      dhcp4: false
      addresses: [172.20.178.134/20]
      routes:
        - to: default
          via: 172.20.176.1
      nameservers:
        addresses: [172.20.176.1]
~~~

/etc/cloud/cloud.cfg.d/99-d6-network.cfg 内容如下。

~~~yaml
network: {config: disabled}
~~~

网络变更前先执行 sudo netplan generate，使用延迟 systemd-run 执行 netplan apply，避免 SSH 断开取消执行。随后按固定地址重连。默认交换机 DHCP 可能将静态地址纳入其管理范围，本轮仅有此 VM；增加 VM 前应规划专用交换机与地址池，不能直接复制此地址。

宿主新增两条规则 SLG-D6-VM-MySQL、SLG-D6-VM-Pulsar，只允许当前 B 地址访问 A 内部地址的 13326、16650、18080。未开放 3308、6379 或 B 的回环监控端口。

## 6. 共享依赖和测试数据

[MySQL 脚本](../scripts/d6-vm-mysql.ps1)只新建独立数据目录、实例与随机库，不接受已有 DSN。本轮命令如下，已有 database.json 后拒绝重复新建。

~~~powershell
.\scripts\d6-vm-mysql.ps1 -HostAddress 172.20.176.1 -GuestAddress 172.20.178.134
.\scripts\d6-vm-pulsar.ps1 -HostAddress 172.20.176.1
~~~

MySQL root 密码、运行密码和 PID 保存在 database.json，业务账号只对本轮库授予 SELECT、INSERT、UPDATE、DELETE，并限定回环与 B 来源。Pulsar 独立配置、元数据实例及存储目录记在 broker.json，与原回环开发 Broker 分开。Broker 进程使用本轮随机主题和订阅，需分别检查健康端和消费者数量。

[数据准备与审计工具](../scripts/d6-fixture/main.go)只接受回环 13326 的 slg_test_ 随机库。首次要求空库，在本轮库执行迁移并创建 32 城。身份有效期 48 小时，到期后 A/B 需同步换发。fixture.json 含测试令牌，不能复制到公开文档或版本库。

本轮首次准备和完工后审计的调用方式如下。先检查 database.json 指向本轮新实例，不打印内容。

~~~powershell
$d=Get-Content .local/d6-vm/database.json -Raw | ConvertFrom-Json
$env:SLG_D6_ADMIN_DSN="root:$($d.rootPassword)@tcp(127.0.0.1:13326)/$($d.database)"
$env:SLG_D6_OUTPUT=(Join-Path (Resolve-Path .local/d6-vm) 'fixture')
# 首次空库准备执行 go run ./scripts/d6-fixture，已准备后不要重复初始化。
# 历史单笔命令已停用，当前使用下方 d6-mixed.ps1 Audit。
Remove-Item Env:SLG_D6_ADMIN_DSN,Env:SLG_D6_OUTPUT
~~~

上方 d6-fixture -audit 是初始单笔环境的历史命令，其“恰有一笔订单”前提已被 D6.2 新增订单改变。当前请使用下方批量清单审计，不执行初始化或删除订单来满足旧前提。

~~~powershell
.\scripts\d6-mixed.ps1 -Action Audit -Manifest .local/d6-vm/entry/mixed-d6m1797673739763210300/manifest.json
~~~

本轮新增 22 项命令，世界内命令、订单与事件各为 23。工具核对完成状态、等级、水位、费用快照、资源流水连续性和库存；它不替代全负载产率证明。

## 7. 构建和部署 B

在同一源码工作区分别构建两种平台。版本统一为 2026.12.19-d6-vm，release=yes。构建时记录未提交变更范围，不能仅用提交号表示本轮全部输入。

| 文件 | SHA-256 |
|---|---|
| Linux slg | ad0f887b773c4d277623a9c3313a39184c13178041d8ec75b14c3367fd2cf9ea |
| Windows slg.exe | 0c26f2da6aa0dabb59ae277d7a86809789097df5ffdeb1002024b362f09addbc8 |

Linux 使用 GOOS=linux、GOARCH=amd64、CGO_ENABLED=0 交叉编译；编译 Windows 前清除这三个进程变量。Linux 产物安装为 /opt/slg/slg。A 原有 Windows 发布流程保持独立。

本机 .local/d6-vm/deploy 保存上传配置，通过专用 SSH 密钥用 scp 复制到 /home/d6/stage，再安装到以下路径。[部署脚本](../scripts/d6-vm-deploy.ps1)已在本轮运行通过，会读取当前 database.json、broker.json 和核验过的 known_hosts，生成配置并安装、重启服务。

~~~powershell
.\scripts\d6-vm-deploy.ps1
~~~

脚本不负责构建二进制、变更来宾网络或创建数据库。重部署前先摘流。以下构建命令只在源码 backend 目录运行。

~~~powershell
$env:GOOS='linux'
$env:GOARCH='amd64'
$env:CGO_ENABLED='0'
go build -mod=readonly -trimpath -buildvcs=false -ldflags "-s -w -X main.version=2026.12.19-d6-vm -X main.release=yes" -o .local/d6-vm/slg-linux .
if($LASTEXITCODE){throw 'Linux build failed'}
Remove-Item Env:GOOS,Env:GOARCH,Env:CGO_ENABLED
go build -mod=readonly -trimpath -buildvcs=false -ldflags "-s -w -X main.version=2026.12.19-d6-vm -X main.release=yes" -o .local/d6-vm/slg.exe .
if($LASTEXITCODE){throw 'Windows build failed'}
~~~

| 来宾路径 | 权限与用途 |
|---|---|
| /opt/slg/slg | root:root 755，可执行文件 |
| /etc/slg/api.yaml | root:d6 640，deployment、API、内部地址 18081 |
| /etc/slg/worker.yaml | root:d6 640，deployment、Worker，回环监控 18082 |
| /etc/slg/identities.txt | root:d6 640，与 A 相同名单 |
| /etc/slg/api.env、worker.env | root:root 600，systemd 读取的连接信息 |
| /etc/systemd/system/slg-api.service、slg-worker.service | root:root 644 |

两份 YAML 保留 deploy 样例的池、操作期限和连接预算。API 为 6 条连接、5 秒，Worker 为 12 条、15 秒。Redis 两个开关均关闭。API 环境设唯一实例 api-b-v1，Worker 为 worker-b-v1。

Worker 的消息环境指向 A 的 16650，时钟 URL 必须显式使用 A 的 18080/admin/v2/brokers/health。两个 Worker 的 topic、subscription 完全相同。不要依赖默认 8080 时钟 URL。

systemd 两个单元仅在角色、配置文件和命令参数处不同，核心设置如下。

~~~ini
[Unit]
Description=SLG D6 API B
Wants=network-online.target
After=network-online.target
[Service]
Type=simple
User=d6
Group=d6
WorkingDirectory=/opt/slg
EnvironmentFile=/etc/slg/api.env
ExecStart=/opt/slg/slg -config /etc/slg/api.yaml -action api
Restart=on-failure
RestartSec=3
TimeoutStopSec=15
KillSignal=SIGTERM
NoNewPrivileges=true
PrivateTmp=true
[Install]
WantedBy=multi-user.target
~~~

安装后执行以下命令，命令均在 B 内运行。

~~~bash
sudo systemd-analyze verify /etc/systemd/system/slg-api.service /etc/systemd/system/slg-worker.service
sudo systemctl daemon-reload
sudo systemctl enable --now slg-api slg-worker
systemctl is-active slg-api slg-worker
systemctl is-enabled slg-api slg-worker
curl -sS http://172.20.178.134:18081/status
curl -sS http://127.0.0.1:18082/status
sudo journalctl -u slg-api -u slg-worker -n 30 --no-pager
~~~

## 8. A 的启动、验收和日常启停

A 使用 [宿主启动脚本](../scripts/d6-vm-host-start.ps1)读取本轮本地记录。脚本拒绝覆盖已有角色 PID 记录，按需先核对现有进程。

~~~powershell
.\scripts\d6-vm-host-start.ps1 -Role api
.\scripts\d6-vm-host-start.ps1 -Role worker
Invoke-RestMethod http://127.0.0.1:18081/status
Invoke-RestMethod http://127.0.0.1:18082/status
~~~

初始部署轮只验证单笔命令，B 下单时间为 01:24:03 UTC，原定完工 01:26:33 UTC。未改写到期时间，也未调用付费加速。B Worker 完工时 A Worker 尚未启动，避免 A 掩盖 B 的结算能力。随后 A Worker 加入，同一订阅出现两个消费者。

B 重启恢复时 A 仍能返回原请求结果；最后两端相对 MySQL 的偏差约为毫秒级。NTP 独立来源稳定性尚待确认。来宾启用开机服务，宿主 VM 的 AutomaticStartAction 保持 Nothing，因此重启整个宿主后需要人工核对网段并启动 VM 和依赖。

~~~powershell
Get-VM -Name slg-d6-app-b
Start-VM -Name slg-d6-app-b
vmconnect.exe localhost slg-d6-app-b
~~~

计划关停先摘除入口中的 B，再在 B 执行 sudo systemctl stop slg-api slg-worker，随后 sudo shutdown -h now。宿主进程使用本轮控制令牌和回环 /internal/drain 排空，不能直接误杀其他 slg 进程。MySQL、Broker 依赖和随机库本轮保留，便于继续演练。

不要在共享库继续变化时回滚旧 VM 磁盘检查点后直接接流。环境清理需依据 database.json、broker.json、hyperv-created.json 和角色记录逐项校验，只清理本轮资源。

## 9. 验证边界

本轮 Go 普通测试含子测试 64 通过、0 失败、108 跳过。未设置通用集成环境，因此数据库、Pulsar、Redis、浏览器及发布包相关自动用例按各自条件跳过，不能计为全量集成通过。本轮另在实际 13326 测试实例和 VM 上完成上述部署、鉴权、原号重放、自然完工、对账及重启验证。

go vet ./...、go build ./... 通过。PowerShell 与 Python 语法、相对链接检查另行核对。未执行完整跨节点负载矩阵、故障窗口重投、滚动升级或双物理机演练。
