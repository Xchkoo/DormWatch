# DormWatch 使用指南

面向使用者的完整说明：每个参数干什么、哪些必须填、怎么拿到、出问题怎么查。

> 接口原理和逆向过程见 [REVERSE_ENGINEERING.md](REVERSE_ENGINEERING.md)。

---

## 0. 它做什么

每 25 分钟查一次宿舍电费和水费，低于阈值就往 Telegram 发一条提醒；可选每天发一条日报。凭证失效时也会告警，不会静默死掉。

---

## 1. 五分钟跑起来

```bash
cp .env.example .env
```

填六个必填项（后面有详细获取方法）：

| 变量 | 一句话 |
|---|---|
| `TELEGRAM_BOT_TOKEN` | @BotFather 创建机器人后返回的 token |
| `TELEGRAM_CHAT_ID` | 接收消息的会话 ID（私聊正数、群组负数） |
| `COOKIE` | 校园物联网平台的 `JSESSIONID` |
| `LOCATION_ID` | 房间节点 ID（不是房间号） |
| `ALI_USER_ID` | 支付宝水费小程序的 userId |
| `WATER_ADDR` | 水表所在房间的中文名 |

然后验证：

```bash
./dormwatch tg-id                  # 打印 chat id（先把机器人拉进群/@一次或发 /start）
./dormwatch --ping                 # Telegram 收到一条测试消息
./dormwatch --once --dry-run       # 打印当前余额，不发消息
```

都正常再部署（见第 6 节）。

---

## 2. 参数总表

### 必填

| 变量 | 示例 | 说明 |
|---|---|---|
| `TELEGRAM_BOT_TOKEN` | `123456:AAH...` | @BotFather 给的 token。`--dry-run`、`probe` 下可不填 |
| `TELEGRAM_CHAT_ID` | `123456789` / `-100...` | 接收消息的会话 ID，`./dormwatch tg-id` 可查 |
| `COOKIE` | `JSESSIONID=xxx` | 电费登录态，**滑动过期**，推荐 |
| `IIOT_TOKEN` | `eyJhbGci...` | 电费 JWT，24 小时过期。与 `COOKIE` **二选一**，两个都填时都带上 |
| `LOCATION_ID` | `1557` | 房间节点 ID，不是房间号 |
| `ALI_USER_ID` | `2088...` | 支付宝 userId，水费登录只认它 |
| `WATER_ADDR` | `北X舍Y楼Z室` | 水表所在房间，接口里的 `deptAddress` |

### 可选（有默认值）

| 变量 | 默认 | 说明 |
|---|---|---|
| `ROOM_NAME` | `我的宿舍` | 消息里显示的房间名，随便写 |
| `ELEC_THRESHOLD` | `10` | 电费告警阈值（元） |
| `WATER_THRESHOLD` | `5` | 水费告警阈值（元） |
| `RESET_MARGIN` | `2` | 余额回升到 `阈值+2` 才重新武装告警，防止抖动刷屏 |
| `INTERVAL_SECS` | `1500` | 轮询间隔（秒），低于 300 会被强制改成 300 |
| `DAILY_REPORT_HOUR` | `9` | 每天几点发日报；`-1` 关闭 |
| `TELEGRAM_PROXY` | 空 | 国内服务器直连 Telegram 不通时走代理，如 `socks5://127.0.0.1:1080` |
| `TELEGRAM_API_BASE` | `https://api.telegram.org` | 自建反代/中转地址（末尾不要带 `/`） |
| `STATE_PATH` | `state.json` | 去重状态文件 |
| `PROBE_LOG` | `probe.log` | `probe` 子命令的日志 |

> 旧版本有一个 `WATER_URL`（微信小程序的签名 URL），已经废弃——那个 URL 半小时就过期。现在水费走支付宝 token 接口，不需要它了。**看到就删掉**。

---

## 3. 必填参数怎么获取

### 3.1 TELEGRAM_BOT_TOKEN / TELEGRAM_CHAT_ID

**建机器人**（3 分钟）：

1. Telegram 搜 **@BotFather**，发 `/newbot`；
2. 设置机器人名称（如 `DormWatch`）和用户名（必须以 `bot` 结尾，如 `DormWatch_Notify_Bot`）；
3. BotFather 返回的 token（形如 `123456:AAH...`）就是 `TELEGRAM_BOT_TOKEN`。

**拿 chat id**：

