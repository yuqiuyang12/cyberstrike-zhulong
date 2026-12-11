package zhaoheng

import (
	"strings"
	"testing"
	"time"
)

// 防的失败方式（无人值守最危险的形态：会跑但不会停）：
//  1. 目标越出 mission 声明范围仍继续打
//  2. 连续失败/无增量还在一轮轮空转烧 token
//  3. 到点/满轮不停，mission 无限延长
//  4. 前沿抽干后还在原地打转
func baseMission() *Mission {
	return &Mission{ID: "m1", ConversationID: "c1", State: MissionRunning, Scope: []string{"example.com"}}
}

func TestGuardScopeValve(t *testing.T) {
	in := GuardInput{Mission: baseMission(), Asset: "evil.other.com", FrontierPending: 3, RunsTotal: 1}
	d := EvalGuard(in, DefaultGuardLimits())
	if d.Verdict != VerdictStop || d.Valve != "scope" {
		t.Fatalf("越界应被范围阀拦下，实际 %+v", d)
	}
	// 同域子域应放行
	in.Asset = "a.example.com"
	if d := EvalGuard(in, DefaultGuardLimits()); d.Verdict == VerdictStop {
		t.Fatalf("子域不应被判越界: %+v", d)
	}
	// 未声明范围 → 不拦
	in.Mission.Scope = nil
	if d := EvalGuard(in, DefaultGuardLimits()); d.Verdict == VerdictStop {
		t.Fatalf("空范围不应拦: %+v", d)
	}
}

func TestGuardPausedIsNotAutoResumed(t *testing.T) {
	m := baseMission()
	m.State = MissionPaused
	d := EvalGuard(GuardInput{Mission: m, Asset: "a.example.com", FrontierPending: 3}, DefaultGuardLimits())
	if d.Verdict != VerdictPause || d.Valve != "redline" {
		t.Fatalf("挂起状态不应自动继续，实际 %+v", d)
	}
}

func TestGuardCostValve(t *testing.T) {
	lim := DefaultGuardLimits()
	d := EvalGuard(GuardInput{Mission: baseMission(), Asset: "a.example.com", FrontierPending: 5, RunsTotal: lim.MaxRounds}, lim)
	if d.Verdict != VerdictStop || d.Valve != "cost" {
		t.Fatalf("满轮应停，实际 %+v", d)
	}

	m := baseMission()
	m.DeadlineAt = time.Now().Add(-time.Minute)
	d = EvalGuard(GuardInput{Mission: m, Asset: "a.example.com", FrontierPending: 5, RunsTotal: 1}, lim)
	if d.Verdict != VerdictStop || d.Valve != "cost" {
		t.Fatalf("过截止应停，实际 %+v", d)
	}
}

func TestGuardBreakerValve(t *testing.T) {
	lim := DefaultGuardLimits()
	d := EvalGuard(GuardInput{Mission: baseMission(), Asset: "a.example.com", FrontierPending: 5,
		RunsTotal: 3, ConsecutiveFailed: lim.FailStreakStop}, lim)
	if d.Verdict != VerdictStop || d.Valve != "breaker" {
		t.Fatalf("连续失败应熔断，实际 %+v", d)
	}
}

func TestGuardIncrementValve(t *testing.T) {
	lim := DefaultGuardLimits()
	d := EvalGuard(GuardInput{Mission: baseMission(), Asset: "a.example.com", FrontierPending: 5,
		RunsTotal: 4, ConsecutiveNoGain: lim.NoGainStreakStop}, lim)
	if d.Verdict != VerdictStop || d.Valve != "increment" {
		t.Fatalf("连续无增量应停，实际 %+v", d)
	}
}

func TestGuardHandoffValve(t *testing.T) {
	lim := DefaultGuardLimits()
	m := baseMission()
	m.DeadlineAt = time.Now().Add(5 * time.Minute) // 距截止 5 分钟 < 15 分钟阈值
	d := EvalGuard(GuardInput{Mission: m, Asset: "a.example.com", FrontierPending: 5, RunsTotal: 1}, lim)
	if d.Verdict != VerdictHandoff || d.Valve != "handoff" {
		t.Fatalf("临近截止应交班，实际 %+v", d)
	}

	// 每 N 轮交班
	d = EvalGuard(GuardInput{Mission: baseMission(), Asset: "a.example.com", FrontierPending: 9,
		RunsTotal: lim.HandoffEveryRuns}, lim)
	if d.Verdict != VerdictHandoff {
		t.Fatalf("满 N 轮应交班，实际 %+v", d)
	}

	// 前沿抽干
	d = EvalGuard(GuardInput{Mission: baseMission(), Asset: "a.example.com", FrontierPending: 0, RunsTotal: 2}, lim)
	if d.Verdict != VerdictHandoff || !strings.Contains(d.Reason, "纵深") {
		t.Fatalf("台账覆盖完应转纵深并交班，实际 %+v", d)
	}
}

