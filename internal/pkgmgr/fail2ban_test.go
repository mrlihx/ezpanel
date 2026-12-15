package pkgmgr

import (
	"strings"
	"testing"
)

func TestRenderFail2banConfig(t *testing.T) {
	settings := Fail2banSettings{
		Whitelist: []string{"192.0.2.10"},
		Rules: map[string]Fail2banRule{
			"sshd": {
				Service:  "sshd",
				Enabled:  true,
				Port:     22222,
				MaxRetry: 5,
				FindTime: 300,
				BanTime:  86400,
			},
			"ftpd": {
				Service:  "ftpd",
				Enabled:  true,
				Port:     21,
				MaxRetry: 5,
				FindTime: 300,
				BanTime:  3600,
			},
		},
	}

	out, err := renderFail2banConfig(settings, true)
	if err != nil {
		t.Fatalf("renderFail2banConfig failed: %v", err)
	}
	for _, want := range []string{
		"[DEFAULT]\nbanaction = nftables\nbanaction_allports = nftables[type=allports]\nignoreip = 127.0.0.0/8 ::1 192.0.2.10\n",
		"[sshd]\nenabled = true\nport = 22222\nmaxretry = 5\nfindtime = 300\nbantime = 86400\nusedns = no\nbackend = systemd\njournalmatch = _SYSTEMD_UNIT=ssh.service + _SYSTEMD_UNIT=sshd.service + _COMM=sshd + _COMM=sshd-session\n",
		"[pure-ftpd]\nenabled = true\nport = 21\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("rendered config missing %q\nfull config:\n%s", want, out)
		}
	}

	withoutNFT, err := renderFail2banConfig(Fail2banSettings{
		Rules: map[string]Fail2banRule{
			"sshd": settings.Rules["sshd"],
		},
	}, false)
	if err != nil {
		t.Fatalf("renderFail2banConfig(hasNFT=false) failed: %v", err)
	}
	if strings.Contains(withoutNFT, "banaction = nftables") {
		t.Fatalf("did not expect nftables banaction when hasNFT=false:\n%s", withoutNFT)
	}
	if !strings.Contains(withoutNFT, "_COMM=sshd-session") {
		t.Fatalf("expected sshd-session journalmatch even when hasNFT=false:\n%s", withoutNFT)
	}
}
