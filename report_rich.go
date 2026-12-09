package main

import (
	"fmt"
	"strings"
	"time"
)

// QQ 消息是纯文本，不用 markdown 语法

func shortDate(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

// elecLines 电费信息块，日报/状态/告警共用
func elecLines(ei elecInfo) string {
	var b strings.Builder

	if ei.HasBalance {
		fmt.Fprintf(&b, "平台余额：%.2f 元\n", ei.Balance)
	} else {
		b.WriteString("平台余额：查询失败\n")
	}

	if ei.HasReading {
		fmt.Fprintf(&b, "电表读数：%.2f 度", ei.Reading)
		if ei.HasUsed {
			fmt.Fprintf(&b, "（较上次结算 +%.2f 度）", ei.Used)
		}
		b.WriteString("\n")
	}

	if ei.Price > 0 {
		fmt.Fprintf(&b, "电价：%.2f 元/度\n", ei.Price)
	}

	if ei.HasSettle {
		ago := int(time.Since(ei.LastSettle).Hours() / 24)
		fmt.Fprintf(&b, "上次结算：%s（%d 天前，%s %+.2f 元）\n",
			ei.LastSettle.Format("2006-01-02 15:04"), ago, ei.SettleNote, ei.SettleAmt)
	}

	if ei.HasEstimate {
		flag := ""
		if ei.Estimated < 0 {
			flag = " ⚠️ 可能已欠费"
		}
		fmt.Fprintf(&b, "估算实际余额：%.2f 元%s\n", ei.Estimated, flag)
		fmt.Fprintf(&b, "结算已停滞 %d 天（估算自 %s 观测起累计）\n", ei.StallDays, shortDate(ei.AnchorDate))
	}
	return b.String()
}

func waterLines(w *Water) string {
	if w == nil {
		return "水费：查询失败\n"
	}
	return fmt.Sprintf("水费：%.2f 元｜剩余 %s m³｜%s（%s 更新）\n",
		w.LeftMoney, w.Remaining, w.Status, w.UpdatedAt)
}

// richDailyContent 日报：余额 + 读数 + 电价 + 结算 + 估算 + 水费
func richDailyContent(cfg *Config, ei elecInfo, w *Water) string {
	var b strings.Builder
	b.WriteString("🏠 宿舍日报\n\n")
	fmt.Fprintf(&b, "房间：%s\n", cfg.RoomName)
	b.WriteString(elecLines(ei))
	b.WriteString(waterLines(w))
	fmt.Fprintf(&b, "时间：%s\n", time.Now().Format("2006-01-02 15:04:05"))
	return b.String()
}

func richStatusContent(cfg *Config, ei elecInfo, w *Water) string {
	var b strings.Builder
	b.WriteString("📊 当前状态\n\n")
	fmt.Fprintf(&b, "房间：%s\n", cfg.RoomName)
	b.WriteString(elecLines(ei))
	b.WriteString(waterLines(w))
	fmt.Fprintf(&b, "时间：%s\n", time.Now().Format("2006-01-02 15:04:05"))
	return b.String()
}

// richAlertContent 低余额告警；电费若处于估算状态，优先报估算值
func richAlertContent(cfg *Config, kind string, value, threshold float64, ei elecInfo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "⚠️ %s余额不足\n\n", kind)
	fmt.Fprintf(&b, "房间：%s\n", cfg.RoomName)

	if kind == "电费" {
		if ei.HasEstimate {
			fmt.Fprintf(&b, "平台余额：%.2f 元（已 %d 天未结算）\n", ei.Balance, ei.StallDays)
			fmt.Fprintf(&b, "估算实际余额：%.2f 元（阈值 %.2f 元）\n", value, threshold)
		} else {
			fmt.Fprintf(&b, "电费：%.2f 元（阈值 %.2f 元）\n", value, threshold)
		}
		if ei.HasReading {
			fmt.Fprintf(&b, "电表读数：%.2f 度\n", ei.Reading)
		}
		if ei.HasSettle {
			fmt.Fprintf(&b, "上次结算：%s\n", ei.LastSettle.Format("2006-01-02 15:04"))
		}
	} else {
		fmt.Fprintf(&b, "水费：%.2f 元（阈值 %.2f 元）\n", value, threshold)
	}

	fmt.Fprintf(&b, "时间：%s\n", time.Now().Format("2006-01-02 15:04:05"))
	b.WriteString("\n记得及时充值，断电/断水就麻烦了")
	return b.String()
}

// stallContent 结算停滞专用告警
func stallContent(cfg *Config, ei elecInfo) string {
	var b strings.Builder
	b.WriteString("⚠️ 电费结算停滞\n\n")
	fmt.Fprintf(&b, "房间：%s\n", cfg.RoomName)
	fmt.Fprintf(&b, "平台余额：%.2f 元，已 %d 天未更新\n", ei.Balance, ei.StallDays)
	if ei.HasUsed {
		fmt.Fprintf(&b, "期间用电：%.2f 度 × %.2f 元/度\n", ei.Used, ei.Price)
	}
	fmt.Fprintf(&b, "估算实际余额：%.2f 元\n", ei.Estimated)
	if ei.HasSettle {
		fmt.Fprintf(&b, "上次结算：%s\n", ei.LastSettle.Format("2006-01-02 15:04"))
	}
	fmt.Fprintf(&b, "时间：%s\n", time.Now().Format("2006-01-02 15:04:05"))
	b.WriteString("\n结算恢复后会一次性补扣，建议先充值兜底")
	return b.String()
}
