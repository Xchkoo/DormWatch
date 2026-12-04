package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"
)

// Telegram Bot API 基址。国内服务器直连 api.telegram.org 通常不通，
// 可以用 TELEGRAM_API_BASE 指向自建反代，或者用 TELEGRAM_PROXY 走代理。
var telegramAPIBase = "https://api.telegram.org"

type tgSendMessage struct {
	ChatID    string `json:"chat_id"`
	Text      string `json:"text"`
	ParseMode string `json:"parse_mode,omitempty"`
}

type tgResponse struct {
	OK          bool   `json:"ok"`
	ErrorCode   int    `json:"error_code"`
	Description string `json:"description"`
}

// newNotifyClient 建一个带可选代理的 HTTP client，只给 Telegram 用。
func newNotifyClient(cfg *Config) (*http.Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.TelegramProxy != "" {
		u, err := url.Parse(cfg.TelegramProxy)
		if err != nil || u.Host == "" || u.Scheme == "" {
			return nil, fmt.Errorf("TELEGRAM_PROXY 不是合法的代理地址：%q（示例 socks5://127.0.0.1:1080）", cfg.TelegramProxy)
		}
		tr.Proxy = http.ProxyURL(u)
	}
	return &http.Client{Timeout: 20 * time.Second, Transport: tr}, nil
}

// sendTelegram 调 Bot API 发一条 HTML 消息。
func sendTelegram(hc *http.Client, cfg *Config, text string) error {
	if cfg.TelegramToken == "" || cfg.TelegramChatID == "" {
		return fmt.Errorf("缺少 TELEGRAM_BOT_TOKEN 或 TELEGRAM_CHAT_ID")
	}
	body, err := json.Marshal(tgSendMessage{
		ChatID:    cfg.TelegramChatID,
		Text:      text,
		ParseMode: "HTML",
	})
	if err != nil {
		return err
	}
	u := telegramAPIBase + "/bot" + cfg.TelegramToken + "/sendMessage"
	resp, err := hc.Post(u, "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var r tgResponse
	_ = json.Unmarshal(raw, &r)
	if !r.OK {
		msg := r.Description
		if msg == "" {
			msg = string(raw)
		}
		return fmt.Errorf("Telegram 返回 %d：%s", r.ErrorCode, msg)
	}
	return nil
}

// tgGet 调一个只读的 Bot API 方法（getMe / getUpdates）。
func tgGet(hc *http.Client, cfg *Config, method string, out any) error {
	u := telegramAPIBase + "/bot" + cfg.TelegramToken + "/" + method
	resp, err := hc.Get(u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("HTTP %d：%s", resp.StatusCode, string(raw))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// runTelegramID 帮用户查 chat_id：先给机器人发消息，再把最近的 chat 列出来。
func runTelegramID(cfg *Config, hc *http.Client) {
	var me struct {
		OK     bool `json:"ok"`
		Result struct {
			Username  string `json:"username"`
			FirstName string `json:"first_name"`
		} `json:"result"`
		Description string `json:"description"`
	}
	if err := tgGet(hc, cfg, "getMe", &me); err != nil {
		log.Fatalf("连不上 Telegram：%v\n如果服务器在国内，先配 TELEGRAM_PROXY（如 socks5://127.0.0.1:1080）", err)
	}
	if !me.OK {
		log.Fatalf("Bot Token 无效：%s", me.Description)
	}
	fmt.Printf("机器人：@%s（%s）\n\n", me.Result.Username, me.Result.FirstName)

	var updates struct {
		OK     bool `json:"ok"`
		Result []struct {
			Message *struct {
				Chat struct {
					ID        int64  `json:"id"`
					Type      string `json:"type"`
					Title     string `json:"title"`
					Username  string `json:"username"`
					FirstName string `json:"first_name"`
				} `json:"chat"`
			} `json:"message"`
		} `json:"result"`
	}
	if err := tgGet(hc, cfg, "getUpdates?limit=100", &updates); err != nil {
		log.Fatalf("getUpdates 失败：%v", err)
	}

	type chat struct {
		id    int64
		kind  string
		label string
	}
	seen := map[int64]bool{}
	var chats []chat
	for _, u := range updates.Result {
		if u.Message == nil || seen[u.Message.Chat.ID] {
			continue
		}
		c := u.Message.Chat
		seen[c.ID] = true
		label := c.Title
		if label == "" {
			label = c.FirstName
		}
		if label == "" {
			label = c.Username
		}
		chats = append(chats, chat{id: c.ID, kind: c.Type, label: label})
	}

	if len(chats) == 0 {
		fmt.Println("还没有收到任何消息。")
		fmt.Printf("请先在 Telegram 里给 @%s 发一条 /start，然后重跑这条命令。\n", me.Result.Username)
		return
	}

	fmt.Println("找到这些会话，把 ID 填进 TELEGRAM_CHAT_ID：")
	for _, c := range chats {
		fmt.Printf("  %-16d  %-8s  %s\n", c.id, c.kind, c.label)
	}
}
