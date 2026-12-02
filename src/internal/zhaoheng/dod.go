package zhaoheng

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// DefinitionOfDone（完成判据）——无人值守最关键的一块。
//
// 现状问题：终止靠"前沿空 / 连续无增量 / 满轮数"这些**过程指标**，
// 所以模型可以在浅扫一遍后自称完成。这里给 mission 一个**可计算的验收判据**：
//   - 每面覆盖率、每面证据条数、高危发现数、轮数与时长上限
// 只有全部满足才允许 outcome=done；否则即使模型说 done，也会被打回继续跑。
//
// 参考：Claude Code 的"压缩后回注约束"、ARTEX 的 prove_goal、sapper 的 noop 判据。

type DoD struct {
	// FaceCoverageRatio：每个面"done 行数 / 总行数"要达到的比例（0-1）。
	FaceCoverageRatio float64 `json:"face_coverage_ratio"`
	// MinEvidencePerFace：每个面至少有 N 行带证据引用。
	MinEvidencePerFace int `json:"min_evidence_per_face"`
	// MinHighFindings：高危（high+critical）发现数下限。
	MinHighFindings int `json:"min_high_findings"`
	// —— M1.1(2026-11-05 v3)：链口径。覆盖面只是地板，能不能算"深度完成"看链。 ——
	// MinExploitedChains：至少要打穿(exploited)几条链（默认 1）。
	MinExploitedChains int `json:"min_exploited_chains"`
	// MinChainRung：最深链至少要到的台阶（默认 3 = 写入；纯展示型目标可调到 2）。
	MinChainRung int `json:"min_chain_rung"`
	// RequireChainAnchored：要求至少一条链锚定目标自身模型（hypothesis_type/target_model_ref）。
	RequireChainAnchored bool `json:"require_chain_anchored"`
	// MaxRounds / MaxHours：过程上限，触顶即视为"时间用尽"，不是"完成"。
	MaxRounds int     `json:"max_rounds"`
	MaxHours  float64 `json:"max_hours"`
}

// DefaultDoD 是深测缺省判据。
func DefaultDoD() DoD {
	return DoD{
		FaceCoverageRatio:    0.5, // v3：面是地板（原来 0.8 是"目标"，会把任务变成八股扫面）
		MinEvidencePerFace:   1,
		MinHighFindings:      0, // v3：高危数不作为完成判据（信息泄露类项目可能确实没有 high）
		MinExploitedChains:   1,
		MinChainRung:         3,
		RequireChainAnchored: true,
		MaxRounds:            24,
		MaxHours:             8,
	}
}

// DoDItem 是一条判据的当前进度。
type DoDItem struct {
	Key     string `json:"key"`
	Desc    string `json:"desc"`
	Current string `json:"current"`
	Target  string `json:"target"`
	Met     bool   `json:"met"`
}

// DoDProgress 是全部判据的评估结果。
type DoDProgress struct {
	Items []DoDItem `json:"items"`
	Met   bool      `json:"met"`
}

// Unmet 返回未达成的判据（用于生成"还差什么"）。
func (p DoDProgress) Unmet() []DoDItem {
	var out []DoDItem
	for _, it := range p.Items {
		if !it.Met {
			out = append(out, it)
		}
	}
	return out
}

