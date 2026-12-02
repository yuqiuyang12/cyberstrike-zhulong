package zhaoheng

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"
)

// 无人值守自动排轮（8 小时那种）。
//
// 设计（对齐 agent-autoloop 的 timers + 我们自己的租约）：
//   - 只扫 zh_missions 里 state=running 的 mission；
//   - 距上一轮结束超过 interval 才排下一轮；
//   - mission 过了 deadline / 达到轮数上限 → 不再排（交给安全阀收口）；
//   - 排轮只是"调用注入的 runner"，本包不碰 HTTP、不碰模型，方便单测。

// AutoLoopOptions 控制排轮节奏。
type AutoLoopOptions struct {
	Interval  time.Duration // 两轮之间的最小间隔
	MaxRounds int           // 单 mission 总轮数上限
	MaxHours  float64       // 单 mission 总时长上限（0 = 用 deadline）
	Now       func() time.Time
}

// AutoRunner 由平台注入：跑一轮，返回错误表示本轮没跑起来。
type AutoRunner func(ctx context.Context, mission Mission, seq int) error

// DueMissions 返回当前应该排下一轮的 mission。
//
// SQL 侧只做粗筛（state=running），精筛在 Go 里做，便于单测与打日志。
func (s *Store) DueMissions(ctx context.Context, interval time.Duration, maxRounds int, now time.Time) ([]Mission, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("zhaoheng: store 未初始化")
	}
	if interval <= 0 {
		interval = 20 * time.Minute
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT m.id, m.conversation_id, m.objective, m.deadline_at, m.created_at
FROM zh_missions m
WHERE m.state = 'running'`)
	if err != nil {
		return nil, fmt.Errorf("zhaoheng: 扫描 mission 失败: %w", err)
	}

	var missions []Mission
	for rows.Next() {
		var m Mission
		var deadline, created string
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.Objective, &deadline, &created); err != nil {
			_ = rows.Close()
			return nil, err
		}
		m.DeadlineAt = parseTS(deadline)
		m.CreatedAt = parseTS(created)
		m.UpdatedAt = m.CreatedAt
		missions = append(missions, m)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	// 必须先关闭上面的结果集，再查轮次统计：SQLite 在单连接配置下不支持
	// 一边遍历 rows 一边对同一连接发起 QueryRow，否则会等待自身而卡死。
	out := make([]Mission, 0, len(missions))
	for _, m := range missions {
		if !m.DeadlineAt.IsZero() && now.After(m.DeadlineAt) {
			continue // 过点不再排
		}
		var lastFinished string
		var total int
		if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*), COALESCE(MAX(finished_at),'') FROM zhulong_runs WHERE conversation_id=?`, m.ConversationID).
			Scan(&total, &lastFinished); err != nil {
			// 统计不可用时 fail-closed：不能把"未知历史"当成零轮而继续自动排任务。
			return nil, fmt.Errorf("zhaoheng: 读取会话轮次统计失败: %w", err)
		}
		if maxRounds > 0 && total >= maxRounds {
			continue
		}
		if lf := parseTS(lastFinished); !lf.IsZero() && now.Sub(lf) < interval {
			continue // 间隔没到
		}
		out = append(out, m)
	}
	return out, nil
}

// StartAutoLoop 启动自动排轮循环。
//
// 安全约束：只有 zh_missions.state=running 才会被排；mission 一旦被安全阀置
// stopped/paused，这里自然不再触发（不需要额外判断）。
func StartAutoLoop(store *Store, opts AutoLoopOptions, runner AutoRunner, logger *zap.Logger) {
	if store == nil || runner == nil {
		return
	}
	if opts.Interval <= 0 {
		opts.Interval = 20 * time.Minute
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	tick := opts.Interval / 4
	if tick < 30*time.Second {
		tick = 30 * time.Second
	}

	go func() {
		ticker := time.NewTicker(tick)
		defer ticker.Stop()
		for range ticker.C {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			due, err := store.DueMissions(ctx, opts.Interval, opts.MaxRounds, nowFn())
			cancel()
			if err != nil {
				if logger != nil {
					logger.Warn("zhulong 自动排轮扫描失败", zap.Error(err))
				}
				continue
			}
			for _, m := range due {
				rctx, rcancel := context.WithTimeout(context.Background(), 60*time.Minute)
				err := runner(rctx, m, 0)
				rcancel()
				if err != nil && logger != nil {
					logger.Warn("zhulong 自动排轮执行失败",
						zap.String("missionId", m.ID), zap.Error(err))
				} else if logger != nil {
					logger.Info("zhulong 自动排轮已触发一轮",
						zap.String("missionId", m.ID), zap.String("conversationId", m.ConversationID))
				}
			}
		}
	}()
}
