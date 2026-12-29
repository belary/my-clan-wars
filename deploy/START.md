# 雾海诸邦 · Windows amd64 隔离环境启动清单

本包面向已迁移至版本 17 的测试游戏库。城市 Redis 缓存默认关闭，独立于 Worker 扫描协调。一个 slg.exe 分别启动迁移任务、API 和 Worker。默认入口为回环 HTTPS，默认 Worker 使用 MySQL 扫描。训练接单默认关闭，完工及军粮已通过 C 阶段隔离验证，D 阶段已验证页面操作和关停后完工。训练开关当前只有受信任的内部管理服务，没有交付 CLI 或玩家管理路由。行军接单默认关闭，战斗与返程已接通，战报和双方站内提醒在到达时同事务写入。包中没有凭据、证书、数据库或试玩页面。

## 1. 核对文件和环境

用 PowerShell 对照交付时的 ZIP SHA-256，解压到新目录。进入该目录，执行以下命令。确认版本和每个文件的摘要无误后再编辑配置副本。

```powershell
Get-Content -LiteralPath .\SHA256SUMS.txt | ForEach-Object {
    $hash, $file = $_ -split '  ', 2
    if ((Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash -ne $hash) { throw "文件不符 $file" }
}
.\slg.exe -version
```

分别在独立终端或进程管理器中注入下列环境变量。不要把密码写进 YAML、命令参数或日志。每个进程的 SLG_INSTANCE_ID 必须不同，最多 64 位。清除继承的 SLG_DEV_TOKEN。

| 角色 | 必需变量 | 可选变量 |
|---|---|---|
| migrate | SLG_DSN，SLG_INSTANCE_ID | 使用有 DDL 权限的账号，任务完成后关闭该终端 |
| api | SLG_DSN，SLG_INSTANCE_ID，SLG_TEST_IDENTITIES_FILE | GIN_MODE 设为 release，SLG_CONTROL_TOKEN 可启用回环退出控制 |
| worker | SLG_DSN，SLG_INSTANCE_ID | SLG_CONTROL_TOKEN 可启用回环退出控制。按需提供 SLG_PULSAR_URL、SLG_PULSAR_TOPIC、SLG_PULSAR_SUBSCRIPTION、SLG_PULSAR_TOKEN。启用 Redis 时按需注入 SLG_REDIS_ADDR、SLG_REDIS_USERNAME、SLG_REDIS_PASSWORD |

三个进程连接同一测试库，DSN 形式为 `用户:密码@tcp(私网地址:端口)/库名`。API 名单路径指向包外只读文件，每行按空格分隔令牌文本的 SHA-256 小写十六进制摘要、该库 player.id 和失效 Unix 秒。令牌用 32 个随机字节转为 64 位小写十六进制文本。两个副本共用同一名单并原子替换。勿使用正式身份或开发令牌。

## 2. 备份并单独执行迁移

确认目标库与备份，停止接单并排空 API、Worker 和维护写入。迁移账号需要触发器权限，禁止混跑旧写者。仅在迁移终端运行一次。

```powershell
$env:SLG_INSTANCE_ID = 'migration-01'
.\slg.exe -config .\migrate.yaml -action migrate
if ($LASTEXITCODE -ne 0) { throw '迁移失败，停止启动并检查 DDL 和版本表' }
```

程序内嵌迁移 1–21。G07 开发包仅用于独立测试库，禁止升级现有试玩档。采集使用 `mist-gather-v1`，战斗使用 `mist-battle-v2` 快照，旧 G06.1～2 的 v20 二进制不能处理新快照，切换时必须先停掉旧 API、Worker，不能混用。已执行版本校验原摘要。空库迁移后无游戏世界和玩家，需要预先准备隔离测试数据。禁止在部署模式执行 init、init-mist 或合并启动 serve。

迁移后在目标库执行以下只读查询。确认版本共 17 条、最小 1、最大 17。核对已有世界的开关，未经确认不开新单。若 v12 或 v13 预检拒绝历史数据，保留现场并检查表结构与数据来源，禁止清空记录或补写版本。已有 v13 行军数据随库保留。下方事件数用于升级前后核对。关闭 march_enabled 只停新出征，仍需启动同版 Worker 结算在途到达和返程。

```sql
SELECT DATABASE(), @@port, COUNT(*), MIN(version), MAX(version) FROM schema_migration;
SELECT id, name, cache_mode, training_enabled, march_enabled FROM game_world;
SELECT COUNT(*) FROM world_event WHERE subject_type=2 OR event_type IN (3,4);
```

v17 新增私有战果提醒表，旧战报不补发。v18 增加营地行军、单城到达事件和营地战报约束。v19 增加侦察与多队行军，每城侦察和攻击上限由 game_world.scout_limit、attack_limit 分别设置，默认 3 和 5。升级前排空并停止旧服务，迁移后启动同版 API 和 Worker。

