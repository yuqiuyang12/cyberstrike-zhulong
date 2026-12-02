package zhulong

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnresolvableEvidenceRefs(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "req.txt")
	if err := os.WriteFile(existing, []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	missing := filepath.Join(dir, "nope.txt")
	uriPath := filepath.ToSlash(missing)
	if filepath.VolumeName(missing) != "" && !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	missingURI := (&url.URL{Scheme: "file", Path: uriPath + "3"}).String()
	refs := []string{
		existing,                  // 存在 → 可复核
		"https://example.com/a",   // URL → 离线不判
		"exec://123",              // 其它 scheme → 不判
		"file://" + existing,      // file:// 存在 → 可复核
		missing,                   // 不存在 → 不可复核
		"file://" + missing + "2", // file:// 不存在 → 不可复核
		missingURI,                // 标准 file URI（Windows 为 file:///C:/...）→ 不可复核
		"  ",                      // 空 → 忽略
	}
	bad := UnresolvableEvidenceRefs(refs)
	if len(bad) != 3 {
		t.Fatalf("bad=%v want 3 条", bad)
	}
	for _, b := range bad {
		if b != missing && b != "file://"+missing+"2" && b != missingURI {
			t.Fatalf("误判不可复核: %q", b)
		}
	}
	if !looksLikeEvidenceRef(existing) {
		t.Fatalf("平台绝对路径应被识别为证据引用: %q", existing)
	}
}

func TestUnresolvableEvidenceRefsNil(t *testing.T) {
	if bad := UnresolvableEvidenceRefs(nil); len(bad) != 0 {
		t.Fatalf("nil refs 应返回空: %v", bad)
	}
	if bad := UnresolvableEvidenceRefs([]string{"", " "}); len(bad) != 0 {
		t.Fatalf("空串应忽略: %v", bad)
	}
}
