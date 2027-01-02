# 《雾海诸邦》地图美术

| 路径 | 内容 |
| --- | --- |
| [source/](source/) | V3 图集、带地标切片的世界地图、[城内建筑](source/mist-city-buildings.aseprite)和[市场装饰](source/mist-market-decorations.aseprite)。Aseprite 源文件共享 V3 的 80 色色板。 |
| [export/](export/) | [83 个地形图块](export/tileset.json)、[12 个世界地标](export/landmarks.json)、[25 个城内建筑](export/city-buildings.json)和[4 个市场装饰](export/market-decorations.json)的素材索引。 |
| [preview/](preview/) | [12×12 格世界地图](preview/mist-world-12x12.png)、[重拼验证图](preview/mist-world-12x12-recomposition.png)、[五个世界地标的前后对比](preview/mist-world-landmarks-comparison.png)、[城内建筑预览](preview/mist-city-buildings.png)和[市场装饰预览](preview/mist-market-decorations.png)。 |

地形每格 32×32 px。图集中的青蓝古树与苔藓断墙各占 64×64 px 的导出画布。主要色阶保存在 Aseprite 的 Palette 面板，草地用 `#75AA35`、`#84B840`、`#377D43`，树冠高光用 `#2BCDE1`、`#61DEEC`，灰紫石材用 `#575365`、`#807C85`、`#A8A7A8`，苔藓用 `#377C62`、`#79A765`。

## 地标与索引

- 图块索引以 Aseprite 切片名为键，保留原名称和大小写。`rect_px` 为图集内的 `[x, y, 宽, 高]`，有枢轴的切片用 `pivot_px` 表示切片内坐标。两个 JSON 的文件路径均相对于各自索引。
- 通用地标 ID 采用「类别.类型」。`resource.{wood,clay,iron,crop}` 和 `camp.{goblin,bandit,mine}` 沿用[采集](../../services/mist_gather.go)和[营地](../../services/mist_camps.go)的代码。`city.capital` 与 `city.branch` 对应城市的 `capital` 字段。`strategic_city.{port,fortress,temple}` 分别对应[赛季战略城](../../services/mist_season.go)的 `slot` 1、2、3。PNG 文件名用小写和连字符连接。
- `footprint_cells` 记录游戏逻辑占地，当前每项为一格。`size_px` 记录完整透明 PNG 的画布尺寸，`anchor_px` 从该 PNG 左上角起算。将锚点对准逻辑格中心，PNG 左上角即为格中心减去锚点。建筑屋顶、城墙、码头和阴影可以伸到相邻格上。
- 样例位置在 `landmarks` 中单独记录，`cell` 为左上角起算的零基 `[列, 行]`。例如首都 C09 对应 `[2,8]`。12 个原切片用于定位，各为 32×32 px，切片内部识别中心均为 `(16,16)`。整图中的归属旗、营地标旗与战略徽记保存在 `Ownership marks` 层，独立精灵取自 `Resources`、`Encounters`、`Settlements` 或 `Strategic cities` 层。

## 维护