func TestGuardContinue(t *testing.T) {
	d := EvalGuard(GuardInput{Mission: baseMission(), Asset: "a.example.com", FrontierPending: 7, RunsTotal: 2}, DefaultGuardLimits())
	if d.Verdict != VerdictContinue {
		t.Fatalf("正常情况应继续，实际 %+v", d)
	}
	if RenderDecision(d) != "" {
		t.Fatal("继续态不应注入提示")
	}
}

func TestInScope(t *testing.T) {
	cases := []struct {
		scope []string
		asset string
		want  bool
	}{
		{nil, "x.com", true},
		{[]string{"example.com"}, "example.com", true},
		{[]string{"example.com"}, "a.example.com", true},
		{[]string{"example.com"}, "notexample.com", false},
		{[]string{"202.107.245."}, "202.107.245.41", true},
		{[]string{"202.107.245."}, "202.107.246.41", false},
	}
	for _, c := range cases {
		if got := InScope(c.scope, c.asset); got != c.want {
			t.Fatalf("InScope(%v,%q)=%v want %v", c.scope, c.asset, got, c.want)
		}
	}
}

func TestRenderDecisionMentionsStop(t *testing.T) {
	d := Decision{Verdict: VerdictStop, Valve: "cost", Reason: "满轮"}
	s := RenderDecision(d)
	for _, want := range []string{"安全阀", "cost", "满轮", "不得继续"} {
		if !strings.Contains(s, want) {
			t.Fatalf("停止提示缺少 %q:\n%s", want, s)
		}
	}
}

// 防的失败方式（2026-11-05 实测：昭衡首轮被判"前沿已抽干"，导致开局就被要求收口）：
//   - 台账为空 ≠ 已覆盖完；第一轮必须做广度，不能收口
func TestGuardEmptyLedgerOnFirstRoundMeansBreadth(t *testing.T) {
	d := EvalGuard(GuardInput{Mission: baseMission(), Asset: "", FrontierPending: 0, RunsTotal: 0}, DefaultGuardLimits())
	if d.Verdict != VerdictContinue {
		t.Fatalf("首轮台账为空应继续做广度，实际 %+v", d)
	}
	if !strings.Contains(d.Reason, "尚未测绘") {
		t.Fatalf("应给出「尚未测绘」的指导，实际 %q", d.Reason)
	}

	// 已跑过一轮、台账仍空 → 才是"该纵深"
	d2 := EvalGuard(GuardInput{Mission: baseMission(), Asset: "a.example.com", FrontierPending: 0, RunsTotal: 2}, DefaultGuardLimits())
	if d2.Verdict != VerdictHandoff || !strings.Contains(d2.Reason, "纵深") {
		t.Fatalf("已测绘后应转纵深，实际 %+v", d2)
	}
}

// TestGuardStopsOnNoRungProgress 守住 2026-11-05 用户点出的失败形态：
// 轮轮都以 continue_pending 收口、看起来"还在跑"，但链的 rung/exploited 一直没涨 → 必须停。
func TestGuardStopsOnNoRungProgress(t *testing.T) {
	lim := DefaultGuardLimits()
	in := GuardInput{
		Mission:         &Mission{ID: "m", State: MissionRunning},
		Asset:           "taxi.example.com",
		RunsTotal:       6,
		FrontierPending: 3,
		NoRungProgress:  lim.NoRungStop,
	}
	d := EvalGuard(in, lim)
	if d.Verdict != VerdictStop || d.Valve != "no-rung-progress" {
		t.Fatalf("连续无台阶进展应停(no-rung-progress)，实际 %+v", d)
	}
	// 差一轮时不停（阈值边界）。
	in.NoRungProgress = lim.NoRungStop - 1
	if d := EvalGuard(in, lim); d.Verdict == VerdictStop && d.Valve == "no-rung-progress" {
		t.Fatalf("未到阈值不应停，实际 %+v", d)
	}
}
