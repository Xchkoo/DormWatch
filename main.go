package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

func main() {
	log.SetFlags(log.LstdFlags)

	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("配置错误：%v", err)
	}
	hc := &http.Client{Timeout: 20 * time.Second}

	if cfg.Ping {
		if err := newQQClient(cfg, hc).Send("✅ 余额监控已联通\n\n这是一条测试消息，收到说明 QQ 推送没问题。"); err != nil {
			log.Fatalf("发送失败：%v", err)
		}
		log.Println("测试消息已发送")
		return
	}

	if cfg.Listen {
		runQQListen(cfg, hc)
		return
	}

	if cfg.Bot {
		runBot(cfg, hc)
		return
	}

	if cfg.Probe {
		runProbe(cfg, hc)
		return
	}

	st := LoadState(cfg.StatePath)
	LoadSettings(cfg.SettingsPath, cfg).Apply(cfg)

	if cfg.Once {
		if err := runOnce(cfg, hc, st); err != nil {
			log.Printf("本轮失败：%v", err)
			os.Exit(1)
		}
		return
	}

	log.Printf("启动｜间隔 %s｜电费 < %.2f 告警｜水费 < %.2f 告警｜房间 %s",
		cfg.Interval, cfg.ElecThreshold, cfg.WaterThreshold, cfg.RoomName)

	for {
		// 每轮重新读一次 settings.json，聊天里改的参数下一轮就生效
		LoadSettings(cfg.SettingsPath, cfg).Apply(cfg)
		if err := runOnce(cfg, hc, st); err != nil {
			log.Printf("本轮失败：%v", err)
		}
		sleep := cfg.Interval + jitter()
		log.Printf("下次查询 %s 后", sleep.Truncate(time.Second))
		time.Sleep(sleep)
	}
}

func runOnce(cfg *Config, hc *http.Client, st *State) error {
	api := newAPIClient(cfg)
	ei, elecChanged, elecErr := collectElectricity(cfg, api, st)
	elec := ei.Balance
	water, waterErr := api.water()

	if elecErr != nil {
		log.Printf("电费查询失败：%v", elecErr)
	}
	if waterErr != nil {
		log.Printf("水费查询失败：%v", waterErr)
	}

	changed := elecChanged

	// 两个都挂 = 大概率登录态失效，连续 3 次才吵一次。
	// 计数必须落盘，否则重启后永远凑不满 3 次。
	if elecErr != nil && waterErr != nil {
		st.FailCount++
		today := time.Now().Format("2006-01-02")
		if st.FailCount >= 3 && st.LastErrorDay != today {
			msg := failureContent(cfg, st.FailCount, elecErr.Error())
			if sent, err := deliver(cfg, hc, msg); err != nil {
				log.Printf("告警发送失败：%v", err)
			} else if sent {
				st.LastErrorDay = today
			}
		}
		saveState(cfg, st)
		return fmt.Errorf("电费与水费均查询失败")
	}
	if st.FailCount != 0 {
		st.FailCount = 0
		changed = true
	}

	elecText := "查询失败"
	if elecErr == nil {
		elecText = fmt.Sprintf("%.2f 元", elec)
		if ei.HasEstimate {
			elecText = fmt.Sprintf("%.2f 元（估算 %.2f）", elec, ei.Estimated)
		}
	}
	waterText := "查询失败"
	if waterErr == nil {
		waterText = fmt.Sprintf("%.2f 元（剩余 %s m³）", water.LeftMoney, water.Remaining)
	}
	log.Printf("本轮：电费 %s｜水费 %s", elecText, waterText)

	if elecErr == nil {
		if st.LastElec != elec {
			st.LastElec = elec
			changed = true
		}

		today := time.Now().Format("2006-01-02")

		// 结算停滞：每天最多一条，单独发，比“余额不足”更能说明问题
		if ei.Stalled && st.StallAlertDay != today {
			if sent, err := deliver(cfg, hc, stallContent(cfg, ei)); err != nil {
				log.Printf("停滞告警发送失败：%v", err)
			} else if sent {
				st.StallAlertDay = today
				changed = true
			}
		}

		// 低余额判定：有估算值时以估算值为准
		lowValue, lowHit := 0.0, false
		switch {
		case ei.HasEstimate && ei.Estimated < cfg.ElecThreshold:
			lowValue, lowHit = ei.Estimated, true
		case elec < cfg.ElecThreshold:
			lowValue, lowHit = elec, true
		}

		switch {
		case lowHit && !st.ElecAlerted && !ei.Stalled:
			if sent, err := deliver(cfg, hc, richAlertContent(cfg, "电费", lowValue, cfg.ElecThreshold, ei)); err != nil {
				log.Printf("告警发送失败：%v", err)
			} else if sent {
				st.ElecAlerted = true
				changed = true
			}
		case !lowHit && elec >= cfg.ElecThreshold+cfg.ResetMargin && st.ElecAlerted:
			st.ElecAlerted = false
			changed = true
			log.Printf("电费已回升到 %.2f，告警重置", elec)
		}
	}

	if waterErr == nil {
		if st.LastWater != water.LeftMoney {
			st.LastWater = water.LeftMoney
			changed = true
		}
		switch {
		case water.LeftMoney < cfg.WaterThreshold && !st.WaterAlerted:
			if sent, err := deliver(cfg, hc, alertContent(cfg, "水费", water.LeftMoney, cfg.WaterThreshold)); err != nil {
				log.Printf("告警发送失败：%v", err)
			} else if sent {
				st.WaterAlerted = true
				changed = true
			}
		case water.LeftMoney >= cfg.WaterThreshold+cfg.ResetMargin && st.WaterAlerted:
			st.WaterAlerted = false
			changed = true
			log.Printf("水费已回升到 %.2f，告警重置", water.LeftMoney)
		}
	}

	// 日报
	if cfg.DailyHour >= 0 {
		now := time.Now()
		today := now.Format("2006-01-02")
		if now.Hour() >= cfg.DailyHour && st.LastDaily != today && elecErr == nil {
			var w *Water
			if waterErr == nil {
				w = water
			}
			if sent, err := deliver(cfg, hc, richDailyContent(cfg, ei, w)); err != nil {
				log.Printf("日报发送失败：%v", err)
			} else if sent {
				st.LastDaily = today
				changed = true
			}
		}
	}

	if cfg.DryRun {
		log.Printf("---- DRY RUN（本轮不推送、不改状态）----\n%s\n---------------------------------------------",
			richStatusContent(cfg, ei, water))
	}

	if changed {
		saveState(cfg, st)
	}
	return nil
}