// EvaluateDoD 用台账 + 漏洞库 + 轮次做一次评估。
// 任何查询失败都按"未达成"处理（宁可多跑一轮，不可误判完成）。
func (s *Store) EvaluateDoD(ctx context.Context, conversationID string, dod DoD, rounds int, elapsed time.Duration) DoDProgress {
	if dod.FaceCoverageRatio <= 0 {
		dod = DefaultDoD()
	}
	progress := DoDProgress{}

	// 每面覆盖率 + 每面证据数
	type faceStat struct{ total, done, evid int }
	stats := map[string]*faceStat{}
	rows, err := s.db.QueryContext(ctx, `
SELECT face,
       COUNT(*) AS total,
       SUM(CASE WHEN state='done' THEN 1 ELSE 0 END) AS done_n,
       SUM(CASE WHEN COALESCE(evidence_ref,'')<>'' THEN 1 ELSE 0 END) AS evid_n
FROM asset_coverage WHERE conversation_id=? GROUP BY face`, conversationID)
	if err == nil {
		for rows.Next() {
			var face string
			var total, done, evid int
			if err := rows.Scan(&face, &total, &done, &evid); err != nil {
				continue
			}
			stats[face] = &faceStat{total: total, done: done, evid: evid}
		}
		_ = rows.Close()
	}

	faces := []string{"port", "path", "param", "auth", "cve"}
	allCovered := true
	allEvid := true
	var coverDesc, evidDesc []string
	for _, f := range faces {
		st := stats[f]
		if st == nil || st.total == 0 {
			allCovered = false
			allEvid = false
			coverDesc = append(coverDesc, f+"=0%")
			evidDesc = append(evidDesc, f+"=0")
			continue
		}
		ratio := float64(st.done) / float64(st.total)
		if ratio < dod.FaceCoverageRatio {
			allCovered = false
		}
		if st.evid < dod.MinEvidencePerFace {
			allEvid = false
		}
		coverDesc = append(coverDesc, fmt.Sprintf("%s=%.0f%%(%d/%d)", f, ratio*100, st.done, st.total))
		evidDesc = append(evidDesc, fmt.Sprintf("%s=%d", f, st.evid))
	}
	progress.Items = append(progress.Items, DoDItem{
		Key: "face_coverage", Desc: "每面覆盖率",
		Current: strings.Join(coverDesc, " "),
		Target:  fmt.Sprintf("≥%.0f%%", dod.FaceCoverageRatio*100), Met: allCovered,
	})
	progress.Items = append(progress.Items, DoDItem{
		Key: "face_evidence", Desc: "每面证据条数",
		Current: strings.Join(evidDesc, " "),
		Target:  fmt.Sprintf("≥%d 条/面", dod.MinEvidencePerFace), Met: allEvid,
	})

	// 高危发现数
	highN := 0
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM vulnerabilities WHERE conversation_id=? AND severity IN ('high','critical')`,
		conversationID).Scan(&highN); err != nil {
		highN = 0
	}
	progress.Items = append(progress.Items, DoDItem{
		Key: "high_findings", Desc: "高危发现数",
		Current: fmt.Sprintf("%d", highN), Target: fmt.Sprintf("≥%d", dod.MinHighFindings),
		Met: highN >= dod.MinHighFindings,
	})

	// 过程上限（不是"完成"，但必须能被看见）
	if dod.MaxRounds > 0 {
		progress.Items = append(progress.Items, DoDItem{
			Key: "rounds", Desc: "已用轮数",
			Current: fmt.Sprintf("%d", rounds), Target: fmt.Sprintf("≤%d", dod.MaxRounds),
			Met: rounds < dod.MaxRounds,
		})
	}
	if dod.MaxHours > 0 {
		progress.Items = append(progress.Items, DoDItem{
			Key: "elapsed", Desc: "已用时长",
			Current: fmt.Sprintf("%.1fh", elapsed.Hours()), Target: fmt.Sprintf("≤%.0fh", dod.MaxHours),
			Met: elapsed.Hours() < dod.MaxHours,
		})
	}

	// M1.1(2026-11-05)：链口径 —— 深度看"打穿了几条链、最深到哪一阶"，不看扫了多少面。
	// 防死锁：目标确实没有任何中/高危确认漏洞、也没有任何链时，链判据自动视为满足（纯侦察任务）。
	vulnN := 0
	_ = s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM vulnerabilities WHERE conversation_id=?
  AND severity IN ('critical','high','medium') AND COALESCE(status,'')<>'fixed'`, conversationID).Scan(&vulnN)
	chainTotal, chainOpen, chainExploited, chainDepth, chainSpecific := 0, 0, 0, 0, 0
	{
		row := s.db.QueryRowContext(ctx, `
SELECT COUNT(*),
       SUM(CASE WHEN state='open' THEN 1 ELSE 0 END),
       SUM(CASE WHEN state='exploited' THEN 1 ELSE 0 END),
       COALESCE(MAX(rung),0),
       SUM(CASE WHEN COALESCE(target_model_ref,'')<>'' OR hypothesis_type IN ('business-logic','own-code','own-contract','diff-probe') THEN 1 ELSE 0 END)
FROM zl_chains WHERE conversation_id=?`, conversationID)
		var openN, expN, specN interface{}
		if err := row.Scan(&chainTotal, &openN, &expN, &chainDepth, &specN); err == nil {
			chainOpen = anyInt(openN)
			chainExploited = anyInt(expN)
			chainSpecific = anyInt(specN)
		} else {
			chainTotal = 0
		}
	}
	noWork := vulnN == 0 && chainTotal == 0
	minExp := dod.MinExploitedChains
	if minExp <= 0 {
		minExp = 1
	}
	minRung := dod.MinChainRung
	if minRung <= 0 {
		minRung = 3
	}
	progress.Items = append(progress.Items,
		DoDItem{
			Key: "chains_open", Desc: "未收口链数",
			Current: fmt.Sprintf("%d", chainOpen), Target: "=0",
			Met: noWork || chainOpen == 0,
		},
		DoDItem{
			Key: "chains_exploited", Desc: "已打穿链数",
			Current: fmt.Sprintf("%d", chainExploited), Target: fmt.Sprintf("≥%d", minExp),
			Met: noWork || chainExploited >= minExp,
		},
		DoDItem{
			Key: "chain_depth", Desc: "最深链台阶",
			Current: fmt.Sprintf("%d", chainDepth), Target: fmt.Sprintf("≥%d", minRung),
			Met: noWork || chainDepth >= minRung,
		},
		DoDItem{
			Key: "chain_anchored", Desc: "锚定目标模型的链",
			Current: fmt.Sprintf("%d", chainSpecific), Target: "≥1",
			Met: noWork || !dod.RequireChainAnchored || chainSpecific >= 1,
		},
	)

	progress.Met = true
	for _, it := range progress.Items {
		if !it.Met {
			progress.Met = false
			break
		}
	}
	return progress
}

