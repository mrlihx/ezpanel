package pkgmgr

import (
	"context"
	"strings"
	"time"

	"ezpanel/internal/localize"
)

const tomcatProjectLabel = "ezpanel.project-tomcat"
const tomcatProbeLabel = "ezpanel.tomcat-probe"

// 探针仅供容器回环地址访问。检查已注册的目标上下文，不要求业务提供首页。
const tomcatProbeSetup = `set -e
if [ "$PORT" != 8080 ]; then
  sed -i 's/<Connector port="8080"/<Connector port="'"$PORT"'"/' /usr/local/tomcat/conf/server.xml
  grep -q '<Connector port="'"$PORT"'"' /usr/local/tomcat/conf/server.xml
fi
probe="$EZPANEL_TOMCAT_PROBE"
mkdir -p /usr/local/tomcat/conf/Catalina/localhost /usr/local/tomcat/ezpanel-probe
cat > "/usr/local/tomcat/conf/Catalina/localhost/$probe.xml" <<'EZPANEL_CONTEXT'
<Context docBase="/usr/local/tomcat/ezpanel-probe" crossContext="true">
  <Valve className="org.apache.catalina.valves.RemoteAddrValve" allow="127\.0\.0\.1" />
</Context>
EZPANEL_CONTEXT
cat > /usr/local/tomcat/ezpanel-probe/ready.jsp <<'EZPANEL_READY'
<%@ page session="false" %><%
String war = System.getenv("EZPANEL_TOMCAT_WAR");
String path = "ROOT.war".equals(war) ? "/" : "/" + war.substring(0, war.length() - 4).replace('#', '/');
ServletContext deployed = application.getContext(path);
response.setStatus(deployed != null && ("/".equals(path) ? "" : path).equals(deployed.getContextPath()) ? 204 : 503);
%>
EZPANEL_READY
`

var tomcatReleases = []Release{
	{Version: "11.0.29", URL: "tomcat:11.0.29-jre21-temurin"},
	{Version: "10.1.62", URL: "tomcat:10.1.62-jre21-temurin"},
	{Version: "9.0.124", URL: "tomcat:9.0.124-jre17-temurin"},
	{Version: "8.5.100", URL: "tomcat:8.5.100-jre8-temurin"},
	{Version: "7.0.109", URL: "tomcat:7.0.109-jdk8-openjdk-slim"},
}

// 旧项目继续使用已缓存的分支镜像，新建项目使用应用商店的补丁版本。
var legacyTomcatPresets = []RuntimeEnvironment{
	{ID: "tomcat-11", Version: "11.0", Image: "tomcat:11.0-jre21-temurin"},
	{ID: "tomcat-10.1", Version: "10.1", Image: "tomcat:10.1-jre21-temurin"},
	{ID: "tomcat-9", Version: "9.0", Image: "tomcat:9.0-jre17-temurin"},
}

func TomcatRuntimePresets() []RuntimeEnvironment {
	presets := make([]RuntimeEnvironment, 0, len(tomcatReleases)+len(legacyTomcatPresets))
	for _, release := range tomcatReleases {
		presets = append(presets, RuntimeEnvironment{ID: "tomcat-" + release.Version, Version: release.Version, Image: release.URL})
	}
	return append(presets, legacyTomcatPresets...)
}

func (m *Manager) TomcatProjectRuntime(id string) (RuntimeEnvironment, error) {
	for _, preset := range TomcatRuntimePresets() {
		if preset.ID == id {
			preset.Version = "Tomcat " + preset.Version
			return preset, nil
		}
	}
	runtime, err := m.RuntimeEnvironment("tomcat", id)
	if err != nil {
		return RuntimeEnvironment{}, err
	}
	runtime.Version = "Tomcat " + runtime.Version
	return runtime, nil
}

func (m *Manager) PrepareProjectTomcat(ctx context.Context, runtime RuntimeEnvironment, log func(string)) (string, error) {
	if info, err := m.docker(ctx, 10*time.Second, "image", "inspect", "--format", "{{.Id}}", runtime.Image); err == nil {
		return strings.TrimSpace(info.Stdout), nil
	}
	if strings.HasPrefix(runtime.Image, "sha256:") {
		return "", localize.Error("error.tomcat_image_removed_please_re_install_at")
	}
	ref, err := m.pullContainer(ctx, runtime.Image, releasePlatform(Release{Platform: runtime.Platform}), log)
	if err != nil {
		return "", localize.Wrap("error.tomcat_image_pull_failed", 0, err)
	}
	if ref != runtime.Image {
		if _, err := m.docker(ctx, 10*time.Second, "image", "tag", ref, runtime.Image); err != nil {
			return "", err
		}
	}
	info, err := m.docker(ctx, 10*time.Second, "image", "inspect", "--format", "{{.Id}}", ref)
	return strings.TrimSpace(info.Stdout), err
}

func (m *Manager) ProjectNeedsTomcatProbe(ctx context.Context, id string) (bool, error) {
	name, err := m.projectContainerName(ctx, id)
	if err != nil {
		return false, err
	}
	info, exists, err := m.inspectContainer(ctx, name)
	return exists && info.Config.Labels[tomcatProbeLabel] == "", err
}

func (m *Manager) checkTomcatDeployment(ctx context.Context, name, probe string) error {
	const request = `exec 3<>"/dev/tcp/127.0.0.1/$PORT" &&
printf 'GET /%s/ready.jsp HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n' "$1" >&3 &&
IFS= read -r status <&3 && [[ "$status" == "HTTP/1.1 204"* ]]`
	if probe == "" {
		return localize.Error("error.the_tomcat_container_lacks_deployment_inspection_please")
	}
	if _, err := m.docker(ctx, 15*time.Second, "exec", name, "bash", "-c", request, "_", probe); err != nil {
		return localize.Error("error.tomcat_is_not_confirmed_war_is_started")
	}
	return nil
}
