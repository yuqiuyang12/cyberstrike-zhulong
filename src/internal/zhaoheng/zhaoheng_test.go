package zhaoheng

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// 防的失败方式：
//  1. 建表不幂等 → 重复启动失败
//  2. 选面不确定（同一台账两次算出不同下一步）→ 无人值守会来回打转
//  3. 已 claimed 的项被重复领 → 两轮并行打同一资产
//  4. 交接档读不回来 → 断了就没法续
func newTestStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "z.db")
	db, err := sql.Open(testSQLiteDriver, testSQLiteDSN(path))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	// 模拟平台台账
	if _, err := db.Exec(`
CREATE TABLE asset_coverage (
  conversation_id TEXT, asset TEXT, face TEXT, state TEXT,
  evidence_ref TEXT, note TEXT, updated_at TEXT
);`); err != nil {
		t.Fatal(err)
	}
	s, _ := NewStore(db)
	ctx := context.Background()
	if err := s.EnsureSchema(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureSchema(ctx); err != nil {
		t.Fatalf("schema 不幂等: %v", err)
	}
	return s
}

func seedCoverage(t *testing.T, s *Store) {
	t.Helper()
	rows := [][]string{
		{"c1", "a.example.com", "port", "open"},
		{"c1", "a.example.com", "path", "open"},
		{"c1", "b.example.com", "port", "done"},
		{"c1", "b.example.com", "path", "blocked"},
		{"c1", "c.example.com", "cve", "open"},
		{"c1", "c.example.com", "port", "na"},
		{"c2", "other.example.com", "port", "open"}, // 别的会话，不应进来
	}
	for _, r := range rows {
		if _, err := s.db.Exec(`INSERT INTO asset_coverage(conversation_id,asset,face,state,evidence_ref,note,updated_at)
			VALUES(?,?,?,?,'','','')`, r[0], r[1], r[2], r[3]); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBuildFrontierAndPick(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	seedCoverage(t, s)
	if err := s.CreateMission(ctx, &Mission{ID: "m1", ConversationID: "c1", Objective: "打 c1"}); err != nil {
		t.Fatal(err)
	}

	n, err := s.BuildFrontier(ctx, "m1", "c1")
	if err != nil {
		t.Fatal(err)
	}
	// 只收 open/blocked，且只收本会话：port/path(a) + path(b) + cve(c) = 4
	if n != 4 {
		t.Fatalf("应生成 4 条前沿，实际 %d", n)
	}

	// 确定性：两次取到同一项，且是 port 面（权重最高）
	f1, err := s.NextFrontier(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	f2, _ := s.NextFrontier(ctx, "m1")
	if f1.Asset != f2.Asset || f1.Face != f2.Face {
		t.Fatalf("选面不确定: %+v vs %+v", f1, f2)
	}
	if f1.Face != "port" {
		t.Fatalf("应先打 port 面，实际 %s", f1.Face)
	}

	// claimed 之后不应再被领到
	if err := s.ClaimFrontier(ctx, "m1", f1.Asset, f1.Face); err != nil {
		t.Fatal(err)
	}
	f3, err := s.NextFrontier(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if f3.Asset == f1.Asset && f3.Face == f1.Face {
		t.Fatalf("已 claimed 的项被重复领取: %+v", f3)
	}

	stats, err := s.FrontierStats(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if stats["claimed"] != 1 || stats["pending"] != 3 {
		t.Fatalf("统计不对: %+v", stats)
	}
}

func TestBuildFrontierIdempotent(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	seedCoverage(t, s)
	_ = s.CreateMission(ctx, &Mission{ID: "m1", ConversationID: "c1", Objective: "x"})
	if _, err := s.BuildFrontier(ctx, "m1", "c1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BuildFrontier(ctx, "m1", "c1"); err != nil {
		t.Fatal(err)
	}
	stats, _ := s.FrontierStats(ctx, "m1")
	if stats["pending"] != 4 {
		t.Fatalf("重复构建不应增加条目，实际 %+v", stats)
	}
}

func TestHandoffRoundTrip(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	_ = s.CreateMission(ctx, &Mission{ID: "m1", ConversationID: "c1", Objective: "x"})

	h := &Handoff{MissionID: "m1", Done: []string{"摸完 A 段"}, Todo: []string{"打 B 段"}, Evidence: []string{"/tmp/e/a.txt"}, Note: "到点交班"}
	if err := s.WriteHandoff(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteHandoff(ctx, &Handoff{MissionID: "m1", Done: []string{"第二轮"}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.LatestHandoff(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Seq != 2 || len(got.Done) != 1 || got.Done[0] != "第二轮" {
		t.Fatalf("应取到 seq=2 的最新交接档，实际 %+v", got)
	}
	md := RenderHandoff(&Handoff{Done: []string{"d1"}, Todo: []string{"t1"}, Evidence: []string{"/e/1"}})
	for _, want := range []string{"已完成", "d1", "未完成", "t1", "/e/1"} {
		if !containsStr(md, want) {
			t.Fatalf("渲染缺少 %q:\n%s", want, md)
		}
	}
}

func TestMissionLifecycle(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateMission(ctx, &Mission{ID: "m1", ConversationID: "c1", Objective: "测 A", Scope: []string{"a.example.com"}}); err != nil {
		t.Fatal(err)
	}
	m, err := s.GetMission(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if m.State != MissionRunning || len(m.Scope) != 1 {
		t.Fatalf("mission 回读不对: %+v", m)
	}
	active, err := s.ActiveMissionForConversation(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if active.ID != "m1" {
		t.Fatalf("应取到活跃 mission，实际 %+v", active)
	}
	if err := s.StopMission(ctx, "m1", MissionStopped, "到点"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ActiveMissionForConversation(ctx, "c1"); err == nil {
		t.Fatal("已停止的 mission 不应再算活跃")
	}
}

func containsStr(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
