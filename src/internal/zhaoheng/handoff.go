package zhaoheng

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// WriteHandoff 写一份交接档（到点/换人/停止前调用）。
//
// 无人值守的关键：任何时刻断掉，接手方只读这一份就能继续，不需要回读聊天历史。
func (s *Store) WriteHandoff(ctx context.Context, h *Handoff) error {
	if h == nil || strings.TrimSpace(h.MissionID) == "" {
		return fmt.Errorf("zhaoheng: handoff mission 为空")
	}
	if h.ID == "" {
		h.ID = fmt.Sprintf("zh-handoff-%s-%d", h.MissionID, time.Now().UTC().UnixNano())
	}
	if h.CreatedAt.IsZero() {
		h.CreatedAt = time.Now().UTC()
	}
	// seq 自增：同一 mission 内单调
	if h.Seq == 0 {
		_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0)+1 FROM zh_handoffs WHERE mission_id=?`, h.MissionID).Scan(&h.Seq)
	}
	done, _ := json.Marshal(h.Done)
	todo, _ := json.Marshal(h.Todo)
	ev, _ := json.Marshal(h.Evidence)
	_, err := s.db.ExecContext(ctx, `
INSERT INTO zh_handoffs(id, mission_id, seq, done_json, todo_json, evidence_json, note, created_at)
VALUES(?,?,?,?,?,?,?,?)`,
		h.ID, h.MissionID, h.Seq, string(done), string(todo), string(ev), h.Note, ts(h.CreatedAt))
	if err != nil {
		return fmt.Errorf("zhaoheng: 写交接档失败: %w", err)
	}
	return nil
}

// LatestHandoff 取某 mission 最新一份交接档。
func (s *Store) LatestHandoff(ctx context.Context, missionID string) (*Handoff, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, mission_id, seq, done_json, todo_json, evidence_json, note, created_at
FROM zh_handoffs WHERE mission_id=? ORDER BY seq DESC LIMIT 1`, missionID)
	var h Handoff
	var done, todo, ev, created string
	if err := row.Scan(&h.ID, &h.MissionID, &h.Seq, &done, &todo, &ev, &h.Note, &created); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(done), &h.Done)
	_ = json.Unmarshal([]byte(todo), &h.Todo)
	_ = json.Unmarshal([]byte(ev), &h.Evidence)
	h.CreatedAt = parseTS(created)
	return &h, nil
}

// RenderHandoff 把交接档渲染成给模型/人看的 markdown（注入下一轮开头）。
func RenderHandoff(h *Handoff) string {
	if h == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("## 交接档（上一棒留下的状态）\n")
	if len(h.Done) > 0 {
		sb.WriteString("已完成：\n")
		for _, d := range h.Done {
			sb.WriteString("- " + strings.TrimSpace(d) + "\n")
		}
	}
	if len(h.Todo) > 0 {
		sb.WriteString("未完成：\n")
		for _, t := range h.Todo {
			sb.WriteString("- " + strings.TrimSpace(t) + "\n")
		}
	}
	if len(h.Evidence) > 0 {
		sb.WriteString("证据路径：\n")
		for _, e := range h.Evidence {
			sb.WriteString("- " + strings.TrimSpace(e) + "\n")
		}
	}
	if n := strings.TrimSpace(h.Note); n != "" {
		sb.WriteString("备注：" + n + "\n")
	}
	return sb.String()
}
