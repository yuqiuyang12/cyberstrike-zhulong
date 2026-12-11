package zhaoheng

import (
	"context"
	"strings"
	"testing"
	"time"
)

// 防的失败方式（"深度不够"的根因）：模型浅扫一遍自称 done，没有可计算判据拦它。
func TestEvaluateDoDUnmet(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS vulnerabilities (id TEXT, conversation_id TEXT, severity TEXT)`); err != nil {
		t.Fatal(err)
	}
	// 只有 port 面有数据，其余 4 面无 → 未达标
	if _, err := s.db.Exec(`INSERT INTO asset_coverage(conversation_id,asset,face,state,evidence_ref,note,updated_at)
		VALUES('c1','a','port','done','/e/1','','')`); err != nil {
		t.Fatal(err)
	}
	p := s.EvaluateDoD(ctx, "c1", DefaultDoD(), 1, 10*time.Minute)
	if p.Met {
		t.Fatalf("只有 1 个面不应达标: %+v", p)
	}
	if len(p.Unmet()) == 0 {
		t.Fatal("应列出未达成项")
	}
	if !strings.Contains(RenderDoD(p), "❌") {
		t.Fatal("未达标时应渲染 ❌")
	}
}

func TestEvaluateDoDMet(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS vulnerabilities (id TEXT, conversation_id TEXT, severity TEXT)`); err != nil {
		t.Fatal(err)
	}
	// 5 面各 4 行、全部 done、各带证据；加 1 个 high
	for _, f := range []string{"port", "path", "param", "auth", "cve"} {
		for i := 0; i < 4; i++ {
			if _, err := s.db.Exec(`INSERT INTO asset_coverage(conversation_id,asset,face,state,evidence_ref,note,updated_at)
				VALUES('c2',? ,?,'done','/e/x','','')`, "a"+string(rune('a'+i)), f); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.db.Exec(`INSERT INTO vulnerabilities(id,conversation_id,severity) VALUES('v1','c2','high')`); err != nil {
		t.Fatal(err)
	}
	p := s.EvaluateDoD(ctx, "c2", DefaultDoD(), 3, time.Hour)
	if !p.Met {
		t.Fatalf("应达标: %+v", p.Unmet())
	}
	if !strings.Contains(RenderDoD(p), "✅") {
		t.Fatal("达标时应渲染 ✅")
	}
}

func TestEvaluateDoDTreatsQueryFailureAsUnmet(t *testing.T) {
	s := newTestStore(t)
	// 不建 vulnerabilities 表 → 高危计数查询失败 → 按 0 处理 → 不达标
	p := s.EvaluateDoD(context.Background(), "nope", DefaultDoD(), 0, 0)
	if p.Met {
		t.Fatal("查询失败必须按未达标处理（宁可多跑一轮，不可误判完成）")
	}
}
