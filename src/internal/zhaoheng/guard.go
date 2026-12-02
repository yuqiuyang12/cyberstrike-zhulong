package zhaoheng

import (
	"fmt"
	"strings"
	"time"
)

// 无人值守的六道安全阀。
//
// 设计铁律：**每道阀都由代码判定，不写进提示词**。
// 模型可以自述"我遵守了边界"，但只有 evalGuard 的返回值能让 mission 停下。

// Verdict 是安全阀的判定结果。
type Verdict string

const (
	VerdictContinue Verdict = "continue" // 继续本轮
	VerdictHandoff  Verdict = "handoff"  // 本轮正常跑，但结束后必须写交接档
	VerdictPause    Verdict = "pause"    // 挂起等人工（不自动放行）
	VerdictStop     Verdict = "stop"     // 停止 mission
)

// Decision 是六道阀的合并结论。
type Decision struct {
	Verdict Verdict
	Valve   string // scope / redline / increment / cost / breaker / handoff
	Reason  string
}

// GuardInput 是判定所需的全部输入（全部来自状态表，不读时钟以外的外部状态）。
type GuardInput struct {
	Mission *Mission
	Now     time.Time

	// 本轮拟打的目标（来自 frontier）
	Asset string

	// 统计（来自 StatsSince）
	RunsTotal         int
	ConsecutiveFailed int
	ConsecutiveNoGain int
	FrontierPending   int
	// NoRungProgress 是"连续几轮链的 rung/exploited 都没涨"(来自 zh_round_progress)。
	// 与 ConsecutiveNoGain 不同:后者只数 failed/nothing,而 continue_pending 轮次也会空转。
	NoRungProgress int
}

// GuardLimits 是各阀的阈值（配置可覆盖，这里给缺省）。
type GuardLimits struct {
	MaxRounds        int           // 成本阀：mission 总轮数上限
	FailStreakStop   int           // 熔断阀：连续失败几轮停
	NoGainStreakStop int           // 增量阀：连续无增量几轮停
	NoRungStop       int           // 链进度阀：连续几轮 rung/exploited 都没涨 → 停
	HandoffBeforeEnd time.Duration // 交班阀：距截止多久强制交班
	HandoffEveryRuns int           // 交班阀：每 N 轮强制交班
}

// DefaultGuardLimits 是缺省阈值。
//
// 取值依据（11-03 归档设计 + 本轮实测）：
//   - 单 mission 40 轮 ≈ 40×60 步，足够覆盖一个 /24 的 5 面；
//   - 连续 3 轮失败/无增量基本可以断定"这条路走不通"；
//   - 每 5 轮写一次交接档，断点损失可控。
func DefaultGuardLimits() GuardLimits {
	return GuardLimits{
		MaxRounds:        40,
		FailStreakStop:   3,
		NoGainStreakStop: 3,
		NoRungStop:       3,
		HandoffBeforeEnd: 15 * time.Minute,
		HandoffEveryRuns: 5,
	}
}

// InScope 判断资产是否落在 mission 声明的范围内。
// 规则：scope 为空 = 未声明范围（视为"不限制"，但会在上下文里提示）；非空时必须匹配后缀或完全相等。
func InScope(scope []string, asset string) bool {
	asset = strings.ToLower(strings.TrimSpace(asset))
	if asset == "" {
		return true
	}
	if len(scope) == 0 {
		return true
	}
	for _, s := range scope {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" {
			continue
		}
		if asset == s {
			return true
		}
		// 允许 "example.com" 命中 "a.example.com"
		if strings.HasSuffix(asset, "."+s) {
			return true
		}
		// 允许 CIDR 的简单前缀匹配（"202.107.245." 命中 "202.107.245.41"）
		if strings.HasSuffix(s, ".") && strings.HasPrefix(asset, s) {
			return true
		}
	}
	return false
}

