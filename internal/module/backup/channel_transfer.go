package backup

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/textproto"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"ezpanel/internal/config"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/store"
	"github.com/jlaffaye/ftp"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type channelTarget struct {
	backupChannel
	url      *url.URL
	password string
	storage  *channelStorage
	unsaved  bool
}

var errChannelMissing = localize.Error("error.remote_backup_channel_does_not_exist")

func (s *channelStorage) target(ctx context.Context, id string, uploading bool) (channelTarget, error) {
	var row backupChannel
	if err := s.db.WithContext(ctx).First(&row, "id = ?", id).Error; err != nil {
		return channelTarget{}, errChannelMissing
	}
	if uploading && !row.Enabled {
		return channelTarget{}, localize.Error("error.remote_backup_channel_disabled")
	}
	return s.openTarget(row)
}

func (s *channelStorage) openTarget(row backupChannel) (channelTarget, error) {
	if strings.HasPrefix(row.Protocol, PluginProtocolPrefix) {
		return channelTarget{backupChannel: row, storage: s}, nil
	}
	address, err := url.Parse(row.Endpoint)
	if err != nil {
		return channelTarget{}, localize.Error("error.remote_backup_channel_address_invalid")
	}
	password, err := store.Decrypt(s.key, row.Secret)
	if err != nil {
		return channelTarget{}, localize.Error("error.could_not_read_credentials_for_the_remote")
	}
	return channelTarget{backupChannel: row, url: address, password: password, storage: s}, nil
}

func (target channelTarget) remotePath(key string) string {
	return path.Join("/", target.url.Path, key)
}

func (target channelTarget) address(defaultPort string) string {
	port := target.url.Port()
	if port == "" {
		port = defaultPort
	}
	return net.JoinHostPort(target.url.Hostname(), port)
}

func backupDial(ctx context.Context, network, address string) (net.Conn, error) {
	dial := pathsafe.NewSSRFDialContext(pathsafe.SSRFOptions{
		DialTimeout: 10 * time.Second,
	})
	conn, err := dial(ctx, network, address)
	if err == nil {
		context.AfterFunc(ctx, func() { _ = conn.Close() })
	}
	return conn, err
}

func (target channelTarget) ftp(ctx context.Context) (*ftp.ServerConn, error) {
	conn, err := ftp.Dial(target.address("21"), ftp.DialWithDialFunc(func(network, address string) (net.Conn, error) {
		return backupDial(ctx, network, address)
	}))
	if err != nil {
		return nil, localize.Error("error.could_not_connect_to_ftp_backup_server")
	}
	if err := conn.Login(target.Username, target.password); err != nil {
		_ = conn.Quit()
		return nil, localize.Error("error.ftp_login_failed")
	}
	return conn, nil
}

func (target channelTarget) sftp(ctx context.Context) (*sftp.Client, error) {
	address := target.address("22")
	conn, err := backupDial(ctx, "tcp", address)
	if err != nil {
		return nil, localize.Error("error.could_not_connect_to_sftp_backup_server")
	}
	fingerprint := ""
	config := &ssh.ClientConfig{
		User: target.Username, Auth: []ssh.AuthMethod{ssh.Password(target.password)},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			fingerprint = ssh.FingerprintSHA256(key)
			if target.Fingerprint != "" && fingerprint != target.Fingerprint {
				return localize.Error("error.sftp_server_public_key_changed_please_refill")
			}
			return nil
		},
	}
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	session, channels, requests, err := ssh.NewClientConn(conn, address, config)
	if err != nil {
		_ = conn.Close()
		return nil, localize.Wrap("error.sftp_authentication_failed", 0, err)
	}
	_ = conn.SetDeadline(time.Time{})
	client, err := sftp.NewClient(ssh.NewClient(session, channels, requests))
	if err != nil {
		_ = session.Close()
		return nil, localize.Error("error.sftp_subsystem_not_available")
	}
	// 首次认证成功后自动记录主机公钥，后续连接校验服务器身份（草稿测试不写库）。
	if !target.unsaved && target.ID != "" && target.Fingerprint == "" && target.storage != nil {
		result := target.storage.db.WithContext(ctx).Model(&backupChannel{}).
			Where("id = ? AND endpoint = ? AND (fingerprint = '' OR fingerprint = ?)", target.ID, target.Endpoint, fingerprint).
			Update("fingerprint", fingerprint)
		if result.Error != nil || result.RowsAffected == 0 {
			_ = client.Close()
			return nil, localize.Error("error.could_not_record_sftp_server_public_key")
		}
	}
	return client, nil
}

