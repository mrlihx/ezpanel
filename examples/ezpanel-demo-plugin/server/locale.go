package main

import (
	"net/http"
	"strings"
)

type locale string

const (
	chinese locale = "zh-CN"
	english locale = "en"
)

// 面板代理通过 Accept-Language 传入当前界面语言。
func requestLocale(r *http.Request) locale {
	tag, _, _ := strings.Cut(r.Header.Get("Accept-Language"), ",")
	tag, _, _ = strings.Cut(tag, ";")
	base, _, _ := strings.Cut(strings.TrimSpace(tag), "-")
	if strings.EqualFold(base, "en") {
		return english
	}
	return chinese
}

func (l locale) text(zh, en string) string {
	if l == english {
		return en
	}
	return zh
}

const defaultGreeting = "你好，欢迎体验 EzPanel演示插件"

func (l locale) greeting(value string) string {
	if value == "" || value == defaultGreeting {
		return l.text(defaultGreeting, "Welcome to the EzPanel Demo Plugin")
	}
	return value
}

func (l locale) probeMessage(value string) string {
	switch value {
	case probeHealthyMessage:
		return l.text(value, "The demo probe is healthy")
	case probeUnhealthyMessage:
		return l.text(value, "The demo probe is unhealthy")
	default:
		return value
	}
}
