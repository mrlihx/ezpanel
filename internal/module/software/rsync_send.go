package software

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/pkgmgr"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"ezpanel/internal/task"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const rsyncWorkspaceKey = "software.rsync.workspace"

var rsyncID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var rsyncHost = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)
var rsyncModulePath = regexp.MustCompile(`^/[a-zA-Z0-9_][a-zA-Z0-9_.-]*(/[a-zA-Z0-9_][a-zA-Z0-9_.-]*)*/?$`)
var rsyncUser = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,63}$`)

type rsyncSender struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Source       string `json:"source"`
	Destination  string `json:"destination"`
	Username     string `json:"username"`
	Password     string `json:"password,omitempty"`
	RuleID       string `json:"ruleId"`
	Mode         string `json:"mode"`
	BandwidthKB  int    `json:"bandwidthKb"`
	Schedule     string `json:"schedule"`
	CheckMinutes int    `json:"checkMinutes"`
}

type rsyncRule struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Patterns string `json:"patterns"`
}

type rsyncWorkspace struct {
	Revision string            `json:"revision"`
	Senders  []rsyncSender     `json:"senders"`
	Rules    []rsyncRule       `json:"rules"`
	Secrets  map[string]string `json:"secrets,omitempty"`
}

func (m *Module) readRsyncWorkspace(ctx context.Context) (rsyncWorkspace, error) {
	out := rsyncWorkspace{Senders: []rsyncSender{}, Rules: []rsyncRule{}}
	var row store.Setting
	err := m.db.WithContext(ctx).First(&row, "key = ?", rsyncWorkspaceKey).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal([]byte(row.Value), &out); err != nil {
		return out, err
	}
	for i := range out.Senders {
		normalizeRsyncSender(&out.Senders[i])
	}
	return out, nil
}

func normalizeRsyncSender(row *rsyncSender) {
	if row.Mode == "" {
		row.Mode = "incremental"
	}
	if row.Schedule == "" {
		row.Schedule = "interval"
	}
}

func (m *Module) rsyncWorkspace(c *gin.Context) {
	ctx := c.Request.Context()
	m.rsyncMu.Lock()
	defer m.rsyncMu.Unlock()
	current, err := m.readRsyncWorkspace(ctx)
	if err != nil {
		fail(c, err)
		return
	}
	if c.Request.Method == "PUT" {
		var in rsyncWorkspace
		if !response.Bind(c, &in) {
			return
		}
		if in.Revision != current.Revision {
			response.FailEvent(c, response.Conflict, "api.rsync_configuration_modified_save_after_refreshing")
			return
		}
		if err := m.prepareRsyncWorkspace(&in, current); err != nil {
			response.FailError(c, response.Invalid, err)
			return
		}
		in.Revision = store.ID()
		data, _ := json.Marshal(in)
		if err = m.db.WithContext(ctx).Save(&store.Setting{Key: rsyncWorkspaceKey, Value: string(data)}).Error; err != nil {
			fail(c, err)
			return
		}
		current = in
		select {
		case m.rsyncChanged <- struct{}{}:
		default:
		}
	}
	current.Secrets = nil
	response.OK(c, current)
}

func (m *Module) prepareRsyncWorkspace(in *rsyncWorkspace, old rsyncWorkspace) error {
	if len(in.Senders) > 100 || len(in.Rules) > 100 {
		return localize.Error("error.send_tasks_and_exclusion_rules_to_save")
	}
	rules := map[string]bool{}
	for i := range in.Rules {
		rule := &in.Rules[i]
		rule.Name = strings.TrimSpace(rule.Name)
		if rule.ID == "" {
			rule.ID = store.ID()
		}
		if !rsyncID.MatchString(rule.ID) || rules[rule.ID] || rule.Name == "" || len(rule.Name) > 256 {
			return localize.Error("error.invalid_name_or_mark_of_exclusion_rule")
		}
		var patterns []string
		for line := range strings.SplitSeq(rule.Patterns, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				if strings.IndexFunc(line, unicode.IsControl) >= 0 || strings.ContainsRune(line, '\\') {
					return localize.Error("error.the_exclusion_rule_contains_invalid_characters")
				}
				patterns = append(patterns, line)
			}
		}
		if len(patterns) == 0 || len(patterns) > 100 || len(rule.Patterns) > 8192 {
			return localize.Error("error.please_complete_a_rule_of_exclusion_per")
		}
		rule.Patterns = strings.Join(patterns, "\n")
		rules[rule.ID] = true
	}
	in.Secrets = map[string]string{}
	ids := map[string]bool{}
	key := m.cfg.Current().AESKey
	for i := range in.Senders {
		row := &in.Senders[i]
		normalizeRsyncSender(row)
		if (row.Mode != "incremental" && row.Mode != "full") || row.BandwidthKB < 0 ||
			(row.Schedule != "realtime" && row.Schedule != "interval") || row.CheckMinutes < 0 || row.CheckMinutes > int((time.Duration(1<<63-1))/time.Minute) {
			return localize.Error("error.invalid_synchronization_speed_limit_or_synchronization_period")
		}
		row.Name = strings.TrimSpace(row.Name)
		if row.ID == "" {
			row.ID = store.ID()
		}
		if !rsyncID.MatchString(row.ID) || ids[row.ID] || row.Name == "" || len(row.Name) > 256 {
			return localize.Error("error.invalid_send_task_name_or_id")
		}
		if row.RuleID != "" && !rules[row.RuleID] {
			return localize.Error("error.the_exclusion_rule_is_still_sent_to", fmt.Sprintf("%s", row.Name))
		}
		row.Destination = strings.TrimSpace(row.Destination)
		row.Username = strings.TrimSpace(row.Username)
		previous := slices.IndexFunc(old.Senders, func(item rsyncSender) bool { return item.ID == row.ID })
		sameRemote := previous >= 0 && old.Senders[previous].Username == row.Username && old.Senders[previous].Destination == row.Destination
		if !sameRemote || old.Senders[previous].Source != row.Source {
			source, _, err := m.rsyncSendPaths(*row)
			if err != nil {
				return fmt.Errorf("%s：%w", row.Name, err)
			}
			row.Source = strings.TrimSuffix(source, "/")
		}
		if len(row.Password) > 256 || strings.IndexFunc(row.Password, unicode.IsControl) >= 0 {
			return localize.Error("error.invalid_sending_task_password_format")
		}
		if row.Username != "" {
			if row.Password != "" {
				secret, err := store.Encrypt(key, row.Password)
				if err != nil {
					return localize.Error("error.could_not_save_the_send_task_password")
				}
				in.Secrets[row.ID] = secret
			} else if sameRemote && old.Secrets[row.ID] != "" {
				in.Secrets[row.ID] = old.Secrets[row.ID]
			} else {
				return localize.Error("error.please_fill_in_the_receiver_password_and")
			}
		}
		row.Password = ""
		ids[row.ID] = true
	}
	if in.Senders == nil {
		in.Senders = []rsyncSender{}
	}
	if in.Rules == nil {
		in.Rules = []rsyncRule{}
	}
	return nil
}

func (m *Module) rsyncSendPaths(row rsyncSender) (string, string, error) {
	policy, err := pathsafe.New(m.cfg.InstallDir)
	if err != nil {
		return "", "", err
	}
	checkDir := func(raw string) (string, error) {
		real, err := policy.Check(raw, true)
		if err != nil || policy.CheckTree(real) != nil {
			return "", localize.Error("error.please_select_a_directory_that_allows_synchronization")
		}
		if info, err := os.Stat(real); err != nil || !info.IsDir() {
			return "", localize.Error("error.sync_directory_must_already_exist")
		}
		return real, nil
	}
	source, err := checkDir(row.Source)
	if err != nil {
		return "", "", err
	}
	address := strings.TrimSpace(row.Destination)
	if filepath.IsAbs(address) {
		destination, err := checkDir(address)
		if err != nil {
			return "", "", err
		}
		if pathsafe.Contains(source, destination) || pathsafe.Contains(destination, source) {
			return "", "", localize.Error("error.source_directory_and_target_directory_cannot_overlap")
		}
		return source + "/", destination + "/", nil
	}
	destination, err := rsyncDaemonTarget(address, row.Username)
	return source + "/", destination, err
}

func rsyncDaemonTarget(address, username string) (string, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "rsync" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		!rsyncModulePath.MatchString(u.Path) || u.EscapedPath() != u.Path {
		return "", localize.Error("error.targets_shall_be_either_in_house_directory")
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); (err != nil || ip.Zone() != "") && !rsyncHost.MatchString(host) {
		return "", localize.Error("error.invalid_address_of_the_rsync_server")
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return "", localize.Error("error.invalid_port_for_rsync_server")
		}
	}
	if username != "" {
		if !rsyncUser.MatchString(username) {
			return "", localize.Error("error.invalid_rsync_username_format")
		}
		u.User = url.User(username)
	}
	u.Path = path.Clean(u.Path) + "/"
	return u.String(), nil
}

func (m *Module) runRsyncSender(c *gin.Context) {
	ctx := c.Request.Context()
	workspace, err := m.readRsyncWorkspace(ctx)
	if err != nil {
		fail(c, err)
		return
	}
	index := slices.IndexFunc(workspace.Senders, func(row rsyncSender) bool { return row.ID == c.Param("id") })
	if index < 0 {
		response.FailEvent(c, response.NotFound, "api.send_task_not_found")
		return
	}
	row := workspace.Senders[index]
	session := auth.Current(c)
	id, err := m.submitRsyncSender(ctx, workspace, row, session.User.Username, m.auth.ClientIP(c), "手动同步", nil)
	if err != nil {
		response.FailError(c, response.Invalid, err)
		return
	}
	c.Set("panel.taskSubmitted", true)
	response.OK(c, gin.H{"taskId": id})
}

func rsyncSendArgs(row rsyncSender, workspace rsyncWorkspace, remote bool) []string {
	args := []string{"--recursive", "--links", "--safe-links", "--times", "--itemize-changes", "--stats", "--timeout=120"}
	if remote {
		args = append(args, "--contimeout=15")
	}
	if row.Mode == "full" {
		args = append(args, "--delete-delay")
	}
	if row.BandwidthKB > 0 {
		args = append(args, "--bwlimit="+strconv.Itoa(row.BandwidthKB))
	}
	if i := slices.IndexFunc(workspace.Rules, func(rule rsyncRule) bool { return rule.ID == row.RuleID }); i >= 0 {
		for pattern := range strings.SplitSeq(workspace.Rules[i].Patterns, "\n") {
			args = append(args, "--exclude="+pattern)
		}
	}
	return args
}

func (m *Module) submitRsyncSender(ctx context.Context, workspace rsyncWorkspace, row rsyncSender, username, ip, trigger string, completed chan<- error) (string, error) {
	state, err := m.packages.Status(ctx, "rsync")
	if err != nil || !state.Manageable {
		return "", pkgmgr.ErrUnsupported
	}
	if completed != nil && (state.Running == nil || !*state.Running) {
		return "", errors.New("rsync service stopped")
	}
	bin, err := m.packages.LookPath("rsync")
	if err != nil {
		return "", err
	}
	source, destination, err := m.rsyncSendPaths(row)
	if err != nil {
		return "", err
	}
	args := rsyncSendArgs(row, workspace, strings.HasPrefix(destination, "rsync://"))
	watchCtx := ctx
	return m.tasks.Submit(task.Meta{
		Module: "software", Action: "rsync-send", Target: row.Name, ResourceID: "rsync",
		LockKey: "software-install:rsync", Username: username, IP: ip,
	}, func(ctx context.Context, log *task.Log) (result any, runErr error) {
		if completed != nil {
			transferCtx, cancel := context.WithCancel(ctx)
			stop := context.AfterFunc(watchCtx, cancel)
			defer stop()
			defer cancel()
			ctx = transferCtx
		}
		defer func() {
			if completed != nil {
				select {
				case completed <- runErr:
				default:
				}
			}
		}()
		if secret := workspace.Secrets[row.ID]; secret != "" && strings.HasPrefix(destination, "rsync://") {
			password, err := store.Decrypt(m.cfg.Current().AESKey, secret)
			if err != nil {
				return nil, localize.Error("error.could_not_read_the_send_task_password")
			}
			log.Secrets(password)
			file, err := os.CreateTemp(m.cfg.DataDir(), ".rsync-password-")
			if err != nil {
				return nil, err
			}
			defer os.Remove(file.Name())
			_, err = file.WriteString(password + "\n")
			if err = errors.Join(err, file.Close()); err != nil {
				return nil, err
			}
			args = append(args, "--password-file="+file.Name())
		}
		log.Line(trigger)
		log.Event(localize.New("task.directory_of_data_sources", source))
		log.Event(localize.New("task.objective", destination))
		if row.Mode == "full" {
			log.Event(localize.New("task.full_sync_clear_the_target_end_redundant"))
		}
		_, err := m.packages.Stream(ctx, 7*24*time.Hour, nil, log.Line, bin, append(args, "--", source, destination)...)
		return nil, err
	})
}
