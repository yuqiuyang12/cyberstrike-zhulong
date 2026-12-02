// Package zhaoheng 实现「昭衡（Zhaoheng）」——无人值守长任务闭环。
//
// 与烛龙（zhulong）的关系：**同一个 kernel，不同 profile**。
//   - 烛龙：人发起、人喊停；一轮 60 步/25 分钟，到点收口等下一句。
//   - 昭衡：mission 驱动；自己从台账算"下一步打哪"，一轮跑完继续排下一轮，直到触阀。
//
// 本包只负责"状态与决策"（mission / frontier / handoff + 确定性选面），
// 执行仍复用 internal/zhulong 的回执契约与 internal/loop2 的执行体。
package zhaoheng

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Store 是昭衡的持久化入口；只新增自己的表（zh_*），不改平台既有表。
type Store struct {
	db *sql.DB
}

// NewStore 用平台已有的 *sql.DB 构造。
func NewStore(db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, fmt.Errorf("zhaoheng: db 为空")
	}
	return &Store{db: db}, nil
}

// SchemaSQL 是昭衡的全部建表语句（幂等）。
const SchemaSQL = `
CREATE TABLE IF NOT EXISTS zh_missions (
  id              TEXT PRIMARY KEY,
  conversation_id TEXT NOT NULL,
  project_id      TEXT NOT NULL DEFAULT '',
  objective       TEXT NOT NULL,
  scope_json      TEXT NOT NULL DEFAULT '[]',
  budget_json     TEXT NOT NULL DEFAULT '{}',
  state           TEXT NOT NULL DEFAULT 'running',   -- running | paused | done | stopped
  stop_reason     TEXT NOT NULL DEFAULT '',
  deadline_at     TEXT NOT NULL DEFAULT '',
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS ix_zh_missions_state ON zh_missions(state, created_at DESC);

CREATE TABLE IF NOT EXISTS zh_frontier (
  mission_id TEXT NOT NULL,
  asset      TEXT NOT NULL,
  face       TEXT NOT NULL,
  priority   INTEGER NOT NULL DEFAULT 0,
  state      TEXT NOT NULL DEFAULT 'pending',   -- pending | claimed | done | dropped
  reason     TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL,
  PRIMARY KEY (mission_id, asset, face)
);

CREATE INDEX IF NOT EXISTS ix_zh_frontier_pick
  ON zh_frontier(mission_id, state, priority DESC, asset);

CREATE TABLE IF NOT EXISTS zh_handoffs (
  id         TEXT PRIMARY KEY,
  mission_id TEXT NOT NULL,
  seq        INTEGER NOT NULL DEFAULT 0,
  done_json  TEXT NOT NULL DEFAULT '[]',
  todo_json  TEXT NOT NULL DEFAULT '[]',
  evidence_json TEXT NOT NULL DEFAULT '[]',
  note       TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS ix_zh_handoffs_mission
  ON zh_handoffs(mission_id, created_at DESC);

CREATE TABLE IF NOT EXISTS zh_round_progress (
  run_id     TEXT PRIMARY KEY,
  mission_id TEXT NOT NULL,
  max_rung   INTEGER NOT NULL DEFAULT 0,
  exploited  INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_zh_round_progress_mission ON zh_round_progress(mission_id, created_at);
`

// EnsureSchema 幂等建表。
func (s *Store) EnsureSchema(ctx context.Context) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("zhaoheng: store 未初始化")
	}
	if _, err := s.db.ExecContext(ctx, SchemaSQL); err != nil {
		return fmt.Errorf("zhaoheng: 建表失败: %w", err)
	}
	return nil
}

const tsLayout = time.RFC3339Nano

func ts(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(tsLayout)
}

func parseTS(v string) time.Time {
	if v == "" {
		return time.Time{}
	}
	if t, err := time.Parse(tsLayout, v); err == nil {
		return t
	}
	return time.Time{}
}

// Mission 是一次无人值守长任务。
type Mission struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversation_id"`
	ProjectID      string    `json:"project_id"`
	Objective      string    `json:"objective"`
	Scope          []string  `json:"scope"`
	State          string    `json:"state"`
	StopReason     string    `json:"stop_reason"`
	DeadlineAt     time.Time `json:"deadline_at"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// FrontierItem 是"下一步该打哪个资产的哪个面"。
type FrontierItem struct {
	MissionID string `json:"mission_id"`
	Asset     string `json:"asset"`
	Face      string `json:"face"`
	Priority  int    `json:"priority"`
	State     string `json:"state"`
	Reason    string `json:"reason"`
}

// Handoff 是到点/换人时的交接档。
type Handoff struct {
	ID        string    `json:"id"`
	MissionID string    `json:"mission_id"`
	Seq       int       `json:"seq"`
	Done      []string  `json:"done"`
	Todo      []string  `json:"todo"`
	Evidence  []string  `json:"evidence"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

