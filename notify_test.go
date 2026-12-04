package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func tgClient(t *testing.T, h http.HandlerFunc) *http.Client {
	t.Helper()
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		h(rec, r)
		return rec.Result(), nil
	})}
}

func TestSendTelegramOK(t *testing.T) {
	cfg := &Config{TelegramToken: "123:abc", TelegramChatID: "42"}
	hc := tgClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if r.URL.Path != "/bot123:abc/sendMessage" {
			t.Errorf("path = %s", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		var msg tgSendMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			t.Fatalf("请求体不是合法 JSON：%v", err)
		}
		if msg.ChatID != "42" || msg.ParseMode != "HTML" || !strings.Contains(msg.Text, "15.16") {
			t.Errorf("请求体不对：%+v", msg)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	})

	if err := sendTelegram(hc, cfg, "电费 <b>15.16 元</b>"); err != nil {
		t.Fatal(err)
	}
}

func TestSendTelegramError(t *testing.T) {
	cfg := &Config{TelegramToken: "123:abc", TelegramChatID: "42"}
	hc := tgClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
	})

	err := sendTelegram(hc, cfg, "x")
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "Unauthorized") {
		t.Fatalf("应带出 Telegram 错误，得到 %v", err)
	}
}

func TestSendTelegramMissingConfig(t *testing.T) {
	if err := sendTelegram(&http.Client{}, &Config{}, "x"); err == nil {
		t.Fatal("缺 token/chat_id 时应报错")
	}
}

func TestNewNotifyClientProxy(t *testing.T) {
	c, err := newNotifyClient(&Config{TelegramProxy: "socks5://127.0.0.1:1080"})
	if err != nil {
		t.Fatal(err)
	}
	tr, ok := c.Transport.(*http.Transport)
	if !ok || tr.Proxy == nil {
		t.Fatal("应设置代理 transport")
	}
	req, _ := http.NewRequest(http.MethodGet, "https://api.telegram.org/", nil)
	u, err := tr.Proxy(req)
	if err != nil || u == nil || u.Host != "127.0.0.1:1080" || u.Scheme != "socks5" {
		t.Fatalf("代理地址不对：%v %v", u, err)
	}
}

func TestNewNotifyClientBadProxy(t *testing.T) {
	if _, err := newNotifyClient(&Config{TelegramProxy: "://bad"}); err == nil {
		t.Fatal("非法代理地址应报错")
	}
}