var webDAVClient = newWebDAVClient(func() config.Config { return config.Config{} }, nil)

func newWebDAVClient(configSnapshot func() config.Config, extraPorts func() []int) *http.Client {
	dialer := net.Dialer{Timeout: 10 * time.Second}
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 30 * time.Second, IdleConnTimeout: 30 * time.Second,
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(address)
				if err != nil {
					return nil, err
				}
				ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
				if err != nil || len(ips) == 0 {
					return nil, localize.Error("error.url_domain_resolution_failed")
				}
				cfg := configSnapshot()
				origin := cfg.PanelOrigin("")
				if cfg.Port > 0 && strings.EqualFold(origin.Hostname(), host) &&
					(origin.Port() == port || origin.Port() == "" && (port == "443" && origin.Scheme == "https" || port == "80" && origin.Scheme == "http")) {
					return nil, localize.Error("error.disable_access_to_this_panel_host_api")
				}
				for _, raw := range ips {
					ip := raw.Unmap()
					if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() ||
						ip == netip.MustParseAddr("100.100.100.200") || ip == netip.MustParseAddr("fd00:ec2::254") {
						return nil, localize.Error("error.disable_access_to_links_local_or_cloud")
					}
				}
				managementPort := port == strconv.Itoa(cfg.Port)
				if extraPorts != nil {
					for _, p := range extraPorts() {
						managementPort = managementPort || port == strconv.Itoa(p)
					}
				}
				if managementPort {
					local, err := net.InterfaceAddrs()
					if err != nil {
						return nil, err
					}
					for _, raw := range ips {
						ip := raw.Unmap()
						if ip.IsLoopback() {
							return nil, localize.Error("error.disable_access_to_this_panel_host_api")
						}
						for _, addr := range local {
							if prefix, err := netip.ParsePrefix(addr.String()); err == nil && ip == prefix.Addr().Unmap() {
								return nil, localize.Error("error.disable_access_to_this_panel_host_api")
							}
						}
					}
				}
				var dialErr error
				for _, ip := range ips {
					conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
					if err == nil {
						return conn, nil
					}
					dialErr = err
				}
				return nil, dialErr
			},
		},
	}
}

func (target channelTarget) webdav(ctx context.Context, method, key string, body io.Reader) (io.ReadCloser, error) {
	address := *target.url
	address.Path, address.RawPath = target.remotePath(key), ""
	if (method == "PROPFIND" || method == "MKCOL") && !strings.HasSuffix(address.Path, "/") {
		address.Path += "/"
	}
	request, err := http.NewRequestWithContext(ctx, method, address.String(), body)
	if err != nil {
		return nil, err
	}
	if target.Username != "" {
		request.SetBasicAuth(target.Username, target.password)
	}
	if method == http.MethodPut {
		// 归档名保留原样，同名对象不能被覆盖。
		request.Header.Set("If-None-Match", "*")
	}
	if method == "PROPFIND" {
		request.Header.Set("Depth", "0")
		request.Header.Set("Content-Type", "application/xml; charset=utf-8")
	}
	// HTTP 会关闭请求体，中转归档由备份调用方在登记前关闭。
	if _, ok := body.(io.ReadCloser); ok {
		request.Body = io.NopCloser(body)
	}
	if file, ok := body.(*os.File); ok {
		if info, err := file.Stat(); err == nil {
			request.ContentLength = info.Size()
		}
	}
	client := webDAVClient
	if target.storage != nil && target.storage.webDAVClient != nil {
		client = target.storage.webDAVClient
	}
	res, err := client.Do(request)
	if err != nil {
		return nil, localize.Wrap("error.webdav_connection_failed", 0, err)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		alreadyExists := method == "MKCOL" && res.StatusCode == http.StatusMethodNotAllowed
		alreadyGone := method == http.MethodDelete && (res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone)
		if !alreadyExists && !alreadyGone {
			res.Body.Close()
			httpErr := localize.Error("error.webdav_returns_http", fmt.Sprintf("%d", res.StatusCode))
			if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone {
				return nil, fmt.Errorf("%w: %w", os.ErrNotExist, httpErr)
			}
			return nil, httpErr
		}
	}
	return res.Body, nil
}