// RenderDoD 渲染成注入上下文的话（每轮开头让模型看到"还差什么"）。
//
// 2026-11-05 v2 口径（用户裁定）：判据只是**地板**。完成的判据长在"覆盖面"上，
// 但深度长在"链"上——所以未达标时明确指向"推链/建目标模型"，而不是"回去补覆盖数字"。
func RenderDoD(p DoDProgress) string {
	var sb strings.Builder
	sb.WriteString("## 完成判据 vs 当前进度\n")
	for _, it := range p.Items {
		mark := "❌"
		if it.Met {
			mark = "✅"
		}
		sb.WriteString(fmt.Sprintf("- %s %s：%s（要求 %s）\n", mark, it.Desc, it.Current, it.Target))
	}
	if p.Met {
		sb.WriteString("\n**判据已满足**（地板到了）：这只说明「可以交」，不说明「该交」。")
		sb.WriteString("收口前还要过链：open 链=0、至少一条链锚定目标自身、deliver_gate=GATE=PASS；")
		sb.WriteString("任一不满足就继续推链，或带拦截报文 zl_chain_close(blocked)。\n")
	} else {
		sb.WriteString("\n**判据未满足**：本轮不能交 done。但**不要**只回去补覆盖率数字——")
		sb.WriteString("先把已完成面里确认的线索推进成链（zl_chain_list → zl_chain_attempt → zl_chain_close），")
		sb.WriteString("只有当前链完全推不动（同台阶连续 3 个变体无增量）时才回头补面，补完立刻回到链。\n")
	}
	return sb.String()
}

// anyInt 把 sql 扫描出来的 interface{}(可能是 int64/nil)安全转成 int。
func anyInt(v interface{}) int {
	switch n := v.(type) {
	case int64:
		return int(n)
	case int:
		return n
	case float64:
		return int(n)
	default:
		return 0
	}
}
