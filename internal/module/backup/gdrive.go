package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"unicode"

	"ezpanel/internal/localize"
)

const (
	gdriveDefaultEndpoint = "https://www.googleapis.com"
	gdriveFolderMimeType  = "application/vnd.google-apps.folder"
	gdriveDefaultChunk    = 8 << 20 // 8 MiB（Google Drive 断点续传要求为 256 KiB 的整数倍）
)

// 以下包级变量支持通过 ldflags 注入官方 OAuth 中转地址，或在单元测试中覆盖。
var (
	defaultGDriveRelayURL = "https://ezpanel-gdrive-oauth-relay.gmrlihx.workers.dev"
	gdriveAPIBaseURL      = gdriveDefaultEndpoint
	gdriveChunkSize       = gdriveDefaultChunk
)

func gdriveRelayBaseURL() string {
	if env := strings.TrimSpace(os.Getenv("EZPANEL_GDRIVE_OAUTH_RELAY")); env != "" {
		return strings.TrimRight(env, "/")
	}
	return strings.TrimRight(strings.TrimSpace(defaultGDriveRelayURL), "/")
}

type gdriveMetadata struct {
	FolderID string `json:"folderId,omitempty"`
	Prefix   string `json:"prefix,omitempty"`
	Email    string `json:"email,omitempty"`
	RelayURL string `json:"relayUrl,omitempty"`
}

type gdriveSecret struct {
	RefreshToken string `json:"refreshToken"`
}

func parseGDriveMetadata(raw string) gdriveMetadata {
	var meta gdriveMetadata
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &meta)
	}
	return meta
}

func encodeGDriveMetadata(meta gdriveMetadata) string {
	data, _ := json.Marshal(meta)
	return string(data)
}

func parseGDriveSecret(raw string) gdriveSecret {
	var sec gdriveSecret
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &sec)
	}
	return sec
}

func encodeGDriveSecret(sec gdriveSecret) string {
	data, _ := json.Marshal(sec)
	return string(data)
}

func normalizeGDriveFolderID(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if id == "" {
		return "", nil
	}
	if len(id) > 128 || strings.IndexFunc(id, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_')
	}) >= 0 {
		return "", localize.Error("backup.gdrive.folder_id_invalid")
	}
	return id, nil
}

func normalizeGDrivePrefix(raw string) (string, error) {
	prefix := strings.Trim(strings.TrimSpace(raw), "/")
	if prefix == "" {
		return "", nil
	}
	if len(prefix) > 1024 || strings.Contains(prefix, "\\") || strings.IndexFunc(prefix, unicode.IsControl) >= 0 {
		return "", localize.Error("backup.gdrive.prefix_format")
	}
	cleaned := path.Clean(prefix)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return "", localize.Error("backup.gdrive.prefix_parent")
	}
	return strings.Trim(cleaned, "/"), nil
}

