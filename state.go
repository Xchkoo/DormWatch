package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// State 跨重启持久化：告警是否已触发、当天日报是否已发
type State struct {
	ElecAlerted  bool    `json:"elec_alerted"`
	WaterAlerted bool    `json:"water_alerted"`
	LastDaily    string  `json:"last_daily"`
	LastErrorDay string  `json:"last_error_day"`
	FailCount    int     `json:"fail_count"`
	LastElec     float64 `json:"last_elec"`
	LastWater    float64 `json:"last_water"`

	// 结算锚点：最近一次余额变动（结算/充值）时的余额与读数
	AnchorSet     bool    `json:"anchor_set"`
	AnchorBalance float64 `json:"anchor_balance"`
	AnchorReading float64 `json:"anchor_reading"`
	AnchorTime    string  `json:"anchor_time"`
	AccountID     int64   `json:"account_id"`
	StallAlertDay string  `json:"stall_alert_day"`
}

func LoadState(path string) *State {
	st := &State{}
	raw, err := os.ReadFile(path)
	if err != nil {
		return st
	}
	_ = json.Unmarshal(raw, st) // 损坏就当作全新状态
	return st
}

func (s *State) Save(path string) error {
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
