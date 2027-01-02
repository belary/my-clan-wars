# 《雾海诸邦》地图美术

| 路径 | 内容 |
| --- | --- |
| [source/](source/) | V3 Tileset 和带地标切片的世界地图。两个 Aseprite 源文件共享同一套 80 色色板。 |
| [export/](export/) | 288×352 RGBA 图集、[83 个命名图块的索引](export/tileset.json)及 [12 个地标精灵的索引](export/landmarks.json)。 |
| [preview/](preview/) | [12×12 格世界地图整图](preview/mist-world-12x12.png)和[重拼验证图](preview/mist-world-12x12-recomposition.png)。每幅地图为 384×384 px。 |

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

## 来源与授权

本批文件来自项目在 Aseprite 中绘制的原创地图原型。V3 使用参考图采样后的代表性色阶；原型图块、精灵和地图由项目绘制。参考截图保留在本地，当前提交无第三方素材文件。历史实验稿和素材备选也保留在原本地目录。

今后引入第三方素材时，在此登记适用文件、作者、来源链接、授权版本及修改或再分发条款，并按授权随素材保留所需的声明或许可证。

## 本批验收

Aseprite 批处理可以打开两份源文件，重导出的图集及整图与保留的 PNG 像素一致。已核对 83 个图集切片、12 个样例切片和 12 张独立精灵的透明区、尺寸及锚点，精灵按锚点放回后与地标图层逐像素一致。已复查数据库关系图，本次交付范围为地图美术资产。
