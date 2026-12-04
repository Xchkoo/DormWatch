# 逆向记录：一个校园水电查询系统的接口分析

> 这份文档记录 DormWatch 背后的接口是怎么一步步摸出来的，重点在**方法**而不是具体凭据。
> 文中所有域名、房间号、学号、token、sign 均已脱敏，仓库里也不包含任何可用凭证。

## 0. 边界

- 目标是自己宿舍的电费/水费余额，数据属于本人；
- 全程只读（查询接口），没有任何写操作、没有绕过登录、没有碰别人的数据；
- 用到的身份是本人微信 / 支付宝账号；
- 频率控制在 25 分钟一次，远低于任何限流阈值。

## 1. 先确认后端在哪

手机端抓包行不通：Android 17 未 root，微信 `targetSdk=34`，不信任用户证书，TLS 解不开。

换成 PC 微信跑同一个小程序，Windows 证书库被信任，mitmproxy 就能解明文。第一轮抓到的握手失败日志里直接留有主机名：

```
TLSFAIL <platform>:443
TLSFAIL <water-platform>:443
```

**技巧**：即使解不开内容，TLS 失败日志里的 SNI 也是情报。域名到手，后面就好办了。

## 2. 找到 Web 端，抽出接口前缀

访问根路径 404，但 `/app` 返回 200，是一个 umi 打包的 SPA（校园物联网管理平台）。

下载主 bundle，正则捞所有字符串字面量里的路径：

```bash
curl -s https://<platform>/app/umi.<hash>.js -o umi.js
grep -oE '"/[a-zA-Z0-9_\-/]{2,40}"' umi.js | sort -u
```

拿到 `/api/v1.0/locations`、`/api/v1.0/accounts`、`/api/v1.0/devices` 这些前缀。

**技巧**：前端 bundle 里的路由和 API 前缀是硬编码的，哪怕代码压缩过，字符串还在。

## 3. 识别框架：它是 Spring Data REST，会自报家门

请求 `/api/v1.0/profile`，返回 ALPS 元数据，等于把数据模型全公开：

```json
{"alps": {"descriptor": [
  {"id": "account-representation", "href": "..."},
  {"id": "location-representation", "href": "..."}
]}}
```

再请求 `/api/v1.0/accounts/search`：

```json
{"_links": {
  "findAccountByUserId": {"href": ".../search/findAccountByUserId{?userId}"},
  "findAccountByLocationsContaining": {"href": "...{?location}"},
  "findLocationAccountMeter": {"href": "...{?organizationId,page,size,sort}"}
}}
```

**这里不用猜接口名**——查询方法、参数名、分页参数全是框架自己报出来的。

同样的套路适用于任何 Spring Data REST：找 `_links`、`_embedded`、`/profile/{resource}`、`/search`。

## 4. 登录与身份确认

Web 端支持三种登录：微信扫码、校园网 CAS、账号密码。扫码后拿到一个 `JSESSIONID`。

```bash
curl -s -H "Cookie: JSESSIONID=..." https://<platform>/api/rbac/user/current
```

返回里除了用户信息，还有业务属性：

```json
{"id":<uid>,"name":"<姓名>","uid":"<学号>",
 "properties":{"buildingName":"<楼栋>","dormName":"<房间>","bedNum":"<床位>"}}
```

**用途**：`buildingName` + `dormName` 就是后面定位房间的输入，不需要手工问用户住哪。

## 5. 树形定位 + 数值对账

平台的组织结构是一棵树，每层独立 ID：

```bash
# 楼栋
GET /api/v1.0/locations/search/getRootLocations?organizationId=1
# → [{id: <楼栋id>, displayName: "<楼栋>"}, ...]

# 楼层
GET /api/v1.0/locations/search/getLocationsByParent?parentId=<楼栋id>
# → [{id: <楼层id>, displayName: "<楼栋>15楼"}, ...]

# 房间
GET /api/v1.0/locations/search/getLocationsByParent?parentId=<楼层id>
# → [{id: <房间id>, displayName: "XXXX室"}, ...]
```

然后用房间 ID 反查账户：

```bash
GET /api/v1.0/accounts/search/findAccountByLocationsContaining?location=.../locations/<房间id>
→ {"displayName":"<楼栋><房间>电费账户","amount":15.16}
```

**关键一步是对账**：这个 `15.16` 必须和小程序界面上显示的数字完全一致，才能确认整条链路没走偏。只对名字不对数值，很容易拿到"同名但不同系统"的脏数据。

