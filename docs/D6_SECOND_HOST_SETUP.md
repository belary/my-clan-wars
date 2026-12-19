# D6 第二台主机部署与配置操作手册

2026-12-19 · Windows amd64 · [D6 计划](plans/2026-12-19-d6.md) · [启动手册](STARTUP_AND_UPGRADE.md)

## 1. 主机分工和当前前置条件

使用本机 Hyper-V 虚拟机作为 B 时，参照 [Hyper-V 实际搭建记录](D6_HYPERV_SETUP.md)。该方案采用 Ubuntu 来宾，本文 Windows 启动命令仅适用于 Windows B。

第二台主机 B 运行一个 API 和一个 Worker。数据库、Pulsar 和 Nginx 入口放在 A。两个 API 访问同一数据库和玩家名单，两个 Worker 共用同一主题与订阅。本文假设使用隔离局域网，示例 A 为 10.20.0.11、B 为 10.20.0.12，执行前替换为实际地址。

**目前可以先准备 B 的系统、软件和目录。** 本机 Hyper-V 方案已建立持续存活的独立测试库和 Broker，实际地址与操作见 Hyper-V 记录。其他两台独立 Windows 主机仍需按现场另建隔离环境。现有 local-mysql.ps1、local-pulsar.ps1 仅监听回环，d6-local.ps1 会清理临时账号及随机库，不能把其输出的连接信息直接用于跨机部署。必须先由 A 完成隔离实例、来源授权和持续数据准备，再执行本文启动部分。家中 3308 存档不参与。

本文尚未在第二台主机实测，现场验收项目保持未勾选。

## 2. B 需要安装什么

| 项目 | 要求 |
|---|---|
| Windows x64 | 优先使用已验证的 Windows 11 x64，其他 Windows amd64 版本需另行验证 |
| PowerShell | 使用系统 PowerShell 执行命令，记录实际版本 |
| slg.exe 发布包 | 必需，从 A 取得同一 ZIP、版本、源提交和可信 SHA-256 |
| 私网连接 | 必需，B 能访问 A 的专用数据库和 Broker，A 能访问 B 的 API |
| 时间同步 | 必需，确认有效授时来源和两机偏差 |
| Go、Git | 运行发布包无需安装，需要源码开发时再装 |
| MySQL、Pulsar、Java、Redis | B 无需安装，首轮 Redis 协调关闭 |
| Nginx | B 无需安装，HTTPS 入口放在 A |
| Chrome、Node.js、Playwright | 仅浏览器测试驱动机需要 |
| Docker、服务包装器 | 首轮无需安装，使用两个可见 PowerShell 终端运行 |

建议至少准备 2 个可用 CPU 核、4 GiB 空闲内存和 5 GiB 磁盘余量。这是小规模演练建议，尚未经过容量验证。Go 配置的内存数值属于软上限，还需保留系统余量。演练期间避免休眠影响基线。

先在 B 普通终端检查，记录输出。

~~~powershell
$PSVersionTable.PSVersion
[Environment]::Is64BitOperatingSystem
Get-CimInstance Win32_OperatingSystem | Select-Object Caption,Version,TotalVisibleMemorySize
Get-CimInstance Win32_Processor | Select-Object Name,NumberOfLogicalProcessors
Get-PSDrive -PSProvider FileSystem | Select-Object Name,Free
Get-NetIPConfiguration
Get-NetConnectionProfile
Get-Service W32Time
w32tm /query /source
w32tm /query /status
~~~

若时间服务未启动，已有有效时间源的独立测试机可在管理员终端执行以下操作。域机器遵循现有域授时策略，不覆盖来源。服务被禁用或重同步失败时，先按本机管理方式修复再继续。

~~~powershell
Start-Service -Name W32Time
w32tm /resync
if ($LASTEXITCODE -ne 0) { throw '校时失败，检查来源和网络' }
w32tm /query /source
w32tm /query /status
~~~