1. 在 Aseprite 修改源文件，保留图层、色板及已有切片名。地标仅换外观时沿用现有 ID。
2. 按 1×、RGBA 导出图集和整图。导出单个地标时只显示索引指定的地标图层，从样例格中心减去 `anchor_px` 定位导出矩形，再以 `size_px` 导出。画布有透明边距时一并保留。调整地标大小时先选定包含全部像素的新画布，再同步更新 `size_px` 和 `anchor_px`。
3. 逐项核对图块矩形、切片中心、PNG 尺寸和透明区域。重拼时先导出隐藏四个地标图层及 `Ownership marks` 的底图，按源图层顺序将精灵按锚点放回，再叠加 `Ownership marks`。以原始整图对照重拼结果，核对跨格部分、阴影和相邻地标。样例画面或地标摆放变动时，更新整图和两幅画面并排的重拼验证图。
4. 源文件、对应 PNG、更新后的 JSON 及受影响的验证图一起提交。确认后按[仓库约定](../../AGENTS.md#雾海诸邦美术素材维护)推送至当前功能分支。使用普通 Git 跟踪正式素材。

## 城内建筑与市场装饰

- 城内建筑覆盖 [四资源建筑配置](../../docs/design/economy-levels-v0.1.csv) 的 25 个原型标识，每个标识对应一张通用建筑精灵。农场 `crop` 与磨坊 `mill` 独立绘制。参考民居的木构外观用于英雄宅邸 `hero`。兵营以盾牌、训练靶和军械架识别，马厩以连续栏门、马头和水槽识别。
- 城内建筑和市场装饰各自使用独立 Aseprite 源文件。每件素材有自己的图层与同名切片。`source_rect_px` 为源图中的导出矩形，`size_px` 为独立 PNG 尺寸，`anchor_px` 从 PNG 左上角起算。将锚点对准城内地块或场景摆放点。这两类素材的尺寸为 64×64 和 36×36 px，锚点分别为 `(32,53)` 和 `(18,29)`。
- 导出时按切片裁出整张透明画布，再核对图层名、切片枢轴与 JSON 记录。果蔬摊、货物摊、武器摊和手推车使用装饰索引，市场建筑 `market` 使用建筑索引。装饰的搭配示例见[市场预览](preview/mist-market-decorations.png)。
- 本批美术已确认。两份源文件均经 Aseprite 重新打开检查。29 张透明 PNG 按切片重拼后，与两个源文件的导出逐像素一致，两张预览也与重新生成的结果一致。建筑还用 21 px 和 27 px 可见宽度检查轮廓。MCP 验证通过，伐木场、货物摊和手推车保留按材质分色的外轮廓，校验器对此给出样式提示。验收范围为精灵和样例预览。

## 来源与授权

本批文件来自项目在 Aseprite 中绘制的原创地图原型。V3 使用参考图采样后的代表性色阶；原型图块、精灵和地图由项目绘制。参考截图保留在本地，当前提交无第三方素材文件。历史实验稿和素材备选也保留在原本地目录。

今后引入第三方素材时，在此登记适用文件、作者、来源链接、授权版本及修改或再分发条款，并按授权随素材保留所需的声明或许可证。

## 世界地标首批样例

| 地标 | 素材 ID | 样例格 | 识别特征 |
| --- | --- | --- | --- |
| 首都 | `city.capital` | C09 | 高主殿、四座尖顶塔、旗杆 |
| 分城 | `city.branch` | E03 | 紧凑山墙、两座矮塔 |
| 古代要塞 | `strategic_city.fortress` | J03 | 厚城墙、双圆塔、拱形铁闸 |
| 远古神殿 | `strategic_city.temple` | F11 | 青铜圆顶、石柱、宽石阶 |
| 雾海港口 | `strategic_city.port` | K09 | 原码头、帆船和灯塔，新增商馆、货箱和起重架 |

五张精灵沿用索引中的尺寸、锚点、单格逻辑占地和样例坐标。新版以 V3 色板原创绘制，参考图留在本地。首批画风已确认。

## 验收

- 原生 Aseprite 可打开更新后的整图源文件。核对了 11 个图层、80 色色板、12 个样例切片与 `(16,16)` 枢轴。V3 图集仍为 83 个图块。五张新版 PNG 均有透明边距，完整保留屋顶、城墙及码头轮廓。
- 将 12 张独立精灵按索引锚点放回，并叠加归属旗和战略徽记，所得整图与 Aseprite 导出逐像素一致。MCP 在两个建筑图层上通过色板、透明度和散点检查。全图检查仍报告原有的地面散点和旗标轮廓提示。
- 参照 Git 中最后一版归档的试玩地图脚本 `60f69d1`，在 390 px 与 960 px 宽的画布上按三档缩放公式检查样例。对应约 31／50／68 px 和 40／64／88 px 每格。在最低档仍可凭轮廓区分五种地标。当前工作树缺少试玩用的本地 `world.js`，此次为样例地图缩放验证，浏览器实机待素材接入时核对。
- 已复查[数据库关系图](../../docs/DATABASE_RELATIONSHIPS.md)。本批交付为地图美术资产。
