package zhaoheng

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 防的失败方式：
//  1. 打完一夜没有报告 → 早上无从核对（无人值守最痛的点）
//  2. 报告每轮覆盖写 → 只剩最后一轮
//  3. mission 目录名带路径分隔符 → 写到别处
func TestAppendRoundReportAppends(t *testing.T) {
	base := t.TempDir()
	mid := "zh-mission-abc"

	p1, err := AppendRoundReport(base, mid, "打 test.local", RoundReport{
		Seq: 1, Time: time.Now(), Outcome: "done",
		Asset: "a.test.local", Face: "port",
		Summary:  "80/443 开放",
		Evidence: []string{"/tmp/e/80.txt"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AppendRoundReport(base, mid, "打 test.local", RoundReport{
		Seq: 2, Time: time.Now(), Outcome: "nothing", Summary: "无增量",
	}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p1)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{"昭衡 mission 报告", "第 1 轮", "第 2 轮", "80/443 开放", "/tmp/e/80.txt", "无增量"} {
		if !strings.Contains(s, want) {
			t.Fatalf("报告缺少 %q:\n%s", want, s)
		}
	}
	// 只追加：第 1 轮内容必须还在
	if strings.Count(s, "第 1 轮") != 1 {
		t.Fatalf("第 1 轮被覆盖")
	}
}

func TestMissionRootSanitizes(t *testing.T) {
	got := MissionRoot("/tmp/x", "../../etc/passwd")
	if strings.Contains(got, "..") || strings.Contains(got, "etc/passwd") {
		t.Fatalf("目录名未净化: %s", got)
	}
	if !strings.HasPrefix(got, filepath.Join("/tmp/x", "zh-missions")) {
		t.Fatalf("根目录不对: %s", got)
	}
}

func TestWriteJSONFile(t *testing.T) {
	base := t.TempDir()
	p, err := WriteJSONFile(base, "m1", "HANDOFF-1.json", map[string]any{"done": []string{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "\"done\"") {
		t.Fatalf("内容不对: %s", b)
	}
}

// 造一张最小的 zhulong_runs（真实环境由 zhulong 包建；这里只测扫描逻辑）。
func ensureRunsTable(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS zhulong_runs (
		id TEXT PRIMARY KEY, conversation_id TEXT, goal_id TEXT, state TEXT,
		attempt INTEGER DEFAULT 0, step_budget INTEGER DEFAULT 0, minute_budget INTEGER DEFAULT 0,
		summary TEXT DEFAULT '', receipt_json TEXT DEFAULT '', result_hash TEXT DEFAULT '',
		not_before TEXT DEFAULT '', seen_at TEXT DEFAULT '', started_at TEXT DEFAULT '',
		finished_at TEXT DEFAULT '', created_at TEXT DEFAULT '')`); err != nil {
		t.Fatal(err)
	}
}

func TestDueMissions(t *testing.T) {
	s := newTestStore(t)
	ensureRunsTable(t, s)
	ctx := context.Background()
	now := time.Now().UTC()

	// 两个 mission：一个刚跑完（不该排），一个很久没跑（该排）
	if err := s.CreateMission(ctx, &Mission{ID: "m-new", ConversationID: "c1", Objective: "x", State: MissionRunning}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateMission(ctx, &Mission{ID: "m-old", ConversationID: "c2", Objective: "y", State: MissionRunning}); err != nil {
		t.Fatal(err)
	}
	// m-new 有刚结束的 run（裸 SQL：zhaoheng 包不持有 zhulong 的 Run 类型）
	for _, c := range []struct{ id, conv string }{{"r1", "c1"}, {"r2", "c2"}} {
		if _, err := s.db.Exec(`INSERT INTO zhulong_runs(id,conversation_id,goal_id,state,finished_at,created_at)
			VALUES(?,?,'g','nothing',?,?)`, c.id, c.conv, ts(now), ts(now)); err != nil {
			t.Fatal(err)
		}
	}
	// 把 c2 的 run 改成 1 小时前结束
	old := ts(now.Add(-time.Hour))
	if _, err := s.db.Exec(`UPDATE zhulong_runs SET finished_at=? WHERE conversation_id='c2'`, old); err != nil {
		t.Fatal(err)
	}

	due, err := s.DueMissions(ctx, 20*time.Minute, 40, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 || due[0].ID != "m-old" {
		t.Fatalf("应只排 m-old，实际 %+v", due)
	}
}

func TestDueMissionsRespectsDeadlineAndMaxRounds(t *testing.T) {
	s := newTestStore(t)
	ensureRunsTable(t, s)
	ctx := context.Background()
	now := time.Now().UTC()

	m := &Mission{ID: "m-x", ConversationID: "c9", Objective: "z", State: MissionRunning, DeadlineAt: now.Add(-time.Minute)}
	if err := s.CreateMission(ctx, m); err != nil {
		t.Fatal(err)
	}
	due, _ := s.DueMissions(ctx, time.Minute, 40, now)
	if len(due) != 0 {
		t.Fatalf("过截止的 mission 不应被排: %+v", due)
	}

	// 轮数超限
	m2 := &Mission{ID: "m-y", ConversationID: "c10", Objective: "z", State: MissionRunning}
	if err := s.CreateMission(ctx, m2); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		id := "ry" + string(rune('a'+i))
		if _, err := s.db.Exec(`INSERT INTO zhulong_runs(id,conversation_id,goal_id,state,finished_at,created_at)
			VALUES(?,?,'g','nothing',?,?)`, id, "c10", ts(now), ts(now)); err != nil {
			t.Fatal(err)
		}
	}
	due, _ = s.DueMissions(ctx, time.Minute, 2, now)
	if len(due) != 0 {
		t.Fatalf("达到轮数上限不应被排: %+v", due)
	}
}
