# 雾海诸邦 · 四资源试玩

## 进入白桦堡

在 Windows PowerShell 中进入仓库根目录，确保 Go 可用、8081 端口空闲。已经启动时，直接使用当前服务的地址和令牌。

- 使用本机 MySQL 8.4 的 `127.0.0.1:3308/my_clan_wars`，运行 `.\scripts\play-mist.ps1 -Local3308`。脚本会提示输入 root 密码，密码不写入文件。这个选项要求数据库已经存在。
- 使用独立便携 MySQL，运行 `.\scripts\play-mist.ps1`。脚本在 13316 端口启动仓库的本地实例，数据保存在 `slg_mist_play`。两个库互不共享进度。
- 脚本编译 Go 服务、校验并执行迁移、初始化或复用名为 `mist-play` 的世界和 `mist-player` 开发账号。打开终端打印的网址，输入本次的开发令牌。令牌不放入链接，不保存到浏览器。请勿分享终端截图或令牌。
- 首次进入可更改村名。已有首都会直接返回。刷新后重新输入令牌即可。退出服务按 Ctrl+C。便携 MySQL 可另用 `.\scripts\local-mysql.ps1 -Action Stop` 停止。

服务仅监听本机。直接双击 [island.html](../.local/field-draft/island.html) 仍是可重置的离线画稿，三档演示价格和时间独立于数据库。

## 第一轮试玩

首村固定放在均衡平原。开局各 750，仓容各 1,200，人口 4，木、泥、铁每小时各 12，粮食净产每小时 14。试着依次升 2 号农场、5 号泥坑、1 号伐木场、3 号铁矿场，然后把主楼升到 3 级，在普通空地建市场。无间隔施工用时 2 小时 23 分 10 秒，见[设计稿的逐单对账表](design/ECONOMY_AND_BUILDINGS_v0.1.md#5-第一局验收)。

资源田和村内共用一条施工队列。开工扣费，完工才改变人口、产量与仓容。关闭浏览器不停止进度。服务器停机后再次启动会按事件到期时间分段补算。普通建造需保留至少 1 点每小时余粮，豁免项目也不能让净产为负。末个普通空位优先留给第二座仓库。地图仅显示进入时服务端返回的周边地块，刷新页面可更新邻村。

本轮只开放建造、产出、仓储、人口和地图查看。市场交易、招兵、行军、联盟及四季经营暂未开放。开发令牌绑定单个玩家。数值用于试玩。

## 维护边界

- `migrate` 与 `migrate-mist` 都顺序校验迁移文件。版本 1 保留历史结构。版本 2 增加四资源库存、余数、同类建筑实例和黏土流水编号 6。旧石料仍是编号 2。版本 3 移除 39 个外键，保留索引、唯一约束和 CHECK。版本 4 增加[城市队列和 Pulsar 可靠投递](CITY_DELIVERY.md)。已执行的迁移不改写。MySQL DDL 可能部分生效，出错需核对实际结构和版本记录。
- 所有写入通过 Go 服务。共享世界锁和城市排他锁内校验规则集、玩家、阵营、城市和地块关联，施工校验目标建筑与订单，Worker 完工重新校验。直接写库可产生孤立记录。新增业务写入口要先实现关联检查和跨世界拒绝测试。
- `init` 仍创建 `dev-economy-v1`。仅 `init-mist` 首次发布 `mist-economy-v1` 时读取并校验 [375 条等级配置](design/economy-levels-v0.1.csv) 和 [7,500 个工期值](design/economy-times-v0.1.csv)。已发布世界使用 MySQL 配置。
- 接口前缀为 `/api/v1/worlds/{world}`。开发令牌放入 Authorization 请求头，采用 Bearer 方式。加入使用 `POST /join` 并携带 `mist_only=true`。查询使用 `GET /cities/{city}` 和 `GET /cities/{city}/guide`。建造使用 `POST /cities/{city}/buildings`，携带 slot、code、target_level 和 request_id。地块 1～18 为资源田，村内地块编号加 18 即为 slot。重试同一订单沿用相同参数和请求编号。
- `scripts/test.ps1 -Integration` 只在独立临时库运行。最近的实测见 [验证记录](VALIDATION.md)。
