package backup

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type backupChannel struct {
	ID          string            `json:"id" gorm:"primaryKey"`
	Name        string            `json:"name"`
	Protocol    string            `json:"protocol"`
	Endpoint    string            `json:"endpoint"`
	Username    string            `json:"username"`
	Secret      string            `json:"-"`
	Fingerprint string            `json:"-"`
	Port        int               `json:"port,omitempty" gorm:"-"`
	Directory   string            `json:"directory,omitempty" gorm:"-"`
	Bucket      string            `json:"bucket,omitempty" gorm:"-"`
	Region      string            `json:"region,omitempty" gorm:"-"`
	PathStyle   bool              `json:"pathStyle,omitempty" gorm:"-"`
	FolderID    string            `json:"folderId,omitempty" gorm:"-"`
	Account     string            `json:"account,omitempty" gorm:"-"`
	Enabled     bool              `json:"enabled"`
	Fields      map[string]string `json:"fields,omitempty" gorm:"-"`
	Provider    string            `json:"provider,omitempty" gorm:"-"`
	Unavailable bool              `json:"unavailable,omitempty" gorm:"-"`
}

func (backupChannel) TableName() string { return "backup_channels" }

type channelStorage struct {
	webDAVClient *http.Client
	db           *gorm.DB
	key          string
	plugins      PluginStorage
	oauth        *gdriveOAuthStore
}

type channelInput struct {
	Name         string            `json:"name"`
	Protocol     string            `json:"protocol"`
	Endpoint     string            `json:"endpoint"`
	Username     string            `json:"username"`
	Password     string            `json:"password"`
	OAuthGrantID string            `json:"oauthGrantId"`
	Port         int               `json:"port"`
	Directory    *string           `json:"directory"`
	Bucket       string            `json:"bucket"`
	Region       string            `json:"region"`
	PathStyle    bool              `json:"pathStyle"`
	FolderID     string            `json:"folderId"`
	Enabled      bool              `json:"enabled"`
	Fields       map[string]string `json:"fields"`
}

var (
	errChannelJobs   = localize.Error("error.the_channel_is_still_being_cited_by")
	errChannelActive = localize.Error("error.the_channel_is_being_backed_up_please")
)

func sameChannelServer(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	port := func(endpoint *url.URL) string {
		if endpoint.Port() != "" {
			return endpoint.Port()
		}
		return map[string]string{"sftp": "22", "ftp": "21", "http": "80", "https": "443"}[endpoint.Scheme]
	}
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

func (s *channelStorage) StorageTargets() []StorageTarget {
	var rows []backupChannel
	_ = s.db.Where("enabled = ?", true).Select("id", "name", "protocol").Order("name").Find(&rows).Error
	providers, _ := s.providers(context.Background())
	available := make(map[string]bool, len(providers))
	for _, provider := range providers {
		available[provider.Protocol] = true
	}
	targets := make([]StorageTarget, 0, len(rows))
	for _, row := range rows {
		if !strings.HasPrefix(row.Protocol, PluginProtocolPrefix) || available[row.Protocol] {
			targets = append(targets, StorageTarget{ID: row.ID, Name: row.Name})
		}
	}
	return targets
}

func (m *Module) listChannels(c *gin.Context) {
	rows := []backupChannel{}
	query := m.db.WithContext(c.Request.Context()).Model(&backupChannel{})
	paged := response.PageRequested(c)
	var total int64
	if paged {
		page, size, ok := response.Page(c, 100, 10)
		if !ok {
			return
		}
		if query.Count(&total).Error != nil {
			response.FailEvent(c, response.Internal, "api.failed_to_read_backup_channels")
			return
		}
		query = query.Offset((page - 1) * size).Limit(size)
	}
	if err := query.Order("name, id").Find(&rows).Error; err != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_read_backup_channels")
		return
	}
	providers, err := m.channels.providers(localize.WithLocale(c.Request.Context(), localize.FromRequest(c.Request)))
	if err != nil {
		response.FailEvent(c, response.Internal, "api.failed_to_read_plugin_storage_service")
		return
	}
	descriptors := make(map[string]PluginProvider, len(providers))
	for _, provider := range providers {
		descriptors[provider.Protocol] = provider
	}
	for i := range rows {
		if pluginID, ok := strings.CutPrefix(rows[i].Protocol, PluginProtocolPrefix); ok {
			provider := descriptors[rows[i].Protocol]
			rows[i].Provider = provider.Name
			rows[i].Unavailable = rows[i].Provider == ""
			if rows[i].Unavailable {
				rows[i].Provider = pluginID
			}
			if fields, err := m.channels.readPluginFields(rows[i]); err == nil {
				for _, key := range fields.Hidden {
					delete(fields.Values, key)
				}
				for _, field := range provider.Fields {
					if field.Type == "password" {
						delete(fields.Values, field.Key)
					}
				}
				rows[i].Fields = fields.Values
			}
		}
		rows[i] = rows[i].view()
	}
	if paged {
		response.OK(c, gin.H{"list": rows, "total": total})
	} else {
		response.OK(c, rows)
	}
}