NTP 使用 UDP 123，配置与诊断见 [Microsoft 时间服务说明](https://learn.microsoft.com/en-us/windows-server/networking/windows-time-service/windows-time-service-tools-and-settings)。无需将系统显示时区改成 UTC。D5 使用 UTC 比较，当绝对偏差加误差预算超过 2 秒时暂停写入或结算。同机时钟正常不能证明两台机器授时有效。

## 3. A 要交付给 B 的资料

| 资料 | 要求 |
|---|---|
| 运行标识 | 本轮 run_id、创建者、清理责任人 |
| 发布包 | A/B 相同 ZIP，另通过可信渠道提供版本和 SHA-256 |
| MySQL | A 私网地址、专用端口、持续存活的随机库名、B 来源受限账号及密码 |
| 数据状态 | A 已迁移版本 1–8、准备玩家城市和请求清单，保留既定规则与金币开关 |
| 身份文件 | 与 API A 相同的名单文件、文件 SHA-256、有效期覆盖整个演练 |
| 测试令牌 | 发给驱动使用，不能把名单中的摘要当成 Bearer 令牌 |
| Pulsar | 可达 broker URL、本轮 topic、相同 subscription、可选 token、直连时钟健康 URL |
| 入口 | A 的 Nginx 地址、证书主机名、受信任证书链及切换方法 |

资料通过现有可信方式传递，放在受限本机目录。不要提交 Git。示例数据库专用端口为 13326，与本机回归的 13316 区分。13326 是待配置值，当前脚本不会自动创建该实例。A 应限制运行账号仅能读写本轮库，root、建库和迁移权限留在 A 本机。禁止将现有免密管理实例直接开放给 B。

## 4. 创建目录、验证发布包

选择一个全新轮次目录。在 B 普通终端执行，ZIP 必须来自可信构建。

~~~powershell
$root = 'D:\slg-d6\b-20261219-01'
if (Test-Path -LiteralPath $root) { throw '请选择全新轮次目录' }
New-Item -ItemType Directory -Path $root | Out-Null
foreach ($name in 'release','config','secrets','logs') {
    New-Item -ItemType Directory -Path (Join-Path $root $name) | Out-Null
}
$archive = Read-Host '输入 ZIP 绝对路径'
$expectedHash = Read-Host '输入可信渠道取得的 ZIP SHA-256'
if ($expectedHash -notmatch '^[a-fA-F0-9]{64}$') { throw '摘要格式不符' }
if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ne $expectedHash) {
    throw 'ZIP 摘要不一致'
}
$release = Join-Path $root 'release'
Expand-Archive -LiteralPath $archive -DestinationPath $release
$allowed = @('slg.exe','api.yaml','worker.yaml','migrate.yaml','nginx.conf','START.md')
foreach ($line in Get-Content -LiteralPath (Join-Path $release 'SHA256SUMS.txt')) {
    if ($line -cnotmatch '^([0-9a-f]{64})  ([A-Za-z.]+)$') { throw '清单格式不符' }
    $digest,$name = $Matches[1],$Matches[2]
    if ($name -cnotin $allowed) { throw '清单存在未知或重复条目' }
    if ((Get-FileHash -LiteralPath (Join-Path $release $name) -Algorithm SHA256).Hash -ne $digest) {
        throw "文件摘要不符 $name"
    }
    $allowed = @($allowed | Where-Object { $_ -cne $name })
}
if ($allowed.Count) { throw '清单不完整' }
& (Join-Path $release 'slg.exe') -version
if ($LASTEXITCODE -ne 0) { throw '程序无法运行' }
Copy-Item -LiteralPath (Join-Path $release 'api.yaml') -Destination (Join-Path $root 'config\api-b.yaml')
Copy-Item -LiteralPath (Join-Path $release 'worker.yaml') -Destination (Join-Path $root 'config\worker-b.yaml')
~~~

确认版本与 A 相同，release 中保留包内原文件。将身份文件复制为 secrets\identities.txt，用 Get-FileHash 核对 A 提供的摘要。通过目录属性的“安全”设置，将 secrets 限制为应用运行账号、必要的管理员和 SYSTEM 可读。不要使用全体用户可读的共享目录。

## 5. 配置 API 和 Worker

使用编辑器只修改 config\api-b.yaml 的 addr 为 B 的实际私网地址。保留其余原值。

~~~yaml
auth_mode: deployment
role: api
addr: 10.20.0.12:18081
worker: false
max_procs: 2
memory_mib: 256
api_concurrency: 6
shutdown_timeout: 10s
~~~

config\worker-b.yaml 保留如下字段，监控继续只监听回环。

~~~yaml
auth_mode: deployment
role: worker
max_procs: 2
memory_mib: 384
publishers: 1
consumers: 4
scan_workers: 2
scan_page: 64
scan_events: 64
redis:
  enabled: false
  scan_enabled: false
shutdown_timeout: 10s
health_addr: 127.0.0.1:18082
~~~

以上为字段摘录，不能用来覆盖整份配置。保留 database 与 connection_budget。API 池上限 6、操作期限 5 秒，Worker 池上限 12、期限 15 秒。常驻四进程总上限 36，滚动预算含 3 个 API、3 个 Worker、迁移 2 和预留 10，共 66，配置限额 80。两机预算必须相同，B 不运行迁移、初始化或合并 serve。

## 6. 检查网络与防火墙

B 检查端口空闲及到 A 的连通性，按实际值替换示例。

