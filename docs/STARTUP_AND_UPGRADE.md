# 雾海诸邦 · 启动与升级手册

适用于 Windows 本地开发和试玩，当前数据库迁移版本为 **4**。在 PowerShell 中进入仓库根目录（含 `go.mod` 和 `main.go`），以下命令均从这里运行。

| 现在要做什么 | 从哪里开始 |
|---|---|
| 继续玩本机 3308 的存档，代码版本未变 | [快捷启动](#快捷启动)，使用 `-Local3308` |
| 第一次试玩，希望与已有数据库隔离 | [快捷启动](#快捷启动)，使用便携 MySQL |
| 拉取了新代码，已有存档需要保留 | [升级已有数据库](#升级已有数据库)，先停服备份 |
| 需要自己指定玩家、分开启动 API 和 Worker | [手动启动](#手动启动) |
| 需要验证多 Worker 延迟投递 | [启用 Pulsar](#启用-pulsar) |
| 启动失败、看不到原村庄或订单未完工 | [故障排查](#故障排查) |

## 快捷启动

**[试玩脚本](../scripts/play-mist.ps1)每次都会编译、迁移数据库、初始化或复用世界及玩家，然后启动合并服务。** 若使用新版本打开旧存档，先走[升级流程](#升级已有数据库)。仅想检查服务是否在运行时，直接访问 [健康检查](http://127.0.0.1:8081/healthCheck)。

准备 Go 1.25 或兼容工具链、PowerShell 和本地 MySQL 8.4。首次构建需要下载缺少的 Go 依赖。默认 HTTP 端口为 8081。

```powershell
Set-Location D:\projects\my-clan-wars\backend
go version
Get-NetTCPConnection -State Listen -LocalPort 8081,3308,13316 -ErrorAction SilentlyContinue |
    Select-Object LocalAddress,LocalPort,OwningProcess
```

**以下两种方式选一种。** 两个数据库各自保存世界、玩家、订单与进度，切换端口不会同步存档。

**使用本机开发库**　先确认 MySQL 已监听 `127.0.0.1:3308` 且已创建 `my_clan_wars`。按提示输入本机 root 密码。

```powershell
.\scripts\play-mist.ps1 -Local3308
```

**使用独立试玩库**　脚本首次运行会准备便携 MySQL，监听 `127.0.0.1:13316`，自动创建或复用 `slg_mist_play`。首次下载需要联网。该实例限本机使用。

```powershell
.\scripts\play-mist.ps1
```

1. 保留运行窗口。打开终端打印的完整 `/play/?world=…&faction=…` 地址，输入同一窗口显示的开发令牌。链接打印后若服务尚未就绪，等到出现 `development server started` 再刷新。
2. 首次进入时确认村名。后续使用同一库、`mist-play` 世界和 `mist-player` 账号会回到原首都。刷新页面需重新输入令牌，脚本每次重启都会生成新令牌。
3. 退出时在运行窗口按 **Ctrl+C** 并等待进程结束。关闭浏览器不会停服。下次使用相同命令即可继续。若要关闭便携数据库，先确认没有其他试玩或测试进程在使用它。

```powershell
.\scripts\local-mysql.ps1 -Action Status
.\scripts\local-mysql.ps1 -Action Stop
```

上述停止命令只针对项目的便携实例，保留其数据。直接打开 `island.html` 进入的是离线画稿。在线试玩入口与资源说明见[四资源试玩](MIST_ECONOMY.md)。

## 手动启动

适合只启动服务、复用已有玩家或分别管理 API 与 Worker。默认配置来自 [env/local/config.yaml](../env/local/config.yaml)，可用 `-config` 指定另一个 YAML 文件。保留仓库中的 `migrations/`、`docs/design/` 和 `.local/field-draft/`，仅复制可执行文件会缺少迁移、首次发布配置或页面素材。

### 设置当前终端的数据库

在每个要启动进程的终端中设置同一个 `SLG_DSN`。下面的示例使用 3308，通过提示输入密码，不把密码写入命令历史。不要打印连接串或将令牌放入 URL。

```powershell
$password = Read-Host '本机 MySQL root 密码' -AsSecureString
try {
    $env:SLG_DSN = 'root:' + [System.Net.NetworkCredential]::new('', $password).Password + '@tcp(127.0.0.1:3308)/my_clan_wars'
} finally {
    $password.Dispose()
}
```

如果要连接已创建的独立试玩库，改用以下命令。

```powershell
.\scripts\local-mysql.ps1 -Action Start
$env:SLG_DSN = 'root@tcp(127.0.0.1:13316)/slg_mist_play'
```

### 首次准备空库

手动模式要求目标数据库已经存在。仅在首次创建四资源世界时执行以下整段。已知玩家编号且库已升级时直接跳到启动服务。

```powershell
go run . -action migrate
if ($LASTEXITCODE -ne 0) { throw '迁移失败，请先检查数据库' }
$result = go run . -action init-mist -world mist-play -player mist-player
if ($LASTEXITCODE -ne 0) { throw '初始化失败，请检查规则配置与数据库' }
$ids = $result | ConvertFrom-Json
$ids
"http://127.0.0.1:8081/play/?world=$($ids.world_id)&faction=$($ids.faction_id)"
```

保存返回的 `world_id`、`player_id`、`faction_id`。启动服务使用 **player_id**，首次进入页面使用世界与阵营编号，建城后也可通过 `/play/?world=世界编号&city=城市编号` 返回。初始化只准备世界和开发账号，建城发生在加入世界时。

| 操作 | 影响 |
|---|---|
| `migrate` 或 `migrate-mist` | 两者使用同一条迁移链，校验已有版本并补齐缺失版本，不创建游戏世界 |
| `init-mist -world mist-play -player mist-player` | 创建或复用四资源世界。首次发布 `mist-economy-v1` 时校验两份 CSV 并写入 MySQL，已有规则集沿用库中配置 |
| `init` | 准备旧版五资源 `dev-economy-v1`，保留原玩法。调用方式见 [README](../README.md#旧版五资源-api-的开发库用法) |

### 找回已有村庄的编号

如果原来一直用快捷脚本，手动启动时可以在对应的 MySQL 库中只读查询已加入的村庄。以下使用脚本默认的世界名和开发账号，自定义世界请替换这两个值。

```sql
SELECT w.id AS world_id, p.id AS player_id, wp.faction_id, c.id AS city_id
FROM player p
JOIN world_player wp ON wp.player_id = p.id
JOIN game_world w ON w.id = wp.world_id AND w.ruleset_id = wp.ruleset_id
JOIN cfg_ruleset r ON r.id = w.ruleset_id
JOIN city c ON c.world_player_id = wp.id AND c.world_id = w.id
WHERE r.code = 'mist-economy-v1' AND w.name = 'mist-play' AND p.external_uid = 'mist-player';
```

尚未建城时没有这条记录。先确认连接了正确的库，再使用初始化返回的世界和阵营编号加入。

### 启动服务

在提供 HTTP 的终端准备令牌和玩家编号。令牌至少 24 个字符，开发服务只监听回环地址，每个进程绑定一名开发玩家。

```powershell
$playerId = [long](Read-Host '输入上一步的 player_id')
$env:SLG_DEV_TOKEN = [guid]::NewGuid().ToString('N')
Write-Host "本次开发令牌（仅供本机使用） $env:SLG_DEV_TOKEN"
```

**合并运行**　默认 `worker: true`，日常开发只需一个进程。

```powershell
go run . -action serve -player-id $playerId
```

**分开运行**　改用两个终端。终端 A 使用上面准备好的玩家和令牌，终端 B 只需配置相同的数据库。需要 Pulsar 时先在终端 B 设置下一节的环境变量。

```powershell
# 终端 A
go run . -action api -player-id $playerId
```

```powershell
# 终端 B
go run . -action worker
```

`api` 不启动后台扫描。`worker` 不监听 HTTP，也不需要玩家令牌。可在更多终端运行同一版本的 Worker。使用独立 Worker 时，避免同时启动默认的 `serve`，否则会多出一个扫描者。每个进程的 MySQL 连接池上限为 12。

## 启用 Pulsar

不设置 `SLG_PULSAR_URL` 时，Worker 直接分页扫描 MySQL，Redis 也无需启动。若已有支持延迟投递的本地 Pulsar，在**每个运行 Worker 的终端**先设置以下变量，再启动 `worker` 或 `serve`。启动脚本不会安装或启动 Broker。

```powershell
$env:SLG_PULSAR_URL = 'pulsar://127.0.0.1:6650'
$env:SLG_PULSAR_TOPIC = 'persistent://public/default/mist-city-event-v1'
$env:SLG_PULSAR_SUBSCRIPTION = 'mist-city-worker-v1'
```

同一数据库的实例共用 Topic 和订阅。不同数据库要使用不同 Topic，并隔离订阅和凭据。若此前已启用 Pulsar，沿用原配置。需要认证时通过环境注入 `SLG_PULSAR_TOKEN`。日志出现 `city delivery connected` 表示订阅与生产者已建立。

| 模式 | 四资源城市补偿 | 旧世界队列 |
|---|---|---|
| 纯 MySQL | 启动时扫描，随后每秒一页 | 启动时扫描，随后每秒一页 |
| Pulsar | 延迟消息触发，启动时和每 30 秒另扫一页 | 启动时扫描，随后每秒一页 |

每页默认最多 64 个队列。积压多页时，30 秒不能视为全部补算完毕的期限。并发预算及调节方法见 [Worker 参数](CITY_DELIVERY.md#worker-参数与隔离)。

若要主动切回纯 MySQL，先停 Worker，在各启动终端清除以下变量并重启。已有订单保留在 MySQL。

```powershell
Remove-Item Env:SLG_PULSAR_URL,Env:SLG_PULSAR_TOPIC,Env:SLG_PULSAR_SUBSCRIPTION,Env:SLG_PULSAR_TOKEN -ErrorAction SilentlyContinue
```

## 升级已有数据库

**升级顺序为停写、备份、迁移、核对、恢复服务。** 当前版本的 API、Worker 和合并服务都要求迁移版本至少为 4。已有库即使显示版本 4，也应使用目标代码的迁移命令核对历史文件校验值。不要用初始化命令替代升级。

### 1. 停写并记录原状态

- 暂停新建造，记录当前代码提交、数据库地址与库名、世界及玩家编号、在建订单编号和原定完工时间。保留旧程序、配置和对应迁移文件。
- 先停止独立 API，再停止全部 Worker。合并模式停止所有 `serve` 实例。等待进程退出，保持 MySQL 运行。不要让新旧写入程序混跑。
- 在目标 MySQL 会话执行下面的只读检查。先确认库名，只有存在版本表时才执行第二段。

```sql
SELECT DATABASE() AS db_name, @@port AS mysql_port, VERSION() AS mysql_version;
SHOW TABLES LIKE 'schema_migration';
```

```sql
SELECT version, sha256, applied_at FROM schema_migration ORDER BY version;
SELECT status, COUNT(*) AS orders FROM game_order GROUP BY status;
SELECT status, COUNT(*) AS events FROM world_event GROUP BY status;
```

若库中已有业务表但缺少迁移记录，或记录版本高于当前代码支持的版本，先查明数据库来源。不要给未知结构手工补版本号。

### 2. 备份并确认可恢复

以下命令备份 **3308 的 my_clan_wars**。示例使用项目便携工具目录中的 MySQL 8.4 客户端。若本机没有该目录，将 `$dump` 改为已安装的 `mysqldump.exe` 完整路径。备份 13316 时将端口和库名同时换为实际值，便携实例默认无需 `--password`。

```powershell
$dump = '.\.local\mysql\mysql-8.4.7-winx64\bin\mysqldump.exe'
if (-not (Test-Path -LiteralPath $dump)) { throw '请指定 mysqldump.exe 的实际路径' }
$backupDir = New-Item -ItemType Directory -Force -Path .\.local\backups
$backup = Join-Path $backupDir.FullName ("my_clan_wars-{0}.sql" -f (Get-Date -Format 'yyyyMMdd-HHmmss-fff'))
& $dump --no-defaults --protocol=TCP --host=127.0.0.1 --port=3308 --user=root --password --single-transaction --no-tablespaces --set-gtid-purged=OFF "--result-file=$backup" my_clan_wars
if ($LASTEXITCODE -ne 0 -or (Get-Item -LiteralPath $backup).Length -eq 0) { throw '备份失败，停止升级' }
Get-FileHash -LiteralPath $backup -Algorithm SHA256
```

将备份和校验值另存到安全位置。用 MySQL 客户端将备份导入**独立空库**，对比版本记录、世界、城市、订单及事件数量，确认原存档能恢复。文件非空和哈希值只能帮助核对文件完整性。

### 3. 用目标代码执行迁移

切换到要运行的代码版本。在仓库根目录按[数据库设置](#设置当前终端的数据库)指向刚备份的库。选择一个终端执行一次，所有实例使用同一套代码。

```powershell
git rev-parse --short HEAD
go run . -action migrate
if ($LASTEXITCODE -ne 0) { throw '迁移未成功，保持停服并核查错误' }
```

[迁移程序](../settings/db.go)逐版获取数据库迁移锁，对已执行文件比对 SHA-256，校验一致时跳过，缺少的版本顺序执行。**MySQL DDL 可能只执行了部分语句。** 出错时先保留报错中的版本与语句序号，按下方故障表处理。

| 版本 | 对已有数据的影响 |
|---|---|
| [1](../migrations/000001_init.up.sql) | 建立初始表结构。首次迁移要求业务库为空 |
| [2](../migrations/000002_mist_economy.up.sql) | 增加四资源库存、建筑实例等结构，保留旧版五资源建筑 |
| [3](../migrations/000003_service_relations.up.sql) | 移除数据库外键，由服务层检查业务关系，保留索引、唯一键和检查约束 |
| [4](../migrations/000004_city_delivery.up.sql) | 为四资源建筑事件回填订单所属城市，待处理事件进入可投递状态。旧规则事件仍走编号为 0 的世界队列 |

### 4. 核对迁移结果并恢复服务

仍保持停服。重新执行第 1 步查询，确认版本记录连续为 1 至 4，订单和事件各状态数量与升级前相符。再执行以下只读检查。两项异常计数都应为 0。

```sql
SELECT COUNT(*) AS invalid_mist_build_events
FROM world_event e
JOIN game_world w ON w.id = e.world_id
JOIN cfg_ruleset r ON r.id = w.ruleset_id
LEFT JOIN game_order o ON o.id = e.subject_id AND o.world_id = e.world_id
WHERE r.code = 'mist-economy-v1' AND e.event_type = 1 AND e.subject_type = 1
  AND (o.id IS NULL OR e.city_id = 0 OR e.city_id <> o.city_id OR e.due_at <> o.finish_at);

SELECT COUNT(*) AS misplaced_legacy_events
FROM world_event e
JOIN game_world w ON w.id = e.world_id
JOIN cfg_ruleset r ON r.id = w.ruleset_id
WHERE r.code = 'dev-economy-v1' AND e.city_id <> 0;
```

分开运行时先启动一台新 Worker，确认积压开始消化，再启动 API 和其余 Worker。合并模式直接用原玩家编号启动 `serve`。已有世界无需再次执行 `init` 或 `init-mist`。

## 启动后验收

另开 PowerShell 窗口，使用实际 HTTP 地址。

```powershell
Invoke-RestMethod -Uri 'http://127.0.0.1:8081/healthCheck'
```

- [ ] HTTP 返回 200，`data` 为 `ok`。这个接口只检查 API 能否连通 MySQL，不能证明 Worker 或 Pulsar 正常。
- [ ] 从原世界及村庄链接进入，核对玩家、资源、建筑和在建订单。没有新建村庄或重复发放开局资源。
- [ ] 核对一笔已有到期订单。若没有待办订单，可在独立试玩库升一次 2 号农场。关闭页面，等到原定完工时间后再打开，确认扣费一次、升级一次，产率已更新。
- [ ] `game_order.completed_at` 等于 `finish_at`，事件的 `processed_at` 可以晚于 `due_at`。停机期间到期的订单仍按原定秒切换产率。
- [ ] 若启用 Pulsar，检查 Worker 连接日志和事件投递状态。单凭订单完成无法区分延迟消息与扫描补偿，验证路径见[集成测试记录](VALIDATION.md)。

## 故障排查

| 现象 | 处理方式 |
|---|---|
| 8081 被占用 | 查看端口所属 PID，确认是否已有试玩服务。复用原窗口或正常停止旧服务，不要直接结束未知进程 |
| 数据库连接失败或找不到原村庄 | 确认端口、库名和玩家编号。快捷脚本按参数选库，并自行生成令牌，不沿用终端已有的 DSN 和令牌 |
| HTTP 401 或页面要求重新登录 | 输入当前服务的开发令牌。手动启动时核对 `-player-id`，切勿用世界或城市编号代替 |
| `city delivery requires migration 4` | 核对目标库与 `schema_migration` 是否可读，再按升级流程执行迁移 |
| `migration lock unavailable` | 排查并行迁移进程，等待其结束，重新核对版本记录 |
| `checksum mismatch` | 核对原提交下迁移文件及换行符。恢复与数据库记录对应的文件，保留历史校验值 |
| `unversioned/nonempty`、重复列、重复索引或部分 DDL 失败 | 保持停服，比较版本记录、实际表结构、索引与失败语句。先在备份副本确认修复路径，避免直接重跑或删除原表 |
| 到期后仍在施工 | 检查是否只启动了 API、是否关闭了合并模式的 Worker、是否有积压。检查 `retry_after` 和 `last_error`，终止失败按[受控恢复](CITY_DELIVERY.md#终止失败的受控恢复)处理，禁止删除队头 |
| 令牌有效但页面素材缺失 | 从仓库根目录启动，确认 `.local/field-draft/` 内页面、脚本与 PNG 完整 |

**需要回退时**，停止新版本全部写入，保留故障现场。仓库只提供向上迁移。若结构已经变化，将升级前备份恢复到独立库，使用与备份匹配的旧代码和独立的消息环境核验。若升级后已有新订单，先逐笔核对新增写入再决定切换，直接覆盖会丢失这些订单。