func gdriveEscapeQuery(val string) string {
	val = strings.ReplaceAll(val, `\`, `\\`)
	return strings.ReplaceAll(val, `'`, `\'`)
}

func (target channelTarget) gdriveConfig() gdriveMetadata {
	return parseGDriveMetadata(target.Fingerprint)
}

func (target channelTarget) gdriveClient() *http.Client {
	if target.storage != nil && target.storage.webDAVClient != nil {
		return target.storage.webDAVClient
	}
	return webDAVClient
}

func gdriveAPIError(status int, body []byte) error {
	var payload struct {
		Error any `json:"error"`
	}
	detail := ""
	if json.Unmarshal(body, &payload) == nil {
		switch e := payload.Error.(type) {
		case map[string]any:
			if msg, ok := e["message"].(string); ok {
				detail = strings.TrimSpace(msg)
			}
		case string:
			detail = strings.TrimSpace(e)
		}
	}
	if detail == "" {
		detail = fmt.Sprintf("HTTP %d", status)
	}
	return localize.Error("backup.gdrive.api_error", detail)
}

func (target channelTarget) gdriveAccessToken(ctx context.Context) (string, error) {
	sec := parseGDriveSecret(target.password)
	meta := target.gdriveConfig()
	relay := strings.TrimRight(strings.TrimSpace(meta.RelayURL), "/")
	if relay == "" {
		relay = gdriveRelayBaseURL()
	}
	if relay == "" || sec.RefreshToken == "" {
		return "", localize.Error("backup.gdrive.credentials_required")
	}
	payload, _ := json.Marshal(map[string]string{"refresh_token": sec.RefreshToken})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, relay+"/gdrive/refresh", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := target.gdriveClient().Do(req)
	if err != nil {
		return "", localize.Wrap("backup.gdrive.auth_failed", 0, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", gdriveAPIError(res.StatusCode, raw)
	}
	var tokenResp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(raw, &tokenResp); err != nil || tokenResp.AccessToken == "" {
		return "", localize.Error("backup.gdrive.token_missing")
	}
	return tokenResp.AccessToken, nil
}

func (target channelTarget) gdriveDoJSON(ctx context.Context, accessToken, method, endpoint string, body any, out any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	res, err := target.gdriveClient().Do(req)
	if err != nil {
		return 0, nil, localize.Wrap("backup.gdrive.request_failed", 0, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	if res.StatusCode >= 200 && res.StatusCode < 300 && out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return res.StatusCode, raw, err
		}
	}
	return res.StatusCode, raw, nil
}

func (target channelTarget) gdriveFindChild(ctx context.Context, accessToken, parentID, name string, wantFolder bool) (string, error) {
	mimeCond := "mimeType != '" + gdriveFolderMimeType + "'"
	if wantFolder {
		mimeCond = "mimeType = '" + gdriveFolderMimeType + "'"
	}
	q := fmt.Sprintf("name = '%s' and '%s' in parents and %s and trashed = false",
		gdriveEscapeQuery(name), gdriveEscapeQuery(parentID), mimeCond)
	params := url.Values{
		"q":                         {q},
		"fields":                    {"files(id,name)"},
		"pageSize":                  {"1"},
		"supportsAllDrives":         {"true"},
		"includeItemsFromAllDrives": {"true"},
	}
	var listResp struct {
		Files []struct {
			ID string `json:"id"`
		} `json:"files"`
	}
	status, raw, err := target.gdriveDoJSON(ctx, accessToken, http.MethodGet, gdriveAPIBaseURL+"/drive/v3/files?"+params.Encode(), nil, &listResp)
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", gdriveAPIError(status, raw)
	}
	if len(listResp.Files) == 0 {
		return "", nil
	}
	return listResp.Files[0].ID, nil
}

func (target channelTarget) gdriveCreateFolder(ctx context.Context, accessToken, parentID, name string) (string, error) {
	var created struct {
		ID string `json:"id"`
	}
	status, raw, err := target.gdriveDoJSON(ctx, accessToken, http.MethodPost,
		gdriveAPIBaseURL+"/drive/v3/files?supportsAllDrives=true&fields=id",
		map[string]any{
			"name":     name,
			"mimeType": gdriveFolderMimeType,
			"parents":  []string{parentID},
		}, &created)
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 || created.ID == "" {
		return "", gdriveAPIError(status, raw)
	}
	return created.ID, nil
}

func (target channelTarget) gdriveResolvePath(ctx context.Context, accessToken, key string, createDirs bool) (parentID, fileName string, err error) {
	meta := target.gdriveConfig()
	parentID = meta.FolderID
	if parentID == "" {
		parentID = "root"
	}
	full := s3ObjectKey(meta.Prefix, key)
	parts := strings.Split(full, "/")
	if len(parts) == 0 || parts[len(parts)-1] == "" {
		return "", "", localize.Error("error.backup_relative_path_invalid")
	}
	fileName = parts[len(parts)-1]
	for _, dir := range parts[:len(parts)-1] {
		if dir == "" {
			continue
		}
		nextID, err := target.gdriveFindChild(ctx, accessToken, parentID, dir, true)
		if err != nil {
			return "", "", err
		}
		if nextID == "" {
			if !createDirs {
				return "", "", os.ErrNotExist
			}
			nextID, err = target.gdriveCreateFolder(ctx, accessToken, parentID, dir)
			if err != nil {
				return "", "", err
			}
		}
		parentID = nextID
	}
	return parentID, fileName, nil
}

func (target channelTarget) gdriveTest(ctx context.Context) error {
	accessToken, err := target.gdriveAccessToken(ctx)
	if err != nil {
		return err
	}
	meta := target.gdriveConfig()
	if meta.FolderID != "" {
		var folder struct {
			ID       string `json:"id"`
			MimeType string `json:"mimeType"`
			Trashed  bool   `json:"trashed"`
		}
		endpoint := fmt.Sprintf("%s/drive/v3/files/%s?fields=id,mimeType,trashed&supportsAllDrives=true",
			gdriveAPIBaseURL, url.PathEscape(meta.FolderID))
		status, raw, err := target.gdriveDoJSON(ctx, accessToken, http.MethodGet, endpoint, nil, &folder)
		if err != nil {
			return err
		}
		if status < 200 || status >= 300 {
			return gdriveAPIError(status, raw)
		}
		if folder.Trashed || folder.MimeType != gdriveFolderMimeType {
			return localize.Error("backup.gdrive.folder_not_found")
		}
		return nil
	}
	status, raw, err := target.gdriveDoJSON(ctx, accessToken, http.MethodGet, gdriveAPIBaseURL+"/drive/v3/about?fields=user(emailAddress)", nil, nil)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return gdriveAPIError(status, raw)
	}
	return nil
}

