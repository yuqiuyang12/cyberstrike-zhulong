//go:build !cgo

package zhaoheng

// 测试用 SQLite 驱动（无 cgo 环境）：纯 Go 的 modernc.org/sqlite，无需 GCC。

import _ "modernc.org/sqlite"

const testSQLiteDriver = "sqlite"

func testSQLiteDSN(path string) string {
	return "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
}
