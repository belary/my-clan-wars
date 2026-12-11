# Q 版中世纪魔幻像素素材参考

核验及下载日期：2026-12-11。均从作者官方站点或官方仓库获取。原始包、授权依据和可编辑样例保存在本机 `.local/art-references/`，未接入游戏运行流程。

推荐先以 **Tiny Swords 旧版 CC0** 为角色和经营场景的参考：Q 版比例明显，包含骑士、弓箭手、工人、哥布林、建筑、树木和资源，有原生 Aseprite 动画工程。当前新版 Free Pack 可作为画风升级的参考，但与旧版采用不同许可。

## 已下载素材及许可

| 素材 | 适合参考什么 | 许可及署名 | 编辑格式 |
| --- | --- | --- | --- |
| [Tiny Swords 旧版](https://pixelfrog-assets.itch.io/tiny-swords)，下载项 `TS_old version_CC0 Licensed` | Q 版骑士、弓箭手、工人、哥布林、建筑、采集资源 | 作者明确标记该旧包为 CC0；可商用、修改，无强制署名 | 实测有 197 个 PNG、36 个原生 `.aseprite`；不计 macOS 元数据文件 |
| [Tiny Swords 当前 Free Pack](https://pixelfrog-assets.itch.io/tiny-swords) | 新版人类部队、建筑与地形，配色和动作参考 | 自定义许可：允许个人及商业项目使用、修改；无需署名；禁止再分发、转售或重新打包素材，修改后亦然 | 实测 410 个 PNG、18 个原生 `.aseprite`；不计 macOS 元数据文件 |
| [Superpowers Medieval Fantasy](https://github.com/sparklinlabs/superpowers-asset-packs/tree/master/medieval-fantasy)，Pixel-boy / Sparklin Labs | 村民、骑士、法师、怪物、龙、城镇与道具 | CC0；作者明确允许商业游戏使用，无强制署名 | PNG、GIF；本轮下载官方仓库中的 medieval-fantasy 子目录及根目录许可证 |
| [Kenney Tiny Town](https://kenney.nl/assets/tiny-town) | 城镇、屋顶、城堡、道路、树木与建筑拼接 | 包内 `License.txt` 为 CC0，允许个人、教育、商业项目，无强制署名 | 16×16 图块，PNG 单图及图集 |
| [Kenney Tiny Dungeon](https://kenney.nl/assets/tiny-dungeon) | 小比例英雄、骷髅、兽人、装备与地牢 | 包内 `License.txt` 为 CC0，允许个人、教育、商业项目，无强制署名 | 16×16 图块，PNG 单图及图集，另含 Tiled 示例 |

CC0 可按其条款使用、修改及再分发，无强制署名；建议仍保留作者与来源便于管理。Tiny Swords 的**旧版 CC0 包**和**当前自定义许可免费包**分别存放，不能把旧版许可套用到新版。未购买、下载或纳入需要付款的 Enemy Pack。

## 直接在 Aseprite 中打开

入口：`.local/art-references/START_HERE/`。已用本机编译的 Aseprite 批量打开验证全部 9 个样例。

| 文件 | 内容 | 实测帧 / 顶层图层 | 来源类型 |
| --- | --- | --- | --- |
| `01-warrior-CC0.aseprite` | 蓝色骑士 | 49 / 7 | 作者原生工程，原样复制 |
| `02-archer-CC0.aseprite` | 蓝色弓箭手 | 55 / 5 | 作者原生工程，原样复制 |
| `03-worker-CC0.aseprite` | 蓝色工人 | 37 / 4 | 作者原生工程，原样复制 |
| `04-goblin-CC0.aseprite` | 持火把哥布林 | 34 / 5 | 作者原生工程，原样复制 |
| `05-resource-tree-CC0.aseprite` | 树木动画 | 8 / 3 | 作者原生工程，原样复制 |
| `06-town-tiles-CC0.aseprite` | Kenney 城镇图集 | 1 / 1 | PNG 无损导入，不含原始分层 |
| `07-dungeon-tiles-CC0.aseprite` | Kenney 地牢图集 | 1 / 1 | PNG 无损导入，不含原始分层 |
| `08-medieval-characters-CC0.aseprite` | Superpowers 角色图集 | 1 / 1 | PNG 无损导入，不含原始分层 |
| `09-warrior-new-CUSTOM-LICENSE.aseprite` | Tiny Swords 新版骑士 | 28 / 10 | 作者原生工程，自定义许可 |

原生工程保留动画、图层和作者的画布尺寸。Tiny Swords 示例的画布是 192×192，包含武器、动作位移等留白；页面的 64×64 tile grid 不等于所有角色的动画帧尺寸。不要为了统一成 64×64 直接缩小或裁掉画布，否则可能损坏动作。

用 Aseprite 的 **File → Open** 打开上述文件，先 **Save As** 另存自己的工作版本，再改颜色、装备、轮廓和帧。只有 PNG 的素材仍可逐像素修改，但导入为 `.aseprite` 不会恢复作者原始图层。静态角色图集的每个角色也不自动等于一帧动画，后续应按实际布局切分。

## 画风选择建议

当前 SLG 的城镇建设与采集参考优先用 Tiny Swords；想更精简、偏复古，可选配套的 Kenney Tiny Town + Tiny Dungeon。Superpowers 更适合参考怪物、法师和道具表现。

这些包的像素密度、轮廓和配色不同，先选一套做主要风格，其他用于设计参考。不要把 16×16 原图放大到 64×64 后，当成同等细节量的素材；像素展示优先使用整数倍、nearest-neighbor。

## 本机留档

- 原始包与内容：`.local/art-references/`，包含未修改的下载 ZIP。
- 来源、下载 SHA-256 与 Superpowers commit：`manifest.json`。
- 每个样例的原始文件路径、许可、画布、帧数和图层数：`START_HERE/index.json`。
- Kenney 许可：各包的 `License.txt`；Superpowers 许可：`superpowers/LICENSE.txt`。
- Tiny Swords 作者页面当前条款及旧包 CC0 标签留档：`tiny-swords-LICENSE-EVIDENCE.txt`。
- 角色 GIF 预览：`previews/`，由 Aseprite 从旧版 CC0 原生动画导出，未改绘。

素材本身只保存在 `.gitignore` 已忽略的 `.local/` 中。当前免费包有再分发限制，后续分享源码、素材包或项目模板时需单独排除它；本轮没有将任何素材发布到外部服务。
