//go:build !linux

package sysinfo

import (
	"context"

	"ezpanel/internal/localize"
)

func collectNetwork(context.Context, networkSnapshot) (networkSnapshot, error) {
	return networkSnapshot{}, localize.Error("error.process_network_details_only_support_linux_inet")
}
