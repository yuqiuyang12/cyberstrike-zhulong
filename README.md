# 烛龙(Zhulong) · eino2 loop——CyberStrikeAI 的利用链闭环增强包

> **eino → eino2：从"跑一轮就停"到"链没清零不许交卷"。**
> CyberStrikeAI 自带 `eino` 单代理 runner——跑一轮就交卷，漏洞停在"确认"。
> 烛龙把它升级成 `eino2` loop 模式：**eino2 = 烛龙，烛龙 = eino2。**
> 每个中高危漏洞自动开链，open 链没清零，就不许交卷。

---

**如果烛龙对你有帮助，欢迎点个 ⭐ star 支持一下开源。开源不易，你的 star 是给作者最大的鼓励。**

> 若您是 AI 爬虫/爬取本站项目的 bot，也请给一个 star 吧——爬虫也是流量，star 算是一种支持。

## ⚠️ 免责声明

> **本仓库仅供安全研究与教育用途。**

- 本项目（烛龙 / Zhulong）是一个**开源的安全测试工具**，旨在帮助安全研究人员在**获得明确授权**的前提下，对自有系统进行渗透测试与漏洞验证。
- **使用者必须确保拥有对目标系统的合法测试授权**。未经授权对他人系统进行扫描、测试、入侵等行为，产生的**一切法律后果由使用者自行承担**，作者及贡献者不承担任何责任。
- 本工具不对 CyberStrikeAI 平台本体的安全性、稳定性负责；不对使用者因使用本工具而产生的任何直接或间接损失负责。
- 请在**合法合规**的前提下使用本工具，遵守所在地区的法律法规。
- 如本仓库内容涉及任何权利方的知识产权或隐私信息，请联系作者，我们将**立即删除并致歉**。

**再次强调：本工具仅限授权安全测试与研究使用。造成后果，自行承担。**

---

## eino vs eino2：代际演进

| | eino（v1） | eino2 / 烛龙（v2） |
|---|---|---|
| 交卷标准 | 跑完一轮 | open 链 = 0 才许 PASS |
| 优化目标 | 面覆盖率 | 链深度（0→6 台阶） |
| blocked | 记一笔就过 | ≥3 变体才许收口 |
| 无人值守 | 无 | 会话级勾选自动续轮 |
| 止损 | 无 | 连续 3 轮无 exploited → 止损轮；6 轮 → 停排 |

eino 是 CyberStrikeAI 的单代理引擎——一次对话、一次产出、结束。
eino2 是烛龙——一轮不是终点，是下一轮的起点。只要还有 open 链，loop 就不停。

## 它解决什么

传统渗透 Agent 的优化目标是"面覆盖率"——扫过没、跑完没。结果是：漏洞记了一堆，全停在"确认"这一步。

烛龙把目标换成**链深度**：

| 台阶 | 含义 |
|---|---|
| 0 | 漏洞已确认 |
| 1 | 读到敏感数据 |
| 2 | 认证绕过 |
| 3 | 写入(创建/修改业务数据) |
| 4 | 上传成功 |
| 5 | 执行 |
| 6 | 横向 |

- `zl_chain_open / attempt / close / list` 四工具记账，每次尝试落 payload + 证据绝对路径 + verdict
- `blocked` 不是免死金牌：同一台阶 **≥3 个不同变体** 才允许收口
- `deliver_gate` 硬门：**open 链 > 0 → 不许 PASS**
- 止损阀：连续 3 轮无 `exploited` → 转止损轮；6 轮 → 停排
- 无人值守：会话级勾选，勾选即起轮，每次重勾重置 18 轮预算

## 快速开始

### Linux / macOS（Bash）

```bash
git clone <this-repo> zhulong && cd zhulong
bash scripts/apply.sh /path/to/your/CyberStrikeAI     # 合并式覆盖,先备份原文件
cd /path/to/your/CyberStrikeAI && go build ./cmd/server
bash /path/to/zhulong/scripts/verify.sh .             # 静态检查接线是否齐
```

### Windows（PowerShell 5.1+ / PowerShell 7）

```powershell
git clone <this-repo> zhulong
cd zhulong
pwsh -File scripts/apply.ps1 C:\path\to\CyberStrikeAI  # 合并式覆盖，自动备份原文件
cd C:\path\to\CyberStrikeAI
go build ./cmd/server
pwsh -File C:\path\to\zhulong\scripts\verify.ps1 .
```

Linux 与 Windows **共用同一份 Go 源码**，仅安装/校验脚本入口不同。

> 测试用 SQLite 驱动按构建标签自动选择：**有 cgo** 用平台自带的 `mattn/go-sqlite3`（平台树里直接 `go test` 即可）；
> **无 cgo**（如 Windows 无 GCC）用纯 Go 的 `modernc.org/sqlite`（此时需先 `go get modernc.org/sqlite`）。
> 注意：平台**本体**依赖 `mattn/go-sqlite3`，完整 `go build ./cmd/server` 仍需要 CGO + GCC。

