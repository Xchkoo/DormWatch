package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func qqTestClient(t *testing.T, cfg *Config, h http.HandlerFunc) *qqClient {
	t.Helper()
	hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		h(rec, r)
		return rec.Result(), nil
	})}
	return newQQClient(cfg, hc)
}

func tokenResponse(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"access_token":"tok-123","expires_in":"7200"}`))
}

func TestQQSendGroup(t *testing.T) {
	cfg := &Config{QQAppID: "app", QQAppSecret: "sec", QQTargetType: "group", QQTargetID: "G1"}
	tokenCalls := 0
	c := qqTestClient(t, cfg, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Host == "bots.qq.com" && r.URL.Path == "/app/getAppAccessToken":
			tokenCalls++
			var body map[string]string
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			if body["appId"] != "app" || body["clientSecret"] != "sec" {
				t.Errorf("token 请求体不对：%v", body)
			}
			tokenResponse(w)
		case r.URL.Path == "/v2/groups/G1/messages":
			if got := r.Header.Get("Authorization"); got != "QQBot tok-123" {
				t.Errorf("Authorization = %q", got)
			}
			var msg map[string]any
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &msg)
			if msg["content"] == "" || msg["msg_type"] != float64(0) {
				t.Errorf("消息体不对：%v", msg)
			}
			if _, ok := msg["msg_seq"]; !ok {
				t.Error("主动消息应带 msg_seq")
			}
			_, _ = w.Write([]byte(`{"id":"m1"}`))
		default:
			t.Errorf("未预期的请求：%s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	})

	if err := c.Send("hello"); err != nil {
		t.Fatal(err)
	}
	if err := c.Send("again"); err != nil {
		t.Fatal(err)
	}
	if tokenCalls != 1 {
		t.Fatalf("access_token 应缓存复用，实际请求了 %d 次", tokenCalls)
	}
}

func TestQQSendChannel(t *testing.T) {
	cfg := &Config{QQAppID: "app", QQAppSecret: "sec", QQTargetType: "channel", QQTargetID: "C1"}
	c := qqTestClient(t, cfg, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/app/getAppAccessToken" {
			tokenResponse(w)
			return
		}
		if r.URL.Path != "/channels/C1/messages" {
			t.Errorf("路径 = %s", r.URL.Path)
		}
		var msg map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &msg)
		if _, ok := msg["msg_type"]; ok {
			t.Error("频道消息不应带 msg_type")
		}
		_, _ = w.Write([]byte(`{"id":"m2"}`))
	})

	if err := c.Send("hello channel"); err != nil {
		t.Fatal(err)
	}
}

func TestQQAPIError(t *testing.T) {
	cfg := &Config{QQAppID: "app", QQAppSecret: "sec", QQTargetType: "group", QQTargetID: "G1"}
	c := qqTestClient(t, cfg, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/app/getAppAccessToken" {
			tokenResponse(w)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":11241,"message":"invalid appid"}`))
	})

	err := c.Send("x")
	if err == nil || !strings.Contains(err.Error(), "11241") || !strings.Contains(err.Error(), "invalid appid") {
		t.Fatalf("应带出 QQ 错误码，得到 %v", err)
	}
}

func TestQQTokenError(t *testing.T) {
	cfg := &Config{QQAppID: "bad", QQAppSecret: "bad", QQTargetType: "group", QQTargetID: "G1"}
	c := qqTestClient(t, cfg, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":10001,"message":"invalid appid or secret"}`))
	})

	if _, err := c.accessToken(); err == nil || !strings.Contains(err.Error(), "access_token") {
		t.Fatalf("token 失败应报错，得到 %v", err)
	}
}

func TestQQInvalidTargetType(t *testing.T) {
	c := newQQClient(&Config{QQTargetType: "invalid", QQTargetID: "x"}, &http.Client{})
	if err := c.Send("x"); err == nil || !strings.Contains(err.Error(), "QQ_TARGET_TYPE") {
		t.Fatalf("未知目标类型应报错，得到 %v", err)
	}
}

func TestSplitMessage(t *testing.T) {
	if got := splitMessage("short", 2000); len(got) != 1 || got[0] != "short" {
		t.Fatalf("短消息不该拆分：%v", got)
	}
	parts := splitMessage(strings.Repeat("a", 4500), 2000)
	if len(parts) != 3 {
		t.Fatalf("4500 字符应拆成 3 段，得到 %d", len(parts))
	}
	for _, p := range parts {
		if len([]rune(p)) > 2000 {
			t.Fatalf("分段超长：%d", len([]rune(p)))
		}
	}
}
