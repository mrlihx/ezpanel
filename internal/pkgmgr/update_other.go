//go:build !linux

package pkgmgr

import (
	"context"

	"ezpanel/internal/localize"
)

func (m *Manager) hotNginx(ctx context.Context, prefix, unit string, old oldProcess, log func(string)) error {
	return localize.Error("error.this_system_does_not_support_in_place")
}
