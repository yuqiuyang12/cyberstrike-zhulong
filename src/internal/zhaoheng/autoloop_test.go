package zhaoheng

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func TestDueMissionsWithSingleSQLiteConnection(t *testing.T) {
	db, err := sql.Open(testSQLiteDriver, testSQLiteDSN(filepath.Join(t.TempDir(), "autoloop.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// 回归旧 bug：遍历 mission rows 时嵌套查询同一连接会等待自身直到超时。
	db.SetMaxOpenConns(1)
	store, err := NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := store.EnsureSchema(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE zhulong_runs (
		conversation_id TEXT, finished_at TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateMission(ctx, &Mission{ID: "mission-1", ConversationID: "conv-1", Objective: "objective"}); err != nil {
		t.Fatal(err)
	}
	due, err := store.DueMissions(ctx, time.Minute, 10, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 || due[0].ID != "mission-1" {
		t.Fatalf("unexpected due missions: %#v", due)
	}
}

func TestDueMissionsFailsClosedWhenRunStatsUnavailable(t *testing.T) {
	db, err := sql.Open(testSQLiteDriver, testSQLiteDSN(filepath.Join(t.TempDir(), "autoloop-missing-runs.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := store.EnsureSchema(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateMission(ctx, &Mission{ID: "mission-1", ConversationID: "conv-1", Objective: "objective"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DueMissions(ctx, time.Minute, 10, time.Now()); err == nil {
		t.Fatal("missing run table must not be treated as zero completed rounds")
	}
}
