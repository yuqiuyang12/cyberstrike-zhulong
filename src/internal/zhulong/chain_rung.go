package zhulong

// chain_rung.go —— 台账 rung 回填与 rung5 执行语义(2026-12-09 P1-4)
//
// 动机(2026-12-08/09 实测,见当时的本地诊断记录):
//  1. zl_chains.max_reachable_rung 与实际战果脱节:2026-12-08 一单已落地 webshell
//     并建隧道,对应链 max=0、state=open —— 台账低估了真实深度;
//  2. rung5(执行)被 XSS 内联渲染占用(229 条链里 3 条),导致"RCE 很少"的统计失真。
//
// 口径(唯一,改动必须同步 app/chain_tools.go 的提示文案与单测):
//   - rung 由 attempts 事实推导,不靠模型自报;
//   - 只有 verdict ∈ {exploited, progress} 的 attempt 参与计阶(rejected/blocked 不算);
//   - **rung>=5 必须带执行类证据**(payload/summary 命中 回显/OOB/回连/whoami/id= 等),
//     否则夹回 4 —— "上传成功了"不等于"代码被执⾏了";
//   - **XSS 渲染不得占 rung5**(客户端执行 ≠ 服务端执行),命中 xss 标记且无执行标记 → 夹回 4。

import (
	"strings"
)

// rungExecMarkers 是"服务端确实被执行"的证据标记。大小写不敏感匹配。
//
// 刻意**不含裸 "shell"**:webshell 文件名(`shell.aspx`)、上传动作里都带这个词,
// 会把"上传成功"误判成"执行成功" —— 那正是本函数要修的病(2026-12-09 单测实测)。
// 需要"拿到 shell"语义时用带上下文的写法(已获得 shell / 反弹 shell)。
var rungExecMarkers = []string{
	"回显", "命令执行", "代码执行", "whoami", "uid=", "nt authority",
	"oob", "回连", "带外", "dnslog", "interactsh", "collaborator",
	"已获得 shell", "已获得shell", "反弹 shell", "反弹shell", "reverse shell",
	";sleep", "sleep 5", "ping -c",
}

// rungClientMarkers 是"客户端渲染类执行"的标记:它们不构成 rung5(服务端执行)证据。
var rungClientMarkers = []string{
	"xss", "跨站", "<script", "innerhtml", "javascript:", "dom ", "alert(",
}

// maxRungByVerdict 返回该 attempt 是否参与计阶。
func attemptCountsForRung(verdict string) bool {
	switch strings.ToLower(strings.TrimSpace(verdict)) {
	case AttemptVerdictExploited, AttemptVerdictProgress:
		return true
	}
	return false
}

// attemptHasExecEvidence 判断一条 rung>=5 的 attempt 是否带执行类证据。
func attemptHasExecEvidence(a ChainAttempt) bool {
	text := strings.ToLower(a.Payload + " " + a.Summary)
	for _, m := range rungExecMarkers {
		if strings.Contains(text, m) {
			return true
		}
	}
	return false
}

// attemptLooksClientSide 判断一条 attempt 是否只是客户端渲染类执行(XSS)。
func attemptLooksClientSide(a ChainAttempt) bool {
	text := strings.ToLower(a.Payload + " " + a.Summary)
	for _, m := range rungClientMarkers {
		if strings.Contains(text, m) {
			return true
		}
	}
	return false
}

// ComputeMaxReachable 由 attempts 事实推导该链的最大可达台阶。
//
// 返回 (rung, note):
//   - 没有任何计阶 attempt → (-1, "无有效 attempt(verdict 仅 rejected/blocked)");
//   - rung>=5 且缺执行类证据 → 夹回 4,note 写明原因;
//   - rung>=5 但只命中客户端标记(XSS) → 夹回 4,note 写明"XSS 渲染不算 rung5";
//   - 否则返回原始最大台阶,note 说明依据。
func ComputeMaxReachable(attempts []ChainAttempt) (int, string) {
	maxRung := -1
	hasExecAt5 := false
	onlyClientAt5 := false
	anyAt5 := false

	for _, a := range attempts {
		if !attemptCountsForRung(a.Verdict) {
			continue
		}
		r := a.Rung
		if r > ChainRungMax {
			r = ChainRungMax
		}
		if r < 0 {
			continue
		}
		if r > maxRung {
			maxRung = r
		}
		if r >= 5 {
			anyAt5 = true
			if attemptHasExecEvidence(a) {
				hasExecAt5 = true
			} else if attemptLooksClientSide(a) && !onlyClientAt5 {
				onlyClientAt5 = true
			}
		}
	}

	if maxRung < 0 {
		return -1, "无有效 attempt(verdict 仅 rejected/blocked,或还没有落 attempt)"
	}
	if maxRung >= 5 {
		switch {
		case hasExecAt5:
			return maxRung, "按 attempts 回填:存在 rung>=5 且带执行类证据(回显/OOB/回连)的尝试"
		case anyAt5 && onlyClientAt5:
			return 4, "rung5 缺执行类证据:payload/summary 只命中客户端渲染标记(XSS/script/DOM)→ 夹回 4(客户端执行不算服务端执行)"
		default:
			return 4, "rung5 缺执行类证据:payload/summary 无回显/OOB/回连标记 → 夹回 4(上传成功≠代码被执行)"
		}
	}
	return maxRung, "按 attempts 回填"
}
