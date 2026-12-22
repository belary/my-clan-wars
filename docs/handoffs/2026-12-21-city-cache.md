# 2026-12-21 交接 · 城市缓存验收完成，建议下一步评审金币立即完工

2026-12-22 续作已完成金币 D1～D6，最新状态见[金币后端接手文档](2026-12-22-gold-d.md)。下文保留 12 月 21 日的交接记录。

**12 月 22 日建议从[整体开发计划的金币进度](../DEVELOPMENT_PLAN.md#gold)开始。** 方案 C 第 10 步压测移到上线前。明天先评审金币 D1，不启动压测、不启用 Redis、不修改数据库。

## 接手先核对

办公室仓库是 `D:\projects\github\my-clan-wars\backend`。当前 `main`，HEAD 为 `64f48b1d8348a0df8ab7ad4bb336b8bd15ea5394`，origin 为 `https://github.com/belary/my-clan-wars.git`。先读 AGENTS.md，按其中要求看 MVP 交接、开发计划和 README。

```powershell
Set-Location 'D:\projects\github\my-clan-wars\backend'
Get-Content -Encoding UTF8 AGENTS.md
git remote -v
git status -sb
git rev-parse HEAD
git diff --stat
git ls-files --others --exclude-standard
```

本地提交 `64f48b1` 已包含方案 C 第二阶段代码。整体计划、接手文档等还有本地修改，换机前先核对文档是否齐全。保留已有修改和两地存档，不自动拉取、切分支、清理、部署、提交或推送。

## 已验收的边界

- [方案 C 第九节](../plans/2026-12-21-redis-city-consistency-c.md#checks)是缓存实施的唯一清单。1～9 已勾选。四资源当前状态集中于 `city_mist_stock`，城市详情返回 `active_order` 和 `read_rev`，订单历史单独分页。
- 默认 DB_ONLY，完整城市详情 3 条 SELECT。隔离快读有效命中为 0，写后首次成功重建为 4。后台采样另计。两 API、两 Worker 同机验证了写后读、回滚、重复处理、进程退出和换代。尚无实际吞吐提升结论。
- 最终 Go 回归 219 通过、0 失败、46 跳过，含缓存专项 22 项全通过。Node 3 项通过。未覆盖真实 Pulsar、原扫描协调 Redis、部分 D6 和 HTTPS 环境。证据在本机 `.local/phasec2-20261221/final2.jsonl`。
- 新程序要求 v11。3308 的 `my_clan_wars` 仍为 v8，`my_clan_wars_c_preview` 是 v10 静态样例。不要运行会自动迁移原库的 `play-mist.ps1 -Local3308`。保留 6379 和已有服务。独立 23473 及临时 Redis 已停，无需重启。

## 明天先产出什么

[金币与立即完工专项计划](../plans/2026-12-13-gold-instant-completion.md)已完成 A～C 共 12 项。余额查询和内部提前结算已实现，玩家尚不能付款立即完工。建议先评审金币 D1 的报价和付款契约，分别说明正常付款、等锁时自然到期和付款回包丢失时，订单、余额与城市版本怎样变化。

对照[现有路由](../../controllers/url.go)、[提前完工结算](../../services/gold_completion.go)和[缓存提交保护](../../services/city_cache.go)。后续依次推进 D 阶段付款与防重、E 阶段资源田和村庄中心交互、F 阶段联调与回退。[训练与驻军](../DEVELOPMENT_PLAN.md#training)保留为下一项玩法建议，尚未批准实现。

## 上线前再安排容量验证

第 10 步保持未勾选，到时先确认独立环境、时间预算、写入率、读量上限、停止条件及验收阈值。不要续跑 [E1](../E1_BASELINE.md)。保留同版本 DB_ONLY 对照，按[方案 C 第八节](../plans/2026-12-21-redis-city-consistency-c.md#cost)记录成功读、唯一新单与完工、尾延迟、积压、错误、命中率和对账。

若沿用 E1 每轮预热 2 分钟、稳态 10 分钟、重复 3 轮，每种模式每场景每档纯运行 36 分钟。两模式六场景单档需 7 小时 12 分钟，若另给两模式各加两档、每档只跑一个场景，再加 2 小时 24 分钟。准备数据、排空、对账、复测和分析另计，建议预留至少两个工作日。增加中间对照组或继续探上限会延长。此为排期估算，未授权运行。

## 明天可直接复制

> 按 docs/handoffs/2026-12-21-city-cache.md 接手。先按 AGENTS.md 只读核对仓库、分支、HEAD 和本地修改，保留未跟踪文件、存档、预览库及已有服务。读 docs/DEVELOPMENT_PLAN.md 和 docs/plans/2026-12-13-gold-instant-completion.md，从金币 D1 开始评审报价与付款契约，说明正常付款、自然到期和超时重试，列出待决定事项。先讨论，不改代码、不操作数据库或 Redis。压测留到上线前，不续跑 E1、不部署、不清理、不提交、不推送。
