package database

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"ezpanel/internal/localize"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

var mongoDatabaseName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,63}$`)
var mongoCollectionName = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,119}$`)

type noSQLConnection struct {
	InstanceID  string `json:"instanceId,omitempty"`
	ID          string `json:"id"`
	IsLocal     bool   `json:"local"`
	Name        string `json:"name"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	PasswordEnc string `json:"passwordEnc,omitempty"`
	TLS         bool   `json:"tls"`
	AuthSource  string `json:"authSource"`
}

func noSQLConnectionSettings(db *gorm.DB, engine string) *gorm.DB {
	prefix := "database." + engine + "."
	// 旧版 Redis 配对记录也使用该前缀，但连接 ID 不含点。
	return db.Where("key LIKE ? AND key NOT LIKE ?", prefix+"%", prefix+"%.%")
}

func (m *Module) noSQLRoutes(r *gin.RouterGroup) {
	n := r.Group("/nosql/:engine")
	n.Use(func(c *gin.Context) {
		if c.Param("engine") != "mongodb" && c.Param("engine") != "redis" {
			response.FailEvent(c, response.Invalid, "api.database_type_invalid")
			c.Abort()
			return
		}
	})
	n.GET("/env", m.noSQLEnvironment)
	n.GET("/connections", m.noSQLConnections)
	n.POST("/connections", m.saveNoSQLConnection)
	n.DELETE("/connections/:connection", m.deleteNoSQLConnection)
	n.POST("/connections/:connection/password/reveal", m.revealNoSQLConnectionPassword)
	n.POST("/connections/:connection/root-password/reveal", m.mongoRootPassword)
	n.PUT("/connections/:connection/root-password", m.mongoRootPassword)
	n.GET("/connections/:connection/databases", m.noSQLDatabases)
	n.POST("/connections/:connection/databases", m.createNoSQLDatabase)
	n.DELETE("/connections/:connection/databases/:database", m.dropNoSQLDatabase)
	n.PUT("/connections/:connection/databases/:database/metadata", m.mongoMetadata)
	n.POST("/connections/:connection/databases/:database/account", m.createMongoDatabaseAccount)
	n.POST("/connections/:connection/databases/:database/password/reveal", m.revealMongoPassword)
	n.POST("/connections/:connection/batch", m.mongoBatch)
	n.GET("/connections/:connection/collections", m.mongoCollections)
	n.POST("/connections/:connection/collections", m.createMongoCollection)
	n.DELETE("/connections/:connection/collections", m.dropMongoCollection)
	n.GET("/connections/:connection/documents", m.mongoDocuments)
	n.POST("/connections/:connection/documents", m.insertMongoDocument)
	n.PUT("/connections/:connection/documents", m.changeMongoDocument)
	n.DELETE("/connections/:connection/documents", m.changeMongoDocument)
	n.GET("/connections/:connection/keys", m.redisKeys)
	n.GET("/connections/:connection/key-list", m.redisKeyList)
	n.DELETE("/connections/:connection/key-list", m.deleteRedisKeys)
	n.GET("/connections/:connection/value", m.redisValue)
	n.PUT("/connections/:connection/value", m.setRedisValue)
	n.DELETE("/connections/:connection/value", m.deleteRedisValue)
}
func (m *Module) noSQLConnections(c *gin.Context) {
	ctx, engine := c.Request.Context(), c.Param("engine")
	installed, err := m.ensureNoSQLLocal(ctx, engine)
	if err != nil {
		failure(c, err)
		return
	}
	instances := m.localInstances(ctx, engine)
	if err := m.syncNoSQLInstances(ctx, engine, instances); err != nil {
		failure(c, err)
		return
	}
	var rows []store.Setting
	if err := noSQLConnectionSettings(m.db.WithContext(ctx), engine).Order("key").Find(&rows).Error; err != nil {
		failure(c, err)
		return
	}
	out := []gin.H{}
	for _, row := range rows {
		var v noSQLConnection
		if err := json.Unmarshal([]byte(row.Value), &v); err != nil {
			failure(c, err)
			return
		}
		item := gin.H{"local": v.IsLocal, "id": v.ID, "name": v.Name, "host": v.Host, "port": v.Port, "username": v.Username, "tls": v.TLS, "authSource": v.AuthSource, "hasPassword": v.PasswordEnc != ""}
		if v.InstanceID != "" {
			instance, ok := instances[v.InstanceID]
			if !ok {
				continue
			}
			item["instanceId"], item["version"], item["running"] = instance.ID, instance.Version, instance.Running
		} else if v.IsLocal && !installed {
			continue
		}
		out = append(out, item)
	}
	response.OK(c, out)
}
func (m *Module) saveNoSQLConnection(c *gin.Context) {
	var in struct {
		ID         string  `json:"id"`
		Name       string  `json:"name"`
		Host       string  `json:"host"`
		Port       int     `json:"port"`
		Username   string  `json:"username"`
		Password   *string `json:"password"`
		TLS        bool    `json:"tls"`
		AuthSource string  `json:"authSource"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" || len([]rune(in.Name)) > 64 || in.Host == "" || strings.ContainsAny(in.Host, "/\r\n\t") || in.Port < 1 || in.Port > 65535 {
		response.FailEvent(c, response.Invalid, "api.invalid_connection_name_address_or_port")
		return
	}
	v := noSQLConnection{ID: in.ID, Name: in.Name, Host: in.Host, Port: in.Port, Username: in.Username, TLS: in.TLS, AuthSource: in.AuthSource}
	if v.AuthSource == "" {
		v.AuthSource = "admin"
	}
	engine := c.Param("engine")
	var previous noSQLConnection
	if v.ID == "" {
		v.ID = store.ID()
	} else {
		var old store.Setting
		if err := m.db.First(&old, "key = ?", "database."+engine+"."+v.ID).Error; err != nil {
			failure(c, err)
			return
		}
		if err := json.Unmarshal([]byte(old.Value), &previous); err != nil {
			failure(c, err)
			return
		}
		if previous.IsLocal {
			// 本机只维护认证，不允许将自动实例改成手工远程连接。
			v = previous
			v.Username = strings.TrimSpace(in.Username)
		}
		v.PasswordEnc = previous.PasswordEnc
	}
	if engine == "redis" && v.IsLocal {
		if v.Username != "" && v.Username != "default" {
			response.FailEvent(c, response.Invalid, "api.this_redis_only_supports_default_users_leave")
			return
		}
		if in.Password != nil && strings.ContainsAny(*in.Password, "\x00\r\n") {
			response.FailEvent(c, response.Invalid, "api.the_r_dis_password_does_not_contain")
			return
		}
	}
	if in.Password != nil {
		v.PasswordEnc = ""
		if *in.Password != "" {
			var err error
			v.PasswordEnc, err = store.Encrypt(m.cfg.AESKey, *in.Password)
			if err != nil {
				failure(c, err)
				return
			}
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		failure(c, err)
		return
	}
	ctx := c.Request.Context()
	save := func() error {
		return m.db.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).Create(&store.Setting{Key: "database." + engine + "." + v.ID, Value: string(b)}).Error
	}
	if engine == "redis" && v.IsLocal && in.Password != nil {
		err = m.packages.ApplicationChange("redis", func() error {
			return m.syncLocalRedisPassword(ctx, previous, *in.Password, save)
		})
	} else {
		err = save()
	}
	if err != nil {
		failure(c, err)
		return
	}
	response.OK(c, gin.H{"id": v.ID})
}

