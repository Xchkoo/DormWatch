package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Settings 是可以在聊天里调整的参数，落盘到 settings.json。
// 启动时用 .env 里的值做默认，文件里的字段覆盖之。
type Settings struct {
	ElecThreshold  float64 `json:"elec_threshold"`
	WaterThreshold float64 `json:"water_threshold"`
	ResetMargin    float64 `json:"reset_margin"`
	IntervalSecs   int     `json:"interval_secs"`
	DailyHour      int     `json:"daily_hour"`
}

func defaultSettings(cfg *Config) Settings {
	return Settings{
		ElecThreshold:  cfg.ElecThreshold,
		WaterThreshold: cfg.WaterThreshold,
		ResetMargin:    cfg.ResetMargin,
		IntervalSecs:   int(cfg.Interval.Seconds()),
		DailyHour:      cfg.DailyHour,
	}
}

// LoadSettings 读 settings.json；文件不存在或损坏就退回 .env 的默认值。
func LoadSettings(path string, cfg *Config) Settings {
	s := defaultSettings(cfg)
	raw, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	_ = json.Unmarshal(raw, &s)
	if s.IntervalSecs < 300 {
		s.IntervalSecs = 300
	}
	return s
}

// Apply 把设置写回 Config，供查询/告警逻辑使用。
func (s Settings) Apply(cfg *Config) {
	cfg.ElecThreshold = s.ElecThreshold
	cfg.WaterThreshold = s.WaterThreshold
	cfg.ResetMargin = s.ResetMargin
	cfg.Interval = time.Duration(s.IntervalSecs) * time.Second
	cfg.DailyHour = s.DailyHour
}

func (s Settings) Save(path string) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s Settings) Validate() error {
	if s.ElecThreshold <= 0 || s.WaterThreshold <= 0 {
		return fmt.Errorf("阈值必须大于 0")
	}
	if s.ResetMargin < 0 {
		return fmt.Errorf("RESET_MARGIN 不能是负数")
	}
	if s.IntervalSecs < 300 {
		return fmt.Errorf("轮询间隔不能小于 300 秒（对方会限流）")
	}
	if s.DailyHour < -1 || s.DailyHour > 23 {
		return fmt.Errorf("日报时间只能是 0-23，或者 -1 关闭")
	}
	return nil
}
