package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseCommand(t *testing.T) {
	cases := []struct {
		in   string
		name string
		args []string
	}{
		{"/eth 8", "eth", []string{"8"}},
		{"余额", "余额", nil},
		{"  帮助  ", "帮助", nil},
		{"", "", nil},
		{"/daily off", "daily", []string{"off"}},
		{"/help", "help", nil},
		{"/HELP", "help", nil},
	}
	for _, c := range cases {
		got := parseCommand(c.in)
		if got.name != c.name || len(got.args) != len(c.args) {
			t.Errorf("parseCommand(%q) = %+v", c.in, got)
		}
	}
}

func TestIsAdmin(t *testing.T) {
	cfg := &Config{QQAdminOpenID: " ID1 , ID2 "}
	if !isAdmin(cfg, "ID1") || !isAdmin(cfg, "ID2") {
		t.Fatal("应识别管理员")
	}
	if isAdmin(cfg, "ID3") || isAdmin(&Config{}, "ID1") {
		t.Fatal("非管理员应被拒绝")
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	cfg := &Config{ElecThreshold: 10, WaterThreshold: 5, ResetMargin: 2, Interval: 1500 * time.Second}
	s := defaultSettings(cfg)
	s.ElecThreshold = 8
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	got := LoadSettings(path, cfg)
	if got.ElecThreshold != 8 || got.WaterThreshold != 5 {
		t.Fatalf("读取设置不对：%+v", got)
	}
	got.Apply(cfg)
	if cfg.ElecThreshold != 8 || cfg.Interval.Seconds() != 1500 {
		t.Fatalf("Apply 后 cfg 不对：%+v", cfg)
	}
}

func TestSettingsDefaultsWhenMissing(t *testing.T) {
	cfg := &Config{ElecThreshold: 10, WaterThreshold: 5, ResetMargin: 2, Interval: 1500 * time.Second, DailyHour: 9}
	s := LoadSettings(filepath.Join(t.TempDir(), "none.json"), cfg)
	if s.ElecThreshold != 10 || s.IntervalSecs != 1500 || s.DailyHour != 9 {
		t.Fatalf("应回退默认值：%+v", s)
	}
}

func TestSettingsValidate(t *testing.T) {
	good := Settings{ElecThreshold: 10, WaterThreshold: 5, ResetMargin: 2, IntervalSecs: 300, DailyHour: 9}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := good
	bad.IntervalSecs = 100
	if err := bad.Validate(); err == nil {
		t.Fatal("间隔过小应报错")
	}
}

func TestApplySettingByAdmin(t *testing.T) {
	cfg := &Config{
		SettingsPath:  filepath.Join(t.TempDir(), "settings.json"),
		ElecThreshold: 10, WaterThreshold: 5, ResetMargin: 2,
		Interval: 1500 * time.Second, DailyHour: 9,
	}
	s := defaultSettings(cfg)
	reply := applySetting(cfg, &s, command{name: "eth", args: []string{"8"}})
	if !strings.Contains(reply, "电费阈值") || s.ElecThreshold != 8 {
		t.Fatalf("改阈值失败：%s / %+v", reply, s)
	}
	loaded := LoadSettings(cfg.SettingsPath, cfg)
	if loaded.ElecThreshold != 8 {
		t.Fatalf("设置没落盘：%+v", loaded)
	}

	reply = applySetting(cfg, &s, command{name: "interval", args: []string{"60"}})
	if !strings.Contains(reply, "300") {
		t.Fatalf("间隔小于 300 应被拒绝：%s", reply)
	}
}

func TestHandleChatWhoamiAndAdminGate(t *testing.T) {
	cfg := &Config{QQAdminOpenID: "ADMIN1", StatePath: filepath.Join(t.TempDir(), "state.json")}
	s := defaultSettings(cfg)

	reply, _ := handleChat(cfg, &s, chatCtx{Kind: "user", UserID: "U1", Content: "我是谁"}, botDeps{})
	if !strings.Contains(reply, "U1") || !strings.Contains(reply, "普通用户") {
		t.Fatalf("whoami 回复不对：%s", reply)
	}

	reply, _ = handleChat(cfg, &s, chatCtx{Kind: "user", UserID: "U1", Content: "/eth 8"}, botDeps{})
	if !strings.Contains(reply, "只有管理员") {
		t.Fatalf("非管理员应被拒绝：%s", reply)
	}

	reply, _ = handleChat(cfg, &s, chatCtx{Kind: "user", UserID: "ADMIN1", Content: "状态"}, botDeps{})
	if !strings.Contains(reply, "当前设置") {
		t.Fatalf("状态回复不对：%s", reply)
	}
}

func TestHelpText(t *testing.T) {
	if !strings.Contains(helpText(true), "/interval") {
		t.Fatal("帮助应列出管理员命令")
	}
	if !strings.Contains(helpText(false), "普通用户") {
		t.Fatal("普通用户帮助应有提示")
	}
	for _, in := range []string{"/help", "help", "帮助", "菜单"} {
		cfg := &Config{StatePath: filepath.Join(t.TempDir(), "state.json")}
		s := defaultSettings(cfg)
		reply, _ := handleChat(cfg, &s, chatCtx{Kind: "user", Content: in}, botDeps{})
		if !strings.Contains(reply, "可用命令") {
			t.Errorf("%q 应返回帮助，得到：%s", in, reply)
		}
	}
}
