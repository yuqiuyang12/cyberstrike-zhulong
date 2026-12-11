//go:build !cgo

package loop2

// 测试用 SQLite 驱动（无 cgo 环境）：纯 Go 的 modernc.org/sqlite，无需 GCC。
// 在平台树里以 CGO_ENABLED=0 跑测试时，需先 `go get modernc.org/sqlite`。

import _ "modernc.org/sqlite"

const testSQLiteDriver = "sqlite"

// testSQLiteBusyDSN 给数据库文件加上 busy_timeout，避免并发写测试偶发 "database is locked"。
func testSQLiteBusyDSN(path string) string {
	return "file:" + path + "?_pragma=busy_timeout(5000)"
}
