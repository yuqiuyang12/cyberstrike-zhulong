//go:build cgo

package zhulong

// 测试用 SQLite 驱动（cgo 环境）。
//
// 真实平台树的 go.mod 自带 github.com/mattn/go-sqlite3，这里直接沿用，
// 保证 `go test ./internal/zhulong/` 在平台里不需要额外依赖。

import _ "github.com/mattn/go-sqlite3"

const testSQLiteDriver = "sqlite3"

func testSQLiteDSN(path string) string {
	return "file:" + path + "?_busy_timeout=5000&_foreign_keys=1"
}
