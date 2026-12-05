package terminal

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/response"
	"ezpanel/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

type Module struct {
	ctx    context.Context
	auth   *auth.Service
	db     *gorm.DB
	key    string
	mu     sync.Mutex
	active map[string]int
	cancel context.CancelFunc
	wg     sync.WaitGroup
	closed bool
}

const (
	defaultCommandsSettingKey = "toolbox.commands"
	defaultCommandsSeededKey  = "toolbox.commands.default_install_seeded"
	defaultInstallCommandName = "面板一键安装脚本"
	defaultInstallCommand     = "curl -fsSL https://raw.githubusercontent.com/mrlihx/ezpanel/main/scripts/install.sh -o ezpanel-install.sh && sudo bash ezpanel-install.sh"
)

type savedQuickCommand struct {
	Name    string `json:"name"`
	Command string `json:"command"`
}

func seedDefaultCommands(db *gorm.DB) {
	if db == nil {
		return
	}
	var marker store.Setting
	if err := db.Where("key = ?", defaultCommandsSeededKey).First(&marker).Error; err == nil {
		return
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return
	}

	var list []savedQuickCommand
	var row store.Setting
	err := db.Where("key = ?", defaultCommandsSettingKey).First(&row).Error
	if err == nil {
		_ = json.Unmarshal([]byte(row.Value), &list)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return
	}

	exists := false
	for _, item := range list {
		if strings.TrimSpace(item.Name) == defaultInstallCommandName ||
			strings.TrimSpace(item.Command) == defaultInstallCommand {
			exists = true
			break
		}
	}
	if !exists {
		list = append(list, savedQuickCommand{
			Name:    defaultInstallCommandName,
			Command: defaultInstallCommand,
		})
		if b, marshalErr := json.Marshal(list); marshalErr == nil {
			_ = db.Save(&store.Setting{Key: defaultCommandsSettingKey, Value: string(b)}).Error
		}
	}
	_ = db.Save(&store.Setting{Key: defaultCommandsSeededKey, Value: "1"}).Error
}

func New(ctx context.Context, db *gorm.DB, a *auth.Service, key string) *Module {
	seedDefaultCommands(db)
	ctx, cancel := context.WithCancel(ctx)
	return &Module{ctx: ctx, cancel: cancel, db: db, auth: a, key: key, active: make(map[string]int)}
}
func (m *Module) Close()       { m.mu.Lock(); m.closed = true; m.cancel(); m.mu.Unlock(); m.wg.Wait() }
func (m *Module) Name() string { return "terminal" }
func (m *Module) Routes(g *gin.RouterGroup) {
	g.GET("/ws/terminal", m.socket)
	g.GET("/api/terminal/hosts", m.listHosts)
	g.POST("/api/terminal/hosts", m.saveHost)
	g.PUT("/api/terminal/hosts/:id", m.saveHost)
	g.DELETE("/api/terminal/hosts/:id", m.deleteHost)
}

type terminalIO struct {
	input    io.Writer
	output   io.Reader
	resize   func(uint16, uint16) error
	close    func()
	done     <-chan struct{}
	exitCode func() int
}

