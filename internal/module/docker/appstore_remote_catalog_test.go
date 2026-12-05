//go:build remote_catalog

package docker

import (
	"fmt"
	"os"
	"testing"

	"ezpanel/internal/catalog"
)

func TestMain(m *testing.M) {
	// 发行包没有内置应用。模板测试使用同一份发布目录源，避免联网。
	source, err := catalog.ReadSource(os.DirFS("../../catalog"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	catalog.Builtin().Apps = source.Apps
	dockerAppCatalog = source.Apps
	os.Exit(m.Run())
}
