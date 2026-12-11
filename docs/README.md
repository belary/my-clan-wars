# 《雾海诸邦》规范与研发入口

更新：2026-12-11。当前为 SDD 基线与详细设计草案阶段，保留已有可运行经营测试切片，不在本轮新增游戏业务。

## 输入与事实来源

| 资料 | 作用与边界 |
| --- | --- |
| [Gameplay Spec V0.1-R2](SLG_GAMEPLAY_SPEC_v0.1.md) | 玩法主文档；Draft、MVP 建议、已确认、TBD 分别按原文理解 |
| [Handoff V0.2](SLG_MVP_HANDOFF.md) | 用户提供的交接快照；附录 A/B 与独立 SQL/Spec 一致。其“后端未开发、MySQL 未验证”已与当前仓库事实不符 |
| [DDL V0.1](slg_mvp_schema_v0.1.sql) | 22 张业务表的精确设计；与 `migrations/000001_init.up.sql` 逐字节相同 |
| [像素地图 HTML 原型](雾海诸邦_像素地图原型.html) | 离线 PixiJS 演示；不承担真实时间、经济、归属或订单裁决 |
| [当前进度](planning/PROGRESS.md) | 本机实际实现、环境和本轮测试证据；历史验证见 [VALIDATION.md](VALIDATION.md) |

最新用户明确要求优先于旧版假设；代码行为说明“现在做了什么”，不能反向把测试值变成玩法规则。输入文件本轮原样纳入 Git；不改写其内嵌快照和摘要。后续玩法修改以独立 Spec 为主文档，同步版本、决策及交接快照，避免两份正文分叉。

## 已确认基线

1. 项目采用《雾海诸邦》名称，原创西方魔幻像素风网页 SLG。
2. 正式世界时间与现实时间 1:1，离线继续推进。
3. 自然春夏秋冬每年循环，与竞争赛季分别建模。
4. 每年 4 月获得经济收入、10 月获得粮食收入；这里只确认月份。
5. Vue 3 + TypeScript + PixiJS；Go + MySQL；异步持久化事件架构。
6. 尚未确定的玩法与数值标为 TBD；后续逐模块讨论实现。

## SDD 工作流程

```mermaid
flowchart LR
  S[玩法 Spec 与决策] --> D[模块详细设计]
  D --> C[数据库与 API 合同]
  C --> T[任务与验收场景]
  T --> I[逐模块实现]
  I --> V[自动化测试]
  V --> P[更新 Spec 与进度]
  P --> S
```

每个模块记录：引用的 Spec 条款、已确认规则、TBD、状态与事务、数据库差异、API、异常/重试、验收场景和测试结果。任务和提交记录引用模块/任务 ID；不能仅以“代码存在”标记验收完成。

状态：`Draft`（设计建议）→ `Ready`（影响本模块的规则与合同已明确）→ `Implementing` → `Verified`（具备对应测试证据）。`Blocked` 必须写出具体依赖；不把全局所有 TBD 作为每个模块的阻塞条件。

## 设计与执行文档

- [总体架构、目录与责任边界](architecture/OVERVIEW.md)
- [玩法、代码与原型审查](reviews/2026-12-11-spec-review.md)
- [真实时间与四季模块设计草案](design/TIME_AND_SEASONS.md)
- [世界、建城、资源经营模块设计草案](design/WORLD_CITY_ECONOMY.md)
- [数据库差异与迁移规划](database/EVOLUTION.md)
- [现有 API 与拟议合同](api/CONTRACTS.md)
- [已确认决策与待讨论项](planning/DECISIONS.md)
- [分阶段研发计划](DEVELOPMENT_PLAN.md)
- [可追踪任务与验收场景](planning/TASKS.md)
- [实际开发进度及验证](planning/PROGRESS.md)

下一轮建议讨论真实时间与自然日历模块，先收敛世界时区及季节边界，再实现服务端日历读取与前端四季表现。年度收入的月份不会因具体结算规则待定而被取消，其实现仍需独立细化。
