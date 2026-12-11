# 上游基线

> 上游已停止公开访问；以下信息记录打包时验证过的基线，供版本对齐与二次适配参考。

| 项 | 值 |
|---|---|
| 上游项目 | CyberStrikeAI |
| 上游仓库 | `https://github.com/AIPentest/CyberStrikeAI` |
| 基线版本（v0.1.x） | `1.7.17` |
| 基线 commit（1.7.17） | `7d2201c`（打包方现役 HEAD，对应 20261110 构建） |
| 基线版本（v0.2.0） | `1.8`（loop2 布局，2026-12-09 版平台树） |
| 1.8 基线来源 | 打包方本地平台源码快照（`cmd/` + `internal/` + `go.mod`/`go.sum`），**无 `.git`、无 commit 号**，用文件指纹对齐（见下） |
| 布局要求 | `loop2`（eino2）布局；`internal/multiagent` 旧布局不适用 |
| 额外依赖 | `internal/zhaoheng` 已随本包内置（昭衡为烛龙前身，保留其包与命名）；仅当你自行移除该包时，才需自备等价实现 |
| Go 版本 | `go 1.25.0`（实测 1.25.x / 1.26.x 可构建；1.23 及以下会被 `go.mod` 拒绝） |
| CGO | 平台本体依赖 `github.com/mattn/go-sqlite3`，**完整构建需要 CGO + GCC**；本包自带测试在无 cgo 时自动改用纯 Go 驱动，无需 GCC |

## 兼容矩阵

| 烛龙版本 | 目标平台 | 状态 |
|---|---|---|
| v0.2.0 | CyberStrikeAI 1.8 / loop2 | ✅ 已同步 1.8（rung 台账回填 + rung5 执行语义闸）；在 1.8 树上实测 `go build ./cmd/server`、`go vet`、`go test ./internal/zhulong/ ./internal/zhaoheng/` 全通过 |
| v0.1.1 | CyberStrikeAI 1.7.17 / loop2 | ✅ 内置 zhaoheng；独立引擎测试覆盖 Linux / Windows |
| v0.1.x | CyberStrikeAI 1.8 / loop2 | ⚠️ 能编译，但缺 `chain_rung.go` 与台账回填（rung5 语义闸失效），建议升到 v0.2.0 |
| v0.2.0 | CyberStrikeAI 1.7.17 / loop2 | ⚠️ 未做回归验证；1.7.17 用户建议继续用 v0.1.1 |
| v0.1.0 | CyberStrikeAI 1.7.17 / loop2 | ⚠️ 缺内置 zhaoheng，请升级到 v0.1.1 |
| 任意 | `internal/multiagent` 旧布局 | ❌ 不支持（需先迁移布局） |

## 已知基线问题（与本包无关）

| 现象 | 说明 |
|---|---|
| `go test ./internal/loop2/` 的 `TestFaceSkillHint` 失败 | 平台侧 `internal/coverage/skills.go` 的 `SkillRoot` 写死 `/home/kali/work/skills`，机器上没有该技能目录时按面提示为空。1.8 基线**未套包时同样失败**；本包不覆盖 `coverage` |
| `TestSkillListProbe` 在基线失败、套包后通过 | 基线版本依赖作者机器的技能目录；本包已改为 `SKILLS_DIR` 环境变量可选运行 |

## 1.8 相对 1.7.17 的差异（与本包相关）

| 文件 | 变化 |
|---|---|
| `internal/zhulong/chain_rung.go`（新增） | `ComputeMaxReachable`：rung 由 attempts 事实推导；rung>=5 必须带执行类证据（回显 / OOB / 回连 / whoami 等），XSS 内联渲染或仅「上传成功」夹回 rung4 |
| `internal/zhulong/chain.go` | 新增 `(*ChainStore).Attempts(ctx, chainID)` |
| `internal/app/chain_tools.go` | `zl_chain_close` 按 attempts 事实上调 `max_reachable_rung`（不再只信模型自报）；`zl_chain_attempt` 增加 rung5 语义提示 |
| 其余 `internal/{loop2,zhaoheng}` | 与 1.7.17 一致（仅注释级差异）；本包保留 1.7.17 以来全部健壮性 / 跨平台修复 |

以上变化**全部落在本包内**，平台侧不需要额外接线。

## 1.8 基线指纹

1.8 树没有版本号与 commit，用文件指纹对齐：对本包 `src/` 会覆盖的平台文件逐个取 SHA256，
按 `相对路径:哈希` 字节序排序后整体再取 SHA256。

- 指纹：`57f32898e61d76cabc4c89bbdaddf172d6610c0dc9e3a6e15f4b23ea3fd35ca6`
- 复算：`bash scripts/baseline-fingerprint.sh <你的平台根目录>`（输出应与上面一致）
- 关键文件（1.8 树原始值，套包前）：
  - `internal/zhulong/chain.go` = `6001bb1485592176e3efe5345619d2a9b95bd61b8862d85cb43fe9fb36bc61fb`
  - `internal/zhulong/chain_rung.go` = `0c8190aa053bc7433d775df637c055d8f04406bb06ba2abff57a3f3381d95255`
  - `internal/app/chain_tools.go` = `4f5240c9c246ecffbc3c24697cbd99c23590074377e6429f30a682a9d78e9fc3`

指纹不同不代表不能用：只要 `hooks/ANCHORS.md` 的锚点符号都在，按 README「版本不匹配」一节自行对齐即可。

## 目标平台的底盘要求

- HTTP 层：gin 路由 + `handler.AgentHandler`（承接 zhulong 轮次）
- 模型层：eino 单代理 runner（`runEinoSingleChatModelAgentNamed` 或其等价物）
- 数据层：`data/conversations.db`（SQLite），`conversations` 表可加列
- 闸门层：`deliver_gate` 工具与 `coverage` 包（若缺，按 `hooks/ANCHORS.md` #5/#6 接）
