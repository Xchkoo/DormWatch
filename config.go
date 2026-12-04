package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	// Telegram 推送
	TelegramToken  string
	TelegramChatID string
	TelegramProxy  string

	// 二选一或都填：COOKIE 是 JSESSIONID（滑动过期，推荐），TOKEN 是 24h 的 JWT
	Cookie string
	Token  string

	LocationID int
	RoomName   string

	// 水费走支付宝 H5 的 token 接口
	AliUserID string
	WaterAddr string

	ElecThreshold  float64
	WaterThreshold float64
	ResetMargin    float64

	Interval  time.Duration
	DailyHour int

	StatePath string
	ProbeLog  string
	DryRun    bool
	Once      bool
	Ping      bool
	Probe     bool
	TGID      bool
}

func loadConfig() (*Config, error) {
	_ = loadDotEnv(".env")

	once := flag.Bool("once", false, "只跑一轮就退出（配合 cron）")
	dry := flag.Bool("dry-run", false, "只打印消息，不真的发送")
	ping := flag.Bool("ping", false, "发一条测试消息验证 Telegram 配置")
	flag.Parse()

	// 子命令写在哪儿都认：`dormwatch probe`、`dormwatch --once probe` 都行
	hasCmd := func(name string) bool {
		for _, a := range os.Args[1:] {
			if a == name {
				return true
			}
		}
		return false
	}
	probe := hasCmd("probe")
	tgid := hasCmd("tg-id")

	cfg := &Config{
		TelegramToken:  env("TELEGRAM_BOT_TOKEN", ""),
		TelegramChatID: env("TELEGRAM_CHAT_ID", ""),
		TelegramProxy:  env("TELEGRAM_PROXY", ""),
		Cookie:         env("COOKIE", ""),
		Token:          strings.TrimPrefix(env("IIOT_TOKEN", ""), "Bearer "),
		LocationID:     envInt("LOCATION_ID", 0),
		RoomName:       env("ROOM_NAME", "我的宿舍"),
		AliUserID:      env("ALI_USER_ID", ""),
		WaterAddr:      env("WATER_ADDR", ""),
		ElecThreshold:  envFloat("ELEC_THRESHOLD", 10),
		WaterThreshold: envFloat("WATER_THRESHOLD", 5),
		ResetMargin:    envFloat("RESET_MARGIN", 2),
		Interval:       time.Duration(envInt("INTERVAL_SECS", 1500)) * time.Second,
		DailyHour:      envInt("DAILY_REPORT_HOUR", -1),
		StatePath:      env("STATE_PATH", "state.json"),
		ProbeLog:       env("PROBE_LOG", "probe.log"),
		DryRun:         *dry,
		Once:           *once,
		Ping:           *ping,
		Probe:          probe,
		TGID:           tgid,
	}
	if base := env("TELEGRAM_API_BASE", ""); base != "" {
		telegramAPIBase = strings.TrimRight(base, "/")
	}

	// --ping / tg-id 只关心推送通道，不需要校园凭证
	if cfg.Ping {
		if cfg.TelegramToken == "" || cfg.TelegramChatID == "" {
			return nil, fmt.Errorf("--ping 需要 TELEGRAM_BOT_TOKEN 和 TELEGRAM_CHAT_ID（获取方法见 docs/USAGE.md）")
		}
		return cfg, nil
	}
	if cfg.TGID {
		if cfg.TelegramToken == "" {
			return nil, fmt.Errorf("tg-id 需要 TELEGRAM_BOT_TOKEN")
		}
		return cfg, nil
	}

	if cfg.Probe {
		// 体检模式：只要求有能用的凭证，不需要 Telegram
		if cfg.AliUserID == "" && cfg.Cookie == "" && cfg.Token == "" {
			return nil, fmt.Errorf("probe 需要 ALI_USER_ID 或 COOKIE/IIOT_TOKEN")
		}
		return cfg, nil
	}

	if cfg.Cookie == "" && cfg.Token == "" {
		return nil, fmt.Errorf("COOKIE 和 IIOT_TOKEN 至少要填一个")
	}
	if cfg.LocationID == 0 {
		return nil, fmt.Errorf("请填写 LOCATION_ID（房间节点 ID，不是房间号；查法见 docs/USAGE.md）")
	}
	if cfg.AliUserID == "" {
		return nil, fmt.Errorf("请填写 ALI_USER_ID（水费登录用；获取方法见 docs/USAGE.md）")
	}
	if cfg.WaterAddr == "" {
		return nil, fmt.Errorf("请填写 WATER_ADDR（水表所在房间，格式如 北X舍Y楼Z室）")
	}
	if !cfg.DryRun && (cfg.TelegramToken == "" || cfg.TelegramChatID == "") {
		return nil, fmt.Errorf("请填写 TELEGRAM_BOT_TOKEN 和 TELEGRAM_CHAT_ID（获取方法见 docs/USAGE.md）")
	}
	if cfg.DailyHour > 23 {
		return nil, fmt.Errorf("DAILY_REPORT_HOUR 只能是 -1（关闭）到 23")
	}
	if cfg.Interval < 5*time.Minute {
		// 太频繁既没必要，也容易被对方网关限流
		cfg.Interval = 5 * time.Minute
	}
	return cfg, nil
}

// loadDotEnv 读取 KEY=VALUE 格式，已存在的环境变量优先（方便 systemd EnvironmentFile 覆盖）
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		if _, exists := os.LookupEnv(k); !exists {
			os.Setenv(k, v)
		}
	}
	return sc.Err()
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(env(key, "")); err == nil {
		return v
	}
	return def
}

func envFloat(key string, def float64) float64 {
	if v, err := strconv.ParseFloat(env(key, ""), 64); err == nil {
		return v
	}
	return def
}
