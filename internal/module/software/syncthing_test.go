package software

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ezpanel/internal/config"
	"ezpanel/internal/executor"
	"ezpanel/internal/pkgmgr"
	"github.com/gin-gonic/gin"
)

func TestSyncthingRoutesDoNotShadowCatalog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.String(200, "%s|%s|%s|%s", c.FullPath(), c.Param("id"), c.Param("folderId"), c.Param("deviceId"))
		c.Abort()
	})
	m := &Module{}
	m.Routes(router.Group(""))

	for _, route := range []struct{ method, path, pattern, id, folderID, deviceID string }{
		{"GET", "/api/software/syncthing/sources", "/api/software/:id/sources", "syncthing", "", ""},
		{"GET", "/api/software/syncthing/versions", "/api/software/:id/versions", "syncthing", "", ""},
		{"GET", "/api/software/syncthing/settings", "/api/software/:id/settings", "syncthing", "", ""},
		{"PUT", "/api/software/syncthing/settings", "/api/software/:id/settings", "syncthing", "", ""},
		{"GET", "/api/software/syncthing/logs", "/api/software/:id/logs", "syncthing", "", ""},
		{"GET", "/api/software/syncthing/guard", "/api/software/:id/guard", "syncthing", "", ""},
		{"GET", "/api/software/syncthing/overview", "/api/software/syncthing/overview", "", "", ""},
		{"PUT", "/api/software/syncthing/options", "/api/software/syncthing/options", "", "", ""},
		{"GET", "/api/software/syncthing/devices", "/api/software/syncthing/devices", "", "", ""},
		{"POST", "/api/software/syncthing/devices", "/api/software/syncthing/devices", "", "", ""},
		{"PUT", "/api/software/syncthing/devices/DEV1-DEV2", "/api/software/syncthing/devices/:deviceId", "", "", "DEV1-DEV2"},
		{"DELETE", "/api/software/syncthing/devices/DEV1-DEV2", "/api/software/syncthing/devices/:deviceId", "", "", "DEV1-DEV2"},
		{"GET", "/api/software/syncthing/folders", "/api/software/syncthing/folders", "", "", ""},
		{"POST", "/api/software/syncthing/folders/site1/action", "/api/software/syncthing/folders/:folderId/action", "", "site1", ""},
		{"GET", "/api/software/syncthing/folders/site1/ignores", "/api/software/syncthing/folders/:folderId/ignores", "", "site1", ""},
		{"GET", "/api/software/syncthing/folders/site1/conflicts", "/api/software/syncthing/folders/:folderId/conflicts", "", "site1", ""},
		{"GET", "/api/software/syncthing/log", "/api/software/syncthing/log", "", "", ""},
	} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(route.method, route.path, nil))
			want := route.pattern + "|" + route.id + "|" + route.folderID + "|" + route.deviceID
			if rec.Code != 200 || rec.Body.String() != want {
				t.Fatalf("got %d %q, want %q", rec.Code, rec.Body.String(), want)
			}
		})
	}
}

func TestSyncthingHandlersOverviewAndLog(t *testing.T) {
	const localID = "AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG-HHHHHHH"
	dir := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/system/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"myID": localID, "discoveryEnabled": true})
		case "/rest/system/connections":
			_ = json.NewEncoder(w).Encode(map[string]any{"connections": map[string]any{}})
		case "/rest/config/options":
			_ = json.NewEncoder(w).Encode(map[string]any{"listenAddresses": []string{"default"}})
		case "/rest/config/devices/" + localID:
			_ = json.NewEncoder(w).Encode(map[string]any{"deviceId": localID, "name": "node-1"})
		case "/rest/config/restart-required":
			_ = json.NewEncoder(w).Encode(map[string]any{"requiresRestart": false})
		case "/rest/cluster/pending/devices", "/rest/cluster/pending/folders":
			_ = json.NewEncoder(w).Encode(map[string]any{})
		case "/rest/config/folders":
			_ = json.NewEncoder(w).Encode([]any{})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	cfg := config.Config{InstallDir: dir}
	packages := pkgmgr.New()
	packages.Configure(cfg)
	_ = os.MkdirAll(filepath.Dir(packages.SyncthingBinary()), 0755)
	_ = os.MkdirAll(packages.SyncthingHome(), 0700)
	_ = os.MkdirAll(filepath.Dir(packages.SyncthingLogPath()), 0750)
	_ = os.WriteFile(packages.SyncthingBinary(), []byte("#!/bin/sh\n"), 0755)
	_ = os.WriteFile(filepath.Join(cfg.Layout().AppDir("syncthing"), ".syncthing.json"), []byte(`{"release":{"version":"1.29.2"}}`), 0600)
	_ = os.WriteFile(packages.SyncthingConfigPath(), []byte(`<configuration><device id="`+localID+`" name="node-1"></device><gui enabled="true"><address>`+u.Host+`</address><apikey>k</apikey></gui></configuration>`), 0600)
	_ = os.WriteFile(packages.SyncthingLogPath(), []byte("syncthing started\n"), 0640)

	packages.ReadFile = func(path string) ([]byte, error) {
		switch path {
		case "/etc/os-release":
			return []byte("ID=debian\n"), nil
		case "/proc/1/comm":
			return []byte("systemd\n"), nil
		default:
			return os.ReadFile(path)
		}
	}
	packages.LookPath = func(file string) (string, error) { return "/usr/bin/" + file, nil }
	packages.Run = func(_ context.Context, _ time.Duration, _ []string, _ string, args ...string) (executor.Result, error) {
		if strings.Join(args, " ") == "is-active ezpanel-syncthing.service" {
			return executor.Result{Stdout: "active\n"}, nil
		}
		return executor.Result{}, nil
	}

	m := &Module{packages: packages}
	router := gin.New()
	m.syncthingRoutes(router.Group(""))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/syncthing/overview", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), localID) {
		t.Fatalf("overview=%d %s", rec.Code, rec.Body.String())
	}

	recLog := httptest.NewRecorder()
	router.ServeHTTP(recLog, httptest.NewRequest(http.MethodGet, "/syncthing/log", nil))
	if recLog.Code != 200 || !strings.Contains(recLog.Body.String(), "syncthing started") {
		t.Fatalf("log=%d %s", recLog.Code, recLog.Body.String())
	}
}
