//go:build !linux

package dirguard

import "ezpanel/internal/localize"

type Guard struct{}

func New(string) (*Guard, error) { return &Guard{}, nil }
func (*Guard) Supported() (bool, string) {
	return false, localize.Encode(localize.New("hardening.dirguard.linux_only"))
}
func (*Guard) Sync(policies []Policy) error {
	if len(policies) > 0 {
		return localize.Error("error.the_directory_supports_only_linux_kernels_that")
	}
	return nil
}
func (*Guard) Close() error { return nil }
