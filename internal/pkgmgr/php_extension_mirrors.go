package pkgmgr

import "fmt"

func PHPExtensionMirrors() []SourceOption {
	return []SourceOption{
		{"https://mirrors.ustc.edu.cn", "software.source.php_ustc"},
		{"https://mirrors.163.com", "software.source.php_netease"},
		{"https://mirrors.aliyun.com", "software.source.aliyun"},
		{"https://mirrors.tuna.tsinghua.edu.cn", "software.source.php_tsinghua"},
		{"https://mirrors.xtom.com.hk", "software.source.php_xtom_hk"},
		{"https://mirrors.xtom.com", "software.source.php_xtom"},
		{"default", "software.source.php_default"},
	}
}

// 只替换 Debian 主仓库和常规更新仓库，保留原有安全更新源及签名配置。
func phpExtensionMirrorLayer(mirror string) string {
	return fmt.Sprintf(`RUN set -eu; \
    pattern='https?://deb\.debian\.org/debian([/[:space:]]|$)'; \
    matched=; \
    for file in /etc/apt/sources.list /etc/apt/sources.list.d/*.list /etc/apt/sources.list.d/*.sources; do \
        if [ -f "$file" ] && grep -Eq "$pattern" "$file"; then \
            sed -E -i "s@${pattern}@%s/debian\\1@g" "$file"; \
            matched=1; \
        fi; \
    done; \
    [ -n "$matched" ] || { echo "Debian APT source not found in the PHP base image" >&2; exit 1; }
`, mirror)
}
