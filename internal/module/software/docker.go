package software

import (
	"encoding/json"

	"ezpanel/internal/auth"
	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
)

func (m *Module) saveDockerRegistrySettings(c *gin.Context) {
	if !auth.RequireAdminSession(c) {
		return
	}
	var in struct {
		Mirrors            []string `json:"mirrors"`
		InsecureRegistries []string `json:"insecureRegistries"`
		Revision           string   `json:"revision"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.Mirrors == nil || in.InsecureRegistries == nil || len(in.Revision) != 64 {
		response.FailEvent(c, response.Invalid, "api.repository_configuration_or_amendment_number_invalid")
		return
	}
	ctx := c.Request.Context()
	current, err := m.packages.Settings(ctx, "docker")
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	if current.Revision != in.Revision {
		response.FailEvent(c, response.Conflict, "api.configuration_modified_save_after_reloading")
		return
	}
	// 保留其他原生配置的 JSON 值，包括大整数和嵌套对象。
	var document map[string]json.RawMessage
	if err = json.Unmarshal([]byte(current.Content), &document); err != nil || document == nil {
		response.FailEvent(c, response.Invalid, "api.please_correct_the_daemon_json_in_all")
		return
	}
	for key, addresses := range map[string][]string{
		"registry-mirrors":    in.Mirrors,
		"insecure-registries": in.InsecureRegistries,
	} {
		if len(addresses) == 0 {
			delete(document, key)
			continue
		}
		document[key], _ = json.Marshal(addresses)
	}
	content, err := json.MarshalIndent(document, "", "  ")
	if err != nil || len(content) >= 1<<20 {
		response.FailEvent(c, response.Invalid, "api.docker_configuration_is_invalid_or_more_than")
		return
	}
	if err = m.packages.SaveSettings(ctx, "docker", string(content)+"\n", in.Revision); err != nil {
		response.FailError(c, response.System, err)
		return
	}
	m.packages.MarkDefaultDockerMirrorsInitialized()
	response.OK(c, gin.H{"saved": true})
}