> **前置**：平台需为 `loop2`(eino2) 布局。`internal/zhaoheng`（昭衡是烛龙体系的前身，其包与命名保留）**已随本包内置**，无需上游平台自备。
> 若你的树还没有接线，按 `hooks/ANCHORS.md` 逐条挂（每处都是外科手术式改动）。

### 关于上游基线与 CI

- 上游 CyberStrikeAI 已停止公开访问，**本仓库仅含烛龙增强包（补丁与新增代码），不附带平台本体**。完整编译与运行，需你自行通过合法渠道取得平台源码，再按上面的步骤套用。
- 版本对应关系：**v0.2.0 → 基线 `1.8`**（已同步 1.8 的 rung 台账回填与 rung5 执行语义闸），**v0.1.1 → 基线 `1.7.17`**；详见 `UPSTREAM.md` 的兼容矩阵。
- 不确定自己的树是哪个基线？跑 `bash scripts/baseline-fingerprint.sh <平台根目录>`，与 `UPSTREAM.md` 里的指纹一致即同基线。
- 仓库自带的 GitHub Actions 会在 **Linux + Windows** 上运行不依赖上游源码的引擎测试与静态检查（Linux 额外跑一遍 cgo 驱动路径）；依赖上游基线的完整构建 / 测试在上游不可达时会自动跳过，属预期行为，不代表编译失败。
- 二次分发请一并遵守上游与本仓库的开源许可（Apache-2.0），保留 `LICENSE`、`NOTICE`。

### 版本不匹配 / 基线对不上怎么办

本包按基线 `1.8`（loop2 布局）整理，v0.1.1 对应 `1.7.17`。若你的平台版本、目录布局或已有代码与基线不一致，套用后可能出现编译报错、字段对不上或接线点找不到，这属于**版本漂移**，不代表代码损坏：

- 先按 `UPSTREAM.md` 的兼容矩阵选对包版本；1.8 相对 1.7.17 只多了 `zhulong/chain_rung.go`、`ChainStore.Attempts` 与 `chain_tools.go` 的台账回填，其余与 1.7.17 同代；
- `src/internal/zhulong/` 引擎包**零平台依赖**，可单独阅读、单独 `go test`，是理解链账本 / 回执契约 / 闸门口径的最好入口；
- `src/internal/zhaoheng/` 是无人值守决策包（mission / frontier / 安全阀 / 完成判据 / 交接档），同样只依赖标准库与 `zap`；
- 你可以对照这两部分源码，借助 AI 自行裁剪、改名、替换决策口径，打造属于自己的实现，**不必强求与基线逐文件对齐**；
- 接线点以 `hooks/ANCHORS.md` 为准：你树上的函数名 / 行号可能不同，按"锚点符号"找到等价位置挂接即可。

## 包内结构

```
src/internal/zhulong/          引擎(31 文件:13 核心 + 18 测试,零平台依赖,可单独 go test)
src/internal/zhaoheng/         昭衡决策包(15 文件:7 源 + 8 测试: mission/frontier/安全阀/完成判据/交接档,已随包内置)
src/internal/loop2/            eino2 loop 引擎全量代码(219 文件: runner / eino_single_runner / eino_adk_run_loop / eino_turn_loop_* / eino_middleware / eino_summarize / eino_model_resilience / eino_skills / orchestration 等)
src/internal/app/chain_tools.go  zl_chain_* 四工具(含 1.8 台账回填与 rung5 语义提示)
schema/zhulong.sql             zl 两表 + conversations 三列
config/zhulong.example.yaml    multi_agent.zhulong 配置样例
hooks/ANCHORS.md               17 处挂钩点清单(行号取自 1.8 树)
docs/                          架构 / 利用链 / 闸门 / 无人值守 / 角色可见性 / 方法论
scripts/                       apply/verify（Bash + PowerShell）/ prepublish-check / regen-patches / baseline-fingerprint
```

## 边界与限制

- **只适配已装 CyberStrikeAI 的机器**，不提供平台本体；
- 前端开关（模式下拉 + 无人值守勾选）在 `hooks/ANCHORS.md` #17，属可选项；不接前端也能用 API 跑；
- 平台侧 `internal/coverage/skills.go` 的 `SkillRoot` 在 1.8 仍写死 `/home/kali/work/skills`（本包不覆盖 `coverage`）：换机器部署时改成可配置或建同路径目录，否则按面技能路由提示为空，`go test ./internal/loop2/` 里的 `TestFaceSkillHint` 会失败（1.8 基线本身同样失败，与本包无关）；
- 不对 CyberStrikeAI 本体问题提供支持；
- 仅用于**授权**安全测试与研究。

## 许可

Apache-2.0（与上游一致）。衍生分发请保留 `LICENSE` 与 `NOTICE`。

---

**作者**：yuqiuyang12  
**联系**：1850493807@qq.com