func (m *Module) revealNoSQLConnectionPassword(c *gin.Context) {
	var row store.Setting
	if err := m.db.First(&row, "key = ?", "database."+c.Param("engine")+"."+c.Param("connection")).Error; err != nil {
		failure(c, err)
		return
	}
	var v noSQLConnection
	if err := json.Unmarshal([]byte(row.Value), &v); err != nil {
		failure(c, err)
		return
	}
	password := ""
	if v.PasswordEnc != "" {
		var err error
		password, err = store.Decrypt(m.cfg.AESKey, v.PasswordEnc)
		if err != nil {
			failure(c, localize.Error("error.unable_to_read_connection_password"))
			return
		}
	}
	c.Header("Cache-Control", "no-store")
	response.OK(c, gin.H{"password": password})
}

func (m *Module) syncLocalRedisPassword(ctx context.Context, current noSQLConnection, newPassword string, save func() error) error {
	instanceID := current.InstanceID
	if instanceID == "" {
		instanceID = "default"
	}
	instance, err := m.packages.DatabaseInstance(ctx, "redis", instanceID)
	if err != nil {
		return localize.Wrap("error.reading_redis_instance_failed", 0, err)
	}
	if instance.ContainerID == "" {
		return localize.Error("error.the_redis_instance_does_not_exist")
	}
	remote := instance.RemoteAccess
	if instance.PendingRemoteAccess != nil {
		remote = *instance.PendingRemoteAccess
	}
	if remote || instance.Running && instance.RemoteAccess {
		if err := pkgmgr.ValidateRedisRemotePassword(newPassword); err != nil {
			return err
		}
	}
	switch instance.Status {
	case "running", "created", "exited":
	default:
		return localize.Error("error.redis_instance_status_does_not_support_reclassification")
	}
	diskPassword, err := m.packages.DatabaseInstancePassword("redis", instanceID)
	if err != nil {
		return localize.Wrap("error.failed_to_read_the_redis_startup_password", 0, err)
	}
	writePassword := func(password string) error {
		return m.packages.SetDatabaseInstancePassword("redis", instanceID, password)
	}
	if !instance.Running {
		return saveRedisPassword(newPassword, diskPassword, writePassword, save)
	}
	if instance.Port == 0 {
		return localize.Error("error.redis_instance_does_not_have_a_local")
	}
	target := noSQLConnection{Host: "127.0.0.1", Port: instance.Port}
	candidates := []string{diskPassword}
	if current.PasswordEnc != "" {
		if plain, err := store.Decrypt(m.cfg.AESKey, current.PasswordEnc); err == nil && !slices.Contains(candidates, plain) {
			candidates = append(candidates, plain)
		}
	}
	if !slices.Contains(candidates, "") {
		candidates = append(candidates, "")
	}
	for _, password := range candidates {
		var oldPassword string
		attempted := false
		err = withRedisConnection(ctx, target, password, "0", func(r *redisConnection) error {
			value, err := r.cmd("CONFIG", "GET", "requirepass")
			if err != nil {
				return err
			}
			values, ok := value.([]any)
			if !ok || len(values) != 2 {
				return localize.Error("error.redis_did_not_return_the_current_password")
			}
			oldPassword, ok = values[1].(string)
			if !ok {
				return localize.Error("error.redis_current_password_configuration_is_invalid")
			}
			attempted = true
			_, err = r.cmd("CONFIG", "SET", "requirepass", newPassword)
			return err
		})
		if !attempted {
			continue
		}
		if err == nil {
			err = saveRedisPassword(newPassword, diskPassword, writePassword, save)
			if err == nil {
				return nil
			}
		} else {
			var reply redisReplyError
			if errors.As(err, &reply) {
				return localize.Error("error.redis_refused_to_update_password_configuration")
			}
			err = localize.Error("error.could_not_verify_the_redis_password_update")
		}
		// 请求已断开时也要完成回滚。先用新密码连接，再尝试修改前的凭据。
		restore := func(credential string) error {
			return withRedisConnection(context.WithoutCancel(ctx), target, credential, "0", func(r *redisConnection) error {
				_, err := r.cmd("CONFIG", "SET", "requirepass", oldPassword)
				return err
			})
		}
		if restore(newPassword) != nil && (newPassword == password || restore(password) != nil) {
			err = errors.Join(err, localize.Error("error.failed_to_restore_redis_running_password_check"))
		}
		return err
	}
	return localize.Error("error.could_not_verify_redis_current_password_or")
}