// 存储使用完整 URL，接口分别呈现 FTP/SFTP 的服务器、端口与备份目录。
func (row backupChannel) view() backupChannel {
	if row.Protocol == "ftp" || row.Protocol == "sftp" {
		endpoint, err := url.Parse(row.Endpoint)
		if err == nil {
			host := endpoint.Hostname()
			if strings.Contains(host, ":") {
				host = "[" + host + "]"
			}
			row.Endpoint = host
			row.Directory = path.Clean("/" + endpoint.Path)
			row.Port, _ = strconv.Atoi(endpoint.Port())
			if row.Port == 0 {
				row.Port = 21
				if row.Protocol == "sftp" {
					row.Port = 22
				}
			}
		}
	}
	if row.Protocol == "s3" {
		meta := parseS3Metadata(row.Fingerprint)
		row.Bucket = meta.Bucket
		row.Region = meta.Region
		row.Directory = meta.Prefix
		row.PathStyle = meta.PathStyle
	}
	if row.Protocol == "gdrive" {
		meta := parseGDriveMetadata(row.Fingerprint)
		row.FolderID = meta.FolderID
		row.Directory = meta.Prefix
		row.Account = meta.Email
	}
	return row
}

func (s *channelStorage) draft(in channelInput, old backupChannel) (channelTarget, error) {
	in.Name, in.Username = strings.TrimSpace(in.Name), strings.TrimSpace(in.Username)
	address := strings.TrimSpace(in.Endpoint)
	if in.Protocol == "gdrive" {
		address = gdriveDefaultEndpoint
	}
	if (in.Protocol == "ftp" || in.Protocol == "sftp") && !strings.Contains(address, "://") {
		if net.ParseIP(address) != nil && strings.Contains(address, ":") {
			address = "[" + address + "]"
		}
		address = in.Protocol + "://" + address
	}
	if in.Protocol == "s3" {
		if address != "" && !strings.Contains(address, "://") {
			address = "https://" + address
		}
		address = strings.TrimRight(address, "/")
	}
	endpoint, err := url.Parse(address)
	if err != nil || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.ForceQuery || endpoint.Fragment != "" || strings.IndexFunc(endpoint.Path, unicode.IsControl) >= 0 {
		return channelTarget{}, localize.Error("error.please_complete_the_server_directory_address_without")
	}
	schemes := map[string][]string{"webdav": {"http", "https"}, "ftp": {"ftp"}, "sftp": {"sftp"}, "s3": {"http", "https"}, "gdrive": {"https"}}
	validScheme := false
	for _, scheme := range schemes[in.Protocol] {
		validScheme = validScheme || endpoint.Scheme == scheme
	}
	if !validScheme || in.Name == "" || len(in.Name) > 128 || len(in.Endpoint) > 4096 || len(in.Username) > 256 || len(in.Password) > 4096 || strings.IndexFunc(in.Username+in.Password, unicode.IsControl) >= 0 || (in.Protocol != "webdav" && in.Protocol != "gdrive" && in.Username == "") {
		return channelTarget{}, localize.Error("error.please_check_the_channel_name_protocol_address")
	}
	fingerprint := ""
	if in.Protocol == "gdrive" {
		folderID, err := normalizeGDriveFolderID(in.FolderID)
		if err != nil {
			return channelTarget{}, err
		}
		prefix := ""
		if in.Directory != nil {
			prefix, err = normalizeGDrivePrefix(*in.Directory)
			if err != nil {
				return channelTarget{}, err
			}
		}
		var email, relayURL string
		var sec gdriveSecret
		if grantID := strings.TrimSpace(in.OAuthGrantID); grantID != "" {
			if s.oauth == nil {
				return channelTarget{}, localize.Error("backup.gdrive.oauth_grant_expired")
			}
			grant, ok := s.oauth.peekGrant(grantID)
			if !ok {
				return channelTarget{}, localize.Error("backup.gdrive.oauth_grant_expired")
			}
			relayURL = grant.RelayURL
			sec.RefreshToken = grant.RefreshToken
			email = grant.Email
			in.Username = grant.Email
		} else if old.ID != "" && old.Protocol == "gdrive" {
			oldMeta := parseGDriveMetadata(old.Fingerprint)
			plain, err := store.Decrypt(s.key, old.Secret)
			if err != nil {
				return channelTarget{}, localize.Error("error.could_not_read_the_current_password_enter")
			}
			sec = parseGDriveSecret(plain)
			relayURL = oldMeta.RelayURL
			email = oldMeta.Email
			in.Username = old.Username
		}
		if sec.RefreshToken == "" {
			return channelTarget{}, localize.Error("backup.gdrive.credentials_required")
		}
		if relayURL == "" {
			relayURL = gdriveRelayBaseURL()
		}
		fingerprint = encodeGDriveMetadata(gdriveMetadata{
			FolderID: folderID,
			Prefix:   prefix,
			Email:    email,
			RelayURL: relayURL,
		})
		row := backupChannel{ID: old.ID, Name: in.Name, Protocol: in.Protocol, Endpoint: endpoint.String(), Username: in.Username, Fingerprint: fingerprint, Enabled: in.Enabled}
		return channelTarget{backupChannel: row, url: endpoint, password: encodeGDriveSecret(sec), storage: s, unsaved: true}, nil
	}
	if in.Protocol == "s3" {
		if endpoint.Path != "" && endpoint.Path != "/" {
			return channelTarget{}, localize.Error("backup.s3.endpoint_root")
		}
		endpoint.Path, endpoint.RawPath = "", ""
		bucket, err := normalizeS3Bucket(in.Bucket)
		if err != nil {
			return channelTarget{}, err
		}
		region, err := normalizeS3Region(in.Region)
		if err != nil {
			return channelTarget{}, err
		}
		prefix := ""
		if in.Directory != nil {
			prefix, err = normalizeS3Prefix(*in.Directory)
			if err != nil {
				return channelTarget{}, err
			}
		}
		fingerprint = encodeS3Metadata(s3Metadata{
			Bucket:    bucket,
			Region:    region,
			Prefix:    prefix,
			PathStyle: in.PathStyle,
		})
	}
	if in.Protocol == "ftp" || in.Protocol == "sftp" {
		port := in.Port
		if port == 0 && endpoint.Port() != "" {
			port, _ = strconv.Atoi(endpoint.Port())
		}
		if port == 0 {
			port = 21
			if in.Protocol == "sftp" {
				port = 22
			}
		}
		if port < 1 || port > 65535 {
			return channelTarget{}, localize.Error("error.port_must_be_1_to_65535")
		}
		endpoint.Host = net.JoinHostPort(endpoint.Hostname(), strconv.Itoa(port))
		if in.Directory != nil {
			directory := strings.TrimSpace(*in.Directory)
			if !path.IsAbs(directory) || len(directory) > 4096 || strings.IndexFunc(directory, unicode.IsControl) >= 0 {
				return channelTarget{}, localize.Error("error.a_backup_directory_must_be_the_absolute")
			}
			endpoint.Path = path.Clean(directory)
			endpoint.RawPath = ""
		}
	}
	previous, _ := url.Parse(old.Endpoint)
	if in.Protocol == "sftp" && in.Password == "" && sameChannelServer(previous, endpoint) {
		fingerprint = old.Fingerprint
	}
	if old.ID != "" && in.Password == "" && in.Username != "" {
		password, err := store.Decrypt(s.key, old.Secret)
		if err != nil {
			return channelTarget{}, localize.Error("error.could_not_read_the_current_password_enter")
		}
		address, _ := url.Parse(old.Endpoint)
		if password != "" && (!sameChannelServer(address, endpoint) || in.Protocol != old.Protocol || in.Username != old.Username) {
			return channelTarget{}, localize.Error("error.please_refill_the_password_after_changing_the")
		}
		in.Password = password
	}
	if in.Protocol == "s3" && in.Password == "" {
		return channelTarget{}, localize.Error("backup.s3.secret_required")
	}
	row := backupChannel{ID: old.ID, Name: in.Name, Protocol: in.Protocol, Endpoint: endpoint.String(), Username: in.Username, Fingerprint: fingerprint, Enabled: in.Enabled}
	return channelTarget{backupChannel: row, url: endpoint, password: in.Password, storage: s, unsaved: true}, nil
}

