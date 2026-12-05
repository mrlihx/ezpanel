package localize

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// Event 只存固定编号和参数，展示时才选择语言。
type Event struct {
	Code   string        `json:"code"`
	Args   []string      `json:"args,omitempty"`
	Nested map[int]Event `json:"nested,omitempty"`
}

func New(code string, values ...any) Event {
	event := Event{Code: code}
	for _, value := range values {
		var nested Event
		switch arg := value.(type) {
		case Event:
			nested = arg
		case error:
			nested, _ = ErrorEvent(arg)
		}
		if nested.Code != "" {
			if event.Nested == nil {
				event.Nested = make(map[int]Event)
			}
			event.Nested[len(event.Args)] = nested
			event.Args = append(event.Args, "")
		} else {
			event.Args = append(event.Args, fmt.Sprint(value))
		}
	}
	return event
}

//go:embed messages.zh.json.gz
var messageChineseGZ []byte

//go:embed messages.en.json.gz
var messageEnglishGZ []byte

var (
	chineseOnce sync.Once
	chineseMap  map[string]string
	englishOnce sync.Once
	englishMap  map[string]string
)

func chineseMessages() map[string]string {
	chineseOnce.Do(func() {
		chineseMap = readGzipMessages(messageChineseGZ)
		messageChineseGZ = nil
	})
	return chineseMap
}

func englishMessages() map[string]string {
	englishOnce.Do(func() {
		englishMap = readGzipMessages(messageEnglishGZ)
		messageEnglishGZ = nil
	})
	return englishMap
}

func readGzipMessages(raw []byte) map[string]string {
	reader, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		panic(err)
	}
	defer reader.Close()
	var messages map[string]string
	if err := json.NewDecoder(reader).Decode(&messages); err != nil {
		panic(err)
	}
	return messages
}

func (locale Locale) Render(event Event) string {
	var message string
	if locale == English {
		message = englishMessages()[event.Code]
	}
	if message == "" {
		message = chineseMessages()[event.Code]
	}
	if message == "" {
		return event.Code
	}
	return slot.ReplaceAllStringFunc(message, func(value string) string {
		index, _ := strconv.Atoi(value[1 : len(value)-1])
		if nested, ok := event.Nested[index]; ok {
			return locale.Render(nested)
		}
		if index < len(event.Args) {
			return event.Args[index]
		}
		return value
	})
}

type messageError struct {
	event Event
	cause error
}

func (e *messageError) Error() string { return Chinese.Render(e.event) }
func (e *messageError) Unwrap() error { return e.cause }

func Error(code string, values ...any) error {
	return &messageError{event: New(code, values...)}
}

func Wrap(code string, index int, values ...any) error {
	cause, _ := values[index].(error)
	return &messageError{event: New(code, values...), cause: cause}
}

func ErrorEvent(err error) (Event, bool) {
	for err != nil {
		switch e := err.(type) {
		case *messageError:
			return e.event, true
		case interface{ Unwrap() []error }:
			var combined Event
			localized := false
			for _, cause := range e.Unwrap() {
				part, ok := ErrorEvent(cause)
				localized = localized || ok
				var detail any = cause.Error()
				if ok {
					detail = part
				}
				if combined.Code == "" {
					if ok {
						combined = part
					} else {
						combined = New("error.raw_detail", detail)
					}
				} else {
					combined = New("error.joined_details", combined, detail)
				}
			}
			return combined, localized
		}
		err = errors.Unwrap(err)
	}
	return Event{}, false
}

func (event Event) MapArgs(mapText func(string) string) Event {
	mapped := Event{Code: event.Code}
	for _, arg := range event.Args {
		mapped.Args = append(mapped.Args, mapText(arg))
	}
	if len(event.Nested) != 0 {
		mapped.Nested = make(map[int]Event, len(event.Nested))
		for index, nested := range event.Nested {
			mapped.Nested[index] = nested.MapArgs(mapText)
		}
	}
	return mapped
}

// 旧日志是纯文本。新日志明确区分外部输出和面板事件。
const recordPrefix = "\x1e"

type logRecord struct {
	Event   Event   `json:"event,omitzero"`
	Raw     string  `json:"raw,omitempty"`
	Target  string  `json:"target,omitempty"`
	Details []Event `json:"details,omitempty"`
}

func Encode(event Event) string   { return encodeRecord(logRecord{Event: event}) }
func EncodeRaw(raw string) string { return encodeRecord(logRecord{Raw: raw}) }

func encodeRecord(record logRecord) string {
	body, _ := json.Marshal(record)
	return recordPrefix + string(body)
}

func EncodeAudit(code, target string) string {
	return encodeRecord(logRecord{Event: New(code), Target: target})
}

func AppendDetails(target string, details []Event) string {
	record, ok := decodeRecord(target)
	if !ok {
		record.Raw = target
	}
	record.Details = append(record.Details, details...)
	return encodeRecord(record)
}

func decodeRecord(value string) (record logRecord, ok bool) {
	body, ok := strings.CutPrefix(value, recordPrefix)
	if !ok {
		return record, false
	}
	err := json.Unmarshal([]byte(body), &record)
	return record, err == nil
}

func (locale Locale) renderRecord(record logRecord) string {
	message := record.Raw
	if record.Event.Code != "" {
		message = locale.Render(record.Event)
		if record.Target != "" {
			if locale == English {
				message += " "
			}
			message += "[" + record.Target + "]"
		}
	}
	for _, detail := range record.Details {
		message += "\n" + locale.Render(detail)
	}
	return message
}

func (locale Locale) Record(value string) string {
	if record, ok := decodeRecord(value); ok {
		return locale.renderRecord(record)
	}
	return value
}

func (locale Locale) RenderError(err error) string {
	if event, ok := ErrorEvent(err); ok {
		return locale.Render(event)
	}
	return err.Error()
}

func StoreError(err error) string {
	if event, ok := ErrorEvent(err); ok {
		return Encode(event)
	}
	return EncodeRaw(err.Error())
}

func (locale Locale) LogRecords(lines []string) {
	for i := range lines {
		lines[i] = locale.Record(lines[i])
	}
}

func (locale Locale) ReadLog(content string) string {
	if content == "" {
		return content
	}
	lines := strings.Split(content, "\n")
	locale.LogRecords(lines)
	return strings.Join(lines, "\n")
}

// WithSink 在后台任务中传递结构化记录入口，命令输出仍由原回调写入。
func WithSink(ctx context.Context, write func(Event)) context.Context {
	return context.WithValue(ctx, sinkKey{}, write)
}

type sinkKey struct{}

func Emit(ctx context.Context, fallback func(string), event Event) {
	if write, ok := ctx.Value(sinkKey{}).(func(Event)); ok {
		write(event)
	} else if fallback != nil {
		fallback(Chinese.Render(event))
	}
}

// Label 从资源的固定标识加载显示名。外部已提供的标签可作为原文回退。
func (locale Locale) Label(code, fallback string) string {
	if chineseMessages()[code] != "" {
		return locale.Render(New(code))
	}
	return fallback
}

// ValidConfirmation 接受新客户端的固定编号，并兼容旧客户端提交的确认语。
func ValidConfirmation(value, code string) bool {
	return value == code || value == chineseMessages()[code]
}

// StoredArgument 保留已保存事件的编号，供外层提示引用。
func StoredArgument(value string) any {
	if record, ok := decodeRecord(value); ok {
		if record.Event.Code != "" {
			return record.Event
		}
		return record.Raw
	}
	return value
}
