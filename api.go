package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// 换学校改这两个域名即可；路径和字段名都跟具体学校无关。
var (
	elecBaseURL  = "https://iiot2.gench.edu.cn"
	waterBaseURL = "https://znsk.gench.edu.cn"
)

type apiClient struct {
	http *http.Client
	cfg  *Config
}

func newAPIClient(cfg *Config) *apiClient {
	return &apiClient{
		cfg: cfg,
		http: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

func (c *apiClient) setHeaders(req *http.Request) {
	req.Header.Set("User-Agent", "Mozilla/5.0 DormWatch/1.0")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	if c.cfg.Cookie != "" {
		req.Header.Set("Cookie", c.cfg.Cookie)
	}
	if c.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	}
}

func (c *apiClient) getJSON(url string, out any) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	c.setHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("HTTP %d：%s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *apiClient) postForm(url string, form url.Values, out any) error {
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	c.setHeaders(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("HTTP %d：%s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// 电费：/locations/{id}/accountValue 直接返回余额数字
func (c *apiClient) electricity() (float64, error) {
	var r struct {
		Result       string   `json:"result"`
		Payload      *float64 `json:"payload"`
		ErrorMessage string   `json:"errorMessage"`
	}
	u := fmt.Sprintf("%s/api/v1.0/locations/%d/accountValue", elecBaseURL, c.cfg.LocationID)
	if err := c.getJSON(u, &r); err != nil {
		return 0, err
	}
	if r.Result != "success" {
		msg := r.ErrorMessage
		if msg == "" {
			msg = "未知错误"
		}
		return 0, fmt.Errorf("电费接口返回失败：%s（多半是登录态过期）", msg)
	}
	if r.Payload == nil {
		return 0, fmt.Errorf("电费接口缺少 payload")
	}
	return *r.Payload, nil
}

type Water struct {
	LeftMoney float64
	Remaining string // 剩余水量 m³
	Status    string // 在线 / 离线
	UpdatedAt string
}

// 水费：走支付宝 H5 那套 token 接口，没有按次签名的坑
//
//	POST /prod-api/publicApi/login            aliUserId=xxx         -> token
//	POST /prod-api/shbusiness/getDeviceMoney  deptAddress,token=... -> leftMoney
//
// waterLogin 只做登录，拿 token。probe 用它来单独验证“凭证还能不能用”
func (c *apiClient) waterLogin() (string, error) {
	if c.cfg.AliUserID == "" {
		return "", fmt.Errorf("没有配置 ALI_USER_ID")
	}
	loginForm := url.Values{"aliUserId": {c.cfg.AliUserID}}
	var login struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := c.postForm(waterBaseURL+"/prod-api/publicApi/login", loginForm, &login); err != nil {
		return "", err
	}
	if login.Code != 200 || login.Data.Token == "" {
		return "", fmt.Errorf("水费登录失败：%s", login.Msg)
	}
	return login.Data.Token, nil
}

func (c *apiClient) water() (*Water, error) {
	token, err := c.waterLogin()
	if err != nil {
		return nil, err
	}
	return c.waterWithToken(token)
}

// waterWithToken 用已拿到的 token 查余额，供 probe 复用，避免一次体检登录两遍。
// ---------------- 电表读数 / 结算信息（估算用） ----------------

// postJSON 发原始 JSON 体（variables/values 要的是数组，不是对象）
func (c *apiClient) postJSON(url, body string, out any) error {
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		return err
	}
	c.setHeaders(req)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("HTTP %d：%s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// 电表累计读数（度）。varID 来自 METER_VAR_ID
func (c *apiClient) meterReading(varID int64) (float64, error) {
	if varID == 0 {
		return 0, fmt.Errorf("未配置 METER_VAR_ID")
	}
	var r struct {
		Result  string      `json:"result"`
		Payload [][]*string `json:"payload"`
	}
	body := fmt.Sprintf(`[{"variableIds":[%d]}]`, varID)
	if err := c.postJSON(elecBaseURL+"/api/v1.0/variables/values", body, &r); err != nil {
		return 0, err
	}
	if r.Result != "success" || len(r.Payload) == 0 || len(r.Payload[0]) == 0 || r.Payload[0][0] == nil {
		return 0, fmt.Errorf("电表读数返回为空")
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(*r.Payload[0][0]), 64)
	if err != nil {
		return 0, fmt.Errorf("电表读数解析失败：%q", *r.Payload[0][0])
	}
	return v, nil
}

// 最近一条账户流水（结算 / 充值）
func (c *apiClient) lastAccountLog(accountID int64) (time.Time, string, float64, error) {
	var r struct {
		Embedded struct {
			Logs []struct {
				UpdateTime string  `json:"updateTime"`
				Type       string  `json:"type"`
				Amount     float64 `json:"amount"`
				Comment    string  `json:"comment"`
			} `json:"accountLogs"`
		} `json:"_embedded"`
	}
	u := fmt.Sprintf("%s/api/v1.0/accountLogs?accountId=%d&size=1&sort=id,desc", elecBaseURL, accountID)
	if err := c.getJSON(u, &r); err != nil {
		return time.Time{}, "", 0, err
	}
	if len(r.Embedded.Logs) == 0 {
		return time.Time{}, "", 0, fmt.Errorf("没有流水记录")
	}
	l := r.Embedded.Logs[0]
	t, err := time.ParseInLocation("2006-01-02 15:04:05", l.UpdateTime, time.Local)
	if err != nil {
		return time.Time{}, l.Comment, l.Amount, nil
	}
	return t, l.Comment, l.Amount, nil
}

// 由房间反查电费账户 id
func (c *apiClient) findAccountID(locationID int) (int64, error) {
	loc := url.QueryEscape(fmt.Sprintf("%s/api/v1.0/locations/%d", elecBaseURL, locationID))
	u := elecBaseURL + "/api/v1.0/accounts/search/findAccountByLocationsContaining?location=" + loc
	var r struct {
		ID int64 `json:"id"`
	}
	if err := c.getJSON(u, &r); err != nil {
		return 0, err
	}
	if r.ID == 0 {
		return 0, fmt.Errorf("未找到账户")
	}
	return r.ID, nil
}

// 用最近几天的日消费反推单价（元/度）
func (c *apiClient) pricePerKWh(locationID int) (float64, error) {
	var r struct {
		Embedded struct {
			Days []struct {
				Consume float64 `json:"consume"`
				Amount  float64 `json:"amount"`
			} `json:"consumptionDays"`
		} `json:"_embedded"`
	}
	u := fmt.Sprintf("%s/api/v1.0/consumptionDays?locationId=%d&size=5&sort=time,desc", elecBaseURL, locationID)
	if err := c.getJSON(u, &r); err != nil {
		return 0, err
	}
	var sumC, sumA float64
	for _, d := range r.Embedded.Days {
		sumC += d.Consume
		sumA += d.Amount
	}
	if sumC <= 0 {
		return 0, fmt.Errorf("消费数据不足")
	}
	return sumA / sumC, nil
}

// waterWithToken 用已拿到的 token 查余额，供 probe 复用，避免一次体检登录两遍。
func (c *apiClient) waterWithToken(token string) (*Water, error) {
	if c.cfg.WaterAddr == "" {
		return nil, fmt.Errorf("没有配置 WATER_ADDR（水表所在房间）")
	}

	moneyForm := url.Values{
		"deptAddress": {c.cfg.WaterAddr},
		"token":       {token},
	}
	var dev struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			DeviceInfo struct {
				LeftMoney      string `json:"leftMoney"`
				UpdateDateTime string `json:"updateDateTime"`
				OnlineStatus   string `json:"onlineStatus"`
				Remaining      string `json:"remaining"`
			} `json:"deviceInfo"`
		} `json:"data"`
	}
	if err := c.postForm(waterBaseURL+"/prod-api/shbusiness/getDeviceMoney", moneyForm, &dev); err != nil {
		return nil, err
	}
	if dev.Code != 200 {
		return nil, fmt.Errorf("水费查询失败：%s", dev.Msg)
	}

	info := dev.Data.DeviceInfo
	left, err := strconv.ParseFloat(strings.TrimSpace(info.LeftMoney), 64)
	if err != nil {
		return nil, fmt.Errorf("leftMoney 解析失败：%q", info.LeftMoney)
	}
	return &Water{
		LeftMoney: left,
		Remaining: info.Remaining,
		Status:    info.OnlineStatus,
		UpdatedAt: info.UpdateDateTime,
	}, nil
}
