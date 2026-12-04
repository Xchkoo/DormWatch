package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// QQ 开放平台地址。测试里可以改成 httptest 起的服务。
var (
	qqTokenURL = "https://bots.qq.com/app/getAppAccessToken"
	qqAPIBase  = "https://api.sgroup.qq.com"
	qqWSBase   = "" // 空表示用 /gateway 返回的地址
)

// qqClient 只管两件事：拿 access_token、调业务接口。
type qqClient struct {
	cfg *Config
	hc  *http.Client

	mu    sync.Mutex
	token string
	exp   time.Time
}

func newQQClient(cfg *Config, hc *http.Client) *qqClient {
	return &qqClient{cfg: cfg, hc: hc}
}

// accessToken 取 access_token，缓存到过期前 5 分钟。
func (c *qqClient) accessToken() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.exp.Add(-5*time.Minute)) {
		return c.token, nil
	}

	body, _ := json.Marshal(map[string]string{
		"appId":        c.cfg.QQAppID,
		"clientSecret": c.cfg.QQAppSecret,
	})
	req, err := http.NewRequest(http.MethodPost, qqTokenURL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("获取 access_token 失败：%w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var r struct {
		AccessToken string          `json:"access_token"`
		ExpiresIn   json.RawMessage `json:"expires_in"`
		Code        int             `json:"code"`
		Message     string          `json:"message"`
	}
	_ = json.Unmarshal(raw, &r)
	if r.AccessToken == "" {
		msg := r.Message
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return "", fmt.Errorf("获取 access_token 失败（HTTP %d）：%s", resp.StatusCode, msg)
	}

	ttl := 7200
	if len(r.ExpiresIn) > 0 {
		s := strings.Trim(string(r.ExpiresIn), `"`)
		if v, err := strconv.Atoi(s); err == nil && v > 0 {
			ttl = v
		}
	}
	c.token = r.AccessToken
	c.exp = time.Now().Add(time.Duration(ttl) * time.Second)
	return c.token, nil
}

// api 调业务接口，自动带 Authorization: QQBot <token>。
func (c *qqClient) api(method, path string, payload any) ([]byte, error) {
	token, err := c.accessToken()
	if err != nil {
		return nil, err
	}
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, qqAPIBase+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "QQBot "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var e struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Message == "" {
			e.Message = strings.TrimSpace(string(raw))
		}
		return nil, fmt.Errorf("QQ 接口返回 HTTP %d（code=%d）：%s", resp.StatusCode, e.Code, e.Message)
	}
	return raw, nil
}

// target 返回 (路径前缀, 是否群/单聊)。频道消息的参数结构不一样，单独处理。
func (c *qqClient) target() (string, string, error) {
	t, id := c.cfg.QQTargetType, c.cfg.QQTargetID
	switch t {
	case "group":
		return "/v2/groups/" + id + "/messages", t, nil
	case "user":
		return "/v2/users/" + id + "/messages", t, nil
	case "channel":
		return "/channels/" + id + "/messages", t, nil
	default:
		return "", "", fmt.Errorf("QQ_TARGET_TYPE 只能是 group / user / channel，当前是 %q", t)
	}
}

// Send 发一条文本消息。群/单聊走 v2 接口；频道走 channels 接口。
func (c *qqClient) Send(text string) error {
	path, kind, err := c.target()
	if err != nil {
		return err
	}
	for i, part := range splitMessage(text, 2000) {
		var payload map[string]any
		if kind == "channel" {
			payload = map[string]any{"content": part}
		} else {
			payload = map[string]any{
				"content":  part,
				"msg_type": 0,
				"msg_seq":  int(time.Now().UnixNano()%1_000_000_000) + i,
			}
		}
		if _, err := c.api(http.MethodPost, path, payload); err != nil {
			return err
		}
	}
	return nil
}

func splitMessage(s string, limit int) []string {
	runes := []rune(s)
	if len(runes) <= limit {
		return []string{s}
	}
	var out []string
	for len(runes) > limit {
		cut := limit
		for i := limit; i > limit/2; i-- {
			if runes[i] == '\n' {
				cut = i + 1
				break
			}
		}
		out = append(out, string(runes[:cut]))
		runes = runes[cut:]
	}
	if len(runes) > 0 {
		out = append(out, string(runes))
	}
	return out
}

