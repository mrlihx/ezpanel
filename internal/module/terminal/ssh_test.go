package terminal

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/config"
	"ezpanel/internal/store"
	"golang.org/x/crypto/ssh"
)

func TestSSHRequiresConfirmationBeforeAuthentication(t *testing.T) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	var authenticated atomic.Int32
	serverConfig := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
		authenticated.Add(1)
		return nil, nil
	}}
	serverConfig.AddHostKey(signer)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, channels, requests, err := ssh.NewServerConn(conn, serverConfig)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(requests)
				for incoming := range channels {
					channel, reqs, err := incoming.Accept()
					if err != nil {
						return
					}
					for req := range reqs {
						_ = req.Reply(req.Type == "pty-req" || req.Type == "shell", nil)
					}
					_ = channel.Close()
				}
			}()
		}
	}()

	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sql, _ := db.DB()
	t.Cleanup(func() { sql.Close() })
	m := &Module{db: db, key: cfg.AESKey}
	secret, err := store.Encrypt(cfg.AESKey, `{"password":"fixture-password"}`)
	if err != nil {
		t.Fatal(err)
	}
	host := savedHost{hostDetails: hostDetails{
		ID: "fixture", Name: "SSH fixture", Address: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port,
		Username: "fixture", AuthType: "password", Fingerprint: "SHA256:previous",
	}, Secret: secret}
	caller := auth.Session{User: store.User{ID: 1}}
	key := hostPrefix(caller) + host.ID
	raw, _ := json.Marshal(host)
	if err := db.Create(&store.Setting{Key: key, Value: string(raw)}).Error; err != nil {
		t.Fatal(err)
	}
	if proxied := hostPrefix(auth.Session{User: store.User{ID: 1}, ProxyUserKey: "proxy:7"}); proxied == hostPrefix(caller) {
		t.Fatalf("proxied hostPrefix %q must be isolated from local admin %q", proxied, hostPrefix(caller))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	fingerprint := ssh.FingerprintSHA256(signer.PublicKey())
	declined := errors.New("declined")
	_, err = m.startSSH(ctx, caller, host.ID, 80, 24, func(prompt hostKeyPrompt) error {
		if prompt.Fingerprint != fingerprint || prompt.Previous != host.Fingerprint {
			return errors.New("unexpected host fingerprint")
		}
		return declined
	})
	if !errors.Is(err, declined) || authenticated.Load() != 0 {
		t.Fatalf("declined fingerprint: auth attempts %d, err %v", authenticated.Load(), err)
	}
	terminal, err := m.startSSH(ctx, caller, host.ID, 80, 24, func(prompt hostKeyPrompt) error {
		if authenticated.Load() != 0 || prompt.Fingerprint != fingerprint {
			return errors.New("unexpected authentication or fingerprint")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	terminal.close()
	stored, _, err := loadHost(db, key)
	if err != nil || stored.Fingerprint != fingerprint || authenticated.Load() != 1 {
		t.Fatalf("approved fingerprint was not saved and used: auth attempts %d, err %v", authenticated.Load(), err)
	}
}