func (target channelTarget) gdriveUpload(ctx context.Context, key string, source io.Reader) error {
	accessToken, err := target.gdriveAccessToken(ctx)
	if err != nil {
		return err
	}
	parentID, fileName, err := target.gdriveResolvePath(ctx, accessToken, key, true)
	if err != nil {
		return err
	}
	existingID, err := target.gdriveFindChild(ctx, accessToken, parentID, fileName, false)
	if err != nil {
		return err
	}
	if existingID != "" {
		return localize.Error("backup.gdrive.file_exists")
	}

	// 启动 Google Drive Resumable Upload 会话，避免大体积备份整包读入内存。
	metaRaw, err := json.Marshal(map[string]any{
		"name":    fileName,
		"parents": []string{parentID},
	})
	if err != nil {
		return err
	}
	initReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		gdriveAPIBaseURL+"/upload/drive/v3/files?uploadType=resumable&supportsAllDrives=true",
		bytes.NewReader(metaRaw))
	if err != nil {
		return err
	}
	initReq.Header.Set("Authorization", "Bearer "+accessToken)
	initReq.Header.Set("Content-Type", "application/json; charset=utf-8")
	initReq.Header.Set("X-Upload-Content-Type", "application/octet-stream")
	initRes, err := target.gdriveClient().Do(initReq)
	if err != nil {
		return localize.Wrap("backup.gdrive.request_failed", 0, err)
	}
	initBody, _ := io.ReadAll(io.LimitReader(initRes.Body, 64<<10))
	initRes.Body.Close()
	if initRes.StatusCode < 200 || initRes.StatusCode >= 300 {
		return gdriveAPIError(initRes.StatusCode, initBody)
	}
	uploadURL := strings.TrimSpace(initRes.Header.Get("Location"))
	if uploadURL == "" {
		return localize.Error("backup.gdrive.upload_session_missing")
	}

	chunkSize := gdriveChunkSize
	if chunkSize <= 0 {
		chunkSize = gdriveDefaultChunk
	}
	buf := make([]byte, chunkSize+1)
	hasCarry := false
	var carry byte
	var offset int64

	for {
		start := 0
		if hasCarry {
			buf[0] = carry
			start = 1
			hasCarry = false
		}
		n, readErr := io.ReadFull(source, buf[start:])
		totalInBuf := start + n
		eof := readErr == io.EOF || readErr == io.ErrUnexpectedEOF
		if readErr != nil && !eof {
			return readErr
		}
		if totalInBuf == 0 && offset == 0 {
			req, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, nil)
			if err != nil {
				return err
			}
			req.ContentLength = 0
			req.Header.Set("Content-Range", "bytes */0")
			res, err := target.gdriveClient().Do(req)
			if err != nil {
				return localize.Wrap("backup.gdrive.request_failed", 0, err)
			}
			raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
			res.Body.Close()
			if res.StatusCode < 200 || res.StatusCode >= 300 {
				return gdriveAPIError(res.StatusCode, raw)
			}
			return nil
		}

		var sendBytes []byte
		var contentRange string
		isFinal := false
		if totalInBuf > chunkSize {
			carry = buf[chunkSize]
			hasCarry = true
			sendBytes = buf[:chunkSize]
			contentRange = fmt.Sprintf("bytes %d-%d/*", offset, offset+int64(len(sendBytes))-1)
		} else {
			isFinal = true
			sendBytes = buf[:totalInBuf]
			totalSize := offset + int64(len(sendBytes))
			contentRange = fmt.Sprintf("bytes %d-%d/%d", offset, totalSize-1, totalSize)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, bytes.NewReader(sendBytes))
		if err != nil {
			return err
		}
		req.ContentLength = int64(len(sendBytes))
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("Content-Range", contentRange)
		res, err := target.gdriveClient().Do(req)
		if err != nil {
			return localize.Wrap("backup.gdrive.request_failed", 0, err)
		}
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		res.Body.Close()
		if isFinal {
			if res.StatusCode < 200 || res.StatusCode >= 300 {
				return gdriveAPIError(res.StatusCode, raw)
			}
			return nil
		}
		if res.StatusCode != http.StatusPermanentRedirect && (res.StatusCode < 200 || res.StatusCode >= 300) {
			return gdriveAPIError(res.StatusCode, raw)
		}
		offset += int64(len(sendBytes))
	}
}

