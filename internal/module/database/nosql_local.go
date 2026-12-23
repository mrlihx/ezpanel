package database

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"

	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (m *Module) noSQLEnvironment(c *gin.Context) {
	state, err := m.packages.Status(c.Request.Context(), c.Param("engine"))
	if err != nil {
		failure(c, err)
		return
	}
	response.OK(c, gin.H{"application": state, "recycleSupported": false, "recycleNotice": localize.FromRequest(c.Request).Render(localize.New("database.recycle_unsupported"))})
}

// 本机连接由实际软件和配置生成，首次接入时复用已有的本机认证，不要求手动添加。
func (m *Module) ensureNoSQLLocal(ctx context.Context, engine string) (bool, error) {
	m.localMu.Lock()
	defer m.localMu.Unlock()
	state, err := m.packages.Status(ctx, engine)
	if err != nil || !state.Installed {
		return false, err
	}
	port := 6379
	if engine == "mongodb" {
		port = 27017
	}
	v := noSQLConnection{ID: "local", IsLocal: true, Name: state.Name, Host: "127.0.0.1", Port: port, AuthSource: "admin"}
	var saved store.Setting
	key := "database." + engine + ".local"
	err = m.db.First(&saved, "key = ?", key).Error
	if err == nil {
		if err = json.Unmarshal([]byte(saved.Value), &v); err != nil {
			return true, err
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return true, err
	} else {
		var rows []store.Setting
		if err = noSQLConnectionSettings(m.db.WithContext(ctx), engine).Find(&rows).Error; err != nil {
			return true, err
		}
		for _, row := range rows {
			var old noSQLConnection
			if json.Unmarshal([]byte(row.Value), &old) == nil && old.InstanceID == "" && (old.IsLocal || ((old.Host == "localhost" || net.ParseIP(old.Host).IsLoopback()) && old.Port == port)) {
				v = old
				v.IsLocal = true
				key = row.Key
				saved = row
				break
			}
		}
	}
	if state.PkgManager == "Docker" {
		instance, err := m.packages.DatabaseInstance(ctx, engine, "default")
		if err != nil {
			return true, err
		}
		// 旧版 Redis 密码更新曾把默认实例 ID 写入本机连接。
		if v.InstanceID == "default" {
			v.InstanceID = ""
		}
		if instance.Port > 0 {
			v.Port = instance.Port
		}
		if saved.Key == "" && v.PasswordEnc == "" {
			password, readErr := os.ReadFile(state.InitialPasswordPath)
			if readErr != nil {
				return true, localize.Error("error.initiation_of_the_database_cannot_be_read")
			}
			if engine == "mongodb" {
				v.Username = "panelAdmin"
			}
			v.PasswordEnc, err = store.Encrypt(m.cfg.AESKey, string(password))
			if err != nil {
				return true, err
			}
		}
	} else {
		paths := []string{"/etc/redis/redis.conf", "/etc/redis.conf"}
		if engine == "mongodb" {
			paths = []string{"/etc/mongod.conf"}
		}
		for _, path := range paths {
			data, readErr := os.ReadFile(path)
			if os.IsNotExist(readErr) {
				continue
			}
			if readErr != nil {
				return true, localize.Error("error.failed_to_read_in_the_current_database")
			}
			if engine == "mongodb" {
				var cfg struct {
					Net struct {
						Port   int    `yaml:"port"`
						BindIP string `yaml:"bindIp"`
					} `yaml:"net"`
				}
				if err = yaml.Unmarshal(data, &cfg); err != nil {
					return true, localize.Error("error.mongodb_configuration_resolution_failed")
				}
				if cfg.Net.Port > 0 {
					v.Port = cfg.Net.Port
				}
				if cfg.Net.BindIP != "" {
					for _, host := range strings.Split(cfg.Net.BindIP, ",") {
						host = strings.TrimSpace(host)
						if host != "0.0.0.0" && host != "::" {
							v.Host = host
							break
						}
					}
				}
			} else {
				for _, line := range strings.Split(string(data), "\n") {
					fields := strings.Fields(line)
					if len(fields) < 2 {
						continue
					}
					switch fields[0] {
					case "port":
						value, e := strconv.Atoi(fields[1])
						if e != nil || value < 1 || value > 65535 {
							return true, localize.Error("error.redis_tcp_port_is_invalid_or_disabled")
						}
						v.Port = value
					case "bind":
						v.Host = strings.TrimPrefix(fields[1], "-")
						if v.Host == "0.0.0.0" || v.Host == "::" {
							v.Host = "127.0.0.1"
						}
					case "requirepass":
						password := strings.Trim(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "requirepass")), `"'`)
						currentPassword := ""
						if v.PasswordEnc != "" {
							currentPassword, err = store.Decrypt(m.cfg.AESKey, v.PasswordEnc)
							if err != nil {
								return true, err
							}
						}
						if currentPassword == password {
							continue
						}
						v.PasswordEnc = ""
						if password != "" {
							v.PasswordEnc, err = store.Encrypt(m.cfg.AESKey, password)
							if err != nil {
								return true, err
							}
						}
					}
				}
			}
			break
		}
	}
	v.IsLocal = true
	v.Name = state.Name
	raw, err := json.Marshal(v)
	if err != nil {
		return true, err
	}
	if saved.Value == string(raw) {
		return true, nil
	}
	err = m.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&store.Setting{Key: key, Value: string(raw)}).Error
	return true, err
}
