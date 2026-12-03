package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strconv"
	"time"

	"ezpanel/internal/store"
	"golang.org/x/crypto/ssh"
	"gorm.io/gorm"
)

const sshHandshakeTimeout = 15 * time.Second

type hostKeyPrompt struct {
	Type        string `json:"type"`
	Challenge   string `json:"challenge"`
	Name        string `json:"name"`
	Address     string `json:"address"`
	Fingerprint string `json:"fingerprint"`
	Previous    string `json:"previous,omitempty"`
}

func (m *Module) startSSH(ctx context.Context, userID uint, id string, cols, rows int, confirm func(hostKeyPrompt) error) (terminalIO, error) {
	var terminal terminalIO
	hostKey := hostPrefix(userID) + id
	db := m.db.WithContext(ctx)
	host, original, err := loadHost(db, hostKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return terminal, errors.New("SSH 主机不存在")
	}
	if err != nil {
		return terminal, errors.New("无法读取 SSH 主机配置")
	}
	plain, err := store.Decrypt(m.key, host.Secret)
	var credential hostCredential
	if err != nil || json.Unmarshal([]byte(plain), &credential) != nil {
		return terminal, errors.New("无法读取 SSH 凭据")
	}
	var method ssh.AuthMethod
	if host.AuthType == "privateKey" {
		signer, err := credential.signer()
		if err != nil {
			return terminal, errors.New("无法读取 SSH 私钥")
		}
		method = ssh.PublicKeys(signer)
	} else {
		method = ssh.Password(credential.Password)
	}
	dialCtx, cancel := context.WithTimeout(ctx, sshHandshakeTimeout)
	defer cancel()
	address := net.JoinHostPort(host.Address, strconv.Itoa(host.Port))
	conn, err := (&net.Dialer{}).DialContext(dialCtx, "tcp", address)
	if err != nil {
		return terminal, errors.New("无法连接 SSH 服务器，请检查地址和端口")
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(sshHandshakeTimeout))
	var keyChecked bool
	var keyError error
	config := &ssh.ClientConfig{
		User: host.Username, Auth: []ssh.AuthMethod{method},
		HostKeyAlgorithms: []string{
			ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384,
			ssh.KeyAlgoECDSA521, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256,
		},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			actual := ssh.FingerprintSHA256(key)
			if actual == host.Fingerprint {
				keyChecked = true
				return nil
			}
			if keyChecked {
				return errors.New("SSH 主机指纹已变化，连接终止")
			}
			// 暂停认证，在原 SSH 连接上等待浏览器确认协商出的密钥。
			_ = conn.SetDeadline(time.Time{})
			keyError = confirm(hostKeyPrompt{
				Type: "host-key-confirm", Challenge: store.ID(), Name: host.Name,
				Address: address, Fingerprint: actual, Previous: host.Fingerprint,
			})
			if keyError != nil {
				return keyError
			}
			host.Fingerprint = actual
			raw, _ := json.Marshal(host)
			result := db.Model(&store.Setting{}).Where("key = ? AND value = ?", hostKey, original).Update("value", string(raw))
			if result.Error != nil || result.RowsAffected != 1 {
				keyError = errors.New("SSH 主机配置已更新或保存失败，请重新连接")
				return keyError
			}
			keyChecked = true
			_ = conn.SetDeadline(time.Now().Add(sshHandshakeTimeout))
			return nil
		},
	}
	transport, channels, requests, err := ssh.NewClientConn(conn, address, config)
	if err != nil {
		conn.Close()
		if keyError != nil {
			return terminal, keyError
		}
		return terminal, errors.New("SSH 握手或认证失败")
	}
	client := ssh.NewClient(transport, channels, requests)
	session, err := client.NewSession()
	if err != nil {
		client.Close()
		return terminal, errors.New("无法打开 SSH 会话")
	}
	input, err := session.StdinPipe()
	if err != nil {
		client.Close()
		return terminal, errors.New("无法打开 SSH 输入")
	}
	if err := session.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{ssh.ECHO: 1}); err != nil {
		client.Close()
		return terminal, errors.New("远程服务器拒绝分配终端")
	}
	output, writer := io.Pipe()
	session.Stdout, session.Stderr = writer, writer
	if err := session.Shell(); err != nil {
		output.Close()
		writer.Close()
		client.Close()
		return terminal, errors.New("无法启动远程 Shell")
	}
	_ = conn.SetDeadline(time.Time{})
	done := make(chan struct{})
	exitCode := 0
	go func() {
		if err := session.Wait(); err != nil {
			exitCode = -1
			var exit *ssh.ExitError
			if errors.As(err, &exit) {
				exitCode = exit.ExitStatus()
			}
		}
		writer.Close()
		close(done)
	}()

	return terminalIO{
		input: input, output: output, done: done,
		resize:   func(cols, rows uint16) error { return session.WindowChange(int(rows), int(cols)) },
		close:    func() { output.Close(); client.Close(); <-done },
		exitCode: func() int { return exitCode },
	}, nil
}
