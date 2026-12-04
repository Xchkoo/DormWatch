package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"time"
)

// chatCtx 是一条待回复的消息。
type chatCtx struct {
	Kind    string // user / group
	ChatID  string // user_openid / group_openid
	MsgID   string
	UserID  string // C2C 是 user_openid，群聊是 member_openid（群内唯一）
	Content string
}

// runBot 常驻监听 QQ 消息，按命令回复；同时负责调整运行参数。
func runBot(cfg *Config, hc *http.Client) {
	c := newQQClient(cfg, hc)
	settings := LoadSettings(cfg.SettingsPath, cfg)
	settings.Apply(cfg)

	var chart *chartRenderer
	if r, err := newChartRenderer(cfg.ChartFont); err != nil {
		log.Printf("余额图不可用（%v），只回文字", err)
	} else {
		chart = r
	}

	s, err := dialGateway(c)
	if err != nil {
		log.Fatalf("%v", err)
	}
	defer s.Close()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	go func() {
		<-sig
		log.Println("机器人下线")
		s.Close()
	}()

	log.Printf("机器人已上线｜管理员 %s", adminDesc(cfg))
	log.Println("命令：余额 / 状态 / 我是谁 / 帮助；管理员可改阈值、间隔、日报")

	for {
		ev, err := s.Next()
		if err != nil {
			log.Printf("连接结束：%v", err)
			return
		}
		switch ev.Op {
		case 7:
			log.Println("服务端要求重连，退出等待 systemd 拉起")
			return
		case 9:
			log.Println("会话失效，退出")
			return
		case 0:
			ctx, ok := parseEvent(ev.T, ev.D)
			if !ok {
				continue
			}
			log.Printf("收到消息：%s（%s）%q", ctx.UserID, ctx.Kind, oneLine(ctx.Content))
			text, img := handleChat(cfg, &settings, ctx, botDeps{chart: chart})

			seq := 1
			if len(img) > 0 {
				if fi, err := c.UploadImage(ctx.Kind, ctx.ChatID, img); err != nil {
					log.Printf("上传余额图失败：%v", err)
				} else if err := c.ReplyImage(ctx.Kind, ctx.ChatID, ctx.MsgID, fi, 1); err != nil {
					log.Printf("发送余额图失败：%v", err)
				} else {
					seq = 2
					log.Printf("已发送余额图（%d KB）", len(img)/1024)
				}
			}

			if text == "" {
				continue
			}
			if err := c.ReplySeq(ctx.Kind, ctx.ChatID, ctx.MsgID, seq, text); err != nil {
				log.Printf("回复失败：%v", err)
			} else {
				log.Printf("已回复 %d 字", len([]rune(text)))
			}
		}
	}
}

// parseEvent 把事件转成 chatCtx；不认识的类型返回 false。
func parseEvent(t string, d json.RawMessage) (chatCtx, bool) {
	switch t {
	case "C2C_MESSAGE_CREATE":
		var v struct {
			ID      string `json:"id"`
			Content string `json:"content"`
			Author  struct {
				UserOpenID string `json:"user_openid"`
			} `json:"author"`
		}
		if err := json.Unmarshal(d, &v); err != nil || v.ID == "" {
			return chatCtx{}, false
		}
		return chatCtx{
			Kind: "user", ChatID: v.Author.UserOpenID, MsgID: v.ID,
			UserID: v.Author.UserOpenID, Content: strings.TrimSpace(v.Content),
		}, true
	case "GROUP_AT_MESSAGE_CREATE":
		var v struct {
			ID          string `json:"id"`
			Content     string `json:"content"`
			GroupOpenID string `json:"group_openid"`
			Author      struct {
				MemberOpenID string `json:"member_openid"`
			} `json:"author"`
		}
		if err := json.Unmarshal(d, &v); err != nil || v.ID == "" {
			return chatCtx{}, false
		}
		return chatCtx{
			Kind: "group", ChatID: v.GroupOpenID, MsgID: v.ID,
			UserID: v.Author.MemberOpenID, Content: strings.TrimSpace(v.Content),
		}, true
	}
	return chatCtx{}, false
}

type command struct {
	name string
	args []string
}

func parseCommand(text string) command {
	t := strings.TrimSpace(text)
	t = strings.TrimPrefix(t, "/")
	t = strings.TrimSpace(t)
	if t == "" {
		return command{}
	}
	fields := strings.Fields(t)
	return command{name: strings.ToLower(fields[0]), args: fields[1:]}
}