func saveState(cfg *Config, st *State) {
	if cfg.DryRun {
		return // dry-run 要能随便跑，不能把告警/日报的已发送标记写进去
	}
	if err := st.Save(cfg.StatePath); err != nil {
		log.Printf("状态保存失败：%v", err)
	}
}

// deliver 统一出口：dry-run 只打印，返回 false 表示“没有真的发出去”，
// 调用方据此决定要不要改状态（否则 dry-run 会把告警标记成已发送）。
func deliver(cfg *Config, hc *http.Client, content string) (bool, error) {
	if cfg.DryRun {
		log.Printf("---- DRY RUN ----\n%s\n-----------------", content)
		return false, nil
	}
	if err := newQQClient(cfg, hc).Send(content); err != nil {
		return false, err
	}
	log.Printf("已推送：%s", firstLine(content))
	return true, nil
}

func alertContent(cfg *Config, kind string, value, threshold float64) string {
	var b strings.Builder
	b.WriteString("⚠️ 宿舍余额预警\n\n")
	fmt.Fprintf(&b, "房间：%s\n", cfg.RoomName)
	if kind == "电费" {
		fmt.Fprintf(&b, "电费：%.2f 元（阈值 %.2f 元）\n", value, threshold)
	} else {
		fmt.Fprintf(&b, "水费：%.2f 元（阈值 %.2f 元）\n", value, threshold)
	}
	fmt.Fprintf(&b, "时间：%s\n", time.Now().Format("2006-01-02 15:04:05"))
	b.WriteString("\n记得及时充值，断电/断水就麻烦了")
	return b.String()
}

func dailyContent(cfg *Config, elec float64, w *Water) string {
	var b strings.Builder
	b.WriteString("🏠 宿舍余额日报\n\n")
	fmt.Fprintf(&b, "房间：%s\n", cfg.RoomName)
	fmt.Fprintf(&b, "电费：%.2f 元\n", elec)
	if w != nil {
		fmt.Fprintf(&b, "水费：%.2f 元｜剩余 %s m³｜%s（%s 更新）\n",
			w.LeftMoney, w.Remaining, w.Status, w.UpdatedAt)
	} else {
		b.WriteString("水费：查询失败\n")
	}
	fmt.Fprintf(&b, "时间：%s\n", time.Now().Format("2006-01-02 15:04:05"))
	return b.String()
}

// statusContent 没有告警时也让人看到当前数值（dry-run / 手动检查用）
func statusContent(cfg *Config, elec float64, w *Water, elecErr, waterErr error) string {
	var b strings.Builder
	b.WriteString("📊 当前状态\n\n")
	fmt.Fprintf(&b, "房间：%s\n", cfg.RoomName)
	if elecErr == nil {
		fmt.Fprintf(&b, "电费：%.2f 元（阈值 %.2f）\n", elec, cfg.ElecThreshold)
	} else {
		b.WriteString("电费：查询失败\n")
	}
	if waterErr == nil && w != nil {
		fmt.Fprintf(&b, "水费：%.2f 元｜剩余 %s m³（阈值 %.2f）\n",
			w.LeftMoney, w.Remaining, cfg.WaterThreshold)
	} else {
		b.WriteString("水费：查询失败\n")
	}
	fmt.Fprintf(&b, "时间：%s\n", time.Now().Format("2006-01-02 15:04:05"))
	return b.String()
}

func failureContent(cfg *Config, count int, lastErr string) string {
	var b strings.Builder
	b.WriteString("❌ 余额监控失效\n\n")
	fmt.Fprintf(&b, "房间：%s\n", cfg.RoomName)
	fmt.Fprintf(&b, "连续失败：%d 次\n", count)
	fmt.Fprintf(&b, "最后错误：%s\n", lastErr)
	fmt.Fprintf(&b, "时间：%s\n", time.Now().Format("2006-01-02 15:04:05"))
	b.WriteString("\n处理：重新扫码登录校园平台，把新的 COOKIE 填进服务器 .env，然后重启：\n")
	b.WriteString("sudo systemctl restart dormwatch")
	return b.String()
}

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}

func jitter() time.Duration {
	return time.Duration(time.Now().UnixNano()%120) * time.Second
}
