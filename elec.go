package main

import (
	"fmt"
	"log"
	"time"
)

const stateTimeLayout = "2006-01-02 15:04:05"

// elecInfo 一轮电费查询的全部信息：平台余额 + 电表读数 + 推算
type elecInfo struct {
	Balance    float64
	HasBalance bool

	Reading    float64
	HasReading bool

	Price       float64
	Estimated   float64
	HasEstimate bool

	Stalled    bool
	StallDays  int
	Used       float64 // 自锚点以来的用电量
	HasUsed    bool
	AnchorDate string

	LastSettle time.Time
	HasSettle  bool
	SettleAmt  float64
	SettleNote string
}

// collectElectricity 查余额 + 读数，维护结算锚点，判断结算是否停滞。
// 第二个返回值表示 state 是否被改动（锚点/账户 id）。
func collectElectricity(cfg *Config, api *apiClient, st *State) (elecInfo, bool, error) {
	var ei elecInfo
	var changed bool
	ei.Price = cfg.PricePerKWh

	balance, err := api.electricity()
	if err != nil {
		return ei, false, err
	}
	ei.Balance, ei.HasBalance = balance, true

	if reading, rerr := api.meterReading(cfg.MeterVarID); rerr == nil {
		ei.Reading, ei.HasReading = reading, true
	} else if cfg.MeterVarID != 0 {
		log.Printf("电表读数失败：%v", rerr)
	}

	// 账户 id：配置 > 缓存 > 自动发现
	acctID := cfg.AccountID
	if acctID == 0 {
		acctID = st.AccountID
	}
	if acctID == 0 {
		if id, ferr := api.findAccountID(cfg.LocationID); ferr == nil {
			acctID = id
			st.AccountID = id
			changed = true
		}
	}
	if acctID != 0 {
		if t, note, amt, lerr := api.lastAccountLog(acctID); lerr == nil {
			ei.LastSettle, ei.HasSettle = t, !t.IsZero()
			ei.SettleNote, ei.SettleAmt = note, amt
		}
	}

	now := time.Now()

	// 维护锚点：余额一变（结算或充值）就重设
	if ei.HasReading {
		switch {
		case !st.AnchorSet:
			setAnchor(st, ei, now)
			changed = true
			log.Printf("建立结算锚点：余额 %.2f，读数 %.2f", ei.Balance, ei.Reading)
		case ei.Balance != st.AnchorBalance:
			log.Printf("余额变动 %.2f → %.2f，重设锚点（读数 %.2f）", st.AnchorBalance, ei.Balance, ei.Reading)
			setAnchor(st, ei, now)
			st.StallAlertDay = ""
			changed = true
		}
	}

	// 停滞判定：余额没变 + 读数在涨 + 超过 N 天
	if st.AnchorSet && ei.HasReading && ei.Balance == st.AnchorBalance {
		anchorT, perr := time.ParseInLocation(stateTimeLayout, st.AnchorTime, time.Local)
		if perr == nil {
			days := now.Sub(anchorT).Hours() / 24
			used := ei.Reading - st.AnchorReading
			if used > 0.5 {
				ei.Used, ei.HasUsed = used, true
			}
			if days >= float64(cfg.StallDays) && used > 0.5 {
				ei.Stalled = true
				ei.StallDays = int(days)
				ei.AnchorDate = st.AnchorTime
				if ei.HasSettle {
					if d := int(now.Sub(ei.LastSettle).Hours() / 24); d > ei.StallDays {
						ei.StallDays = d
					}
				}
				if p, perr := api.pricePerKWh(cfg.LocationID); perr == nil && p > 0.1 && p < 10 {
					ei.Price = p
				}
				ei.Estimated = st.AnchorBalance - used*ei.Price
				ei.HasEstimate = true
			}
		}
	}
	return ei, changed, nil
}

func setAnchor(st *State, ei elecInfo, now time.Time) {
	st.AnchorSet = true
	st.AnchorBalance = ei.Balance
	st.AnchorReading = ei.Reading
	st.AnchorTime = now.Format(stateTimeLayout)
}

func money(v float64) string { return fmt.Sprintf("%.2f", v) }
