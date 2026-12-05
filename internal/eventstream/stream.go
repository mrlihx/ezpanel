package eventstream

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"ezpanel/internal/auth"
	"ezpanel/internal/localize"
	"github.com/gin-gonic/gin"
)

type Stream struct {
	writer     http.ResponseWriter
	controller *http.ResponseController
	locale     localize.Locale
}

func (s Stream) Send(event, id string, value any) bool {
	if message, ok := value.(localize.Event); ok {
		value = s.locale.Render(message)
	}
	data, err := json.Marshal(value)
	if err != nil {
		return false
	}
	if id != "" {
		return s.writeFrame("id: %s\nevent: %s\ndata: %s\n\n", id, event, data)
	}
	return s.writeFrame("event: %s\ndata: %s\n\n", event, data)
}

func (s Stream) writeFrame(format string, args ...any) bool {
	// 写入超时只约束本次发送，避免在下次心跳前关闭空闲流。
	_ = s.controller.SetWriteDeadline(time.Now().Add(5 * time.Second))
	defer s.controller.SetWriteDeadline(time.Time{})
	_, err := fmt.Fprintf(s.writer, format, args...)
	return err == nil && s.controller.Flush() == nil
}

func Serve(c *gin.Context, service *auth.Service, done <-chan struct{}, changes <-chan struct{}, send func(Stream) bool) {
	ServeModule(c, service, "", done, changes, send)
}

func ServeModule(c *gin.Context, service *auth.Service, module string, done <-chan struct{}, changes <-chan struct{}, send func(Stream) bool) {
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-store, no-transform")
	c.Header("X-Accel-Buffering", "no")
	s := Stream{writer: c.Writer, controller: http.NewResponseController(c.Writer), locale: localize.FromRequest(c.Request)}
	if !s.writeFrame("retry: 2000\n\n") {
		return
	}
	if !send(s) {
		return
	}
	session := auth.Current(c)
	requiresAdmin := auth.RequiresAdminSession(c)
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	recheck := time.NewTicker(auth.SessionRecheckInterval)
	defer recheck.Stop()
	delay := time.NewTimer(time.Hour)
	defer delay.Stop()
	delay.Stop()
	var ready <-chan time.Time
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-done:
			return
		case <-recheck.C:
			if fresh, err := service.RecheckSession(session); err != nil || requiresAdmin && !fresh.IsAdminSession() || module != "" && !fresh.CanAccessModule(module) {
				s.Send("session-expired", "", nil)
				return
			}
		case <-heartbeat.C:
			if !s.writeFrame(": ping\n\n") {
				return
			}
		case _, ok := <-changes:
			if !ok {
				changes = nil
				continue
			}
			// 合并密集写入，空闲时只发送心跳。
			if ready == nil {
				delay.Reset(250 * time.Millisecond)
				ready = delay.C
			}
		case <-ready:
			ready = nil
			if !send(s) {
				return
			}
		}
	}
}