~~~powershell
Get-NetTCPConnection -State Listen -LocalPort 18081,18082 -ErrorAction SilentlyContinue
Test-NetConnection -ComputerName 10.20.0.11 -Port 13326
Test-NetConnection -ComputerName 10.20.0.11 -Port 6650
Test-NetConnection -ComputerName 10.20.0.11 -Port 8080
Invoke-WebRequest -UseBasicParsing -Uri 'http://10.20.0.11:8080/admin/v2/brokers/health' -TimeoutSec 3
~~~

Broker 的 advertisedAddress 必须能从 B 访问。健康端需要有效 HTTP Date，直连 Broker，不经代理缓存。TCP 成功后还必须完成真实数据库登录、消息收发和延迟投递。主机 B 无需 MySQL 客户端，可由应用启动及健康检查完成数据库准入验证。

B 只为 A 的入口开放 API 入站。在管理员终端执行下列规则，先确认隔离网卡使用 Private 配置。不要通过关闭整个防火墙解决问题。

~~~powershell
New-NetFirewallRule -Name 'SLG-D6-B-API-20261219' -DisplayName 'SLG D6 B API from A' -Direction Inbound -Action Allow -Protocol TCP -LocalAddress 10.20.0.12 -LocalPort 18081 -RemoteAddress 10.20.0.11 -Profile Private
~~~