// 启动密码文件必须保留 bind mount 的 inode，因此写入失败也要恢复旧内容。
func saveRedisPassword(newPassword, oldPassword string, write func(string) error, save func() error) error {
	err := write(newPassword)
	if err != nil {
		err = localize.Wrap("error.failed_to_save_the_redis_startup_password", 0, err)
	} else if err = save(); err != nil {
		err = localize.Wrap("error.save_redis_panel_proof_failed", 0, err)
	} else {
		return nil
	}
	if restoreErr := write(oldPassword); restoreErr != nil {
		return errors.Join(err, localize.Wrap("error.failed_to_restore_the_redis_startup_password", 0, restoreErr))
	}
	return err
}
func (m *Module) deleteNoSQLConnection(c *gin.Context) {
	v, _, err := m.noSQLConnection(c)
	if err != nil {
		failure(c, err)
		return
	}
	if v.IsLocal {
		response.FailEvent(c, response.Invalid, "api.auto_manage_on_line_connection_cannot_delete")
		return
	}
	engine := c.Param("engine")
	release, err := m.tasks.Acquire(LockKey(engine + ":" + v.ID))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()
	err = m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&store.Setting{}, "key = ?", "database."+engine+"."+v.ID).Error; err != nil {
			return err
		}
		if engine == "mongodb" {
			if err := tx.Where("connection_id = ?", v.ID).Delete(&store.MongoMetadata{}).Error; err != nil {
				return err
			}
			if err := tx.Where("engine = ? AND server_id = ?", "mongodb", v.ID).Delete(&databaseRecord{}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		failure(c, err)
		return
	}
	response.OK(c, nil)
}
func (m *Module) noSQLConnection(c *gin.Context) (noSQLConnection, string, error) {
	return m.readNoSQLConnection(c.Request.Context(), c.Param("engine"), c.Param("connection"))
}
func (m *Module) readNoSQLConnection(ctx context.Context, engine, connection string) (noSQLConnection, string, error) {
	var row store.Setting
	var v noSQLConnection
	if err := m.db.WithContext(ctx).First(&row, "key = ?", "database."+engine+"."+connection).Error; err != nil {
		return v, "", err
	}
	if err := json.Unmarshal([]byte(row.Value), &v); err != nil {
		return v, "", err
	}
	if v.InstanceID != "" {
		if _, err := m.packages.RunningDatabaseInstance(ctx, engine, v.InstanceID, v.Port); err != nil {
			return v, "", err
		}
	}
	password := ""
	if v.PasswordEnc != "" {
		var err error
		password, err = store.Decrypt(m.cfg.AESKey, v.PasswordEnc)
		if err != nil {
			return v, "", err
		}
	}
	return v, password, nil
}
func (m *Module) withMongo(c *gin.Context, fn func(context.Context, *mongo.Client) error) {
	if c.Param("engine") != "mongodb" {
		response.FailEvent(c, response.Invalid, "api.for_mongodb_only")
		return
	}
	v, password, err := m.noSQLConnection(c)
	if err != nil {
		failure(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	client, err := connectMongo(ctx, v, password)
	if err != nil {
		failure(c, err)
		return
	}
	defer client.Disconnect(context.WithoutCancel(ctx))
	if err = fn(ctx, client); err != nil {
		failure(c, localize.Error("error.mongodb_operation_failed", response.Summary(err.Error(), password)))
		return
	}
}
func (m *Module) noSQLDatabases(c *gin.Context) {
	if c.Param("engine") == "redis" {
		m.redisDatabases(c)
		return
	}
	m.withMongo(c, func(ctx context.Context, client *mongo.Client) error {
		rows, _, err := m.mongoDatabaseRows(ctx, client, c.Param("connection"), nil)
		if err == nil {
			response.OK(c, rows)
		}
		return err
	})
}

func (m *Module) mongoCatalogRows(ctx context.Context, id string, window *catalogWindow) ([]gin.H, int, error) {
	conn, password, err := m.readNoSQLConnection(ctx, "mongodb", id)
	if err != nil {
		return nil, 0, err
	}
	client, err := connectMongo(ctx, conn, password)
	if err != nil {
		return nil, 0, errors.New(response.Summary(err.Error(), password))
	}
	defer client.Disconnect(context.WithoutCancel(ctx))
	rows, count, err := m.mongoDatabaseRows(ctx, client, id, window)
	if err != nil {
		return nil, 0, errors.New(response.Summary(err.Error(), password))
	}
	return rows, count, nil
}

func (m *Module) mongoDatabaseRows(ctx context.Context, client *mongo.Client, id string, window *catalogWindow) ([]gin.H, int, error) {
	result, err := client.ListDatabases(ctx, bson.D{})
	if err != nil {
		return nil, 0, err
	}
	databases := slices.DeleteFunc(result.Databases, func(db mongo.DatabaseSpecification) bool {
		return (db.Name == "admin" || db.Name == "local" || db.Name == "config") || (window != nil && !strings.Contains(strings.ToLower(db.Name), window.keyword))
	})
	total := len(databases)
	if window != nil {
		start := min(window.offset, total)
		databases = databases[start : start+min(window.limit, total-start)]
	}
	out := []gin.H{}
	if len(databases) == 0 {
		return out, total, nil
	}
	names := make([]string, 0, len(databases))
	for _, db := range databases {
		names = append(names, db.Name)
	}
	var records []databaseRecord
	if err := m.db.WithContext(ctx).Where("engine = ? AND server_id = ? AND name IN ?", "mongodb", id, names).Find(&records).Error; err != nil {
		return nil, 0, err
	}
	var metadata []store.MongoMetadata
	if err := m.db.WithContext(ctx).Where("connection_id = ? AND name IN ?", id, names).Find(&metadata).Error; err != nil {
		return nil, 0, err
	}
	notes := map[string]store.MongoMetadata{}
	for _, row := range metadata {
		notes[row.Name] = row
	}
	var backups []struct {
		Database string
		Count    int64
	}
	if err := m.db.WithContext(ctx).Model(&store.MongoBackup{}).Select("\"database\",count(*) AS count").Where("connection_id = ? AND \"database\" IN ?", id, names).Group("database").Scan(&backups).Error; err != nil {
		return nil, 0, err
	}
	counts := map[string]int64{}
	for _, row := range backups {
		counts[row.Database] = row.Count
	}
	stamps := map[string]time.Time{}
	for _, record := range records {
		stamps[record.Name] = record.CreatedAt
	}
	for _, db := range databases {
		row := gin.H{"name": db.Name, "size": db.SizeOnDisk, "system": false}
		users, userErr := mongoUsers(ctx, client, db.Name)
		note := notes[db.Name]
		username := note.Username
		recorded := slices.Contains(users, username) && username != "" && note.PasswordEnc != ""
		if !slices.Contains(users, username) {
			username = ""
			if len(users) == 1 {
				username = users[0]
			}
		}
		row["users"], row["username"], row["hasPassword"], row["remark"], row["backupCount"] = users, username, recorded, note.Remark, counts[db.Name]
		if userErr != nil {
			row["userNotice"] = "当前连接无权读取此库用户，请使用具备查看用户权限的账号"
		}
		if stamp, ok := stamps[db.Name]; ok {
			row["createdAt"] = stamp
		}
		out = append(out, row)
	}
	return out, total, nil
}

func (m *Module) createNoSQLDatabase(c *gin.Context) {
	if c.Param("engine") != "mongodb" {
		response.FailEvent(c, response.Invalid, "api.redis_logic_library_is_determined_by_service")
		return
	}
	var in struct {
		Name       string `json:"name"`
		Collection string `json:"collection"`
		Username   string `json:"username"`
		Password   string `json:"password"`
	}
	if !response.Bind(c, &in) {
		return
	}
	autoUser := in.Collection == "" && in.Username == "" && in.Password == ""
	if in.Collection == "" {
		in.Collection = "init"
	}
	if !mongoDatabaseName.MatchString(in.Name) || !mongoCollectionName.MatchString(in.Collection) || in.Name == "admin" || in.Name == "local" || in.Name == "config" {
		response.FailEvent(c, response.Invalid, "api.invalid_database_or_initial_pool_name")
		return
	}
	if autoUser {
		in.Username = in.Name
		in.Password = rand.Text()
	}
	if (in.Username == "") != (in.Password == "") || len(in.Username) > 128 || strings.ContainsRune(in.Username, 0) || len(in.Password) > 4096 || strings.ContainsRune(in.Password, 0) {
		response.FailEvent(c, response.Invalid, "api.the_exclusive_username_and_password_must_be")
		return
	}
	release, err := m.tasks.Acquire(LockKey("mongodb:" + c.Param("connection")))
	if err != nil {
		failure(c, err)
		return
	}
	c.Set("panel.auditName", in.Name)
	defer release()
	m.withMongo(c, func(ctx context.Context, client *mongo.Client) error {
		existing, err := client.ListDatabaseNames(ctx, bson.D{{Key: "name", Value: in.Name}})
		if err != nil {
			return err
		}
		if len(existing) > 0 {
			return localize.Error("error.database_already_exists_please_manage_its_collections")
		}

		if err := client.Database(in.Name).CreateCollection(ctx, in.Collection); err != nil {
			return err
		}
		if in.Username != "" {
			if err := m.mongoCreateAccount(ctx, client, c.Param("connection"), in.Name, in.Username, in.Password); err != nil {
				return localize.Wrap("error.the_database_has_been_created_account_numbers", 0, err)
			}
		}
		record := databaseRecord{Engine: "mongodb", ServerID: c.Param("connection"), Name: in.Name, CreatedAt: time.Now().UTC()}
		if err := m.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&record).Error; err != nil {
			return localize.Error("error.database_created_but_creation_time_saved_failed")
		}
		response.OK(c, nil)
		return nil
	})
}
func (m *Module) dropNoSQLDatabase(c *gin.Context) {
	name := c.Param("database")
	var in struct {
		ConfirmName  string `json:"confirmName"`
		Confirmation string `json:"confirmation"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if !localize.ValidConfirmation(in.Confirmation, "confirm.database") || in.ConfirmName != name || !mongoDatabaseName.MatchString(name) || name == "admin" || name == "local" || name == "config" {
		response.FailEvent(c, response.Invalid, "api.please_confirm_the_name_of_the_database")
		return
	}
	if c.Param("engine") == "redis" {
		response.FailEvent(c, response.Invalid, "api.redis_does_not_support_the_deletion_of")
		return
	}
	release, err := m.tasks.Acquire(LockKey("mongodb:" + c.Param("connection")))
	if err != nil {
		failure(c, err)
		return
	}
	c.Set("panel.auditName", name)
	defer release()
	m.withMongo(c, func(ctx context.Context, client *mongo.Client) error {
		if err := client.Database(name).Drop(ctx); err != nil {
			return err
		}
		if err := m.db.Where("engine = ? AND server_id = ? AND name = ?", "mongodb", c.Param("connection"), name).Delete(&databaseRecord{}).Error; err != nil {
			return localize.Error("error.database_deleted_but_panel_record_update_failed")
		}
		if err := m.db.Where("connection_id = ? AND name = ?", c.Param("connection"), name).Delete(&store.MongoMetadata{}).Error; err != nil {
			return localize.Error("error.database_deleted_but_panel_comment_cleanup_failed")
		}
		response.OK(c, nil)
		return nil
	})
}
func mongoTarget(c *gin.Context) (string, string, bool) {
	db, collection := c.Query("database"), c.Query("collection")
	if !mongoDatabaseName.MatchString(db) || (collection != "" && !mongoCollectionName.MatchString(collection)) {
		response.FailEvent(c, response.Invalid, "api.invalid_database_or_pool_name")
		return "", "", false
	}
	return db, collection, true
}

type mongoCollection struct {
	Name      string   `json:"name"`
	Count     *int64   `json:"count"`
	Size      *float64 `json:"size"`
	Average   *float64 `json:"average"`
	Storage   *float64 `json:"storage"`
	Indexes   *int64   `json:"indexes"`
	IndexSize *float64 `json:"indexSize"`
	Notice    string   `json:"notice"`
}

func (m *Module) mongoCollections(c *gin.Context) {
	db, _, ok := mongoTarget(c)
	if !ok {
		return
	}
	page, size, ok := response.Page(c, 100, 10)
	if !ok {
		return
	}
	m.withMongo(c, func(ctx context.Context, client *mongo.Client) error {
		names, err := client.Database(db).ListCollectionNames(ctx, bson.D{})
		if err != nil {
			return err
		}
		sort.Strings(names)
		start := min((page-1)*size, len(names))
		end := min(start+size, len(names))
		out := []mongoCollection{}
		for _, name := range names[start:end] {
			row := mongoCollection{Name: name}
			cursor, err := client.Database(db).Collection(name).Aggregate(ctx, mongo.Pipeline{
				bson.D{{Key: "$collStats", Value: bson.D{{Key: "storageStats", Value: bson.D{}}}}},
				bson.D{{Key: "$project", Value: bson.D{{Key: "count", Value: "$storageStats.count"}, {Key: "size", Value: "$storageStats.size"}, {Key: "average", Value: "$storageStats.avgObjSize"}, {Key: "storage", Value: "$storageStats.storageSize"}, {Key: "indexes", Value: "$storageStats.nindexes"}, {Key: "indexSize", Value: "$storageStats.totalIndexSize"}}}},
			})
			if err != nil {
				row.Notice = localize.FromRequest(c.Request).Render(localize.New("mongodb.collection_stats_unavailable"))
			} else {
				// 分片集合可能返回多条统计，按文档数加权平均对象大小。
				var count, indexes int64
				var logical, storage, indexSize float64
				for cursor.Next(ctx) {
					var stats struct {
						Count     int64   `bson:"count"`
						Size      float64 `bson:"size"`
						Storage   float64 `bson:"storage"`
						Indexes   int64   `bson:"indexes"`
						IndexSize float64 `bson:"indexSize"`
					}
					if err = cursor.Decode(&stats); err != nil {
						break
					}
					count += stats.Count
					logical += stats.Size
					storage += stats.Storage
					indexes = max(indexes, stats.Indexes)
					indexSize += stats.IndexSize
				}
				if err == nil {
					err = cursor.Err()
				}
				cursor.Close(ctx)
				if err != nil {
					row.Notice = localize.FromRequest(c.Request).Render(localize.New("mongodb.collection_stats_read_failed"))
				} else {
					average := float64(0)
					if count > 0 {
						average = logical / float64(count)
					}
					row.Count = &count
					row.Size = &logical
					row.Average = &average
					row.Storage = &storage
					row.Indexes = &indexes
					row.IndexSize = &indexSize
				}
			}
			out = append(out, row)
		}
		response.OK(c, gin.H{"list": out, "total": len(names)})
		return nil
	})
}
func (m *Module) createMongoCollection(c *gin.Context) {
	db, _, ok := mongoTarget(c)
	if !ok {
		return
	}
	var in struct {
		Name     string          `json:"name"`
		Document json.RawMessage `json:"document"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if db == "admin" || db == "local" || db == "config" || strings.HasPrefix(in.Name, "system.") || !mongoCollectionName.MatchString(in.Name) {
		response.FailEvent(c, response.Invalid, "api.the_group_name_is_invalid")
		return
	}
	var document bson.D
	if len(in.Document) > 0 && bson.UnmarshalExtJSON(in.Document, false, &document) != nil {
		response.FailEvent(c, response.Invalid, "api.the_initial_document_must_be_a_valid")
		return
	}
	m.withMongo(c, func(ctx context.Context, client *mongo.Client) error {
		if err := client.Database(db).CreateCollection(ctx, in.Name); err != nil {
			return err
		}
		if len(in.Document) > 0 {
			if _, err := client.Database(db).Collection(in.Name).InsertOne(ctx, document); err != nil {
				if cleanup := client.Database(db).Collection(in.Name).Drop(ctx); cleanup != nil {
					return localize.Error("error.initial_document_creation_failed_new_collection_cleanup")
				}
				return localize.Error("error.initial_document_creation_failed_empty_collection_cleared")
			}
		}
		response.OK(c, nil)
		return nil
	})
}
func (m *Module) mongoDocuments(c *gin.Context) {
	db, collection, ok := mongoTarget(c)
	if !ok {
		return
	}
	if collection == "" {
		response.FailEvent(c, response.Invalid, "api.please_select_a_collection")
		return
	}
	page, size, ok := response.Page(c, 100, 10)
	if !ok {
		return
	}
	m.withMongo(c, func(ctx context.Context, client *mongo.Client) error {
		total, err := client.Database(db).Collection(collection).CountDocuments(ctx, bson.D{})
		if err != nil {
			return err
		}
		cursor, err := client.Database(db).Collection(collection).Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}).SetSkip(int64((page-1)*size)).SetLimit(int64(size)).SetBatchSize(10))
		if err != nil {
			return err
		}
		defer cursor.Close(ctx)
		out := []json.RawMessage{}
		size, truncated := 0, false
		for cursor.Next(ctx) {
			raw, err := bson.MarshalExtJSON(cursor.Current, true, false)
			if err != nil {
				return err
			}
			if size+len(raw) > 2<<20 {
				truncated = true
				break
			}
			size += len(raw)
			out = append(out, json.RawMessage(raw))
		}
		if err = cursor.Err(); err != nil {
			return err
		}
		response.OK(c, gin.H{"list": out, "truncated": truncated, "total": total})
		return nil
	})
}
func (m *Module) insertMongoDocument(c *gin.Context) {
	db, collection, ok := mongoTarget(c)
	if !ok {
		return
	}
	if collection == "" || strings.HasPrefix(collection, "system.") || db == "admin" || db == "local" || db == "config" {
		response.FailEvent(c, response.Invalid, "api.please_select_the_business_pool")
		return
	}
	var in struct {
		Document json.RawMessage `json:"document"`
	}
	if !response.Bind(c, &in) {
		return
	}
	var document bson.D
	if err := bson.UnmarshalExtJSON(in.Document, false, &document); err != nil {
		response.FailEvent(c, response.Invalid, "api.document_must_be_a_valid_mongodb_extended")
		return
	}
	m.withMongo(c, func(ctx context.Context, client *mongo.Client) error {
		out, err := client.Database(db).Collection(collection).InsertOne(ctx, document)
		if err != nil {
			return err
		}
		response.OK(c, out)
		return nil
	})
}

