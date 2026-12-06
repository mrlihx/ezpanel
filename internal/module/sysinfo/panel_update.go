package sysinfo

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/geoip"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/version"
	"github.com/gin-gonic/gin"
)

const (
	panelRepoURL     = "https://github.com/mrlihx/ezpanel"
	panelReleaseAPI  = "https://api.github.com/repos/mrlihx/ezpanel/releases"
	panelReleaseDown = panelRepoURL + "/releases/download"
	giteeRepoURL     = "https://gitee.com/mrlihx/ezpanel"
	giteeReleaseAPI  = "https://gitee.com/api/v5/repos/mrlihx/ezpanel/releases"
)

//go:embed update_apply.sh
var panelUpdateScript []byte

var releaseTagPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-r[1-9][0-9]*)?$`)

type PanelStatus struct {
	PanelVersion    string `json:"panelVersion"`
	CurrentTag      string `json:"currentTag,omitempty"`
	PublicIP        string `json:"publicIp"`
	RepoURL         string `json:"repoUrl"`
	ReleaseSource   string `json:"releaseSource"`
	LatestVersion   string `json:"latestVersion"`
	LatestTag       string `json:"latestTag"`
	HasUpdate       bool   `json:"hasUpdate"`
	ReleaseURL      string `json:"releaseUrl"`
	ReleaseNotes    string `json:"releaseNotes,omitempty"`
	PublishedAt     string `json:"publishedAt,omitempty"`
	CheckedAt       string `json:"checkedAt,omitempty"`
	LastUpdateError string `json:"lastUpdateError,omitempty"`
}

type panelMetaCache struct {
	mu            sync.RWMutex
	publicIP      string
	publicIPAt    time.Time
	refreshingIP  bool
	latestVersion string
	latestTag     string
	hasUpdate     bool
	releaseURL    string
	releaseNotes  string
	publishedAt   string
	checkedAt     time.Time
	updating      bool
}

func (m *Module) startPanelMetaLoop(ctx context.Context) {
	go func() {
		// 启动后稍等 3 秒异步探测外网 IP 与最新版本，不阻塞启动。
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		m.refreshPublicIP(ctx)
		_, _ = m.checkPanelUpdate(ctx)

		daily := time.NewTicker(24 * time.Hour)
		defer daily.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-daily.C:
				m.refreshPublicIP(ctx)
				_, _ = m.checkPanelUpdate(ctx)
			}
		}
	}()
}

func (m *Module) panelUpdateErrorFile() string {
	dataDir := ""
	if m.auth != nil {
		dataDir = m.auth.CurrentConfig().DataDir()
	}
	if dataDir == "" {
		dataDir = filepath.Join(".", "data")
	}
	return filepath.Join(dataDir, "panel-update-error.txt")
}

func (m *Module) readLastUpdateError() string {
	raw, err := os.ReadFile(m.panelUpdateErrorFile())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func (m *Module) PublicIP(ctx context.Context) string {
	m.panelMeta.mu.RLock()
	ip := m.panelMeta.publicIP
	m.panelMeta.mu.RUnlock()
	if ip != "" {
		return ip
	}
	subCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return m.refreshPublicIP(subCtx)
}

func (m *Module) refreshPublicIP(ctx context.Context) string {
	m.panelMeta.mu.RLock()
	if m.panelMeta.publicIP != "" && time.Since(m.panelMeta.publicIPAt) < 30*time.Minute {
		ip := m.panelMeta.publicIP
		m.panelMeta.mu.RUnlock()
		return ip
	}
	m.panelMeta.mu.RUnlock()

	if ip := DetectPublicIP(ctx); ip != "" {
		m.panelMeta.mu.Lock()
		m.panelMeta.publicIP = ip
		m.panelMeta.publicIPAt = time.Now()
		m.panelMeta.mu.Unlock()
		return ip
	}
	m.panelMeta.mu.RLock()
	ip := m.panelMeta.publicIP
	m.panelMeta.mu.RUnlock()
	return ip
}

// DetectPublicIP 也供未启动面板服务时的命令行菜单使用。
func DetectPublicIP(ctx context.Context) string {
	endpoints := []string{
		"https://4.ipw.cn",
		"https://api.ipify.org",
		"https://ifconfig.me/ip",
	}
	client := &http.Client{Timeout: 3 * time.Second}
	for _, ep := range endpoints {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ep, nil)
		req.Header.Set("User-Agent", "ezpanel/"+version.Version)
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			continue
		}
		candidate := strings.TrimSpace(string(body))
		if ip := net.ParseIP(candidate); ip.IsGlobalUnicast() && !ip.IsPrivate() {
			return ip.String()
		}
	}
	return ""
}

func compareSemver(a, b string) int {
	pa := parseSemverParts(a)
	pb := parseSemverParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] > pb[i] {
				return 1
			}
			return -1
		}
	}
	return 0
}

func parseSemverParts(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		out[i], _ = strconv.Atoi(parts[i])
	}
	return out
}

func stripReleaseVersion(tag string) string {
	v := strings.TrimPrefix(strings.TrimSpace(tag), "v")
	if idx := strings.Index(v, "-r"); idx >= 0 {
		v = v[:idx]
	}
	return v
}

func isNewerPanelRelease(current, latestVersion string) bool {
	if latestVersion == "" {
		return false
	}
	cur := strings.TrimSpace(current)
	if cur == "" || strings.Contains(cur, "dev") {
		return false
	}
	if cmp := compareSemver(latestVersion, cur); cmp != 0 {
		return cmp > 0
	}
	_, latestRevision, _ := strings.Cut(latestVersion, "-r")
	_, currentRevision, _ := strings.Cut(cur, "-r")
	if len(latestRevision) != len(currentRevision) {
		return len(latestRevision) > len(currentRevision)
	}
	return latestRevision > currentRevision
}

type releaseAsset struct {
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	State string `json:"state"`
}

type githubRelease struct {
	ID          int64          `json:"id"`
	TagName     string         `json:"tag_name"`
	HTMLURL     string         `json:"html_url"`
	Body        string         `json:"body"`
	PublishedAt string         `json:"published_at"`
	CreatedAt   string         `json:"created_at"`
	Prerelease  bool           `json:"prerelease"`
	Draft       bool           `json:"draft"`
	Assets      []releaseAsset `json:"assets"`
}

func releasePreferred(candidate, current githubRelease) bool {
	if current.TagName == "" {
		return true
	}
	if candidate.Prerelease != current.Prerelease {
		return !candidate.Prerelease
	}
	return isNewerPanelRelease(current.TagName, candidate.TagName)
}

func releaseComplete(assets []releaseAsset, additional ...string) bool {
	available := make(map[string]bool, len(assets))
	for _, asset := range assets {
		available[asset.Name] = asset.Size > 0 && (asset.State == "" || asset.State == "uploaded")
	}
	for _, name := range additional {
		if !available[name] {
			return false
		}
	}
	return available["ezpanel-linux-"+runtime.GOARCH] && available["SHA256SUMS"] && available["SHA256SUMS.sig"]
}

func fetchLatestRelease(ctx context.Context, releaseAPI string, additional ...string) (githubRelease, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	client := &http.Client{}
	fetch := func(url string, result any) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "ezpanel/"+version.Version)
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return localize.Error("error.release_source_api_returns_abnormal_state", fmt.Sprintf("%d", resp.StatusCode))
		}
		return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(result)
	}
	var list []githubRelease
	if err := fetch(releaseAPI+"?per_page=20", &list); err != nil {
		return githubRelease{}, err
	}
	var latest githubRelease
	for _, rel := range list {
		if rel.Draft || !releaseTagPattern.MatchString(rel.TagName) || !releasePreferred(rel, latest) {
			continue
		}
		assets := rel.Assets
		if releaseAPI == giteeReleaseAPI && rel.ID > 0 {
			assets = nil
			if err := fetch(fmt.Sprintf("%s/%d/attach_files", releaseAPI, rel.ID), &assets); err != nil {
				continue
			}
		}
		if releaseComplete(assets, additional...) {
			if releaseAPI == giteeReleaseAPI {
				rel.HTMLURL = giteeRepoURL + "/releases/tag/" + rel.TagName
				rel.PublishedAt = rel.CreatedAt
			}
			latest = rel
		}
	}
	if latest.TagName == "" {
		return latest, localize.Error("error.no_distribution_with_full_signature_attachments_found")
	}
	return latest, nil
}

func (m *Module) releaseSource() string {
	name, _ := os.ReadFile(filepath.Join(filepath.Dir(m.panelUpdateErrorFile()), "panel-release-source"))
	switch strings.TrimSpace(string(name)) {
	case "github", "gitee":
		return strings.TrimSpace(string(name))
	}
	return "auto"
}

func (m *Module) releaseAPIs(ctx context.Context) [2]string {
	source := m.releaseSource()
	if source == "auto" {
		detail := geoip.LookupDefault(m.PublicIP(ctx))
		if detail.Country == "中国" || detail.Country == "China" || detail.Country == "中国大陆" {
			switch detail.Province {
			case "香港", "澳门", "台湾", "Hong Kong", "Macau", "Taiwan":
			default:
				source = "gitee"
			}
		}
	}
	if source == "gitee" {
		return [2]string{giteeReleaseAPI, panelReleaseAPI}
	}
	return [2]string{panelReleaseAPI, giteeReleaseAPI}
}

func releaseDownloadBase(api string) string {
	if api == giteeReleaseAPI {
		return giteeRepoURL + "/releases/download"
	}
	return panelReleaseDown
}

func latestFromSources(ctx context.Context, apis [2]string, additional ...string) (githubRelease, error) {
	var releases [2]githubRelease
	var wg sync.WaitGroup
	for i, api := range apis {
		wg.Go(func() { releases[i], _ = fetchLatestRelease(ctx, api, additional...) })
	}
	wg.Wait()
	if releases[1].TagName != "" && releasePreferred(releases[1], releases[0]) {
		return releases[1], nil
	}
	if releases[0].TagName != "" {
		return releases[0], nil
	}
	return githubRelease{}, localize.Error("error.neither_github_nor_gitee_found_a_release")
}

func (m *Module) saveReleaseSource(c *gin.Context) {
	var in struct {
		Source string `json:"source"`
	}
	if !response.Bind(c, &in) {
		return
	}
	switch in.Source {
	case "auto", "github", "gitee":
	default:
		response.FailEvent(c, response.Invalid, "api.select_auto_github_or_gite")
		return
	}
	dir := filepath.Dir(m.panelUpdateErrorFile())
	f, err := os.CreateTemp(dir, ".panel-release-source-*")
	if err == nil {
		defer os.Remove(f.Name())
		_, writeErr := f.WriteString(in.Source + "\n")
		err = errors.Join(writeErr, f.Close())
		if err == nil {
			err = os.Rename(f.Name(), filepath.Join(dir, "panel-release-source"))
		}
	}
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_save_update_source")
		return
	}
	c.Set("panel.auditAction", "audit.change_update_source")
	response.OK(c, m.panelStatusSnapshot().presentation(localize.FromRequest(c.Request)))
}

func (m *Module) checkPanelUpdate(ctx context.Context) (PanelStatus, error) {
	rel, err := latestFromSources(ctx, m.releaseAPIs(ctx))
	if err != nil {
		return m.panelStatusSnapshot(), err
	}
	latestVer := stripReleaseVersion(rel.TagName)
	current := version.ReleaseTag
	if current == "" {
		current = version.Version
	}
	hasUpdate := isNewerPanelRelease(current, rel.TagName)
	notes := strings.TrimSpace(rel.Body)
	if chars := []rune(notes); len(chars) > 2000 {
		notes = string(chars[:2000]) + "\n..."
	}
	m.panelMeta.mu.Lock()
	m.panelMeta.latestTag = rel.TagName
	m.panelMeta.latestVersion = latestVer
	m.panelMeta.hasUpdate = hasUpdate
	m.panelMeta.releaseURL = rel.HTMLURL
	m.panelMeta.releaseNotes = notes
	m.panelMeta.publishedAt = rel.PublishedAt
	m.panelMeta.checkedAt = time.Now().UTC()
	m.panelMeta.mu.Unlock()
	return m.panelStatusSnapshot(), nil
}

func (m *Module) panelStatusSnapshot() PanelStatus {
	m.panelMeta.mu.RLock()
	defer m.panelMeta.mu.RUnlock()
	checkedAt := ""
	if !m.panelMeta.checkedAt.IsZero() {
		checkedAt = m.panelMeta.checkedAt.Format(time.RFC3339)
	}
	return PanelStatus{
		PanelVersion:    version.Version,
		CurrentTag:      version.ReleaseTag,
		PublicIP:        m.panelMeta.publicIP,
		RepoURL:         panelRepoURL,
		ReleaseSource:   m.releaseSource(),
		LatestVersion:   m.panelMeta.latestVersion,
		LatestTag:       m.panelMeta.latestTag,
		HasUpdate:       m.panelMeta.hasUpdate,
		ReleaseURL:      m.panelMeta.releaseURL,
		ReleaseNotes:    m.panelMeta.releaseNotes,
		PublishedAt:     m.panelMeta.publishedAt,
		CheckedAt:       checkedAt,
		LastUpdateError: m.readLastUpdateError(),
	}
}

func (s PanelStatus) presentation(locale localize.Locale) PanelStatus {
	s.LastUpdateError = locale.Label(s.LastUpdateError, locale.ReadLog(s.LastUpdateError))
	return s
}

func (m *Module) panelStatus(c *gin.Context) {
	m.panelMeta.mu.RLock()
	needIP := m.panelMeta.publicIP == "" && !m.panelMeta.refreshingIP
	m.panelMeta.mu.RUnlock()
	if needIP {
		m.panelMeta.mu.Lock()
		if m.panelMeta.publicIP == "" && !m.panelMeta.refreshingIP {
			m.panelMeta.refreshingIP = true
			ctx := m.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			go func() {
				defer func() {
					m.panelMeta.mu.Lock()
					m.panelMeta.refreshingIP = false
					m.panelMeta.mu.Unlock()
				}()
				m.refreshPublicIP(ctx)
			}()
		}
		m.panelMeta.mu.Unlock()
	}
	response.OK(c, m.panelStatusSnapshot().presentation(localize.FromRequest(c.Request)))
}

func (m *Module) panelUpdateCheck(c *gin.Context) {
	status, err := m.checkPanelUpdate(c.Request.Context())
	if err != nil {
		response.FailError(c, response.System, err)
		return
	}
	response.OK(c, status.presentation(localize.FromRequest(c.Request)))
}

func (m *Module) dismissPanelUpdateError(c *gin.Context) {
	_ = os.Remove(m.panelUpdateErrorFile())
	response.OK(c, nil)
}

func verifyReleaseSignature(sumsData, sigData []byte) error {
	block, _ := pem.Decode([]byte(version.ReleasePublicKeyPEM))
	if block == nil {
		return localize.Error("error.internalally_published_public_key_format_invalid")
	}
	pubAny, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return localize.Error("error.internalally_release_public_key_resolution_failed")
	}
	pub, ok := pubAny.(*rsa.PublicKey)
	if !ok {
		return localize.Error("error.inline_release_public_key_type_invalid")
	}
	digest := sha256.Sum256(sumsData)
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sigData); err != nil {
		return localize.Error("error.official_signature_authentication_failed_update_aborted")
	}
	return nil
}

func extractExpectedSHA256(sumsData []byte, filename string) (string, error) {
	found := ""
	for line := range strings.SplitSeq(string(sumsData), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == filename {
			if found != "" {
				return "", localize.Error("error.there_are_duplicate_entries_in_sha256sums")
			}
			h := strings.ToLower(fields[0])
			if len(h) != 64 {
				return "", localize.Error("error.the_sha256sums_verification_and_format_is_invalid")
			}
			found = h
		}
	}
	if found == "" {
		return "", localize.Error("error.no_release_package_found_for_current_architecture")
	}
	return found, nil
}

func downloadToFile(ctx context.Context, url, dst string, maxBytes int64) (string, error) {
	client := &http.Client{Timeout: 5 * time.Minute}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "ezpanel/"+version.Version)
	resp, err := client.Do(req)
	if err != nil {
		return "", localize.Wrap("error.download_failed", 0, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", localize.Error("error.download_failed_remote_return_status_code", fmt.Sprintf("%d", resp.StatusCode))
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0700)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		return "", localize.Wrap("error.writing_to_download_file_failed", 0, copyErr)
	}
	if closeErr != nil {
		return "", closeErr
	}
	if n > maxBytes {
		return "", localize.Error("error.download_file_exceeding_size_limit")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// DownloadVerifiedInstaller 复用面板更新的公钥和发行源，只返回签名清单覆盖的脚本。
func DownloadVerifiedInstaller(ctx context.Context, preferredSource, work string) (string, error) {
	const installer = "install.sh"
	apis := [2]string{panelReleaseAPI, giteeReleaseAPI}
	if preferredSource == "gitee" {
		apis[0], apis[1] = apis[1], apis[0]
	}
	release, err := latestFromSources(ctx, apis, installer)
	if err != nil {
		return "", err
	}
	if current := version.ReleaseTag; releaseTagPattern.MatchString(current) &&
		isNewerPanelRelease(release.TagName, current) {
		return "", localize.Error("error.release_installer_older_than_current", release.TagName, current)
	}
	sumsPath := filepath.Join(work, "SHA256SUMS")
	sigPath := filepath.Join(work, "SHA256SUMS.sig")
	for _, api := range apis {
		base := releaseDownloadBase(api) + "/" + release.TagName + "/"
		if _, err = downloadToFile(ctx, base+"SHA256SUMS", sumsPath, 1<<20); err != nil {
			continue
		}
		if _, err = downloadToFile(ctx, base+"SHA256SUMS.sig", sigPath, 1<<20); err != nil {
			continue
		}
		sums, sumsErr := os.ReadFile(sumsPath)
		sig, sigErr := os.ReadFile(sigPath)
		if err := errors.Join(sumsErr, sigErr); err != nil {
			return "", err
		}
		if err := verifyReleaseSignature(sums, sig); err != nil {
			return "", err
		}
		expected, hashErr := extractExpectedSHA256(sums, installer)
		if hashErr != nil {
			return "", hashErr
		}
		actual, downloadErr := downloadToFile(ctx, base+installer, filepath.Join(work, installer), 4<<20)
		if downloadErr != nil {
			err = downloadErr
			continue
		}
		if actual != expected {
			return "", localize.Error("api.download_file_sha_256_not_matched_updated")
		}
		return release.TagName, nil
	}
	return "", err
}

func (m *Module) panelUpdateApply(c *gin.Context) {
	var in struct {
		Tag string `json:"tag"`
	}
	if c.Request.ContentLength > 0 && !response.Bind(c, &in) {
		return
	}

	if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		response.FailEvent(c, response.Invalid, "api.online_updates_only_support_linux_amd64_environment")
		return
	}
	ctx := c.Request.Context()
	var running int64
	if m.db == nil || m.db.WithContext(ctx).Model(&store.Task{}).Where("status = ?", "running").Count(&running).Error != nil {
		response.FailEvent(c, response.System, "api.could_not_read_panel_task_state")
		return
	}
	if running > 0 {
		response.FailEvent(c, response.Conflict, "api.there_are_ongoing_back_office_tasks_please")
		return
	}
	systemctl, err := executor.LookPath("systemctl")
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.this_environment_does_not_support_ssystemd_cannot")
		return
	}
	systemdRun, err := executor.LookPath("systemd-run")
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.this_environment_is_not_stymd_run_and")
		return
	}
	const unit = "ezpanel.service"
	pidRes, err := executor.Run(ctx, 5*time.Second, systemctl, "show", "--property=MainPID", "--value", unit)
	if err != nil || strings.TrimSpace(pidRes.Stdout) != strconv.Itoa(os.Getpid()) {
		response.FailEvent(c, response.Invalid, "api.use_the_command_line_script_to_update")
		return
	}
	exePath, err := os.Executable()
	if err != nil {
		response.FailEvent(c, response.System, "api.could_not_determine_the_current_panel_program")
		return
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}
	installDir := m.auth.CurrentConfig().Layout().Root()

	m.panelMeta.mu.Lock()
	if m.panelMeta.updating {
		m.panelMeta.mu.Unlock()
		response.FailEvent(c, response.Conflict, "api.panel_update_is_in_progress_do_not")
		return
	}
	m.panelMeta.updating = true
	m.panelMeta.mu.Unlock()
	updateDispatched := false
	defer func() {
		if updateDispatched {
			return
		}
		m.panelMeta.mu.Lock()
		m.panelMeta.updating = false
		m.panelMeta.mu.Unlock()
	}()
	const updateUnit = "ezpanel-self-update"
	if _, err := executor.Run(ctx, 5*time.Second, systemctl, "is-active", "--quiet", updateUnit+".timer", updateUnit+".service"); err == nil {
		response.FailEvent(c, response.Conflict, "api.panel_update_is_in_progress_do_not")
		return
	}

	tag := strings.TrimSpace(in.Tag)
	if tag == "" {
		rel, err := latestFromSources(ctx, m.releaseAPIs(ctx))
		if err != nil {
			response.FailError(c, response.System, err)
			return
		}
		tag = rel.TagName
	}
	if !releaseTagPattern.MatchString(tag) {
		response.FailEvent(c, response.Invalid, "api.invalid_publishing_tab_format")
		return
	}
	targetVer := stripReleaseVersion(tag)
	artifact := "ezpanel-linux-" + runtime.GOARCH

	workDir, err := os.MkdirTemp("", "ezpanel-self-update-*")
	if err != nil {
		response.FailEvent(c, response.System, "api.failed_to_create_temporary_update_directory")
		return
	}
	keepWorkDir := false
	defer func() {
		if !keepWorkDir {
			_ = os.RemoveAll(workDir)
		}
	}()

	sumsPath := filepath.Join(workDir, "SHA256SUMS")
	sigPath := filepath.Join(workDir, "SHA256SUMS.sig")
	newBinPath := filepath.Join(workDir, "ezpanel.new")

	var downloadErr error
	for _, api := range m.releaseAPIs(ctx) {
		baseURL := releaseDownloadBase(api) + "/" + tag
		if _, downloadErr = downloadToFile(ctx, baseURL+"/SHA256SUMS", sumsPath, 1<<20); downloadErr != nil {
			continue
		}
		if _, downloadErr = downloadToFile(ctx, baseURL+"/SHA256SUMS.sig", sigPath, 1<<20); downloadErr != nil {
			continue
		}
		sumsData, sumsErr := os.ReadFile(sumsPath)
		sigData, sigErr := os.ReadFile(sigPath)
		if sumsErr != nil || sigErr != nil {
			response.FailEvent(c, response.System, "api.failed_to_read_release_verification_file")
			return
		}
		if err := verifyReleaseSignature(sumsData, sigData); err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		expectedHash, err := extractExpectedSHA256(sumsData, artifact)
		if err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		var actualHash string
		actualHash, downloadErr = downloadToFile(ctx, baseURL+"/"+artifact, newBinPath, 256<<20)
		if downloadErr != nil {
			continue
		}
		if actualHash != expectedHash {
			response.FailEvent(c, response.Invalid, "api.download_file_sha_256_not_matched_updated")
			return
		}
		break
	}
	if downloadErr != nil {
		response.FailEvent(c, response.System, "api.both_official_sources_were_unable_to_download", response.Summary(downloadErr.Error()))
		return
	}
	if err := os.Chmod(newBinPath, 0755); err != nil {
		response.FailEvent(c, response.System, "api.failed_to_set_new_version_execution_permissions")
		return
	}
	verRes, err := executor.Run(ctx, 10*time.Second, newBinPath, "version")
	if err != nil || strings.TrimSpace(verRes.Stdout) != targetVer {
		response.FailEvent(c, response.Invalid, "api.new_version_self_checking_failed_version_number")
		return
	}
	tagRes, err := executor.Run(ctx, 10*time.Second, newBinPath, "version", "--tag")
	if builtTag := strings.TrimSpace(tagRes.Stdout); err == nil && builtTag != "" && builtTag != tag {
		response.FailEvent(c, response.Invalid, "api.the_release_label_of_the_new_version")
		return
	}

	errFile := m.panelUpdateErrorFile()
	_ = os.Remove(errFile)
	scriptPath := filepath.Join(workDir, "apply.sh")
	if err := os.WriteFile(scriptPath, panelUpdateScript, 0700); err != nil {
		response.FailEvent(c, response.System, "api.writing_to_update_execution_script_failed")
		return
	}
	job := []string{"--quiet", "--collect", "--unit=" + updateUnit, "--on-active=2s", "--timer-property=AccuracySec=1s",
		"/bin/bash", scriptPath, exePath, installDir, workDir}
	if _, err := executor.Run(ctx, 10*time.Second, systemdRun, job...); err != nil {
		response.FailEvent(c, response.System, "api.schedule_update_failed_check_systemmd_status")
		return
	}

	keepWorkDir = true
	updateDispatched = true
	response.OK(c, gin.H{"updating": true, "targetVersion": targetVer, "targetTag": tag})
}
