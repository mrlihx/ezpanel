package docker

import (
	"context"
	"net"
	"net/netip"
	"strings"

	"ezpanel/internal/response"

	"github.com/gin-gonic/gin"
)

func (m *Module) SetPublicIP(resolve func(context.Context) string) { m.publicIP = resolve }

func (m *Module) listStoreAddresses(c *gin.Context) {
	app, ok := lookupStoreApp(m.appCatalog.Snapshot().Apps, c.Query("appId"))
	if !ok {
		response.Fail(c, response.Invalid, "未找到对应的 Docker 应用模板")
		return
	}
	response.OK(c, gin.H{"addresses": m.storeAddresses(c.Request.Context(), app.EnvFields, nil)})
}

func (m *Module) storeAddresses(ctx context.Context, fields []AppEnvField, supplied map[string]string) map[string]string {
	var needPublic, needLocal bool
	addresses := make(map[string]string)
	for _, field := range fields {
		if field.Address == "" || strings.TrimSpace(supplied[field.Key]) != "" {
			continue
		}
		needPublic = needPublic || field.Address == "public" || field.Address == "host"
		needLocal = needLocal || field.Address == "local" || field.Address == "host"
	}
	var public, local string
	if needPublic && m.publicIP != nil {
		if ip, err := netip.ParseAddr(m.publicIP(ctx)); err == nil && ip.Is4() && ip.IsGlobalUnicast() && !ip.IsPrivate() {
			public = ip.String()
		}
	}
	if needLocal {
		// UDP connect 只查询内核路由选择，不向目标发送数据。
		conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(1, 1, 1, 1), Port: 53})
		if err == nil {
			local = conn.LocalAddr().(*net.UDPAddr).IP.String()
			_ = conn.Close()
		}
	}
	host := public
	if host == "" {
		host = local
	}
	byKind := map[string]string{"public": public, "local": local, "host": host}
	for _, field := range fields {
		if value := byKind[field.Address]; value != "" && strings.TrimSpace(supplied[field.Key]) == "" {
			addresses[field.Key] = value
		}
	}
	return addresses
}
