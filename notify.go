package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type webhookPayload struct {
	MsgType  string `json:"msgtype"`
	Markdown struct {
		Content       string   `json:"content"`
		MentionedList []string `json:"mentioned_list,omitempty"`
	} `json:"markdown"`
}

// sendMarkdown 调企业微信群机器人 webhook
func sendMarkdown(hc *http.Client, key, content string, mentionAll bool) error {
	var p webhookPayload
	p.MsgType = "markdown"
	p.Markdown.Content = content
	if mentionAll {
		p.Markdown.MentionedList = []string{"@all"}
	}

	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	url := "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=" + key
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	var r struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	_ = json.Unmarshal(raw, &r)
	if r.ErrCode != 0 {
		return fmt.Errorf("企业微信返回 %d：%s（检查 key 或是否被限流）", r.ErrCode, r.ErrMsg)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}
