package zhaoheng

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMissionRootContainsUntrustedMissionID(t *testing.T) {
	base := t.TempDir()
	for _, id := range []string{"../../escape", `..\\escape`, ".", "..", "正常/mission", "name:stream"} {
		root := MissionRoot(base, id)
		rel, err := filepath.Rel(base, root)
		if err != nil {
			t.Fatalf("Rel(%q): %v", id, err)
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Fatalf("mission id %q escaped base: %s", id, root)
		}
	}
}

func TestWriteJSONFileRejectsPathTraversal(t *testing.T) {
	base := t.TempDir()
	for _, name := range []string{"", ".", "..", "../escape.json", `..\\escape.json`, "/tmp/escape.json"} {
		if _, err := WriteJSONFile(base, "mission-1", name, map[string]string{"x": "y"}); err == nil {
			t.Fatalf("name %q should be rejected", name)
		}
	}
	path, err := WriteJSONFile(base, "mission-1", "frontier.json", map[string]string{"x": "y"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestAppendRoundReportAppendsWithoutRewriting(t *testing.T) {
	base := t.TempDir()
	for i := 1; i <= 2; i++ {
		if _, err := AppendRoundReport(base, "mission-1", "objective", RoundReport{
			Seq: i, Time: time.Unix(int64(i), 0), RunID: "run-1", Outcome: "continue",
		}); err != nil {
			t.Fatal(err)
		}
	}
	body, err := os.ReadFile(filepath.Join(MissionRoot(base, "mission-1"), "MISSION.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if strings.Count(text, "# 昭衡 mission 报告") != 1 || !strings.Contains(text, "## 第 1 轮") || !strings.Contains(text, "## 第 2 轮") {
		t.Fatalf("unexpected report:\n%s", text)
	}
}
