package main

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// runProbe 只做“凭证还有没有效”的体检，不发消息、不改 state。
// 每天跑一次，日志攒一周就能看出 aliUserId / cookie 的寿命。
func runProbe(cfg *Config, hc *http.Client) {
	api := newAPIClient(cfg)
	ts := time.Now().Format("2006-01-02 15:04:05")

	var parts []string
	ok := true

	// 电费：cookie / JWT 还能不能用
	if v, err := api.electricity(); err != nil {
		parts = append(parts, "elec=fail("+oneLine(err.Error())+")")
		ok = false
	} else {
		parts = append(parts, fmt.Sprintf("elec=ok(%.2f)", v))
	}

	// 水费：aliUserId 还能不能换到 token
	token, err := api.waterLogin()
	if err != nil {
		parts = append(parts, "water_login=fail("+oneLine(err.Error())+")")
		// 没 token 就不用再打一次查询接口，省得日志里两条一样的错
		parts = append(parts, "water_money=fail(no token)")
		ok = false
	} else {
		parts = append(parts, "water_login=ok")
		// 水费：token 还能不能查余额（复用上面的 token，不重复登录）
		if w, err := api.waterWithToken(token); err != nil {
			parts = append(parts, "water_money=fail("+oneLine(err.Error())+")")
			ok = false
		} else {
			parts = append(parts, fmt.Sprintf("water_money=ok(%.2f)", w.LeftMoney))
		}
	}

	line := ts + "  " + strings.Join(parts, "  ")
	appendLog(cfg.ProbeLog, line)
	// 直接打到 stdout：日志行本身已带时间，别让 log 前缀再叠一层
	fmt.Println(line)

	if !ok {
		os.Exit(1)
	}
}

func appendLog(path, line string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line + "\n")
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	if len(s) > 120 {
		s = s[:120] + "..."
	}
	return s
}
