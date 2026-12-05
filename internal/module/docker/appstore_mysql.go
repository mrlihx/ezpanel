package docker

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/module/database"
	"ezpanel/internal/response"
	"ezpanel/internal/task"

	"github.com/gin-gonic/gin"
)

func (m *Module) SetAppDatabaseCreator(create func(context.Context, string, string, string, string) error) {
	m.createAppDatabase = create
}

var appDatabaseLabels = map[string]string{"mysql": "MySQL", "postgresql": "PostgreSQL", "redis": "Redis"}

type appDatabaseOption struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

func (m *Module) storeDatabaseOptions(ctx context.Context, engine string) ([]appDatabaseOption, error) {
	list := []appDatabaseOption{}
	if m.packages == nil {
		return list, nil
	}
	rows, err := m.packages.DatabaseInstanceSummaries(ctx, engine)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.Running && row.NetworkReady {
			list = append(list, appDatabaseOption{row.ID, row.Name, row.Version})
		}
	}
	return list, nil
}

func (m *Module) listDockerAppMySQL(c *gin.Context) {
	list, err := m.storeDatabaseOptions(c.Request.Context(), "mysql")
	if err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"list": list})
}

func (m *Module) listStoreDatabases(c *gin.Context) {
	app, ok := m.loadStoreApp(c, m.appCatalog.Snapshot(), c.Query("appId"))
	if !ok {
		return
	}
	instances := make(map[string][]appDatabaseOption, len(app.Databases))
	for _, engine := range app.Databases {
		list, err := m.storeDatabaseOptions(c.Request.Context(), engine)
		if err != nil {
			fail(c, err)
			return
		}
		instances[engine] = list
	}
	response.OK(c, gin.H{"instances": instances, "canManageDatabase": auth.Current(c).CanAccessModule("database")})
}

func (app DockerAppSpec) deployFields() []AppEnvField {
	fields := append([]AppEnvField{}, app.EnvFields...)
	dbName := strings.ReplaceAll(app.ID, "-", "_")
	for _, engine := range app.Databases {
		switch engine {
		case "mysql":
			if app.ID != "wordpress" {
				fields = append(fields,
					AppEnvField{LabelCode: "catalog.database.MYSQL_DATABASE", Key: "MYSQL_DATABASE", DefaultValue: dbName, Required: true},
					AppEnvField{LabelCode: "catalog.database.MYSQL_USER", Key: "MYSQL_USER", DefaultValue: dbName, Required: true},
					AppEnvField{LabelCode: "catalog.database.MYSQL_PASSWORD", Key: "MYSQL_PASSWORD", Secret: true, Required: true})
			}
		case "postgresql":
			fields = append(fields,
				AppEnvField{LabelCode: "catalog.database.PG_DATABASE", Key: "PG_DATABASE", DefaultValue: dbName, Required: true},
				AppEnvField{LabelCode: "catalog.database.PG_USER", Key: "PG_USER", DefaultValue: dbName, Required: true},
				AppEnvField{LabelCode: "catalog.database.PG_PASSWORD", Key: "PG_PASSWORD", Secret: true, Required: true})
		case "redis":
			index := map[string]string{"dify": "3", "immich": "5", "paperless-ngx": "6", "cloudreve": "7"}[app.ID]
			if index == "" {
				index = "0"
			}
			fields = append(fields, AppEnvField{LabelCode: "catalog.database.REDIS_DB", Key: "REDIS_DB", DefaultValue: index, Required: true})
		}
	}
	return fields
}

