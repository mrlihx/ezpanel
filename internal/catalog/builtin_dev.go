//go:build !remote_catalog

package catalog

import "embed"

//go:embed docker sources
var files embed.FS

var builtin = func() *Bundle {
	b, err := ReadSource(files)
	if err != nil {
		panic(err)
	}
	b.Official = true
	return b
}()

// Builtin 返回内置的只读快照。目录数据只在整份校验后替换。
func Builtin() *Bundle { return builtin }
