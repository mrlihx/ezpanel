//go:build !linux

package sysinfo

import (
	"context"
	"ezpanel/internal/response"
)

func terminatePID(context.Context, int32, int64) error {
	return &processFailure{response.Forbidden, "process.process_termination_only_supports_linux_systems_with"}
}
