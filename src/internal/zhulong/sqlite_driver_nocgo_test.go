//go:build !cgo

package zhulong

// 测试用 SQLite 驱动（无 cgo 环境，例如 Windows CI 或 CGO_ENABLED=0）。
//
// 用纯 Go 的 modernc.org/sqlite，无需 GCC。
// 若在平台树里以 CGO_ENABLED=0 跑测试，需先 `go get modernc.org/sqlite`。

import _ "modernc.org/sqlite"

const testSQLiteDriver = "sqlite"

func testSQLiteDSN(path string) string {
	return "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
}