// 只读取服务器账号配置，浏览器不能选择程序或传入 shell 参数。
func loginShell() string {
	data, err := os.ReadFile("/etc/passwd")
	if err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Split(line, ":")
			if len(fields) == 7 && fields[0] == "root" && filepath.IsAbs(fields[6]) {
				if info, e := os.Stat(fields[6]); e == nil && info.Mode().IsRegular() && info.Mode()&0111 != 0 {
					return fields[6]
				}
			}
		}
	}
	return "/bin/bash"
}
func (m *Module) socket(c *gin.Context) {
	q, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.terminal_arguments_invalid")
		return
	}
	cols, rows := 80, 24
	if q.Has("cols") {
		cols, err = strconv.Atoi(q.Get("cols"))
	}
	if err != nil {
		response.FailEvent(c, response.Invalid, "api.terminal_arguments_invalid")
		return
	}
	if q.Has("rows") {
		rows, err = strconv.Atoi(q.Get("rows"))
	}
	if err != nil || cols < 1 || cols > 500 || rows < 1 || rows > 300 {
		response.FailEvent(c, response.Invalid, "api.terminal_size_invalid")
		return
	}
	cwd, hostID := q.Get("cwd"), q.Get("hostId")
	if hostID != "" {
		if _, err := hex.DecodeString(hostID); len(hostID) != 32 || err != nil || cwd != "" {
			response.FailEvent(c, response.Invalid, "api.invalid_ssh_host_parameter")
			return
		}
	} else {
		if !auth.RequireAdminSession(c) {
			return
		}
		if cwd == "" {
			cwd = "/root"
		}
		info, statErr := os.Stat(cwd)
		if !filepath.IsAbs(cwd) || statErr != nil || !info.IsDir() {
			response.FailEvent(c, response.Invalid, "api.terminal_work_directory_is_invalid_default_directory")
			return
		}
		cwd, err = filepath.EvalSymlinks(cwd)
		if err != nil {
			response.FailEvent(c, response.Invalid, "api.work_directory_not_available")
			return
		}
	}
	session := auth.Current(c)
	username := session.User.Username
	m.mu.Lock()
	if m.closed || m.active[username] >= 5 {
		m.mu.Unlock()
		response.FailEvent(c, response.Conflict, "api.up_to_5_terminals_connected_at_once")
		return
	}
	m.active[username]++
	m.wg.Add(1)
	m.mu.Unlock()
	defer m.wg.Done()
	defer func() {
		m.mu.Lock()
		m.active[username]--
		if m.active[username] == 0 {
			delete(m.active, username)
		}
		m.mu.Unlock()
	}()
	// 来源在全局 SourceGuard 按配置验证。
	conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	locale := localize.FromRequest(c.Request)
	conn.SetReadLimit(64 * 1024)
	ctx, cancel := context.WithCancel(m.ctx)
	defer cancel()
	authorized := func() bool {
		current, err := m.auth.RecheckSession(session)
		return err == nil && current.CanAccessModule("terminal") && (hostID != "" || current.IsAdminSession())
	}
	reason := localize.Encode(localize.New("terminal.connection_disconnected"))
	ip := m.auth.ClientIP(c)
	targetDesc := localize.Encode(localize.New("audit.connect_to_local_terminal"))
	if hostID != "" {
		targetDesc = localize.EncodeAudit("audit.connect_to_ssh_terminal", hostID)
	}
	var terminal terminalIO
	if hostID != "" {
		terminal, err = m.startSSH(ctx, session.User.ID, hostID, cols, rows, func(prompt hostKeyPrompt) error {
			conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteJSON(prompt); err != nil {
				return localize.Error("error.could_not_send_ssh_fingerprint_confirmation")
			}
			conn.SetReadDeadline(time.Now().Add(90 * time.Second))
			var decision struct {
				Type      string `json:"type"`
				Challenge string `json:"challenge"`
				Approve   bool   `json:"approve"`
			}
			if err := conn.ReadJSON(&decision); err != nil {
				return localize.Error("error.ssh_fingerprint_confirmation_timeout_or_connection_disconnected")
			}
			conn.SetReadDeadline(time.Time{})
			if decision.Type != "host-key-decision" || decision.Challenge != prompt.Challenge || !decision.Approve {
				return localize.Error("error.canceled_ssh_fingerprint_confirmation")
			}
			if !authorized() {
				return localize.Error("error.the_session_or_terminal_permission_is_invalid")
			}
			return nil
		})
	} else {
		var pty *executor.PTY
		pty, err = executor.StartPTY(ctx, loginShell(), cwd, uint16(cols), uint16(rows))
		if err == nil {
			terminal = terminalIO{
				input: pty.File, output: pty.File, resize: pty.Resize, done: pty.Done(),
				close:    func() { pty.Close(); pty.Wait() },
				exitCode: func() int { code, _ := pty.ExitCode(); return code },
			}
		} else {
			err = localize.Error("error.could_not_start_login_shell")
		}
	}
	if err != nil {
		message := locale.RenderError(err)
		if len(message) > 123 {
			message = locale.Render(localize.New("panel.terminal_connection_failed"))
		}
		conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(1011, message), time.Now().Add(time.Second))
		return
	}
	m.db.Create(&store.OpLog{Username: &username, IP: ip, Module: "terminal", Action: "start", Target: targetDesc, Phase: "start", Success: true, CreatedAt: time.Now().UTC()})
	defer func() {
		terminal.close()
	}()
	if hostID != "" {
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if err := conn.WriteJSON(gin.H{"type": "ready"}); err != nil {
			return
		}
	}
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	var writeMu sync.Mutex
	write := func(kind int, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMessage(kind, data)
	}
	closeSocket := func(code int, msg string) {
		conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, locale.Record(msg)), time.Now().Add(time.Second))
		conn.Close()
	}
	readDone := make(chan string, 1)
	go func() {
		var lastSessionTouch time.Time
		for {
			kind, data, e := conn.ReadMessage()
			if e != nil {
				readDone <- localize.Encode(localize.New("terminal.frame.disconnected"))
				return
			}
			var frame struct {
				Type string  `json:"type"`
				Data *string `json:"data"`
				Cols *int    `json:"cols"`
				Rows *int    `json:"rows"`
			}
			decoder := json.NewDecoder(bytes.NewReader(data))
			decoder.DisallowUnknownFields()
			if kind != websocket.TextMessage || decoder.Decode(&frame) != nil || decoder.Decode(new(any)) != io.EOF {
				readDone <- localize.Encode(localize.New("terminal.frame.invalid_protocol"))
				return
			}
			switch frame.Type {
			case "input":
				if frame.Data == nil || frame.Cols != nil || frame.Rows != nil {
					readDone <- localize.Encode(localize.New("terminal.frame.invalid_input"))
					return
				}
				if !authorized() {
					readDone <- localize.Encode(localize.New("terminal.frame.permission_revoked"))
					return
				}
				now := time.Now()
				last.Store(now.UnixNano())
				if !session.IsAPIToken && *frame.Data != "" && now.Sub(lastSessionTouch) >= 15*time.Second && m.auth.Touch(session.Token) {
					lastSessionTouch = now
				}
				if _, e = io.WriteString(terminal.input, *frame.Data); e != nil {
					readDone <- localize.Encode(localize.New("terminal.frame.input_failed"))
					return
				}
			case "resize":
				if frame.Data != nil || frame.Cols == nil || frame.Rows == nil || *frame.Cols < 1 || *frame.Cols > 500 || *frame.Rows < 1 || *frame.Rows > 300 {
					readDone <- localize.Encode(localize.New("terminal.frame.invalid_dimensions"))
					return
				}
				last.Store(time.Now().UnixNano())
				if terminal.resize(uint16(*frame.Cols), uint16(*frame.Rows)) != nil {
					readDone <- localize.Encode(localize.New("terminal.frame.resize_failed"))
					return
				}
			case "ping":
				if frame.Data != nil || frame.Cols != nil || frame.Rows != nil {
					readDone <- localize.Encode(localize.New("terminal.frame.invalid_ping"))
					return
				}
			default:
				readDone <- localize.Encode(localize.New("terminal.frame.unknown_frame"))
				return
			}
		}
	}()
	outputDone := make(chan error, 1)
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, e := terminal.output.Read(buf)
			if n > 0 {
				if err := write(websocket.BinaryMessage, buf[:n]); err != nil {
					outputDone <- err
					return
				}
			}
			if e != nil {
				outputDone <- nil
				return
			}
		}
	}()
	recheck := time.NewTicker(auth.SessionRecheckInterval)
	defer recheck.Stop()
	idle := time.NewTicker(time.Second)
	defer idle.Stop()
	for {
		select {
		case <-ctx.Done():
			reason = localize.Encode(localize.New("terminal.server_closes"))
			closeSocket(1001, reason)
			return
		case reason = <-readDone:
			closeSocket(1008, reason)
			return
		case e := <-outputDone:
			if e != nil {
				reason = localize.Encode(localize.New("terminal.the_terminal_output_stream_was_interrupted"))
				closeSocket(1001, reason)
				return
			}
			outputDone = nil
		case <-terminal.done:
			// 退出前排空缓冲输出，超时则关闭终端以解除读取等待。
			if outputDone != nil {
				select {
				case <-outputDone:
				case <-time.After(10 * time.Second):
					terminal.close()
					<-outputDone
				case <-ctx.Done():
					terminal.close()
					<-outputDone
				}
			}
			data, _ := json.Marshal(gin.H{"type": "exit", "code": terminal.exitCode()})
			_ = write(websocket.TextMessage, data)
			reason = localize.Encode(localize.New("terminal.shell_quit"))
			closeSocket(1000, reason)
			return
		case <-recheck.C:
			if !authorized() {
				reason = localize.Encode(localize.New("terminal.the_session_or_terminal_permission_is_invalid"))
				closeSocket(4001, reason)
				return
			}
		case <-idle.C:
			if time.Since(time.Unix(0, last.Load())) >= 30*time.Minute {
				reason = localize.Encode(localize.New("terminal.the_terminal_is_free_for_more_than"))
				closeSocket(1000, reason)
				return
			}
		}
	}
}