func (m *Module) saveChannel(c *gin.Context) {
	var in channelInput
	if !response.Bind(c, &in) {
		return
	}
	db := m.db.WithContext(c.Request.Context())
	var old backupChannel
	if id := c.Param("id"); id != "" {
		if err := db.First(&old, "id = ?", id).Error; err != nil {
			channelFailure(c, err)
			return
		}
	}
	if strings.HasPrefix(in.Protocol, PluginProtocolPrefix) || strings.HasPrefix(old.Protocol, PluginProtocolPrefix) {
		if old.ID != "" && old.Protocol != in.Protocol {
			response.FailEvent(c, response.Invalid, "api.plugin_channel_type_is_fixed_please_create")
			return
		}
		m.savePluginChannel(c, in, old)
		return
	}
	target, err := m.channels.draft(in, old)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	row := target.backupChannel
	row.Secret, err = store.Encrypt(m.channels.key, target.password)
	if err != nil {
		response.FailEvent(c, response.Internal, "api.could_not_save_channel_evidence")
		return
	}
	if row.ID == "" {
		row.ID = store.ID()
		err = db.Create(&row).Error
	} else {
		err = db.Transaction(func(tx *gorm.DB) error {
			if old.backupLocation() != row.backupLocation() {
				if err := checkChannelLocation(tx, row.ID); err != nil {
					return err
				}
			}
			result := tx.Model(&row).Select("name", "protocol", "endpoint", "username", "secret", "fingerprint", "enabled").Updates(row)
			if result.Error == nil && result.RowsAffected == 0 {
				return gorm.ErrRecordNotFound
			}
			return result.Error
		})
	}
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed: backup_channels.name") {
			response.FailEvent(c, response.Conflict, "api.backup_channel_name_already_exists")
		} else {
			channelFailure(c, err)
		}
		return
	}
	if in.Protocol == "gdrive" && strings.TrimSpace(in.OAuthGrantID) != "" && m.channels.oauth != nil {
		m.channels.oauth.deleteGrant(strings.TrimSpace(in.OAuthGrantID))
	}
	response.OK(c, row.view())
}

