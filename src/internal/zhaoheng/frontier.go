package zhaoheng

import (
	"context"
	"fmt"
	"time"
)

// facePriority 是"先打哪个面"的确定性权重（不交给模型判断）。
//
// 依据平台 5 面覆盖台账（port/path/param/auth/cve）：
// 端口面是其他面的前置；路径面决定攻击面宽度；参数/鉴权/CVE 逐层收敛。
func facePriority(face string) int {
	switch face {
	case "port":
		return 50
	case "path":
		return 40
	case "param":
		return 30
	case "auth":
		return 20
	case "cve":
		return 10
	default:
		return 5
	}
}

// BuildFrontier 从平台台账（asset_coverage）重建 mission 的待办前沿。
//
// 只收 open / blocked 的面：done 的不再重打，na 的本来就不该打。
// 幂等：重复调用不会重复插入（主键 mission_id+asset+face），只会刷新 priority/state。
func (s *Store) BuildFrontier(ctx context.Context, missionID, conversationID string) (int, error) {
	if missionID == "" || conversationID == "" {
		return 0, fmt.Errorf("zhaoheng: missionID/conversationID 为空")
	}
	// 先把该 mission 已 claimed/done 的保留，其余待办按台账重算
	rows, err := s.db.QueryContext(ctx, `
SELECT asset, face, state, COALESCE(evidence_ref,'')
FROM asset_coverage
WHERE conversation_id=? AND state IN ('open','blocked')`, conversationID)
	if err != nil {
		return 0, fmt.Errorf("zhaoheng: 读取覆盖台账失败: %w", err)
	}
	type item struct{ asset, face, state, evidence string }
	var items []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.asset, &it.face, &it.state, &it.evidence); err != nil {
			_ = rows.Close()
			return 0, err
		}
		items = append(items, it)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	now := ts(time.Now().UTC())
	added := 0
	for _, it := range items {
		priority := facePriority(it.face)
		if it.state == "open" {
			priority += 5 // 完全没碰过 > 碰过但卡住
		}
		reason := "台账缺面（" + it.state + "）"
		res, err := s.db.ExecContext(ctx, `
INSERT INTO zh_frontier(mission_id, asset, face, priority, state, reason, updated_at)
VALUES(?,?,?,?, 'pending', ?, ?)
ON CONFLICT(mission_id, asset, face) DO UPDATE SET
  priority=excluded.priority,
  reason=excluded.reason,
  updated_at=excluded.updated_at
WHERE zh_frontier.state='pending'`,
			missionID, it.asset, it.face, priority, reason, now)
		if err != nil {
			return added, fmt.Errorf("zhaoheng: 写 frontier 失败: %w", err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added++
		}
	}
	return added, nil
}

// NextFrontier 取优先级最高的 pending 项（同优先级按 asset 字典序，保证确定性）。
func (s *Store) NextFrontier(ctx context.Context, missionID string) (*FrontierItem, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT mission_id, asset, face, priority, state, reason FROM zh_frontier
WHERE mission_id=? AND state='pending'
ORDER BY priority DESC, asset ASC, face ASC LIMIT 1`, missionID)
	var f FrontierItem
	if err := row.Scan(&f.MissionID, &f.Asset, &f.Face, &f.Priority, &f.State, &f.Reason); err != nil {
		return nil, err
	}
	return &f, nil
}

// ClaimFrontier 把某一项标为 claimed（一轮开始时调用，避免同一项被并行两轮重复打）。
func (s *Store) ClaimFrontier(ctx context.Context, missionID, asset, face string) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE zh_frontier SET state='claimed', updated_at=? WHERE mission_id=? AND asset=? AND face=? AND state='pending'`,
		ts(time.Now().UTC()), missionID, asset, face)
	return err
}

// SettleFrontier 一轮结束后更新该项结局（done/dropped/pending 回退）。
func (s *Store) SettleFrontier(ctx context.Context, missionID, asset, face, state, reason string) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE zh_frontier SET state=?, reason=?, updated_at=? WHERE mission_id=? AND asset=? AND face=?`,
		state, reason, ts(time.Now().UTC()), missionID, asset, face)
	return err
}

// FrontierStats 返回某个 mission 的前沿统计（用于观测与交接）。
func (s *Store) FrontierStats(ctx context.Context, missionID string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT state, COUNT(*) FROM zh_frontier WHERE mission_id=? GROUP BY state`, missionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}