参数见 [Microsoft 防火墙规则说明](https://learn.microsoft.com/en-us/powershell/module/netsecurity/new-netfirewallrule)。A 对应开放专用数据库与 Broker 给 B，限制管理端必需路径。18082 不开放远程入站。现有阻止规则、出站限制和组策略应由本机管理方式处理。

## 7. 启动 API B

打开一个普通 PowerShell 窗口，保持前台运行。完整 DSN 格式为 用户:密码@tcp(A私网地址:专用端口)/本轮随机库名，隐藏输入整条 DSN，避免进入命令历史。不要复制本文中文占位符作为连接值。

~~~powershell
$root = 'D:\slg-d6\b-20261219-01'
$env:SLG_DEV_TOKEN = $null
$env:SLG_CONTROL_TOKEN = $null
$env:SLG_INSTANCE_ID = 'api-b-v1'
$env:GIN_MODE = 'release'
$env:SLG_TEST_IDENTITIES_FILE = Join-Path $root 'secrets\identities.txt'
$credential = Get-Credential -UserName 'dsn' -Message '在密码栏输入 B 的完整测试库 DSN'
$env:SLG_DSN = $credential.GetNetworkCredential().Password
$credential = $null
& (Join-Path $root 'release\slg.exe') -config (Join-Path $root 'config\api-b.yaml') -action api
~~~

在 B 另一个检查终端使用 B 的实际私网地址访问。

~~~powershell
Invoke-RestMethod -Uri 'http://10.20.0.12:18081/livez'
Invoke-RestMethod -Uri 'http://10.20.0.12:18081/readyz'
Invoke-RestMethod -Uri 'http://10.20.0.12:18081/status'
~~~

预期 live=true、ready=true、node_vs_db.state=ok。API 不运行 Worker。旧 /healthCheck 只代表数据库探活。私网 HTTP 仅用于隔离演练和测试身份，公网客户端通过 A 的 HTTPS 入口。

## 8. 启动 Worker B

另开一个普通 PowerShell 窗口。替换本轮 topic 与 subscription，两端必须相同。Broker 若需 token，使用隐藏输入方式设置 SLG_PULSAR_TOKEN。清除无关继承值。

~~~powershell
$root = 'D:\slg-d6\b-20261219-01'
$env:SLG_DEV_TOKEN = $null
$env:SLG_CONTROL_TOKEN = $null
$env:SLG_PULSAR_TOKEN = $null
$env:SLG_INSTANCE_ID = 'worker-b-v1'
$env:GIN_MODE = 'release'
$env:SLG_PULSAR_URL = 'pulsar://10.20.0.11:6650'
$env:SLG_PULSAR_TOPIC = 'persistent://public/default/d6-替换本轮标识'
$env:SLG_PULSAR_SUBSCRIPTION = 'd6-替换本轮标识'
$env:SLG_BROKER_CLOCK_URL = 'http://10.20.0.11:8080/admin/v2/brokers/health'
$credential = Get-Credential -UserName 'dsn' -Message '在密码栏输入 B 的完整测试库 DSN'
$env:SLG_DSN = $credential.GetNetworkCredential().Password
$credential = $null
& (Join-Path $root 'release\slg.exe') -config (Join-Path $root 'config\worker-b.yaml') -action worker
~~~

B 检查终端执行如下命令。

~~~powershell
Invoke-RestMethod -Uri 'http://127.0.0.1:18082/livez'
Invoke-RestMethod -Uri 'http://127.0.0.1:18082/readyz'
Invoke-RestMethod -Uri 'http://127.0.0.1:18082/status'
~~~

预期 state=ready，node_vs_db 和 broker_vs_db 的 state 均为 ok，broker_clock_blocked=false。启动日志核对版本、role=worker、instance=worker-b-v1，以及 city delivery connected。A 从订阅端确认两个消费者已连接。degraded 可能仍可扫描推进，应先排除消息连接问题再进行正常双机基线。

## 9. A 加入 B 并进行验收

A 先直接访问 B 的 /readyz，再用本轮凭据读取 B 的城市，核对玩家映射。A 的 Nginx 副本增加两个 upstream，保留 proxy_next_upstream off。

~~~nginx
upstream slg_api {
    server 10.20.0.11:18081;
    server 10.20.0.12:18081;
}
~~~

在 A 的独立 Nginx 前缀目录执行，使用实际 nginx.exe 路径。reload 适用于已经启动的 Nginx。

~~~powershell
nginx.exe -p "$($PWD.Path)/" -c nginx.conf -t
if ($LASTEXITCODE -ne 0) { throw '配置检查失败' }
nginx.exe -p "$($PWD.Path)/" -c nginx.conf -s reload
if ($LASTEXITCODE -ne 0) { throw '入口 reload 失败' }
~~~

入口只代理 /api/v1/，健康与控制端不对外代理。现有样例没有主动摘流脚本，后续 D6 将补齐。当前若需人工摘流，在候选配置移除上游、校验后 reload。

- [ ] 两机版本和摘要相同，身份有效且一致，四个进程实例 ID 唯一。
- [ ] B 两进程就绪，数据库与时钟正常，订阅有两个消费者。
- [ ] 入口日志证明两 API 均被访问，无凭据返回 401，越权读城返回 403。
- [ ] 向 A 下单后经 B 原号重试得到同一订单，只扣一次费用，交换方向复测。
- [ ] 一批城市停止发写指令，只观察 Worker 自然完工并对账。
- [ ] 记录真实机器、端口、时间源及故障范围，说明入口、数据库和 Broker 仍在 A 单点。

## 10. 故障排查

| 现象 | 检查 |
|---|---|
| 监听失败 | B 实际 IP、deployment 模式、role 与 -action、占用端口 |
| API 启动缺身份或一直 401 | 名单绝对路径、摘要、有效期、令牌原文及玩家对应关系 |
| require migration 8 | A 是否迁移同一随机库，B 不用初始化补救 |
| 数据库 Access denied | 账号是否还有效、B 来源授权、密码和库名 |
| /readyz 503 | /status、数据库可写与版本、偏差和往返延迟、是否在排空 |
| clock_unavailable | 授时、数据库延迟、Broker 时钟，恢复后保留原请求号重试 |
| Pulsar 端口通但未连接 | 广播地址、topic 权限、token、订阅和 Broker 日志 |
| Broker 时钟 unknown | 直连 URL、Date、重定向及超时。已确认超限后失联仍保持阻塞 |
| 入口偶发 502 或 503 | 实际 upstream、B 状态、A 到 B 的网络、候选配置是否生效 |
| A 无法访问 B 的 Worker 监控 | 监控只绑定 B 回环，登录 B 本机检查 |

## 11. 排空与收尾

由 A 先移除 API B，确认新请求不再进入 B，然后在 B 的 API 和 Worker 两个窗口分别按 Ctrl+C，记录退出与超时。API 只绑定私网 IP 时不能假设回环 18081 可达，/internal/drain 也要求回环来源，首轮使用 Ctrl+C。

两终端分别清空凭据变量或关闭窗口。

~~~powershell
$env:SLG_DSN = $null
$env:SLG_PULSAR_TOKEN = $null
$env:SLG_TEST_IDENTITIES_FILE = $null
$env:SLG_CONTROL_TOKEN = $null
~~~

仅当本轮创建过该规则时，在管理员终端移除。

~~~powershell
Remove-NetFirewallRule -Name 'SLG-D6-B-API-20261219'
~~~

A 确认应用连接释放后按运行归属清理本轮库、账号、主题及订阅。保留包、摘要和脱敏报告，身份文件按本轮清理流程处理。本文没有自动删除目录的命令。

## 12. 文档验证范围

字段、环境变量和端口已对照当前仓库核对。PowerShell 代码块进行语法解析，相对链接检查。未在本机执行本文授时、防火墙或跨机操作，未安装软件或启动服务。B 的实际安装、网络、启动及故障接管待现场验收。
