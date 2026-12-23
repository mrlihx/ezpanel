package docker

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/crypto/bcrypt"

	"ezpanel/internal/localize"
)

var kafkaClientUser = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func prepareToolStoreCredentials(appID string, env map[string]string) error {
	switch appID {
	case "maxkey", "apollo", "dozzle", "traefik":
		key, prefix := "MAXKEY_ADMIN_PASSWORD", "{bcrypt}"
		if appID != "maxkey" {
			key, prefix = strings.ToUpper(appID)+"_ADMIN_PASSWORD", ""
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(env[key]), bcrypt.DefaultCost)
		if err != nil {
			return localize.Error("error.the_initial_administrator_password_cannot_exceed_72")
		}
		if appID == "dozzle" || appID == "traefik" {
			env[key+"_HASH"] = string(hash)
		} else {
			env[key+"_HEX"] = hex.EncodeToString([]byte(prefix + string(hash)))
		}
		delete(env, key)
	case "qbittorrent":
		username := env["QBITTORRENT_ADMIN_USER"]
		if strings.ContainsAny(username, ",;\"\\=") || strings.TrimSpace(username) != username {
			return localize.Error("error.qbittorrent_administrator_account_cannot_contain_quotation_marks")
		}
		var salt [16]byte
		rand.Read(salt[:])
		hash, err := pbkdf2.Key(sha512.New, env["QBITTORRENT_ADMIN_PASSWORD"], salt[:], 100000, 64)
		if err != nil {
			return err
		}
		env["QBITTORRENT_PASSWORD_HASH"] = base64.StdEncoding.EncodeToString(salt[:]) + ":" + base64.StdEncoding.EncodeToString(hash)
		delete(env, "QBITTORRENT_ADMIN_PASSWORD")
	case "bark-server":
		user, password := env["BARK_SERVER_BASIC_AUTH_USER"], env["BARK_SERVER_BASIC_AUTH_PASSWORD"]
		if (user == "") != (password == "") || strings.Contains(user, ":") {
			return localize.Error("error.bark_you_have_to_fill_in_the")
		}
	case "kafka":
		user, password := env["KAFKA_CLIENT_USER"], env["KAFKA_CLIENT_PASSWORD"]
		if (user == "") != (password == "") || (user != "" && !kafkaClientUser.MatchString(user)) {
			return localize.Error("error.kafka_authentication_account_number_and_password_must")
		}
		env["KAFKA_CLIENT_PROTOCOL"] = "PLAINTEXT"
		env["KAFKA_CLIENT_JAAS"] = "org.apache.kafka.common.security.plain.PlainLoginModule required;"
		if user != "" {
			env["KAFKA_CLIENT_PROTOCOL"] = "SASL_PLAINTEXT"
			quoted := strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(password)
			jaas := "org.apache.kafka.common.security.plain.PlainLoginModule required user_" + user + "=\"" + quoted + "\";"
			// 官方镜像直接生成 Java properties，属性解码后仍须保留 JAAS 的转义。
			var property strings.Builder
			for _, ch := range utf16.Encode([]rune(jaas)) {
				switch {
				case ch == '\\':
					property.WriteString("\\\\")
				case ch > 127:
					fmt.Fprintf(&property, "\\u%04x", ch)
				default:
					property.WriteByte(byte(ch))
				}
			}
			env["KAFKA_CLIENT_JAAS"] = property.String()
			delete(env, "KAFKA_CLIENT_PASSWORD")
		}
	case "gatus":
		user, password := env["GATUS_AUTH_USER"], env["GATUS_AUTH_PASSWORD"]
		if (user == "") != (password == "") || strings.Contains(user, ":") {
			return localize.Error("error.gatus_authentication_account_numbers_and_password_must")
		}
		if user != "" {
			hash, err := bcrypt.GenerateFromPassword([]byte(password), 9)
			if err != nil {
				return localize.Error("error.gatus_authentication_password_cannot_exceed_72_bytes")
			}
			env["GATUS_AUTH_USER_YAML"] = strconv.Quote(strings.ReplaceAll(user, "$", "$$"))
			env["GATUS_AUTH_PASSWORD_HASH"] = base64.StdEncoding.EncodeToString(hash)
		}
		delete(env, "GATUS_AUTH_PASSWORD")
	}
	return nil
}