// EvalGuard 依次过六道阀，返回第一个触发的结果（顺序即优先级）。
//
// 优先级理由：范围/红线是"不许做"，先拦；成本/熔断是"做不下去"，其次；
// 增量是"做了没用"，再次；交班是"该交棒了"，最后（不影响本轮跑）。
func EvalGuard(in GuardInput, limits GuardLimits) Decision {
	if limits.MaxRounds <= 0 {
		limits = DefaultGuardLimits()
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}

	// 1) 范围阀
	if in.Mission != nil && len(in.Mission.Scope) > 0 && !InScope(in.Mission.Scope, in.Asset) {
		return Decision{VerdictStop, "scope", fmt.Sprintf("目标 %q 不在 mission 声明范围内（%s）", in.Asset, strings.Join(in.Mission.Scope, ", "))}
	}

	// 2) 红线阀：mission 被标记 paused（例如回执 blocked 需要人拍板）→ 不自动继续
	if in.Mission != nil && in.Mission.State == MissionPaused {
		return Decision{VerdictPause, "redline", "mission 处于挂起状态（等待人工解除阻塞），不自动继续"}
	}

	// 3) 成本阀：总轮数 / 截止时间
	if in.RunsTotal >= limits.MaxRounds {
		return Decision{VerdictStop, "cost", fmt.Sprintf("已达 mission 总轮数上限（%d 轮）", limits.MaxRounds)}
	}
	if in.Mission != nil && !in.Mission.DeadlineAt.IsZero() && now.After(in.Mission.DeadlineAt) {
		return Decision{VerdictStop, "cost", "已过 mission 截止时间"}
	}

	// 4) 熔断阀：连续失败
	if in.ConsecutiveFailed >= limits.FailStreakStop {
		return Decision{VerdictStop, "breaker", fmt.Sprintf("连续 %d 轮失败，判定这条路走不通", in.ConsecutiveFailed)}
	}

	// 5) 增量阀：连续无增量
	// 链进度阀（2026-11-05 M1.1）：轮轮 continue_pending 但 rung 一直不涨 = 空转,必须停。
	// 放在增量阀之前:它比"failed/nothing"更早抓到"看起来在跑、其实没往前走"。
	noRungStop := limits.NoRungStop
	if noRungStop <= 0 {
		noRungStop = 3
	}
	if in.NoRungProgress >= noRungStop {
		return Decision{VerdictStop, "no-rung-progress",
			fmt.Sprintf("连续 %d 轮的链台阶与打穿数都没有上涨，判定空转（不是「还在跑」=「在进展」）", in.NoRungProgress)}
	}
	if in.ConsecutiveNoGain >= limits.NoGainStreakStop {
		return Decision{VerdictStop, "increment", fmt.Sprintf("连续 %d 轮无新证据，判定原地打转", in.ConsecutiveNoGain)}
	}

	// 6) 交班阀：临近截止 或 每 N 轮
	if in.Mission != nil && !in.Mission.DeadlineAt.IsZero() && now.Add(limits.HandoffBeforeEnd).After(in.Mission.DeadlineAt) {
		return Decision{VerdictHandoff, "handoff", "临近 mission 截止，本轮结束后必须交班"}
	}
	if limits.HandoffEveryRuns > 0 && in.RunsTotal > 0 && in.RunsTotal%limits.HandoffEveryRuns == 0 {
		return Decision{VerdictHandoff, "handoff", fmt.Sprintf("已跑满 %d 轮，按纪律交班", in.RunsTotal)}
	}

	// 前沿为空有两种完全不同的含义，必须分开：
	//   ① 从未测绘（台账空、还没跑过一轮）→ 本轮该做**广度**，不是收口；
	//   ② 已测绘完（跑过且有台账）→ 转**纵深**（利用链/绕过/组合），不是"别扫了"。
	if in.FrontierPending == 0 {
		if in.RunsTotal == 0 {
			return Decision{VerdictContinue, "", "尚未测绘：台账为空。本轮做广度——port/path/param/auth/cve 逐面建立台账，每面至少一条可复核证据，不要提前收口。"}
		}
		return Decision{VerdictHandoff, "handoff", "台账五面已覆盖：本轮转纵深（利用链、绕过、组合利用），并在回执里列出仍未覆盖的面。"}
	}

	return Decision{VerdictContinue, "", "六道阀均未触发"}
}

// RenderDecision 把判定渲染成一段注入上下文的话（模型看得见"为什么停"）。
func RenderDecision(d Decision) string {
	switch d.Verdict {
	case VerdictStop:
		return fmt.Sprintf("## 安全阀已触发：**本轮不得继续**\n- 阀：%s\n- 原因：%s\n- 要求：直接交回执（outcome=blocked，asks 里写清需要人做什么），不要再调用探测类工具。\n", d.Valve, d.Reason)
	case VerdictPause:
		return fmt.Sprintf("## 安全阀：**挂起等待人工**\n- 阀：%s\n- 原因：%s\n- 要求：不要自行放行；如已具备继续条件，在回执 asks 里说明。\n", d.Valve, d.Reason)
	case VerdictHandoff:
		return fmt.Sprintf("## 安全阀：本轮结束后交班\n- 阀：%s\n- 原因：%s\n- 要求：本轮正常推进，但回执的 next_actions 必须写清接手方第一步做什么。\n", d.Valve, d.Reason)
	default:
		return ""
	}
}