v14～16 分别引入建筑代次、资产代次和城市归属。默认关闭 city_actors、actor_fencing、scan_burst、scan_dynamic。actor_fencing 依赖 city_actors。要撤回围栏，先停止新票并排空所有写者，等待旧票过期（租期 750 ms），再关围栏、按需关闭 Actor，用与数据库 Schema 匹配的程序重启并核对在途队伍。禁止清空归属表或回退数据库版本。

## 3. 启动 API 和 HTTPS 入口

在 API 终端运行以下命令。每个副本使用独立实例名。同机增加副本时复制 YAML 并更换端口。

```powershell
$env:SLG_INSTANCE_ID = 'api-01'
$env:GIN_MODE = 'release'
.\slg.exe -config .\api.yaml -action api
```

在另一终端执行 `Invoke-RestMethod http://127.0.0.1:18081/healthCheck`，确认数据库连接正常。此检查不验证身份名单。API 进程不运行 Worker。

独立安装支持 TLS 的 Nginx。将 nginx.conf 复制到独立前缀目录的根部，创建 logs、temp 和 tls 子目录。通过环境的证书管理工具挂载 tls/entry.crt 和 tls/entry.key，证书须匹配入口主机名。以下命令在该前缀目录运行，nginx.exe 需在 PATH 中。

```powershell
nginx.exe -p "$($PWD.Path)/" -c nginx.conf -t
if ($LASTEXITCODE -ne 0) { throw '入口配置校验失败' }
nginx.exe -p "$($PWD.Path)/" -c nginx.conf
```

入口只代理 `https://localhost:18443/api/v1/`。用受信任证书验证带 Bearer 凭据的城市读取，缺凭据应返回 401。内部探活与 /play/ 经入口应返回 404。跨主机需同步调整私网监听地址、upstream、证书和网络访问规则。只允许入口访问 API 端口，数据库及消息端口保留在内部网络。

## 4. 启动 Worker 和回退

```powershell
$env:SLG_INSTANCE_ID = 'worker-01'
.\slg.exe -config .\worker.yaml -action worker
```

核对各终端启动日志中的 version、role、instance、max_procs 和 memory_bytes。样例 API、Worker、迁移分别为 2/256、2/384、1/128，单位是 Go 并行度和 MiB 内存软上限。硬配额由运行平台配置。

三份配置中的 connection_budget 必须一致。API 最多 6 条、空闲 3 条，Worker 最多 12 条、空闲 6 条，迁移最多 2 条、空闲 1 条。连接寿命均为 3 分钟，空闲寿命 1 分钟。timeout 包含连接等待和操作执行，API 为 5 秒、Worker 为 15 秒、迁移为 60 秒，调用者更短的期限优先。API 最多同时接收 6 个操作，超出返回可重试 503。Worker 并发不得超过自身池预算。

示例按滚动期间 API 3 个、Worker 3 个，加一个迁移任务及 10 条监控应急预留计算，总额为 3×6+3×12+2+10=66，配置限额 80，余量 14。程序核对该限额不得大于 MySQL max_connections。扩大副本数或共用数据库的其他服务时先同步预算，超过预算先降低副本数、池大小或并发。预算依赖真实部署数量，没有跨进程自动计数。数据库超时或 database_busy 时保留原请求编号重试。

扫描协调默认关闭。检查到期订单是否完成，核对库存、流水和等级。

API 内部端口和 Worker 的 health_addr 提供 /livez、/readyz、/status。Worker 样例监控地址为 127.0.0.1:18082，仅提供监控和退出控制。存活不依赖数据库。就绪要求服务器非只读、版本恰为 1–21、时钟校验通过且未退出。Broker 不可达而扫描正常时 /status 显示 degraded，仍可就绪。数据库探活 /healthCheck 保留旧含义，仅用于 API。监控路径不经 Nginx 对外代理。

退出时先摘除入口流量，独立 Nginx 可在上述前缀目录执行 `nginx.exe -p "$($PWD.Path)/" -c nginx.conf -s quit`。API 和 Worker 分别用 Ctrl+C 停止。Windows 后台进程可预先从环境注入至少 24 字节的随机 SLG_CONTROL_TOKEN，再从回环地址发起以下请求，控制令牌与玩家令牌分别配置。

```powershell
$controlHeaders = @{Authorization = "Bearer $env:SLG_CONTROL_TOKEN"}
Invoke-RestMethod -Method Post -Uri http://127.0.0.1:18081/internal/drain -Headers $controlHeaders
# Worker 对应 http://127.0.0.1:18082/internal/drain
```

API 停止接收新请求，等待原请求完成。Worker 先停止接收消息及领取新任务，保留订阅并等待在途事务与确认。样例 shutdown_timeout 为 10 秒，超时取消剩余工作，监控关闭另预留 1 秒。进程管理器应额外预留清理时间再强杀。Broker 建连阶段可能等待客户端已有的 3 秒连接或 6 秒操作期限。原请求未得到明确结果时，用原编号重试。未确认消息由 Broker 重投，投递租约及 MySQL 扫描继续补偿。需要回退时保留日志及新包，换回与现有库版本兼容的旧包和对应配置。MySQL DDL 失败可能部分生效，先核对实际表结构，禁止假定已自动回滚。