func checkChannelLocation(tx *gorm.DB, id string) error {
	if err := checkPendingBackupChannel(tx, id); err != nil {
		return err
	}
	var count int64
	if err := tx.Table("cron_jobs").Joins("JOIN tasks ON tasks.cron_job_id = cron_jobs.id").Where(channelJobCondition+" AND tasks.status = ?", id, "running").Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return errChannelActive
	}
	return nil
}

func channelFailure(c *gin.Context, err error) {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.FailEvent(c, response.NotFound, "api.backup_channel_does_not_exist")
	case errors.Is(err, errChannelJobs), errors.Is(err, errChannelActive), errors.Is(err, errChannelPendingBackup):
		response.FailError(c, response.Conflict, err)
	default:
		response.FailEvent(c, response.Internal, "api.backup_channel_operation_failed")
	}
}

const channelJobCondition = "CASE WHEN json_valid(cron_jobs.config) THEN json_extract(cron_jobs.config, '$.backupStorageId') END = ?"

func (m *Module) deleteChannel(c *gin.Context) {
	id := c.Param("id")
	err := m.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		if err := checkPendingBackupChannel(tx, id); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&store.CronJob{}).Where(channelJobCondition, id).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return errChannelJobs
		}
		result := tx.Delete(&backupChannel{}, "id = ?", id)
		if result.Error == nil && result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return result.Error
	})
	if err != nil {
		channelFailure(c, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) testChannel(c *gin.Context) {
	var in struct {
		ID     string        `json:"id"`
		Config *channelInput `json:"config"`
	}
	if !response.Bind(c, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	var old backupChannel
	if in.ID != "" {
		if err := m.db.WithContext(ctx).First(&old, "id = ?", in.ID).Error; err != nil {
			channelFailure(c, err)
			return
		}
	}
	if in.Config == nil && old.ID == "" {
		response.FailEvent(c, response.Invalid, "api.please_select_or_fill_in_a_backup")
		return
	}
	if strings.HasPrefix(old.Protocol, PluginProtocolPrefix) || in.Config != nil && strings.HasPrefix(in.Config.Protocol, PluginProtocolPrefix) {
		if in.Config != nil && old.ID != "" && old.Protocol != in.Config.Protocol {
			response.FailEvent(c, response.Invalid, "api.please_use_the_old_channel_type_to")
			return
		}
		row := old
		var err error
		if in.Config != nil {
			row, err = m.channels.draftPluginChannel(ctx, *in.Config, old)
		}
		if err == nil {
			var body io.ReadCloser
			body, err = m.channels.callPlugin(ctx, row, "test", "", nil)
			if err == nil {
				_ = body.Close()
			}
		}
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		response.OK(c, nil)
		return
	}
	var target channelTarget
	var err error
	if in.Config != nil {
		target, err = m.channels.draft(*in.Config, old)
	} else {
		target, err = m.channels.openTarget(old)
	}
	if err == nil {
		err = target.test(ctx)
	}
	if err != nil {
		if ctx.Err() != nil {
			err = localize.Error("error.connection_testing_timeout_check_server_address_and")
		}
		response.FailError(c, response.Invalid, err)
		return
	}
	response.OK(c, nil)
}

func (m *Module) toggleChannel(c *gin.Context) {
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !response.Bind(c, &in) {
		return
	}
	if in.Enabled == nil {
		response.FailEvent(c, response.Invalid, "api.please_select_channel_status")
		return
	}
	result := m.db.WithContext(c.Request.Context()).Model(&backupChannel{}).Where("id = ?", c.Param("id")).Update("enabled", *in.Enabled)
	if result.Error != nil {
		response.FailEvent(c, response.Internal, "api.could_not_update_the_channel_status")
		return
	}
	if result.RowsAffected == 0 {
		response.FailEvent(c, response.NotFound, "api.backup_channel_does_not_exist")
		return
	}
	response.OK(c, nil)
}