func (target channelTarget) test(ctx context.Context) error {
	switch target.Protocol {
	case "ftp":
		client, err := target.ftp(ctx)
		if err != nil {
			return err
		}
		defer client.Quit()
		if err = client.ChangeDir(target.remotePath("")); err != nil {
			return localize.Error("error.could_not_access_ftp_backup_directory_check")
		}
	case "sftp":
		client, err := target.sftp(ctx)
		if err != nil {
			return err
		}
		defer client.Close()
		info, err := client.Stat(target.remotePath(""))
		if err != nil || !info.IsDir() {
			return localize.Error("error.unable_to_access_sftp_backup_directory_check")
		}
	case "webdav":
		const props = `<propfind xmlns="DAV:"><prop><resourcetype/></prop></propfind>`
		body, err := target.webdav(ctx, "PROPFIND", "", strings.NewReader(props))
		if err != nil {
			return err
		}
		defer body.Close()
		var result struct {
			XMLName xml.Name `xml:"DAV: multistatus"`
			Props   []struct {
				Status     string    `xml:"status"`
				Collection *struct{} `xml:"prop>resourcetype>collection"`
			} `xml:"response>propstat"`
		}
		if err := xml.NewDecoder(io.LimitReader(body, 64<<10)).Decode(&result); err != nil {
			return localize.Error("error.server_does_not_return_valid_webdav_directory")
		}
		for _, prop := range result.Props {
			status := strings.Fields(prop.Status)
			if prop.Collection != nil && len(status) >= 2 && status[1] == "200" {
				return nil
			}
		}
		return localize.Error("error.could_not_access_webdav_backup_directory_check")
	case "s3":
		return target.s3Test(ctx)
	case "gdrive":
		return target.gdriveTest(ctx)
	default:
		return localize.Error("error.backup_channel_type_invalid")
	}
	return nil
}

