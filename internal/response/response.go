package response

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"ezpanel/internal/localize"
	"github.com/gin-gonic/gin"
)

const (
	Invalid               = 1001
	Unauthorized          = 1002
	Forbidden             = 1003
	NotFound              = 1004
	Conflict              = 1005
	TooLarge              = 1006
	RateLimited           = 1007
	UploadTargetExists    = 1008
	System                = 2001
	PluginInvalid         = 3001
	PluginConflict        = 3002
	PluginOperationFailed = 3003
	PluginUnavailable     = 3004
	Internal              = 5000
	NodeUnavailable       = 5020
	NodeAuthFailed        = 5021
)

var failHTTPStatus = map[int]int{
	Invalid:               400,
	Unauthorized:          401,
	Forbidden:             403,
	NotFound:              404,
	Conflict:              409,
	TooLarge:              413,
	RateLimited:           429,
	UploadTargetExists:    409,
	System:                500,
	PluginInvalid:         400,
	PluginConflict:        409,
	PluginOperationFailed: 500,
	PluginUnavailable:     503,
	Internal:              500,
	NodeUnavailable:       502,
	NodeAuthFailed:        502,
}

func IsV2(c *gin.Context) bool { return strings.HasPrefix(c.FullPath(), "/api/v2/") }

func OK(c *gin.Context, data any) { c.JSON(200, gin.H{"code": 0, "msg": "ok", "data": data}) }
func Fail(c *gin.Context, code int, msg string) {
	fail(c, code, msg, localize.Event{})
}

func FailEvent(c *gin.Context, code int, name string, values ...any) {
	fail(c, code, "", localize.New(name, values...))
}

func FailMessage(c *gin.Context, code int, event localize.Event) {
	fail(c, code, "", event)
}

func FailError(c *gin.Context, code int, err error) {
	if event, ok := localize.ErrorEvent(err); ok {
		fail(c, code, "", event)
		return
	}
	fail(c, code, err.Error(), localize.Event{})
}

func fail(c *gin.Context, code int, raw string, event localize.Event) {
	status := failHTTPStatus[code]
	if status == 0 {
		status = 500
		code = Internal
	}
	if code == Internal {
		event = localize.New("api.internal_error")
	}
	c.Set("panel.errorCode", code)
	msg := raw
	if event.Code != "" {
		msg = localize.FromRequest(c.Request).Render(event)
	}
	body := gin.H{"code": code, "msg": Summary(msg), "data": nil}
	if IsV2(c) {
		errorCode := event.Code
		if errorCode == "" {
			errorCode = "api.request_failed"
		}
		body["error"] = errorCode
	}
	c.AbortWithStatusJSON(status, body)
}

func Bind(c *gin.Context, dst any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20)
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	e := dec.Decode(dst)
	if e == nil {
		var rest any
		if trailing := dec.Decode(&rest); trailing != io.EOF {
			if trailing != nil {
				e = trailing
			} else {
				e = localize.Error("error.allow_only_one_json_object")
			}
		}
	}
	if e != nil {
		var max *http.MaxBytesError
		if errors.As(e, &max) {
			FailEvent(c, TooLarge, "api.request_body_limit", 4)
		} else {
			FailEvent(c, Invalid, "api.invalid_json")
		}
		return false
	}
	return true
}
func PageRequested(c *gin.Context) bool {
	_, page := c.GetQuery("page")
	_, size := c.GetQuery("page_size")
	return page || size
}

func Page(c *gin.Context, max, defaultSize int) (page, size int, ok bool) {
	page, size = 1, defaultSize
	for _, v := range []struct {
		key string
		dst *int
	}{{"page", &page}, {"page_size", &size}} {
		if s, exists := c.GetQuery(v.key); exists {
			n, e := strconv.Atoi(s)
			if e != nil || n < 1 {
				FailEvent(c, Invalid, "api.page.invalid")
				return 0, 0, false
			}
			*v.dst = n
		}
	}
	if size > max {
		FailEvent(c, Invalid, "api.page.size_limit")
		return 0, 0, false
	}
	if page > math.MaxInt/size {
		FailEvent(c, Invalid, "api.page.out_of_range")
		return 0, 0, false
	}
	return page, size, true
}

// PageSlice 用于来自文件或聚合结果、无法由原始存储分页的列表。
func PageSlice[T any](rows []T, page, size int) []T {
	start := min((page-1)*size, len(rows))
	return rows[start : start+min(size, len(rows)-start)]
}

// Summary 只处理受控摘要；调用方不得传入请求正文、脚本或SQL。
func Summary(s string, secrets ...string) string {
	s = strings.ToValidUTF8(s, "�")
	for _, v := range secrets {
		if v != "" {
			s = strings.ReplaceAll(s, v, "[REDACTED]")
		}
	}
	if len(s) > 2048 {
		s = s[:2048]
		for !utf8.ValidString(s) && len(s) > 0 {
			s = s[:len(s)-1]
		}
	}
	return s
}
