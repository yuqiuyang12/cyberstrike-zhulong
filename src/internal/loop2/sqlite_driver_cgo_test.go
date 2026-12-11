//go:build cgo

package loop2

// 测试用 SQLite 驱动（cgo 环境）：沿用平台自带的 mattn/go-sqlite3，
// 保证在真实平台树里 `go test ./internal/loop2/` 不需要额外依赖。

import _ "github.com/mattn/go-sqlite3"

const testSQLiteDriver = "sqlite3"

// testSQLiteBusyDSN 给数据库文件加上 busy_timeout，避免并发写测试偶发 "database is locked"。
func testSQLiteBusyDSN(path string) string {
	return path + "?_busy_timeout=5000"
}