// runQQListen 连上 QQ 的 WebSocket 网关，把收到的会话 ID 打印出来。
// 机器人被拉进群 / 被 @ / 被私聊时，这里能看到对应的 openid，填进 .env 即可。
func runQQListen(cfg *Config, hc *http.Client) {
	c := newQQClient(cfg, hc)
	token, err := c.accessToken()
	if err != nil {
		log.Fatalf("%v", err)
	}

	raw, err := c.api(http.MethodGet, "/gateway", nil)
	if err != nil {
		log.Fatalf("获取网关地址失败：%v", err)
	}
	var gw struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(raw, &gw); err != nil || gw.URL == "" {
		log.Fatalf("网关地址解析失败：%s", strings.TrimSpace(string(raw)))
	}
	if qqWSBase != "" {
		gw.URL = qqWSBase
	}

	dialer := websocket.DefaultDialer
	conn, _, err := dialer.Dial(gw.URL, nil)
	if err != nil {
		log.Fatalf("连接网关失败：%v", err)
	}
	defer conn.Close()
	log.Printf("已连接网关 %s", gw.URL)

	_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	var hello struct {
		Op int `json:"op"`
		D  struct {
			HeartbeatInterval int `json:"heartbeat_interval"`
		} `json:"d"`
	}
	if err := conn.ReadJSON(&hello); err != nil {
		log.Fatalf("读取 Hello 失败：%v", err)
	}
	interval := hello.D.HeartbeatInterval
	if interval <= 0 {
		interval = 30000
	}

	const intents = 1<<25 | 1<<30 // 群/单聊 + 公域频道 @
	identify := map[string]any{
		"op": 2,
		"d": map[string]any{
			"token":      "QQBot " + token,
			"intents":    intents,
			"shard":      []int{0, 1},
			"properties": map[string]string{"$os": "linux", "$browser": "dormwatch", "$device": "dormwatch"},
		},
	}
	var wmu sync.Mutex
	write := func(v any) error {
		wmu.Lock()
		defer wmu.Unlock()
		return conn.WriteJSON(v)
	}
	if err := write(identify); err != nil {
		log.Fatalf("发送 Identify 失败：%v", err)
	}

	var seq atomicInt64
	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(time.Duration(interval) * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				_ = write(map[string]any{"op": 1, "d": seq.Load()})
			case <-stop:
				return
			}
		}
	}()
	defer close(stop)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	go func() {
		<-sig
		log.Println("退出监听")
		conn.Close()
	}()

	log.Println("等待事件：把机器人拉进群、在群里 @ 它，或者私聊它，这里会打印 openid。Ctrl-C 退出。")
	for {
		_ = conn.SetReadDeadline(time.Now().Add(120 * time.Second))
		var ev struct {
			Op int             `json:"op"`
			T  string          `json:"t"`
			S  int64           `json:"s"`
			D  json.RawMessage `json:"d"`
		}
		if err := conn.ReadJSON(&ev); err != nil {
			log.Printf("连接结束：%v", err)
			return
		}
		if ev.S > 0 {
			seq.Store(ev.S)
		}
		switch ev.Op {
		case 11: // heartbeat ack
			continue
		case 7: // reconnect
			log.Println("服务端要求重连，请重跑 qq-listen")
			return
		case 9:
			log.Println("会话失效（token 或 intents 不对），请重跑")
			return
		case 0:
			printQQEvent(ev.T, ev.D)
		}
	}
}

func printQQEvent(t string, d json.RawMessage) {
	switch t {
	case "READY":
		var r struct {
			User struct {
				Username string `json:"username"`
				ID       string `json:"id"`
			} `json:"user"`
		}
		_ = json.Unmarshal(d, &r)
		log.Printf("网关就绪：%s（%s）", r.User.Username, r.User.ID)
	case "GROUP_ADD_ROBOT":
		var v struct {
			GroupOpenID string `json:"group_openid"`
			OpMember    string `json:"op_member_openid"`
		}
		_ = json.Unmarshal(d, &v)
		log.Printf("被拉进群：group_openid=%s（操作人 %s）", v.GroupOpenID, v.OpMember)
		fmt.Printf("\n>>> 把这一行填进 .env：\nQQ_TARGET_TYPE=group\nQQ_TARGET_ID=%s\n\n", v.GroupOpenID)
	case "GROUP_AT_MESSAGE_CREATE":
		var v struct {
			ID          string `json:"id"`
			Content     string `json:"content"`
			GroupOpenID string `json:"group_openid"`
			Author      struct {
				MemberOpenID string `json:"member_openid"`
			} `json:"author"`
		}
		_ = json.Unmarshal(d, &v)
		log.Printf("群消息：group_openid=%s 内容=%q", v.GroupOpenID, v.Content)
		fmt.Printf("\n>>> 把这一行填进 .env：\nQQ_TARGET_TYPE=group\nQQ_TARGET_ID=%s\n（这条消息的 msg_id=%s）\n\n", v.GroupOpenID, v.ID)
	case "C2C_MESSAGE_CREATE":
		var v struct {
			Content string `json:"content"`
			Author  struct {
				UserOpenID string `json:"user_openid"`
			} `json:"author"`
		}
		_ = json.Unmarshal(d, &v)
		log.Printf("私聊消息：user_openid=%s 内容=%q", v.Author.UserOpenID, v.Content)
		fmt.Printf("\n>>> 把这一行填进 .env：\nQQ_TARGET_TYPE=user\nQQ_TARGET_ID=%s\n\n", v.Author.UserOpenID)
	case "AT_MESSAGE_CREATE":
		var v struct {
			ID        string `json:"id"`
			Content   string `json:"content"`
			ChannelID string `json:"channel_id"`
			GuildID   string `json:"guild_id"`
		}
		_ = json.Unmarshal(d, &v)
		log.Printf("频道消息：channel_id=%s guild_id=%s 内容=%q", v.ChannelID, v.GuildID, v.Content)
		fmt.Printf("\n>>> 把这一行填进 .env：\nQQ_TARGET_TYPE=channel\nQQ_TARGET_ID=%s\n\n", v.ChannelID)
	}
}

// atomicInt64 小包装，避免为了一个心跳序号引入 sync/atomic 的调用噪音。
type atomicInt64 struct {
	mu sync.Mutex
	v  int64
}

func (a *atomicInt64) Store(v int64) { a.mu.Lock(); a.v = v; a.mu.Unlock() }
func (a *atomicInt64) Load() int64   { a.mu.Lock(); defer a.mu.Unlock(); return a.v }
