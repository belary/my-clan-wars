# W01 · 世界通知和百科 v1 契约

基线 bc8b2c8。以 [设计](2026-12-27-world-features.md) 为业务约束。[测试数据](../../web/play/world-features/contract.test.json) 的 members 每行依次为世界、内部位置、名字、阵营、UTC 时间。两个 troop 分属不同响应，禁止合并返回。测试数据不加入静态白名单。

## 共同约定

独立布尔开关 world_notices_enabled、encyclopedia_enabled 默认 false。关闭时不注册该 GET，页面不加载该模块、不请求、不计时。通知另需跨实例一致的独立 32 字节随机密钥，缺失时禁止启用。W07 已按此契约接入配置和路由，见[试玩步骤](../handoffs/2026-12-27-world-features.md#w07-play)。

路径中的 world、city 均为正十进制 int64。复用 controllers/auth.go 的 requirePlayer、playerID 和 private, no-store，两种模式均严格检查查询。按 responses.Result 返回 code=200、msg=ok、data。失败沿用 FailCode，无 data。

| HTTP | error_code | 处理 |
|---|---|---|
| 400 | invalid_request | 非法路径、未知键、重复、空值、编码或长度错误 |
| 400 | notice_cursor_reset | 合法编码但无法验证、绑定错误或过期。最多一次静默重载 |
| 401 / 403 | unauthorized / forbidden | 未登录或无权，取消请求并清空会话 |
| 409 | world_unavailable | 世界或规则不可用，暂停 |
| 503 | identity_unavailable / database_unavailable | retryable=true，保留位置，退避重试 |

## GET /api/v1/worlds/:world/brief

同一只读快照检查 game_world、已发布 cfg_ruleset、player、world_player、city.capital_owner_id。仅取本人位置之后的有效账号、成员和首都。当前 join 持世界锁分配 id。按世界内 id 排序，禁止按时间去重。joined_at 为 UTC DATETIME(3)，转 UTC+8 输出 joined_date，旧记录缺失为 null。空名隐藏，合法名称纯文本。世界起点与试玩倍率不参与换日。

data.notices 包含 mode、items、next_cursor、has_more。每项恰为 kind=lord_joined、lord_name、joined_date、notice_key。展示键为按用途隔离的 HMAC-SHA256，绑定世界、接收成员、事件。游标用独立用途 AES-GCM 封装版本、世界、接收成员、位置、上界和失效秒，寿命 24 小时。仅允许单个 after=self 或最多 512 字符的无填充 Base64URL。禁止记录查询串。

无参 history 倒序最多 20 条，空页也返回当前位置，has_more=false。after=self 从本人位置开始，其他 after 从解封位置开始，均为 delta，升序查 21 返 20。未完页锁定快照上界，末页推进至上界并释放。无法确认首次建城时静默读历史。

## GET /api/v1/worlds/:world/cities/:city/encyclopedia

无查询。复用 services/game_service.go 的 cityRelations 和 cityOwnerFilter，核对本城发布版本，按本阵营过滤。data.catalog_version 是格式、规则发布身份与阵营的稳定版本串。无资料返回空数组，缺项省略，零值保留。训练和行军接单开关不影响展示。

| 来源 | 输出与单位 |
|---|---|
| mist_map.go MistGuide.catalog | 仅复制 code 键、requirements 与 levels 的 level、cost、population、value、seconds_by_main。人口为累计，本级减前级得增量。主楼 1～20 对应下标 0～19。田产按单位/小时、仓容按单位、磨坊按百分比 |
| mist_training_preview.go TrainingOption | code、name、requirements、unit_cost、unit_upkeep_per_hour。费用依 models.Goods 的 wood/clay/iron/crop，维护为每小时。金额均为十进制微单位字符串 |
| cfg_building 与 cfg_building_level.effects | buildings[] 为 code、name、levels[]，每级 level 和可选 train_permille、wall_defense_permille、wall_flat_defense、hide_per_resource_micro。前两者千分比，固定防御为整数，藏量为每资源微单位字符串 |
| cfg_troop | troops[] 为 code、name、attack、defense、speed_milli（speed_tiles_per_hour × 1000）、carry_per_troop（carry_capacity 微单位字符串）、base_train_seconds（train_seconds 标准秒） |

1 单位 = 1000000 微单位。基础工期只折算一次。旧存档不补造兵种或特殊效果。guide 暂无发布版本，限同登录期不可变规则，按 code 和 level 匹配，版本变化、未知条目或身份变化清除补充资料。不得复制 home、cells、原始 effects 或身份凭据。
