package zhaoheng

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// 无人值守 8 小时最怕"打完一晚上，早上不知道它干了什么"。
// 这里把每一轮的结果落到 mission 专属目录，形成一份**追加式报告**：
//
//	<root>/zh-missions/<missionID>/
//	  MISSION.md          逐轮追加：时间 / 资产 / 面 / 结论 / 证据路径 / 下一步
//	  FRONTIER.json       当前前沿快照（哪些面还 open/blocked）
//	  HANDOFF-<seq>.json  交接档
//
// 口径：**只追加不改写**（MISSION.md），便于人工事后核对与当交付物用。

// RoundReport 是一轮的结构化摘要。
type RoundReport struct {
	Seq         int       `json:"seq"`
	Time        time.Time `json:"time"`
	RunID       string    `json:"run_id"`
	Asset       string    `json:"asset,omitempty"`
	Face        string    `json:"face,omitempty"`
	Outcome     string    `json:"outcome"`
	Summary     string    `json:"summary"`
	Evidence    []string  `json:"evidence,omitempty"`
	NextActions []string  `json:"next_actions,omitempty"`
	Note        string    `json:"note,omitempty"`
}

// MissionRoot 返回 mission 产物根目录（相对平台根目录的 tmp/workspace 下）。
func MissionRoot(baseDir, missionID string) string {
	base := strings.TrimSpace(baseDir)
	if base == "" {
		base = filepath.Join("tmp", "workspace")
	}
	return filepath.Join(base, "zh-missions", sanitizeSegment(missionID))
}

func sanitizeSegment(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-_ .@", r) {
			return r
		}
		return '-'
	}, s)
	// 分隔符已被替换成 '-'，但 ".." 片段仍可能残留（如 "../../etc/passwd" → "..-..-etc-passwd"）。
	// 单段目录名里出现 ".." 既无意义又容易误导审计，一律折叠掉。
	for strings.Contains(s, "..") {
		s = strings.ReplaceAll(s, "..", "-")
	}
	s = strings.Trim(s, " .-")
	if s == "" {
		return "unknown"
	}
	r := []rune(s)
	if len(r) > 180 {
		s = string(r[:180])
	}
	return s
}

// AppendRoundReport 把一轮结果追加到 MISSION.md；首次写入时生成表头。
func AppendRoundReport(baseDir, missionID string, objective string, r RoundReport) (string, error) {
	if strings.TrimSpace(missionID) == "" {
		return "", fmt.Errorf("zhaoheng: missionID 为空")
	}
	dir := MissionRoot(baseDir, missionID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("zhaoheng: 建 mission 目录失败: %w", err)
	}
	path := filepath.Join(dir, "MISSION.md")
	_, statErr := os.Stat(path)
	header := ""
	if os.IsNotExist(statErr) {
		header = fmt.Sprintf("# 昭衡 mission 报告 · %s\n\n- 目标：%s\n- 起始时间：%s\n\n> 本文件由平台逐轮**追加**，只增不改。每轮含时间、目标面、结论、证据绝对路径、下一步。\n\n---\n",
			missionID, strings.TrimSpace(objective), time.Now().Format(time.RFC3339))
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("\n## 第 %d 轮 · %s\n\n", r.Seq, r.Time.Format("2006-01-02 15:04:05")))
	sb.WriteString(fmt.Sprintf("- 结论：**%s**\n", r.Outcome))
	if r.Asset != "" || r.Face != "" {
		sb.WriteString(fmt.Sprintf("- 目标面：`%s` / `%s`\n", r.Asset, r.Face))
	}
	if r.RunID != "" {
		sb.WriteString(fmt.Sprintf("- run：`%s`\n", r.RunID))
	}
	if s := strings.TrimSpace(r.Summary); s != "" {
		sb.WriteString("\n**摘要**\n\n" + s + "\n")
	}
	if len(r.Evidence) > 0 {
		sb.WriteString("\n**证据**\n\n")
		for _, e := range r.Evidence {
			sb.WriteString("- `" + strings.TrimSpace(e) + "`\n")
		}
	}
	if len(r.NextActions) > 0 {
		sb.WriteString("\n**下一步**\n\n")
		for _, n := range r.NextActions {
			sb.WriteString("- " + strings.TrimSpace(n) + "\n")
		}
	}
	if n := strings.TrimSpace(r.Note); n != "" {
		sb.WriteString("\n> " + n + "\n")
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return "", fmt.Errorf("zhaoheng: 打开报告失败: %w", err)
	}
	defer f.Close()
	if _, err := f.WriteString(header + sb.String()); err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("zhaoheng: 关闭报告失败: %w", err)
	}
	return path, nil
}

// WriteJSONFile 把任意快照落到 mission 目录（前沿 / 交接档）。
func WriteJSONFile(baseDir, missionID, name string, v interface{}) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || filepath.IsAbs(name) ||
		filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("zhaoheng: 非法快照文件名 %q", name)
	}
	dir := MissionRoot(baseDir, missionID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		return "", err
	}
	return path, nil
}