func (m *Module) prepareStoreDatabases(ctx context.Context, app DockerAppSpec, ids, env map[string]string, createMySQL bool) (func(context.Context, *task.Log) error, error) {
	var checks []func(context.Context, *task.Log) error
	for _, engine := range app.Databases {
		id := strings.TrimSpace(ids[engine])
		label := appDatabaseLabels[engine]
		if id == "" {
			return nil, localize.Error("error.select_panel_management_instance", fmt.Sprintf("%s", label))
		}
		if m.packages == nil {
			return nil, localize.Error("error.panel_database_service_not_ready")
		}
		row, err := m.packages.DatabaseInstance(ctx, engine, id)
		if err != nil || !row.Running || !row.NetworkReady {
			return nil, localize.Error("error.select_the_network_of_active_and_connected", fmt.Sprintf("%s", label))
		}
		port := strconv.Itoa(row.ContainerPort)
		address := net.JoinHostPort(row.ContainerHost, port)
		switch engine {
		case "mysql":
			if (app.ID == "halo" || app.ID == "nextcloud" || app.ID == "maxkey" || app.ID == "apollo") && strings.HasPrefix(row.Version, "5.") {
				return nil, localize.Error("error.mysql_8_0_or_higher_version_required", fmt.Sprintf("%s", app.Name))
			}
			if createMySQL && m.createAppDatabase == nil {
				return nil, localize.Error("error.panel_mysql_service_not_ready")
			}
			env["WORDPRESS_DB_HOST"], env["MYSQL_HOST"] = address, address
			env["MYSQL_HOSTNAME"], env["MYSQL_PORT"] = row.ContainerHost, port
			prefixes := []string{"MYSQL_"}
			if app.ID == "apollo" {
				if strings.TrimSpace(env["MYSQL_DATABASE"]) == strings.TrimSpace(env["MYSQL_PORTAL_DATABASE"]) ||
					strings.TrimSpace(env["MYSQL_USER"]) == strings.TrimSpace(env["MYSQL_PORTAL_USER"]) {
					return nil, localize.Error("error.apollo_configuration_library_and_portal_library_must")
				}
				prefixes = append(prefixes, "MYSQL_PORTAL_")
			}
			for _, prefix := range prefixes {
				name, user, password := strings.TrimSpace(env[prefix+"DATABASE"]), strings.TrimSpace(env[prefix+"USER"]), env[prefix+"PASSWORD"]
				if err := database.ValidateMySQLAppCredentials(name, user, password); err != nil {
					return nil, err
				}
				env[prefix+"DATABASE"], env[prefix+"USER"] = name, user
				checks = append(checks, func(ctx context.Context, log *task.Log) error {
					log.Secrets(password)
					if err := database.CheckMySQLAppConnection(ctx, row, name, user, password); err == nil {
						return nil
					} else if !createMySQL {
						return err
					}
					log.Event(localize.New("task.creating_application_specific_databases_and_accounts_in"))
					return m.createAppDatabase(ctx, id, name, user, password)
				})
			}
		case "postgresql":
			name, user, password := strings.TrimSpace(env["PG_DATABASE"]), strings.TrimSpace(env["PG_USER"]), env["PG_PASSWORD"]
			pluginDB := strings.TrimSpace(env["DB_PLUGIN_DATABASE"])
			if app.ID == "dify" && name == pluginDB {
				return nil, localize.Error("error.diffy_main_library_and_plugin_library_need")
			}
			if app.ID == "dify" {
				env["DB_PLUGIN_DATABASE"] = pluginDB
			}
			env["PG_DATABASE"], env["PG_USER"] = name, user
			env["PG_HOST"], env["PG_PORT"] = row.ContainerHost, port
			pgURL := url.URL{Scheme: "postgresql", Host: address, User: url.UserPassword(user, password), Path: "/" + name}
			env["PG_URL"] = pgURL.String()
			checks = append(checks, func(ctx context.Context, log *task.Log) error {
				log.Secrets(password, env["PG_URL"])
				if err := database.CheckPostgresAppDatabase(ctx, row, name, user, password, app.PostgresExtensions); err != nil {
					return err
				}
				if app.ID == "dify" {
					return database.CheckPostgresAppDatabase(ctx, row, pluginDB, user, password, nil)
				}
				return nil
			})
		case "redis":
			index, err := strconv.Atoi(env["REDIS_DB"])
			if err != nil || index < 0 || index > 65534 {
				return nil, localize.Error("error.redis_logical_library_numbers_must_be_integers")
			}
			password, err := m.packages.DatabaseInstancePassword(engine, id)
			if err != nil || password == "" {
				return nil, localize.Error("error.could_not_read_redis_password_for_panel")
			}
			redisURL := url.URL{Scheme: "redis", Host: address, User: url.UserPassword("", password), Path: "/" + strconv.Itoa(index)}
			env["REDIS_HOST"], env["REDIS_PORT"], env["REDIS_PASSWORD"] = row.ContainerHost, port, password
			env["REDIS_DB"], env["REDIS_URL"] = strconv.Itoa(index), redisURL.String()
			if app.ID == "dify" {
				redisURL.Path = "/" + strconv.Itoa(index+1)
				env["CELERY_BROKER_URL"] = redisURL.String()
			}
			checks = append(checks, func(ctx context.Context, log *task.Log) error {
				log.Secrets(password, env["REDIS_URL"], env["CELERY_BROKER_URL"])
				if err := database.CheckRedisAppConnection(ctx, row, password, env["REDIS_DB"]); err != nil {
					return err
				}
				if app.ID == "dify" {
					return database.CheckRedisAppConnection(ctx, row, password, strconv.Itoa(index+1))
				}
				return nil
			})
		}
	}
	return func(ctx context.Context, log *task.Log) error {
		for _, check := range checks {
			if err := check(ctx, log); err != nil {
				return err
			}
		}
		return nil
	}, nil
}
