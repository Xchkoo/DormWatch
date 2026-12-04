package main

import (
	"os"
	"path/filepath"
	"testing"
)

// unsetenv 清掉变量并在测试结束后恢复原值（t.Setenv 做不到“不存在”这个状态）。
func unsetenv(t *testing.T, key string) {
	t.Helper()
	old, ok := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset %s: %v", key, err)
	}
	t.Cleanup(func() {
		if ok {
			_ = os.Setenv(key, old)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

func TestEnvString(t *testing.T) {
	unsetenv(t, "DW_TEST_STR")
	if got := env("DW_TEST_STR", "def"); got != "def" {
		t.Fatalf("未设置时应返回默认值，得到 %q", got)
	}
	t.Setenv("DW_TEST_STR", "  hello  ")
	if got := env("DW_TEST_STR", "def"); got != "hello" {
		t.Fatalf("应去掉首尾空白，得到 %q", got)
	}
	t.Setenv("DW_TEST_STR", "   ")
	if got := env("DW_TEST_STR", "def"); got != "def" {
		t.Fatalf("全空白应视为未设置，得到 %q", got)
	}
}

func TestEnvBool(t *testing.T) {
	cases := []struct {
		in   string
		def  bool
		want bool
	}{
		{"1", false, true},
		{"true", false, true},
		{"YES", false, true},
		{"On", false, true},
		{"0", true, false},
		{"false", true, false},
		{"no", true, false},
		{"off", true, false},
		{"garbage", true, true},
		{"garbage", false, false},
	}
	for _, c := range cases {
		t.Setenv("DW_TEST_BOOL", c.in)
		if got := envBool("DW_TEST_BOOL", c.def); got != c.want {
			t.Errorf("envBool(%q, %v) = %v，期望 %v", c.in, c.def, got, c.want)
		}
	}
}

func TestEnvNumber(t *testing.T) {
	t.Setenv("DW_TEST_NUM", "42")
	if got := envInt("DW_TEST_NUM", 7); got != 42 {
		t.Fatalf("envInt = %d", got)
	}
	t.Setenv("DW_TEST_NUM", "3.5")
	if got := envFloat("DW_TEST_NUM", 1); got != 3.5 {
		t.Fatalf("envFloat = %v", got)
	}
	t.Setenv("DW_TEST_NUM", "not-a-number")
	if got := envInt("DW_TEST_NUM", 7); got != 7 {
		t.Fatalf("非法数字应回退默认值，得到 %d", got)
	}
	if got := envFloat("DW_TEST_NUM", 2.5); got != 2.5 {
		t.Fatalf("非法数字应回退默认值，得到 %v", got)
	}
}

func TestNormalizeWebhookKey(t *testing.T) {
	const key = "07ad566b-1111-2222-3333-444455556666"
	cases := []struct{ in, want string }{
		{key, key},
		{"  " + key + "  ", key},
		{"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=" + key, key},
		{"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=" + key + "&foo=1", key},
	}
	for _, c := range cases {
		if got := normalizeWebhookKey(c.in); got != c.want {
			t.Errorf("normalizeWebhookKey(%q) = %q，期望 %q", c.in, got, c.want)
		}
	}
}

func TestLoadDotEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	content := "" +
		"# 注释\n" +
		"\n" +
		"A_PLAIN=1\n" +
		"B_QUOTED=\"quoted value\"\n" +
		"C_SPACE =  padded  \n" +
		"this-line-has-no-equals\n" +
		"EXISTING=from-file\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, k := range []string{"A_PLAIN", "B_QUOTED", "C_SPACE"} {
		unsetenv(t, k)
	}
	t.Setenv("EXISTING", "from-env")

	if err := loadDotEnv(path); err != nil {
		t.Fatal(err)
	}

	if got := os.Getenv("A_PLAIN"); got != "1" {
		t.Errorf("A_PLAIN = %q", got)
	}
	if got := os.Getenv("B_QUOTED"); got != "quoted value" {
		t.Errorf("B_QUOTED = %q", got)
	}
	if got := os.Getenv("C_SPACE"); got != "padded" {
		t.Errorf("C_SPACE = %q", got)
	}
	// 已存在的环境变量优先，方便 systemd EnvironmentFile 覆盖
	if got := os.Getenv("EXISTING"); got != "from-env" {
		t.Errorf("已存在的变量不该被 .env 覆盖，得到 %q", got)
	}
}

func TestLoadDotEnvMissing(t *testing.T) {
	if err := loadDotEnv(filepath.Join(t.TempDir(), "nope.env")); err == nil {
		t.Fatal("文件不存在时应返回错误")
	}
}
