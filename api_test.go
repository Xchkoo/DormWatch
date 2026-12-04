package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// testClient 用内存 transport 拦住所有请求，不开本地端口。
// （用 httptest.Server 在 Windows 上偶发被防火墙拦掉，测试会随机超时。）
func testClient(t *testing.T, h http.HandlerFunc) *apiClient {
	t.Helper()
	api := newAPIClient(&Config{
		Cookie:     "JSESSIONID=test",
		Token:      "jwt-test",
		LocationID: 42,
		AliUserID:  "ali-user",
		WaterAddr:  "北1舍2楼201室",
	})
	api.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		h(rec, r)
		return rec.Result(), nil
	})}
	return api
}

func TestElectricityOK(t *testing.T) {
	api := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1.0/locations/42/accountValue" {
			t.Errorf("路径不对：%s", r.URL.Path)
		}
		if got := r.Header.Get("Cookie"); got != "JSESSIONID=test" {
			t.Errorf("Cookie = %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer jwt-test" {
			t.Errorf("Authorization = %q", got)
		}
		fmt.Fprint(w, `{"result":"success","payload":15.16}`)
	})

	v, err := api.electricity()
	if err != nil {
		t.Fatal(err)
	}
	if v != 15.16 {
		t.Fatalf("余额 = %v", v)
	}
}

func TestElectricityAPIError(t *testing.T) {
	api := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"result":"fail","errorMessage":"登录态过期"}`)
	})

	_, err := api.electricity()
	if err == nil || !strings.Contains(err.Error(), "登录态过期") {
		t.Fatalf("应带出接口错误信息，得到 %v", err)
	}
}

func TestElectricityMissingPayload(t *testing.T) {
	api := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"result":"success","payload":null}`)
	})

	if _, err := api.electricity(); err == nil || !strings.Contains(err.Error(), "payload") {
		t.Fatalf("payload 为空应报错，得到 %v", err)
	}
}

func TestElectricityHTTPError(t *testing.T) {
	api := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		fmt.Fprint(w, "bad gateway")
	})

	if _, err := api.electricity(); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("非 200 应报错，得到 %v", err)
	}
}

func waterHandler(t *testing.T, moneyStatus int, moneyBody string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		switch r.URL.Path {
		case "/prod-api/publicApi/login":
			if got := r.PostForm.Get("aliUserId"); got != "ali-user" {
				t.Errorf("aliUserId = %q", got)
			}
			fmt.Fprint(w, `{"code":200,"data":{"token":"tok-123"}}`)
		case "/prod-api/shbusiness/getDeviceMoney":
			if got := r.PostForm.Get("deptAddress"); got != "北1舍2楼201室" {
				t.Errorf("deptAddress = %q", got)
			}
			if got := r.PostForm.Get("token"); got != "tok-123" {
				t.Errorf("token = %q", got)
			}
			w.WriteHeader(moneyStatus)
			fmt.Fprint(w, moneyBody)
		default:
			t.Errorf("未预期的路径：%s", r.URL.Path)
			http.NotFound(w, r)
		}
	}
}

func TestWaterOK(t *testing.T) {
	body := `{"code":200,"data":{"deviceInfo":{` +
		`"leftMoney":"6.00","remaining":"0.15",` +
		`"onlineStatus":"在线","updateDateTime":"2026-12-04 00:00:00"}}}`
	api := testClient(t, waterHandler(t, http.StatusOK, body))

	w, err := api.water()
	if err != nil {
		t.Fatal(err)
	}
	if w.LeftMoney != 6 || w.Remaining != "0.15" || w.Status != "在线" {
		t.Fatalf("解析结果不对：%+v", w)
	}
	if w.UpdatedAt != "2026-12-04 00:00:00" {
		t.Fatalf("UpdatedAt = %q", w.UpdatedAt)
	}
}

func TestWaterLoginFail(t *testing.T) {
	api := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":401,"msg":"userId 无效"}`)
	})

	_, err := api.water()
	if err == nil || !strings.Contains(err.Error(), "userId 无效") {
		t.Fatalf("应报登录失败，得到 %v", err)
	}
}

func TestWaterEmptyToken(t *testing.T) {
	api := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":200,"data":{"token":""}}`)
	})

	if _, err := api.water(); err == nil || !strings.Contains(err.Error(), "水费登录失败") {
		t.Fatalf("token 为空应报错，得到 %v", err)
	}
}

func TestWaterMoneyFail(t *testing.T) {
	api := testClient(t, waterHandler(t, http.StatusOK, `{"code":500,"msg":"房间不存在"}`))

	if _, err := api.water(); err == nil || !strings.Contains(err.Error(), "房间不存在") {
		t.Fatalf("应报查询失败，得到 %v", err)
	}
}

func TestWaterBadMoney(t *testing.T) {
	body := `{"code":200,"data":{"deviceInfo":{"leftMoney":"abc"}}}`
	api := testClient(t, waterHandler(t, http.StatusOK, body))

	if _, err := api.water(); err == nil || !strings.Contains(err.Error(), "leftMoney") {
		t.Fatalf("leftMoney 非数字应报错，得到 %v", err)
	}
}

func TestWaterRequiresAddr(t *testing.T) {
	api := newAPIClient(&Config{AliUserID: "x"})
	if _, err := api.waterWithToken("tok"); err == nil || !strings.Contains(err.Error(), "WATER_ADDR") {
		t.Fatalf("未配置 WATER_ADDR 应报错，得到 %v", err)
	}
}
