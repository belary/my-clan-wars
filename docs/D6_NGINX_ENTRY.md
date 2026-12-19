# D6 Nginx 双上游、无粘性与健康摘流

2026-12-19 · [D6 计划](plans/2026-12-19-d6.md) · [本轮任务](plans/2026-12-19-d6-entry.md) · [Hyper-V 部署](D6_HYPERV_SETUP.md) · [验证记录](VALIDATION.md)

## 1. 当前范围

在现有独立测试环境增加回环 HTTPS 入口，使用同一玩家身份访问 Windows API A 和 Ubuntu API B。沿用本轮随机 MySQL 测试库、32 城、原始订单和消息订阅。入口验证使用读请求和原号重放，不创建额外收费订单。

Nginx 使用开源 Windows 版本和一个 worker，均等轮询两端。未设置 ip_hash、sticky、业务共享缓存或代理自动重试。proxy_next_upstream off，客户端对不确定结果保留原请求号重试。API 自身继续执行准入和事务校验。

本轮功能验证不代表容量结论。Windows Nginx 的性能与 worker 限制见 [官方说明](https://nginx.org/en/docs/windows.html)，轮询和配置重载分别参考 [upstream](https://nginx.org/en/docs/http/ngx_http_upstream_module.html)、[reload](https://nginx.org/en/docs/control.html)。

## 2. 本轮地址与组件

| 组件 | 本轮配置 |
|---|---|
| TLS 入口 | https://localhost:18443，仅绑定 127.0.0.1 |
| 上游 A | 127.0.0.1:18081 |
| 上游 B | 172.20.178.134:18081 |
| Nginx 配置版本确认 | 127.0.0.1:18444/generation，仅内部 HTTP |
| 控制器状态与管理 | 127.0.0.1:18445，管理 POST 需本轮控制密钥 |
| 配置与证书目录 | backend/.local/d6-vm/entry |
| 控制器配置 | backend/.local/d6-vm/entry.json |
| 运行程序 | backend/.local/d6-vm/entry-controller.exe |
| Nginx 程序 | 使用现有本地 phpts-nginx.exe，具体路径在 entry.json |

本轮恢复宿主依赖时发现旧 Broker 内存元数据无法匹配磁盘 Cookie。确认随机测试库无未完成事件后保留旧目录，使用新的独立存储恢复 Broker，Worker 自动重连。两个消费者与健康状态已复查，历史消息持久化恢复不列为通过。详见验证记录。

原 deploy/nginx.conf 保持单节点发布样例。本轮控制器生成独立配置，不覆盖其他 Nginx 或原应用配置。宿主重启后先核对 Default Switch 地址和已有依赖，再恢复入口。

## 3. 健康状态与摘流

控制器每秒并行探测 A/B，每个节点本轮探测总期限 800 ms。先读取 /readyz，要求 HTTP 200 且 ready=true，再使用本轮有效身份直接读取同一座城市，要求 HTTP 200 和业务 code=200。身份过期、数据库不可用、D5 拒绝准入或探测超时都会导致失败。

| 状态变化 | 行为 |
|---|---|
| 启动或控制器重启 | 不信任旧健康状态，先使入口无上游，重新积累合格探测 |
| 连续 3 次成功 | 自动加入，人工禁入时保持移除 |
| 连续 1 次失败 | 继续原路由，保留探测结果 |
| 连续 2 次失败 | 移除节点并应用新配置 |
| 人工禁入 | 立即持久化禁入标记并请求摘除，优先于健康恢复 |
| 手工解除禁入 | 仅当当前连续成功条件已满足才加入 |
| 无节点可用 | /api/v1/ 显式返回 503 |
| 应用配置失败 | 保存错误并重试，不报告新配置已确认 |

控制器用监听端口实现单实例互斥。人工状态写入 manual.json，由控制器串行处理和原子替换，重启后仍保留。POST 管理操作使用 control.key 的本轮随机 Bearer 密钥，错误或缺失密钥返回 404。CLI 读取本地密钥，不通过命令行传递。

状态中的 applied 为上次确认节点集合，confirmed 表示是否仍有待确认的配置应用错误；last_error 提供失败原因。故障发生后达到两次失败前存在检测窗口，可能返回 502 或 503，应与摘流生效后窗口分开统计。

## 4. 配置热加载与生效确认

每次路由变更生成新的 r 加 UTC 纳秒版本。先写 candidate.conf 并执行 nginx -t，成功后原子替换 nginx.conf，再发送 reload。候选检查失败不会改写活动文件。

控制器以新连接轮询内部 /generation，最长等待 4 秒。只有观察到目标版本才记录 apply_confirmed。命令返回成功本身不作为生效证明。运行中配置应用失败时，使用独立期限恢复旧文件、请求 reload 并确认旧版本；失败原因留在状态与事件日志中。

Nginx 关闭客户端空闲 keepalive，减少旧 worker 继续接收新请求的窗口，worker_shutdown_timeout 为 30 秒，供已接受的请求排空。仍须区分重载前的在途请求与重载后的新请求。功能测试用新尝试编号和实际 upstream 日志确认摘流。

如果控制器停止，Nginx 保留最后有效配置，主动探测随之停止。它没有独立守护进程，宿主启动后的自动恢复与控制器长期失联告警尚未实现。API 自身仍执行准入，但不能依此宣称入口具有持续自动故障切换。

## 5. 操作步骤

从 backend 目录执行。既有环境已完成初始化，不重复运行 Setup。首次为新环境准备时，使用可信 Nginx 路径，本轮 VM 的 database.json 和 fixture 必须已就位。

~~~powershell
.\scripts\d6-entry.ps1 -Action Setup -Nginx 'D:\tool\phpts2\apps\nginx\phpts-nginx.exe'
.\scripts\d6-entry.ps1 -Action Start
.\scripts\d6-entry.ps1 -Action Status
~~~

[操作脚本](../scripts/d6-entry.ps1)在 .local 内构建控制器并生成配置。Setup 拒绝覆盖已有配置。TLS 使用本轮自签证书，包含 localhost 和 127.0.0.1，有效期 7 天。没有安装系统根证书，测试客户端只信任本轮 entry.crt，不使用跳过证书校验。

预期 Status 中 applied=AB、confirmed=true，A/B 的 Ready 均为 true、Disabled 均为 false。初始三次成功前返回 503 属于预热阶段。

维护 A 时先摘流，检查 applied 不含 A 且 confirmed=true，再排空 API。Worker 是否停止按相应演练方案决定。

~~~powershell
.\scripts\d6-entry.ps1 -Action Disable -Node A
.\scripts\d6-entry.ps1 -Action Status
.\scripts\d6-entry.ps1 -Action Enable -Node A
~~~

B 操作相同。Disable 命令失败时不能假定已摘流，必须读取状态和日志排障。manual.json、control.key 不应手工并发编辑或打印到报告。身份名单仅有效 48 小时，到期应同步换发 A/B 与测试夹具，不能通过移除健康检查绕过。

停止和恢复控制器不会停止应用。

~~~powershell
.\scripts\d6-entry.ps1 -Action StopController
.\scripts\d6-entry.ps1 -Action Start
~~~

关停入口时先停止控制器，再让 Nginx 优雅退出。

~~~powershell
.\scripts\d6-entry.ps1 -Action StopController
.\scripts\d6-entry.ps1 -Action StopNginx
~~~

再次启动前确认旧 Nginx 已退出，并核对前缀内 pid 文件是否陈旧。当前工具对陈旧 pid 不自动删除或强杀进程，需核对归属后处理。

## 6. 日志、证据与隐私

| 文件 | 内容 |
|---|---|
| entry/logs/access.jsonl | 请求时间、受限尝试编号、实际 upstream、状态、耗时和配置版本 |
| entry/logs/controller.jsonl | 启停、探测状态变化、人工操作、配置应用开始、确认和失败 |
| entry/logs/error.log | 受限本机 Nginx 排障日志，不应直接对外共享 |
| entry/live-results.json | 成功实测轮次、分布、延迟和故障窗口统计 |
| entry/live-test-final.log | 最后一次实测测试输出，失败另查退出码与轮次 |
| entry/controller.pid | 本轮控制器进程记录，操作前仍需核对路径 |

访问日志不记录请求正文、令牌、完整 URL 或查询串。尝试编号只接受 1–64 位字母、数字、下划线或连字符，否则记为空。不要把敏感内容放在尝试编号中。Nginx 原生排障日志可能包含请求上下文，只保留在受限本机目录；对外汇总使用脱敏访问日志与测试报告。

TLS 私钥、控制密钥、测试凭据、运行配置及原始文件全部留在 .local，不纳入 Git。

## 7. 复验方法与限制

复验会短暂停止和恢复 A/B 的 API，并重启控制器。Worker 保持运行，使用本轮原有请求重放。只在隔离演练环境执行。

~~~powershell
$env:SLG_D6_ENTRY_CONFIG=(Resolve-Path .local/d6-vm/entry.json).Path
go test ./internal/entry -run '^TestD6EntryLive$' -count=1 -v
Remove-Item Env:SLG_D6_ENTRY_CONFIG
~~~

测试覆盖双上游分布、TLS 验证、内部路径隔离、原号重放、人工禁入、全摘流 503、管理鉴权、单控制器约束、控制器重启、真实错误候选拒绝、双方向 API 停止及恢复。摘流后各观察 10 秒，按日志确认无新误路由，故障检测窗口的失败单列。D6.2 已新增 22 笔订单，之后按 [批量清单](D6_MIXED_LOAD.md)审计，旧单笔全世界计数前提不再成立。

入口专项与 D6.2 分开统计。后续已完成 [60 秒预热、180 秒混合负载与跨节点幂等](D6_MIXED_LOAD.md)。之后 [D6.3](D6_FAULTS.md) 已验证 API/Worker 双向联合退出、精确消息窗口与整台来宾断电。滚动替换与独立物理主机故障仍未验收。最终数字和失败修正见 [验证记录](VALIDATION.md)。
