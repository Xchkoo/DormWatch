package main

import (
	"strings"
	"testing"
)

func testCfg() *Config {
	return &Config{
		RoomName:       "测试宿舍",
		ElecThreshold:  10,
		WaterThreshold: 5,
	}
}

func TestAlertContent(t *testing.T) {
	msg := alertContent(testCfg(), "电费", 3.2, 10)
	for _, want := range []string{"<b>", "余额预警", "测试宿舍", "3.20 元", "阈值 10.00 元"} {
		if !strings.Contains(msg, want) {
			t.Errorf("告警消息缺少 %q：\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "<font") || strings.Contains(msg, "<html>") {
		t.Errorf("不应出现 Telegram 不支持的标签：\n%s", msg)
	}

	msg = alertContent(testCfg(), "水费", 1.5, 5)
	if !strings.Contains(msg, "1.50 元") || strings.Contains(msg, "电费：") {
		t.Errorf("水费告警内容不对：\n%s", msg)
	}

	cfg := testCfg()
	cfg.RoomName = `A&B <C>`
	msg = alertContent(cfg, "电费", 1, 10)
	if strings.Contains(msg, "<C>") || !strings.Contains(msg, "A&amp;B &lt;C&gt;") {
		t.Errorf("房间名应做 HTML 转义：\n%s", msg)
	}
}

func TestFailureContentNoStaleHint(t *testing.T) {
	msg := failureContent(testCfg(), 3, "cookie 过期")
	if strings.Contains(msg, "renew") {
		t.Errorf("不应再提示不存在的 renew 子命令：\n%s", msg)
	}
	for _, want := range []string{"监控失效", "连续失败：3 次", "cookie 过期", "<code>sudo systemctl restart dormwatch</code>"} {
		if !strings.Contains(msg, want) {
			t.Errorf("失效消息缺少 %q：\n%s", want, msg)
		}
	}
}

func TestStatusContent(t *testing.T) {
	w := &Water{LeftMoney: 6, Remaining: "0.15"}
	msg := statusContent(testCfg(), 15.16, w, nil, nil)
	for _, want := range []string{"15.16 元", "6.00 元", "0.15"} {
		if !strings.Contains(msg, want) {
			t.Errorf("状态消息缺少 %q：\n%s", want, msg)
		}
	}

	msg = statusContent(testCfg(), 0, nil, errFake("elec down"), errFake("water down"))
	if n := strings.Count(msg, "查询失败"); n != 2 {
		t.Errorf("两项都失败时应出现两次“查询失败”，实际 %d：\n%s", n, msg)
	}
}

func TestDailyContent(t *testing.T) {
	msg := dailyContent(testCfg(), 15.16, nil)
	if !strings.Contains(msg, "15.16 元") || !strings.Contains(msg, "水费：查询失败") {
		t.Errorf("日报内容不对：\n%s", msg)
	}

	w := &Water{LeftMoney: 6, Remaining: "0.15", Status: "在线", UpdatedAt: "2026-12-04 00:00:00"}
	msg = dailyContent(testCfg(), 15.16, w)
	for _, want := range []string{"6.00 元", "在线", "2026-12-04 00:00:00"} {
		if !strings.Contains(msg, want) {
			t.Errorf("日报缺少 %q：\n%s", want, msg)
		}
	}
}

func TestFirstLine(t *testing.T) {
	if got := firstLine("\n\n  ## 标题\n正文"); got != "## 标题" {
		t.Fatalf("firstLine = %q", got)
	}
	if got := firstLine("   "); got != "" {
		t.Fatalf("空内容应返回空串，得到 %q", got)
	}
}

func TestOneLine(t *testing.T) {
	if got := oneLine("a\nb\r\nc"); got != "a b  c" {
		t.Fatalf("换行应替换成空格，得到 %q", got)
	}
	long := strings.Repeat("x", 200)
	got := oneLine(long)
	if len(got) != 123 || !strings.HasSuffix(got, "...") {
		t.Fatalf("超长内容应截断成 120+3 字符，得到长度 %d", len(got))
	}
}

type errFake string

func (e errFake) Error() string { return string(e) }