// MissionState 取值。
const (
	MissionRunning = "running"
	MissionPaused  = "paused"
	MissionDone    = "done"
	MissionStopped = "stopped"
)

// CreateMission 建一条 mission。
func (s *Store) CreateMission(ctx context.Context, m *Mission) error {
	if m == nil || strings.TrimSpace(m.ID) == "" {
		return fmt.Errorf("zhaoheng: mission id 为空")
	}
	if m.State == "" {
		m.State = MissionRunning
	}
	now := time.Now().UTC()
	if m.CreatedAt.IsZero() {
		m.CreatedAt = now
	}
	m.UpdatedAt = now
	scope, _ := json.Marshal(m.Scope)
	_, err := s.db.ExecContext(ctx, `
INSERT INTO zh_missions(id, conversation_id, project_id, objective, scope_json, budget_json, state,
                        stop_reason, deadline_at, created_at, updated_at)
VALUES(?,?,?,?,?,'{}',?,'',?,?,?)
ON CONFLICT(id) DO UPDATE SET objective=excluded.objective, scope_json=excluded.scope_json,
                              updated_at=excluded.updated_at
-- 注意：**不覆盖 state**。否则每轮新建都会把已 stopped/paused 的 mission 重新激活，
-- 安全阀会被"复活"，无人值守就变成会跑不会停。`,
		m.ID, m.ConversationID, m.ProjectID, m.Objective, string(scope), m.State,
		ts(m.DeadlineAt), ts(m.CreatedAt), ts(m.UpdatedAt))
	if err != nil {
		return fmt.Errorf("zhaoheng: 建 mission 失败: %w", err)
	}
	return nil
}

// GetMission 读 mission。
func (s *Store) GetMission(ctx context.Context, id string) (*Mission, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, conversation_id, project_id, objective, scope_json, state, stop_reason,
       deadline_at, created_at, updated_at FROM zh_missions WHERE id=?`, id)
	var m Mission
	var scope, deadline, created, updated string
	if err := row.Scan(&m.ID, &m.ConversationID, &m.ProjectID, &m.Objective, &scope, &m.State,
		&m.StopReason, &deadline, &created, &updated); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(scope), &m.Scope)
	m.DeadlineAt = parseTS(deadline)
	m.CreatedAt = parseTS(created)
	m.UpdatedAt = parseTS(updated)
	return &m, nil
}

// ActiveMissionForConversation 取会话当前未结束的 mission（续跑用）。
func (s *Store) ActiveMissionForConversation(ctx context.Context, conversationID string) (*Mission, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, conversation_id, project_id, objective, scope_json, state, stop_reason,
       deadline_at, created_at, updated_at
FROM zh_missions WHERE conversation_id=? AND state IN (?,?) ORDER BY created_at DESC LIMIT 1`,
		conversationID, MissionRunning, MissionPaused)
	var m Mission
	var scope, deadline, created, updated string
	if err := row.Scan(&m.ID, &m.ConversationID, &m.ProjectID, &m.Objective, &scope, &m.State,
		&m.StopReason, &deadline, &created, &updated); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(scope), &m.Scope)
	m.DeadlineAt = parseTS(deadline)
	m.CreatedAt = parseTS(created)
	m.UpdatedAt = parseTS(updated)
	return &m, nil
}

// StopMission 结束 mission 并记录原因。
func (s *Store) StopMission(ctx context.Context, id, state, reason string) error {
	if state == "" {
		state = MissionStopped
	}
	_, err := s.db.ExecContext(ctx, `UPDATE zh_missions SET state=?, stop_reason=?, updated_at=? WHERE id=?`,
		state, reason, ts(time.Now().UTC()), id)
	return err
}

// RunStats 是某会话自某时刻以来的轮次统计（成本阀/熔断阀/增量阀的输入）。
type RunStats struct {
	Total             int
	ConsecutiveFailed int
	ConsecutiveNoGain int
}

