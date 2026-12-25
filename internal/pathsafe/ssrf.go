package pathsafe

import (
	"context"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ezpanel/internal/localize"
)

// SSRFOptions configures SSRF protection for outbound HTTP DialContext calls.
type SSRFOptions struct {
	DialTimeout       time.Duration
	PanelPort         int
	PanelOrigin       *url.URL
	PublicURL         string
	ExtraBlockedPorts []int
	InvalidAddrError  string
	ResolveFailError  string
	LinkLocalError    string
	ManagementError   string
}

// ValidateSSRFAddress resolves and validates a host:port address against SSRF policies.
func ValidateSSRFAddress(ctx context.Context, address string, opts SSRFOptions) ([]net.IPAddr, error) {
	invalidErr := opts.InvalidAddrError
	if invalidErr == "" {
		invalidErr = "error.invalid_download_address"
	}
	resolveErr := opts.ResolveFailError
	if resolveErr == "" {
		resolveErr = "error.failed_to_download_domain_name_resolution"
	}
	linkLocalErr := opts.LinkLocalError
	if linkLocalErr == "" {
		linkLocalErr = "error.prohibit_download_from_a_local_link_or"
	}
	mgmtErr := opts.ManagementError
	if mgmtErr == "" {
		mgmtErr = "error.disable_download_from_the_management_port_of"
	}
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return nil, localize.Error(invalidErr)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, localize.Error(resolveErr)
	}
	if opts.PanelOrigin != nil && opts.PanelOrigin.Host != "" && strings.EqualFold(opts.PanelOrigin.Hostname(), host) &&
		(opts.PanelOrigin.Port() == portText || opts.PanelOrigin.Port() == "" && (opts.PanelOrigin.Scheme == "https" && port == 443 || opts.PanelOrigin.Scheme == "http" && port == 80)) {
		return nil, localize.Error(mgmtErr)
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, localize.Error("error.could_not_read_local_addresses_the_unknown")
	}
	local := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		if ip, _, parseErr := net.ParseCIDR(a.String()); parseErr == nil {
			local = append(local, ip)
		}
	}
	blockedPorts := make([]int, 0, 2+len(opts.ExtraBlockedPorts))
	if opts.PanelPort > 0 {
		blockedPorts = append(blockedPorts, opts.PanelPort)
	}
	blockedPorts = append(blockedPorts, opts.ExtraBlockedPorts...)
	if opts.PublicURL != "" {
		if public, parseErr := url.Parse(opts.PublicURL); parseErr == nil && public.Host != "" {
			publicPort := 443
			if public.Scheme == "http" {
				publicPort = 80
			}
			if value := public.Port(); value != "" {
				if n, atoiErr := strconv.Atoi(value); atoiErr == nil {
					publicPort = n
				}
			}
			blockedPorts = append(blockedPorts, publicPort)
		}
	}
	for _, resolved := range ips {
		ip := resolved.IP
		if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
			ip.Equal(net.ParseIP("100.100.100.200")) || ip.Equal(net.ParseIP("fd00:ec2::254")) {
			return nil, localize.Error(linkLocalErr)
		}
		isLocal := ip.IsLoopback()
		for _, own := range local {
			if ip.Equal(own) {
				isLocal = true
				break
			}
		}
		if isLocal {
			for _, p := range blockedPorts {
				if p > 0 && port == p {
					return nil, localize.Error(mgmtErr)
				}
			}
		}
	}
	return ips, nil
}

// NewSSRFDialContext returns a DialContext function that blocks loopback/local management ports,
// unspecified/multicast/link-local addresses, and cloud metadata endpoints.
func NewSSRFDialContext(opts SSRFOptions) func(ctx context.Context, network, address string) (net.Conn, error) {
	timeout := opts.DialTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	dialer := net.Dialer{Timeout: timeout}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		_, portText, err := net.SplitHostPort(address)
		if err != nil {
			invalidErr := opts.InvalidAddrError
			if invalidErr == "" {
				invalidErr = "error.invalid_download_address"
			}
			return nil, localize.Error(invalidErr)
		}
		ips, err := ValidateSSRFAddress(ctx, address, opts)
		if err != nil {
			return nil, err
		}
		var last error
		for _, resolved := range ips {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(resolved.IP.String(), portText))
			if dialErr == nil {
				return conn, nil
			}
			last = dialErr
		}
		return nil, last
	}
}