1. 在 Telegram 里给机器人发一条 `/start`；想发到群就把机器人拉进群，随便 @ 一次；
2. 跑：

```bash
./dormwatch tg-id
```

它会先调 `getMe` 确认 token 有效，再调 `getUpdates` 列出最近的会话：

```
机器人：@DormWatch_Notify_Bot（DormWatch）

找到这些会话，把 ID 填进 TELEGRAM_CHAT_ID：
  123456789         private  你的名字
  -1001234567890    group    宿舍群
```

把对应 ID 填进 `.env`，再 `./dormwatch --ping` 验证。群组 ID 是负数，照抄即可。

> 机器人只能给「先跟它说过话」的会话发消息，所以第 1 步不能省；否则会报 `400 Bad Request: chat not found`。

> 国内服务器直连 `api.telegram.org` 通常超时，需要配 `TELEGRAM_PROXY` 或 `TELEGRAM_API_BASE`，见第 2 节。

### 3.2 COOKIE（电费登录态）

1. 电脑浏览器打开校园物联网平台，用微信扫码登录；
2. `F12` → **Application / 应用** → **Cookies** → 选中该站点；
3. 复制 `JSESSIONID` 的值，写成：

```
COOKIE=JSESSIONID=0f3a...-...
```

**为什么推荐 COOKIE 而不是 IIOT_TOKEN**：`JSESSIONID` 是服务端会话，**滑动过期**——只要程序在轮询，它就一直是活的；JWT 则是硬性 24 小时到期。

> Cookie 等于你的登录态，别贴到群里、别提交到仓库。

### 3.3 LOCATION_ID（房间节点 ID）

平台的组织结构是树，要一层层查（把 `<域名>` 和 `$COOKIE` 换成你自己的）：

```bash
# 1) 楼栋
curl -s -H "Cookie: $COOKIE" \
  "https://<域名>/api/v1.0/locations/search/getRootLocations?organizationId=1"

# 2) 楼层：<楼栋id> 换成上一步拿到的 id
curl -s -H "Cookie: $COOKIE" \
  "https://<域名>/api/v1.0/locations/search/getLocationsByParent?parentId=<楼栋id>"

# 3) 房间：<楼层id> 换成上一步拿到的 id
curl -s -H "Cookie: $COOKIE" \
  "https://<域名>/api/v1.0/locations/search/getLocationsByParent?parentId=<楼层id>"
```

返回里找到你那间，比如：

```json
{"id": 1557, "displayName": "1534室", "description": "北7号楼1534室"}
```

`1557` 就是 `LOCATION_ID`。

> 注意：这是**数据库主键**，不是房间号。1534 室不等于 1557，纯属巧合。

### 3.4 ALI_USER_ID（支付宝 userId）

打开支付宝里的水费小程序，进入后地址栏/链接里会有：

```
...aliUserId=2088332005450062&inputStuNo=...
```

或者用抓包看 `publicApi/login` 请求体：

```
aliUserId=2088332005450062
```

> 这个值实际上等同于你水费账号的凭证（拿到就能登录），别外传。

### 3.5 WATER_ADDR（水表房间名）

水费系统和电费系统**编码不一样**，要用中文地址，格式类似：

```
北七舍15楼1534室
```

不确定的话，调一次水费接口看 `piplineName` / `deptAddress` 字段返回什么，照着填：

```bash
curl -s -X POST "https://<水费域名>/prod-api/shbusiness/getDeviceMoney" \
  -H "Content-Type: application/x-www-form-urlencoded" \
  --data-urlencode "deptAddress=<你的房间>" \
  --data-urlencode "token=<登录拿到的 token>"
```

---

## 4. 阈值怎么定

| 场景 | 建议 |
|---|---|
| 电费 | 10 元 ≈ 两三天用量，够你充值；低于 3 元很多宿舍会直接断电 |
| 水费 | 5 元。水表**每天 0 点才更新一次**，设太低会来不及 |
| `RESET_MARGIN` | 保持 2 就行。设 0 会导致余额在阈值附近反复触发 |

电费是实时的，水费一天一变——所以电费可以设得激进一点。

---

## 5. 六种运行方式