var commandAlias = map[string]string{
	"余额": "balance", "balance": "balance", "b": "balance",
	"帮助": "help", "help": "help", "?": "help", "h": "help", "menu": "help", "菜单": "help", "commands": "help",
	"状态": "status", "status": "status",
	"我是谁": "whoami", "whoami": "whoami", "id": "whoami",
	"电费": "eth", "eth": "eth",
	"水费": "wth", "wth": "wth",
	"余量": "margin", "margin": "margin",
	"间隔": "interval", "interval": "interval",
	"日报": "daily", "daily": "daily",
}

// botDeps 是处理命令时需要的额外依赖（目前只有图表渲染器）。
type botDeps struct {
	chart *chartRenderer
}

// handleChat 处理一条消息，返回要回复的文本和可选图片。
func handleChat(cfg *Config, settings *Settings, ctx chatCtx, deps botDeps) (string, []byte) {
	cmd := parseCommand(ctx.Content)
	if cmd.name == "" {
		return "", nil
	}
	if name, ok := commandAlias[cmd.name]; ok {
		cmd.name = name
	} else if strings.Contains(ctx.Content, "余额") {
		cmd.name = "balance"
	} else {
		// 私聊里说别的话给个提示，群聊里不理
		if ctx.Kind == "user" {
			return "没看懂这条命令。发「帮助」看看能做什么。", nil
		}
		return "", nil
	}

	admin := isAdmin(cfg, ctx.UserID)

	switch cmd.name {
	case "balance":
		return balanceWithChart(cfg, deps)

	case "help":
		return helpText(admin), nil

	case "whoami":
		role := "普通用户"
		if admin {
			role = "管理员"
		}
		return fmt.Sprintf("你的 ID：\n%s\n\n类型：%s\n角色：%s\n\n（把这个 ID 填进 QQ_ADMIN_OPENID 就能获得管理权限）",
			ctx.UserID, ctx.Kind, role), nil

	case "status":
		return statusText(cfg, settings, admin), nil

	case "eth", "wth", "margin", "interval", "daily":
		if !admin {
			return fmt.Sprintf("只有管理员能改参数。\n你的 ID：%s\n把它填进服务器 .env 的 QQ_ADMIN_OPENID，重启 bot 即可。", ctx.UserID), nil
		}
		return applySetting(cfg, settings, cmd), nil

	default:
		return helpText(admin), nil
	}
}

func applySetting(cfg *Config, settings *Settings, cmd command) string {
	var field string
	var old string
	needArg := func() (string, bool) {
		if len(cmd.args) == 0 {
			return "", false
		}
		return strings.TrimSpace(cmd.args[0]), true
	}

	switch cmd.name {
	case "eth":
		arg, ok := needArg()
		if !ok {
			return "用法：/eth 8   把电费告警阈值设为 8 元"
		}
		v, err := strconv.ParseFloat(arg, 64)
		if err != nil || v <= 0 {
			return "电费阈值要是正数，比如 /eth 8"
		}
		old = fmt.Sprintf("%.2f 元", settings.ElecThreshold)
		settings.ElecThreshold = v
		field = "电费阈值"
	case "wth":
		arg, ok := needArg()
		if !ok {
			return "用法：/wth 3   把水费告警阈值设为 3 元"
		}
		v, err := strconv.ParseFloat(arg, 64)
		if err != nil || v <= 0 {
			return "水费阈值要是正数，比如 /wth 3"
		}
		old = fmt.Sprintf("%.2f 元", settings.WaterThreshold)
		settings.WaterThreshold = v
		field = "水费阈值"
	case "margin":
		arg, ok := needArg()
		if !ok {
			return "用法：/margin 2   余额回升到「阈值+2」才重置告警"
		}
		v, err := strconv.ParseFloat(arg, 64)
		if err != nil || v < 0 {
			return "回差要是不小于 0 的数字，比如 /margin 2"
		}
		old = fmt.Sprintf("%.2f 元", settings.ResetMargin)
		settings.ResetMargin = v
		field = "回差"
	case "interval":
		arg, ok := needArg()
		if !ok {
			return "用法：/interval 600   轮询间隔（秒，最小 300）"
		}
		v, err := strconv.Atoi(arg)
		if err != nil || v < 300 {
			return "间隔必须是 >= 300 的整数秒，比如 /interval 600"
		}
		old = fmt.Sprintf("%d 秒", settings.IntervalSecs)
		settings.IntervalSecs = v
		field = "轮询间隔"
	case "daily":
		arg, ok := needArg()
		if !ok {
			return "用法：/daily 9   每天 9 点发日报；/daily off 关闭"
		}
		if arg == "off" || arg == "关闭" || arg == "-1" {
			old = dailyDesc(settings.DailyHour)
			settings.DailyHour = -1
			field = "日报"
			break
		}
		v, err := strconv.Atoi(arg)
		if err != nil || v < 0 || v > 23 {
			return "日报时间要填 0-23 的整数小时，或者 off 关闭"
		}
		old = dailyDesc(settings.DailyHour)
		settings.DailyHour = v
		field = "日报"
	}

	if err := settings.Validate(); err != nil {
		return "改不了：" + err.Error()
	}
	if err := settings.Save(cfg.SettingsPath); err != nil {
		return "保存失败：" + err.Error()
	}
	settings.Apply(cfg)

	note := "已生效（监控进程已重启）"
	if err := restartMonitor(); err != nil {
		note = "已保存，下一轮轮询生效（重启监控失败：" + err.Error() + "）"
	}
	return fmt.Sprintf("✅ %s：%s → %s\n%s", field, old, describeSetting(cmd.name, settings), note)
}

