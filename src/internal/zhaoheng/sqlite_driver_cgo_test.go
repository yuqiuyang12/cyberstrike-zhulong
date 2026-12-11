//go:build cgo

package zhaoheng

// 测试用 SQLite 驱动（cgo 环境）：沿用平台自带的 mattn/go-sqlite3。

import _ "github.com/mattn/go-sqlite3"

const testSQLiteDriver = "sqlite3"

func testSQLiteDSN(path string) string {
	return "file:" + path + "?_busy_timeout=5000&_foreign_keys=1"
}