## 6. 水费为什么在另一个系统

房间下的设备只有门锁、电表、灯、空调、断路器，**没有水表**；账户也只有电费账户一个；全站 tag 里也没有水表类型。

真正的请求是在抓包流量里发现的——它跨域打到了另一台主机：

```
GET https://<water-platform>/APIXCX/app/xcx/meterinfo/getMeterStatusJQ
    ?userName=<共用的设备账号>&time=<unix秒>&num=<固定数>&sign=<64位hex>
    &buildingName=<房间中文名>
```

响应里的 `leftMoney` 就是水表余额，`meterData` 是用量，`updateDateTime` 是抄表时间（每天 0 点更新一次）。

**教训**：页面上的数字不一定来自同一个后端。别只盯一个域名，抓包时把跨域请求单独列出来看。

## 7. 两个客户端的鉴权差异（这是整个项目最关键的一节）

| | 微信小程序 | 支付宝 H5 |
|---|---|---|
| 签名 | 每条请求带 `sign`（SHA-256 + `time`） | 入口链接带一次 `sign`（32 位 hex） |
| 进去之后 | 继续按次签名 | 换一个 **token**，后续只认 token |
| 时间窗 | 约 30 分钟，过期报「时间参数错误」 | token 无 `exp` 字段 |
| 可自动化 | 否（除非逆向出签名算法） | 是 |

微信那条路的具体表现：

```
21:54 抓到的 URL
21:57 重放 → 200，余额正确
22:27 重放 → {"msg":"时间参数错误，请重新输入"}
```

支付宝那条路则是标准的 token 体系：

```bash
# 1) 只要 userId 就能换 token，不需要签名、时间、referer
POST /prod-api/publicApi/login
aliUserId=<支付宝 userId>
→ {"code":200,"data":{"token":"<JWT>"}}

# 2) 拿 token 查余额
POST /prod-api/shbusiness/getDeviceMoney
deptAddress=<中文房间名>&token=<JWT>
→ {"code":200,"data":{"deviceInfo":{"leftMoney":"6.00","remaining":"0.15",...}}}
```

而且 JWT 的 payload 只有 `{"login_user_key":"<固定的key>"}`，没有 `exp`；连续登录返回的 token 完全相同——说明它是按用户生成的静态凭证，不是每次新签发的会话。

**结论**：同一个业务，两个客户端的安全模型完全不同。以后碰到"小程序抓不了"，先看看有没有支付宝/网页版入口。

## 8. 方法论提炼

1. **先拿域名**：TLS 失败日志、DNS 查询、页面里的外链，都能给主机名。
2. **前端 bundle 是宝藏**：路由、接口前缀、错误文案都在字符串里。
3. **认框架**：Spring Data REST 查 `_links`/`/profile`/`/search`；GraphQL 查 `__schema`；Swagger 查 `/v3/api-docs`。框架越"标准"，越不用猜。
4. **树形结构逐层查**，别想着一把梭；每层拿 id 再查下一层。
5. **数值对账**：用界面上已知的数字验证接口结果，名字对不代表数据对。
6. **横向找替代入口**：小程序不行就看 H5、看 App、看支付宝端，鉴权强度往往不一样。
7. **区分"凭证过期"和"请求非法"**：前者换个凭证就好，后者要重算签名。

## 9. 踩过的坑

| 坑 | 表现 | 处理 |
|---|---|---|
| 安卓证书信任 | mitmproxy 只看到 TLSFAIL | 换 PC 微信，用 Windows 证书库 |
| 抓包 URL 被当成长期凭证 | 半小时后报时间错误 | 只用它做一次性分析，不进监控 |
| 短时间重复请求 | 连接被重置（http=000） | 加间隔、失败退避，别并发 |
| 小程序包加密 | `V1MMWX` 头，常见解密方案打不开 | 放弃静态分析，改黑盒抓包 |
| 系统代理残留 | 关了 mitmproxy 但注册表还指向 8080 | 用完恢复原值并通知系统刷新 |

## 10. 免责

- 这套接口不是公开 API，随时可能变；本仓库只是个人自用工具，不保证长期可用。
- 请只查询自己有权访问的数据，不要扩散域名、凭证或本文档里的可复现路径。
- 如果校方提供了正式的开放接口或通知类服务，优先用官方的。