func (target channelTarget) gdriveOpen(ctx context.Context, key string) (io.ReadCloser, error) {
	accessToken, err := target.gdriveAccessToken(ctx)
	if err != nil {
		return nil, err
	}
	parentID, fileName, err := target.gdriveResolvePath(ctx, accessToken, key, false)
	if err != nil {
		return nil, err
	}
	fileID, err := target.gdriveFindChild(ctx, accessToken, parentID, fileName, false)
	if err != nil {
		return nil, err
	}
	if fileID == "" {
		return nil, fmt.Errorf("%w: %s", os.ErrNotExist, key)
	}
	endpoint := fmt.Sprintf("%s/drive/v3/files/%s?alt=media&supportsAllDrives=true",
		gdriveAPIBaseURL, url.PathEscape(fileID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	res, err := target.gdriveClient().Do(req)
	if err != nil {
		return nil, localize.Wrap("backup.gdrive.request_failed", 0, err)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		res.Body.Close()
		if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone {
			return nil, fmt.Errorf("%w: %w", os.ErrNotExist, gdriveAPIError(res.StatusCode, raw))
		}
		return nil, gdriveAPIError(res.StatusCode, raw)
	}
	return res.Body, nil
}

func (target channelTarget) gdriveDelete(ctx context.Context, key string) error {
	accessToken, err := target.gdriveAccessToken(ctx)
	if err != nil {
		return err
	}
	parentID, fileName, err := target.gdriveResolvePath(ctx, accessToken, key, false)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	fileID, err := target.gdriveFindChild(ctx, accessToken, parentID, fileName, false)
	if err != nil || fileID == "" {
		return err
	}
	endpoint := fmt.Sprintf("%s/drive/v3/files/%s?supportsAllDrives=true",
		gdriveAPIBaseURL, url.PathEscape(fileID))
	status, raw, err := target.gdriveDoJSON(ctx, accessToken, http.MethodDelete, endpoint, nil, nil)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound || status == http.StatusGone || (status >= 200 && status < 300) {
		return nil
	}
	return gdriveAPIError(status, raw)
}
