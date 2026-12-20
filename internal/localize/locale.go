package localize

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/language"
)

type Locale string

const (
	Chinese Locale = "zh-CN"
	English Locale = "en"
)

func (locale Locale) Valid() bool { return locale == Chinese || locale == English }

type localeKey struct{}

func WithLocale(ctx context.Context, locale Locale) context.Context {
	return context.WithValue(ctx, localeKey{}, locale)
}

func ContextLocale(ctx context.Context) Locale {
	locale, _ := ctx.Value(localeKey{}).(Locale)
	return locale
}

func InContext(ctx context.Context) Locale {
	if locale := ContextLocale(ctx); locale.Valid() {
		return locale
	}
	return Chinese
}

var slot = regexp.MustCompile(`\{([0-9]+)\}`)
var runtimeMessage = regexp.MustCompile(`(?:^| )msg=("(?:\\.|[^"\\])*"|[^ ]+)`)

func FromRequest(request *http.Request) Locale {
	if locale := ContextLocale(request.Context()); locale.Valid() {
		return locale
	}
	if strings.Contains(request.Header.Get("Accept"), "text/event-stream") {
		switch locale := Locale(request.URL.Query().Get("uiLanguage")); locale {
		case English, Chinese:
			return locale
		}
	}
	return FromBrowser(request)
}

func FromBrowser(request *http.Request) Locale {
	if header := request.Header.Get("Accept-Language"); header != "" {
		tags, _, _ := language.ParseAcceptLanguage(header)
		for _, tag := range tags {
			base, _ := tag.Base()
			switch base.String() {
			case "zh":
				return Chinese
			case "en":
				return English
			}
		}
		return English
	}
	return Chinese
}

// AuditTarget 翻译动作，保留方括号中原始站点名、路径和资源 ID。
func (locale Locale) AuditTarget(target string) string {
	head, tail, found := strings.Cut(target, "\n")
	if record, ok := decodeRecord(head); ok {
		text := locale.renderRecord(record)
		if found {
			text += "\n" + tail
		}
		return text
	}
	return target
}

func (locale Locale) RuntimeLog(content string) string {
	if content == "" {
		return content
	}
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		fields := runtimeMessage.FindStringSubmatchIndex(line)
		if len(fields) != 4 {
			continue
		}
		body := line[fields[2]:fields[3]]
		message := body
		if decoded, err := strconv.Unquote(body); err == nil {
			message = decoded
		}
		if !strings.HasPrefix(message, "runtime.") {
			continue
		}
		translated := locale.Render(New(message))
		if translated != message {
			lines[i] = line[:fields[2]] + strconv.Quote(translated) + line[fields[3]:]
		}
	}
	return strings.Join(lines, "\n")
}