func (s *channelStorage) Upload(ctx context.Context, id, key string, source io.Reader) (string, error) {
	target, err := s.target(ctx, id, true)
	if err != nil {
		return "", err
	}
	if key == "" || key == "." || key == ".." || path.IsAbs(key) || path.Clean(key) != key ||
		strings.HasPrefix(key, "../") || strings.Contains(key, "\\") || strings.IndexFunc(key, unicode.IsControl) >= 0 {
		return "", localize.Error("error.backup_relative_path_invalid")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	if strings.HasPrefix(target.Protocol, PluginProtocolPrefix) {
		body, err := s.callPlugin(ctx, target.backupChannel, "upload", key, source)
		if err != nil {
			return "", err
		}
		return key, body.Close()
	}
	parents := strings.Split(key, "/")
	parents = parents[:len(parents)-1]
	switch target.Protocol {
	case "ftp":
		client, err := target.ftp(ctx)
		if err != nil {
			return "", err
		}
		defer client.Quit()
		for i := range parents {
			dir := target.remotePath(strings.Join(parents[:i+1], "/"))
			if err = client.MakeDir(dir); err != nil {
				if err = client.ChangeDir(dir); err != nil {
					return "", localize.Wrap("error.ftp_create_backup_directory_failed", 1, fmt.Sprintf("%s", dir), err)
				}
			}
		}
		if err = client.Stor(target.remotePath(key), source); err != nil {
			return "", localize.Wrap("error.ftp_upload_failed", 0, err)
		}
	case "sftp":
		client, err := target.sftp(ctx)
		if err != nil {
			return "", err
		}
		defer client.Close()
		if len(parents) > 0 {
			if err := client.MkdirAll(target.remotePath(path.Dir(key))); err != nil {
				return "", localize.Wrap("error.failed_to_create_sftp_backup_directory", 0, err)
			}
		}
		file, err := client.OpenFile(target.remotePath(key), os.O_WRONLY|os.O_CREATE|os.O_EXCL)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(file, source)
		if err = errors.Join(err, file.Close()); err != nil {
			_ = client.Remove(target.remotePath(key))
			return "", err
		}
	case "webdav":
		for i := range parents {
			dir := strings.Join(parents[:i+1], "/")
			res, err := target.webdav(ctx, "MKCOL", dir, nil)
			if err != nil {
				return "", localize.Wrap("error.webdav_create_backup_directory_failed", 1, fmt.Sprintf("%s", dir), err)
			}
			res.Close()
		}
		res, err := target.webdav(ctx, http.MethodPut, key, source)
		if err != nil {
			return "", err
		}
		res.Close()
	case "s3":
		if err := target.s3Upload(ctx, key, source); err != nil {
			return "", err
		}
	case "gdrive":
		if err := target.gdriveUpload(ctx, key, source); err != nil {
			return "", err
		}
	}
	return key, nil
}

type channelDownload struct {
	io.ReadCloser
	finish func()
}

func (download channelDownload) Close() error {
	err := download.ReadCloser.Close()
	download.finish()
	return err
}

func (s *channelStorage) Open(ctx context.Context, id, key string) (reader io.ReadCloser, err error) {
	target, err := s.target(ctx, id, false)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer func() {
		if err != nil {
			cancel()
		}
	}()
	if strings.HasPrefix(target.Protocol, PluginProtocolPrefix) {
		body, err := s.callPlugin(ctx, target.backupChannel, "open", key, nil)
		if err != nil {
			return nil, err
		}
		return channelDownload{body, cancel}, nil
	}
	switch target.Protocol {
	case "ftp":
		client, err := target.ftp(ctx)
		if err != nil {
			return nil, err
		}
		file, err := client.Retr(target.remotePath(key))
		if err != nil {
			_ = client.Quit()
			if isFTPNotFound(err) {
				return nil, fmt.Errorf("%w: %w", os.ErrNotExist, err)
			}
			return nil, err
		}
		return channelDownload{file, func() { _ = client.Quit(); cancel() }}, nil
	case "sftp":
		client, err := target.sftp(ctx)
		if err != nil {
			return nil, err
		}
		file, err := client.Open(target.remotePath(key))
		if err != nil {
			_ = client.Close()
			return nil, err
		}
		return channelDownload{file, func() { _ = client.Close(); cancel() }}, nil
	case "s3":
		res, err := target.s3Open(ctx, key)
		if err != nil {
			return nil, err
		}
		return channelDownload{res, cancel}, nil
	case "gdrive":
		res, err := target.gdriveOpen(ctx, key)
		if err != nil {
			return nil, err
		}
		return channelDownload{res, cancel}, nil
	default:
		res, err := target.webdav(ctx, http.MethodGet, key, nil)
		if err != nil {
			return nil, err
		}
		return channelDownload{res, cancel}, nil
	}
}

func isFTPNotFound(err error) bool {
	var tpErr *textproto.Error
	return errors.As(err, &tpErr) && tpErr.Code == 550
}

func (s *channelStorage) Delete(ctx context.Context, id, key string) error {
	target, err := s.target(ctx, id, false)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if strings.HasPrefix(target.Protocol, PluginProtocolPrefix) {
		body, err := s.callPlugin(ctx, target.backupChannel, "delete", key, nil)
		if err != nil {
			return err
		}
		return body.Close()
	}
	switch target.Protocol {
	case "ftp":
		client, err := target.ftp(ctx)
		if err != nil {
			return err
		}
		defer client.Quit()
		err = client.Delete(target.remotePath(key))
		if isFTPNotFound(err) {
			return nil
		}
		return err
	case "sftp":
		client, err := target.sftp(ctx)
		if err != nil {
			return err
		}
		defer client.Close()
		err = client.Remove(target.remotePath(key))
		if os.IsNotExist(err) {
			return nil
		}
		return err
	case "s3":
		return target.s3Delete(ctx, key)
	case "gdrive":
		return target.gdriveDelete(ctx, key)
	default:
		res, err := target.webdav(ctx, http.MethodDelete, key, nil)
		if err != nil {
			return err
		}
		return res.Close()
	}
}