| 命令 | 用途 |
|---|---|
| `./dormwatch` | 常驻，按 `INTERVAL_SECS` 轮询 |
| `./dormwatch --once` | 只跑一轮就退出，配合 cron |
| `./dormwatch --once --dry-run` | 打印当前状态，不发送、不改 `state.json` |
| `./dormwatch --ping` | 发一条测试消息，验证 Telegram |
| `./dormwatch tg-id` | 查 chat id（调用 getMe/getUpdates） |
| `./dormwatch probe` | 体检凭证：电费/水费各测一次，写 `probe.log`，不发送 |

> `--dry-run` 走完整的查询和判断流程，但既不推消息，也不写 `state.json`，所以可以随时跑、不会把告警或日报标记成“已发送”。
> `probe` 只要有凭证就能跑，不需要 Telegram；任一项失败时退出码为 1，方便 systemd / cron 发现。

---

## 6. 部署到服务器

```bash
# 1) 本地交叉编译
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dormwatch

# 2) 上传
scp dormwatch .env user@server:/opt/dormwatch/

# 3) 建账号
sudo useradd -r -s /usr/sbin/nologin dormwatch
sudo chown -R dormwatch:dormwatch /opt/dormwatch
sudo chmod 600 /opt/dormwatch/.env

# 4) systemd
sudo cp deploy/dormwatch.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now dormwatch
sudo journalctl -u dormwatch -f
```

不用 systemd 的话：

```
*/25 * * * * cd /opt/dormwatch && ./dormwatch --once >> monitor.log 2>&1
```

**没有 root？** 二进制和 `.env` 放 `~/DormWatch`，用 `deploy/user/` 下的单元：

```bash
mkdir -p ~/.config/systemd/user
cp deploy/user/* ~/.config/systemd/user/
loginctl enable-linger "$USER"
systemctl --user daemon-reload
systemctl --user enable --now dormwatch.service dormwatch-probe.timer
journalctl --user -u dormwatch -f
```

---

## 7. 日常运维

**看日志**（每轮都会打印一行结果）：

```
本轮：电费 15.16 元｜水费 6.00 元（剩余 0.15 m³）
```

**体检凭证**（建议每天跑一次，用来判断 cookie / aliUserId 的寿命）：

```bash
./dormwatch probe
cat probe.log
systemctl status dormwatch-probe.service   # 退出码非 0 说明当天体检有失败项
```

**凭证过期了怎么办**：程序连续 3 轮失败会往 Telegram 发「余额监控失效」，按提示重新取 `COOKIE`，更新 `.env`，然后：

```bash
sudo systemctl restart dormwatch
```

---

## 8. 排障

| 现象 | 原因 | 处理 |
|---|---|---|
| 跑 `--once` 没任何输出 | 旧版本问题，已修复；现在每轮至少打一行 | 升级到最新版 |
| 日报没发 | 当天已经发过（`state.json` 的 `last_daily`） | 正常行为，别重复发 |
| 一直不发告警 | 余额还没低于阈值 | 临时验证：`ELEC_THRESHOLD=99 ./dormwatch --once --dry-run` |
| `电费接口返回失败` | `COOKIE` 过期 | 重新扫码取 cookie |
| `水费登录失败` | `ALI_USER_ID` 不对或失效 | 重新从支付宝拿 |
| `水费登录成功但查不到余额` | `WATER_ADDR` 和系统里的写法不一致 | 用接口返回的 `piplineName` 校准 |
| `Telegram 返回 401 Unauthorized` | token 不对或被 revoke | 去 @BotFather 重新拿 token |
| `Telegram 返回 400 chat not found` | chat id 错，或没先给机器人发消息 | `./dormwatch tg-id` 重新查，先发 `/start` |
| `Telegram 返回 429` | 触发限流 | 程序不会重试，调大 `INTERVAL_SECS` |
| `dial tcp ... i/o timeout`（Telegram） | 国内服务器直连被阻断 | 配 `TELEGRAM_PROXY` 或 `TELEGRAM_API_BASE` |
| `probe` 退出码 1 | 电费或水费至少一项失败 | 看 `probe.log` 行末括号里的原因；三项都 ok 时退出码是 0 |

---

## 9. 安全

- `.env`、`state.json`、`probe.log` 都在 `.gitignore` 里，**不要 `git add -f`**，也不要打包上传；
- `COOKIE` = 你的登录态，`ALI_USER_ID` = 你的水费凭证，`TELEGRAM_BOT_TOKEN` = 机器人控制权，泄露等于把账号给别人；
- 只查询自己的房间，别改成别人的 `LOCATION_ID`；
- 轮询间隔不要低于 5 分钟，既没必要也容易触发对方限流。