func (m *Module) mongoRootPassword(c *gin.Context) {
	if c.Param("engine") != "mongodb" {
		response.FailEvent(c, response.Invalid, "api.for_mongodb_only")
		return
	}
	v, password, err := m.noSQLConnection(c)
	if err != nil {
		failure(c, err)
		return
	}
	if c.Request.Method == "POST" {
		if v.Username != "root" {
			password = ""
		}
		c.Header("Cache-Control", "no-store")
		response.OK(c, gin.H{"password": password})
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.Password == "" || len(in.Password) > 1024 || strings.ContainsRune(in.Password, 0) {
		response.FailEvent(c, response.Invalid, "api.please_enter_a_valid_new_password")
		return
	}
	encrypted, err := store.Encrypt(m.cfg.AESKey, in.Password)
	if err != nil {
		failure(c, err)
		return
	}
	release, err := m.tasks.Acquire(LockKey("mongodb:" + v.ID))
	if err != nil {
		failure(c, err)
		return
	}
	defer release()
	m.withMongo(c, func(ctx context.Context, client *mongo.Client) error {
		admin := client.Database("admin")
		var result struct {
			Users []bson.M `bson:"users"`
		}
		if err := admin.RunCommand(ctx, bson.D{{Key: "usersInfo", Value: "root"}}).Decode(&result); err != nil {
			return err
		}
		command := bson.D{{Key: "updateUser", Value: "root"}, {Key: "pwd", Value: in.Password}}
		if len(result.Users) == 0 {
			command = bson.D{{Key: "createUser", Value: "root"}, {Key: "pwd", Value: in.Password}, {Key: "roles", Value: bson.A{bson.D{{Key: "role", Value: "root"}, {Key: "db", Value: "admin"}}}}}
		}
		if err := admin.RunCommand(ctx, command).Err(); err != nil {
			return localize.Error("error.mogodb_administrator_password_change_failed_check_permissions")
		}
		v.Username = "root"
		v.AuthSource = "admin"
		v.PasswordEnc = encrypted
		raw, _ := json.Marshal(v)
		if err := m.db.Model(&store.Setting{}).Where("key = ?", "database.mongodb."+v.ID).Update("value", string(raw)).Error; err != nil {
			return localize.Error("error.the_mongodb_password_was_updated_but_the")
		}
		response.OK(c, nil)
		return nil
	})
}