func describeSetting(name string, s *Settings) string {
	switch name {
	case "eth":
		return fmt.Sprintf("%.2f 元", s.ElecThreshold)
	case "wth":
		return fmt.Sprintf("%.2f 元", s.WaterThreshold)
	case "margin":
		return fmt.Sprintf("%.2f 元", s.ResetMargin)
	case "interval":
		return fmt.Sprintf("%d 秒", s.IntervalSecs)
	case "daily":
		return dailyDesc(s.DailyHour)
	}
	return ""
}

func dailyDesc(h int) string {
	if h < 0 {
		return "关闭"
	}
	return fmt.Sprintf("每天 %d 点", h)
}

func restartMonitor() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "systemctl", "--user", "restart", "dormwatch.service").Run()
}

func isAdmin(cfg *Config, id string) bool {
	for _, a := range strings.Split(cfg.QQAdminOpenID, ",") {
		if strings.TrimSpace(a) != "" && strings.TrimSpace(a) == id {
			return true
		}
	}
	return false
}

func adminDesc(cfg *Config) string {
	if strings.TrimSpace(cfg.QQAdminOpenID) == "" {
		return "未配置（先发「我是谁」拿 ID，填进 QQ_ADMIN_OPENID）"
	}
	return fmt.Sprintf("%d 个", len(strings.Split(cfg.QQAdminOpenID, ",")))
}

func balanceWithChart(cfg *Config, deps botDeps) (string, []byte) {
	api := newAPIClient(cfg)
	elec, elecErr := api.electricity()
	water, waterErr := api.water()
	text := statusContent(cfg, elec, water, elecErr, waterErr)

	if deps.chart == nil {
		return text, nil
	}
	var wv float64
	remain := "-"
	if waterErr == nil && water != nil {
		wv = water.LeftMoney
		remain = water.Remaining
	}
	img, err := deps.chart.Render(cfg.RoomName, elec, elecErr, wv, remain, waterErr,
		cfg.ElecThreshold, cfg.WaterThreshold, time.Now())
	if err != nil {
		log.Printf("生成余额图失败：%v", err)
		return text, nil
	}
	return text, img
}

func statusText(cfg *Config, s *Settings, admin bool) string {
	st := LoadState(cfg.StatePath)
	role := "普通用户"
	if admin {
		role = "管理员"
	}
	return fmt.Sprintf(`⚙️ 当前设置
电费阈值：%.2f 元
水费阈值：%.2f 元
回差：%.2f 元
轮询间隔：%d 秒
日报：%s
管理员：%s
你的角色：%s

最近一次记录：电费 %.2f 元，水费 %.2f 元`,
		s.ElecThreshold, s.WaterThreshold, s.ResetMargin, s.IntervalSecs,
		dailyDesc(s.DailyHour), adminDesc(cfg), role, st.LastElec, st.LastWater)
}

func helpText(admin bool) string {
	h := `📖 可用命令（带不带 / 都行）

余额 / /balance —— 立即查一次电费/水费
状态 / /status —— 看当前设置
我是谁 / /whoami —— 看你的 ID（配置管理员用）
帮助 / /help —— 这条

管理员命令：
/eth 8 —— 电费阈值 8 元
/wth 3 —— 水费阈值 3 元
/margin 2 —— 回差
/interval 600 —— 轮询间隔（>=300 秒）
/daily 9 —— 每天 9 点日报；/daily off 关闭`
	if !admin {
		h += "\n\n（你现在是普通用户，只能查询）"
	}
	return h
}