// StatsSince 统计 since 之后该会话的 run 情况（只看终态）。
// ConsecutiveFailed：最近连续 failed 的轮数；ConsecutiveNoGain：最近连续 failed/nothing 的轮数。
func (s *Store) StatsSince(ctx context.Context, conversationID string, since time.Time) (RunStats, error) {
	var out RunStats
	rows, err := s.db.QueryContext(ctx, `
SELECT state, COALESCE(receipt_json,'') FROM zhulong_runs
WHERE conversation_id=? AND created_at>=? ORDER BY created_at DESC LIMIT 30`,
		conversationID, ts(since))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	first := true
	failStreakDone, gainStreakDone := false, false
	for rows.Next() {
		var state, receipt string
		if err := rows.Scan(&state, &receipt); err != nil {
			return out, err
		}
		out.Total++
		if first {
			first = false
		}
		// 只统计"已收口"的轮次作为连续段
		if !failStreakDone {
			if state == "failed" {
				out.ConsecutiveFailed++
			} else if state != "running" && state != "queued" && state != "unknown" {
				failStreakDone = true
			}
		}
		if !gainStreakDone {
			if state == "failed" || state == "nothing" {
				out.ConsecutiveNoGain++
			} else if state != "running" && state != "queued" && state != "unknown" {
				gainStreakDone = true
			}
		}
	}
	return out, rows.Err()
}

// —— M1.1(2026-11-05)：链进度台账（防"结束就发继续"的空转）——
//
// 背景：昭衡原来只把 failed/nothing 算"无增量"，而烛龙/昭衡的轮次绝大多数以
// continue_pending 收口 —— 这种轮次在旧口径里算"有增量"，于是会出现「轮轮都继续、
// rung 却一直停在原地」的空转（实测 5 轮 max_rung 恒为 3）。
// 这里按"每轮结束时的最深 rung + 已打穿链数"记账，连续 N 轮两者都没涨就判空转。

// RoundProgress 是一轮的进度快照。
type RoundProgress struct {
	RunID     string
	MissionID string
	MaxRung   int
	Exploited int
	CreatedAt string
}

// RecordRoundProgress 记录一轮结束时的链进度（幂等：同 run_id 覆盖）。
func (s *Store) RecordRoundProgress(ctx context.Context, missionID, runID string, maxRung, exploited int) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("zhaoheng: store 未初始化")
	}
	if strings.TrimSpace(runID) == "" || strings.TrimSpace(missionID) == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO zh_round_progress(run_id, mission_id, max_rung, exploited, created_at)
VALUES(?,?,?,?,?)
ON CONFLICT(run_id) DO UPDATE SET max_rung=excluded.max_rung, exploited=excluded.exploited`,
		strings.TrimSpace(runID), strings.TrimSpace(missionID), maxRung, exploited, ts(time.Now().UTC()))
	return err
}

// NoProgressStreak 返回"连续没有涨进"的轮数（最深 rung 与已打穿链数都没变的连续轮数）。
func (s *Store) NoProgressStreak(ctx context.Context, missionID string) int {
	if s == nil || s.db == nil {
		return 0
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT max_rung, exploited FROM zh_round_progress
WHERE mission_id=? ORDER BY rowid DESC LIMIT 12`, strings.TrimSpace(missionID))
	if err != nil {
		return 0
	}
	defer rows.Close()
	type snap struct{ rung, expl int }
	var snaps []snap
	for rows.Next() {
		var x snap
		if err := rows.Scan(&x.rung, &x.expl); err != nil {
			return 0
		}
		snaps = append(snaps, x)
	}
	if len(snaps) < 2 {
		return 0
	}
	// 从最近一轮往前数：只要"rung 不升且 exploited 不增"，就算一轮无进展。
	streak := 0
	bestRung, bestExpl := snaps[0].rung, snaps[0].expl
	for _, prev := range snaps[1:] {
		if prev.rung > bestRung || prev.expl > bestExpl {
			break
		}
		streak++
	}
	return streak
}

// ChainProgress 取该会话的链进度（最深 rung / 已打穿链数）。zl_chains 不存在时返回 0（降级）。
func (s *Store) ChainProgress(ctx context.Context, convID string) (maxRung, exploited int) {
	if s == nil || s.db == nil || strings.TrimSpace(convID) == "" {
		return 0, 0
	}
	err := s.db.QueryRowContext(ctx, `
SELECT COALESCE(MAX(rung),0), COALESCE(SUM(CASE WHEN state='exploited' THEN 1 ELSE 0 END),0)
FROM zl_chains WHERE conversation_id=?`, strings.TrimSpace(convID)).Scan(&maxRung, &exploited)
	if err != nil {
		return 0, 0
	}
	return maxRung, exploited
}

// ConversationIDOfMission 取 mission 对应的会话（settle 记进度用）。
func (s *Store) ConversationIDOfMission(ctx context.Context, missionID string) string {
	if s == nil || s.db == nil {
		return ""
	}
	var cid string
	_ = s.db.QueryRowContext(ctx, `SELECT conversation_id FROM zh_missions WHERE id=?`, strings.TrimSpace(missionID)).Scan(&cid)
	return strings.TrimSpace(cid)
}
