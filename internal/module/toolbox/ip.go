package toolbox

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/response"

	"github.com/gin-gonic/gin"
)

const ipTrySeconds = 120

type ipTrial struct {
	Deadline time.Time `json:"deadline"`
	confirm  func(context.Context) error
	cancel   func(context.Context) error
	timer    *time.Timer
}

type ipFamilySettings struct {
	Enabled   *bool    `json:"enabled,omitempty"`
	DHCP      bool     `json:"dhcp"`
	Addresses []string `json:"addresses"`
	Gateway   string   `json:"gateway"`
	AcceptRA  *bool    `json:"acceptRA"`
}

type ipDevice struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Current []string         `json:"current"`
	IPv4    ipFamilySettings `json:"ipv4"`
	IPv6    ipFamilySettings `json:"ipv6"`
}

type ipUpdateRequest struct {
	Interface string `json:"interface"`
	Family    int    `json:"family"`
	ipFamilySettings
}

type ipBackend interface {
	Name() string
	Editable() bool
	List(ctx context.Context) ([]ipDevice, error)
	Try(ctx context.Context, req ipUpdateRequest, addresses []string) (*ipTrial, error)
}

func (m *Module) readIP(c *gin.Context) {
	m.ipMu.Lock()
	defer m.ipMu.Unlock()

	ctx := c.Request.Context()
	backend := detectIPBackend(ctx)
	list, err := backend.List(ctx)
	if err != nil {
		fail(c, err)
		return
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	if m.ipTry != nil && time.Now().After(m.ipTry.Deadline) {
		m.ipTry = nil
	}
	response.OK(c, gin.H{
		"supported": true,
		"editable":  backend.Editable(),
		"backend":   backend.Name(),
		"list":      list,
		"trial":     m.ipTry,
	})
}

func (m *Module) tryIP(c *gin.Context) {
	var in ipUpdateRequest
	if !response.Bind(c, &in) {
		return
	}
	bits := 32
	switch in.Family {
	case 4:
	case 6:
		bits = 128
	default:
		response.FailEvent(c, response.Invalid, "api.select_ipv4_or_ipv6")
		return
	}
	in.Interface = strings.TrimSpace(in.Interface)
	if in.Interface == "" {
		response.FailEvent(c, response.Invalid, "api.select_a_network_interface")
		return
	}
	disableIPv6 := bits == 128 && in.Enabled != nil && !*in.Enabled
	if disableIPv6 {
		in.DHCP, in.AcceptRA, in.Addresses, in.Gateway = false, new(bool), nil, ""
	}
	addresses := []string{}
	for _, value := range in.Addresses {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(value))
		a := prefix.Addr()
		if err != nil || a.BitLen() != bits || a.Is4In6() || a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() {
			response.FailEvent(c, response.Invalid, "api.please_fill_in_a_valid_ip_address")
			return
		}
		if p := prefix.String(); !slices.Contains(addresses, p) {
			addresses = append(addresses, p)
		}
	}
	in.Gateway = strings.TrimSpace(in.Gateway)
	if in.Gateway != "" {
		gateway, err := netip.ParseAddr(in.Gateway)
		if err != nil || gateway.BitLen() != bits || gateway.Zone() != "" || gateway.Is4In6() || gateway.IsLoopback() || gateway.IsUnspecified() || gateway.IsMulticast() {
			response.FailEvent(c, response.Invalid, "api.the_default_gateway_must_be_a_valid")
			return
		}
		in.Gateway = gateway.String()
	}

	m.ipMu.Lock()
	defer m.ipMu.Unlock()
	if m.ipTry != nil && time.Now().Before(m.ipTry.Deadline) {
		response.FailEvent(c, response.Invalid, "api.please_confirm_or_cancel_the_current_ip")
		return
	}

	ctx := context.WithoutCancel(c.Request.Context())
	backend := detectIPBackend(ctx)
	if !backend.Editable() {
		response.FailError(c, response.Invalid, localize.Error("error.ip_backend_readonly"))
		return
	}
	trial, err := backend.Try(ctx, in, addresses)
	if err != nil {
		fail(c, err)
		return
	}
	if trial.timer == nil && trial.cancel != nil && backend.Name() != "netplan" {
		m.armTrialRollbackLocked(trial)
	}
	m.ipTry = trial
	response.OK(c, m.ipTry)
}

func (m *Module) armTrialRollbackLocked(trial *ipTrial) {
	wait := time.Until(trial.Deadline)
	if wait <= 0 {
		wait = ipTrySeconds * time.Second
	}
	trial.timer = time.AfterFunc(wait, func() {
		m.ipMu.Lock()
		if m.ipTry != trial {
			m.ipMu.Unlock()
			return
		}
		m.ipTry = nil
		cancelFn := trial.cancel
		m.ipMu.Unlock()
		if cancelFn != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_ = cancelFn(ctx)
		}
	})
}

func (m *Module) finishIP(c *gin.Context) {
	action := c.Param("action")
	if action != "confirm" && action != "cancel" {
		response.FailEvent(c, response.NotFound, "api.operation_does_not_exist")
		return
	}
	m.ipMu.Lock()
	defer m.ipMu.Unlock()
	if m.ipTry == nil || time.Now().After(m.ipTry.Deadline) {
		m.ipTry = nil
		response.FailEvent(c, response.Invalid, "api.ip_setup_trial_has_been_completed")
		return
	}
	trial := m.ipTry
	if trial.timer != nil {
		trial.timer.Stop()
	}
	ctx := context.WithoutCancel(c.Request.Context())
	var err error
	if action == "confirm" {
		if trial.confirm != nil {
			err = trial.confirm(ctx)
		}
	} else {
		if trial.cancel != nil {
			err = trial.cancel(ctx)
		}
	}
	if err != nil {
		fail(c, fmt.Errorf("%w", err))
		return
	}
	m.ipTry = nil
	response.OK(c, nil)
}
