# DormWatch 使用指南

面向使用者的完整说明：每个参数干什么、哪些必须填、怎么拿到、出问题怎么查。

> 接口原理和逆向过程见 [REVERSE_ENGINEERING.md](REVERSE_ENGINEERING.md)。

---

## 0. 它做什么

每 25 分钟查一次宿舍电费和水费，低于阈值就往 QQ 发一条提醒；可选每天发一条日报。凭证失效时也会告警，不会静默死掉。

---

## 1. 五分钟跑起来

```bash
cp .env.example .env
```

填七个必填项（后面有详细获取方法）：

| 变量 | 一句话 |
|---|---|
| `QQ_APP_ID` | QQ 开放平台的 AppID |
| `QQ_APP_SECRET` | 对应的 AppSecret |
| `QQ_TARGET_TYPE` | `group` / `user` / `channel` |
| `QQ_TARGET_ID` | 群/单聊 openid，或频道 channel_id |
| `COOKIE` | 校园物联网平台的 `JSESSIONID` |
| `LOCATION_ID` | 房间节点 ID（不是房间号） |
| `ALI_USER_ID` | 支付宝水费小程序的 userId |
| `WATER_ADDR` | 水表所在房间的中文名 |

然后验证：

```bash
./dormwatch qq-listen              # 把机器人拉进群/@一次，打印 openid
./dormwatch --ping                 # QQ 收到一条测试消息
./dormwatch --once --dry-run       # 打印当前余额，不发消息
```

都正常再部署（见第 6 节）。

---

## 2. 参数总表

### 必填

| 变量 | 示例 | 说明 |
|---|---|---|
| `QQ_APP_ID` | `102012345` | QQ 开放平台 → 开发设置。`--dry-run`、`probe` 下可不填 |
| `QQ_APP_SECRET` | `aBcDeF...` | 对应的 AppSecret |
| `QQ_TARGET_TYPE` | `group` | 发到群 / 私聊 / 频道：`group` / `user` / `channel` |
| `QQ_TARGET_ID` | `A1B2C3...` | 群或单聊的 openid，频道的 channel_id；`qq-listen` 可查 |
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
| `QQ_API_BASE` | `https://api.sgroup.qq.com` | 改成 `https://sandbox.api.sgroup.qq.com` 用沙箱 |
| `QQ_ADMIN_OPENID` | 空 | 允许在聊天里改参数的人，逗号分隔；先发「我是谁」拿 ID |
| `SETTINGS_PATH` | `settings.json` | 聊天里改的参数存这里 |
| `STATE_PATH` | `state.json` | 去重状态文件 |
| `PROBE_LOG` | `probe.log` | `probe` 子命令的日志 |

> 旧版本有一个 `WATER_URL`（微信小程序的签名 URL），已经废弃——那个 URL 半小时就过期。现在水费走支付宝 token 接口，不需要它了。**看到就删掉**。

---

## 3. 必填参数怎么获取

### 3.1 QQ_APP_ID / QQ_APP_SECRET / QQ_TARGET_ID

**建机器人**：

1. 登录 [QQ 开放平台](https://q.qq.com/)，创建机器人；个人主体只能用在「自己是群主/管理员」的群；
2. **开发 → 开发设置** 里拿 `AppID`、`AppSecret`；
3. 同一页把**服务器公网 IP** 加进 IP 白名单（不加会认证失败）；
4. 用手机 QQ 把机器人拉进群；**群主**点机器人 →「设置权限」→ 打开 **主动推送消息能力**。

**拿 QQ_TARGET_ID**：

1. 在服务器上跑：

```bash
./dormwatch qq-listen
```

2. 在群里 @ 一次机器人（或直接私聊它）；
3. 终端会打印：

```
>>> 把这一行填进 .env：
QQ_TARGET_TYPE=group
QQ_TARGET_ID=A1B2C3D4E5F6...
```

4. 填进 `.env` 后 `./dormwatch --ping` 验证。频道/私聊分别打印 `channel` / `user` 类型的 ID。

> `qq-listen` 需要服务器能访问 `api.sgroup.qq.com` 和 `bots.qq.com`（国内正常），并保持运行；Ctrl-C 退出。
> 如果机器人刚被拉进群但没有任何 @，`GROUP_ADD_ROBOT` 事件也会打印 group_openid。

> 主动推送需要群主授权；没开的话发消息会报 `40034105 主动消息发送失败，无权限`。

### 3.1.1 聊天命令与管理员

`./dormwatch bot` 常驻后，机器人会在私聊/群 @ 时响应：

| 命令 | 权限 | 说明 |
|---|---|---|
| `余额` | 所有人 | 实时查询 |
| `状态` | 所有人 | 当前设置 |
| `我是谁` | 所有人 | 返回你的 openid |
| `帮助` | 所有人 | 命令列表 |
| `/eth 8` `/wth 3` `/margin 2` | 管理员 | 阈值/回差 |
| `/interval 600` | 管理员 | 轮询间隔（>=300 秒） |
| `/daily 9` `/daily off` | 管理员 | 日报 |

管理员 ID 填 `QQ_ADMIN_OPENID`：私聊是 `user_openid`，群聊是 `member_openid`（每个群不同），多个用逗号隔开。改完重启 bot 生效。

命令改的参数写到 `settings.json`，监控进程每轮读取；机器人改完会自动 `systemctl --user restart dormwatch`，所以立即生效。

「余额」会先发一张余额卡片图（电费/水费进度条、阈值刻度、正常/偏低胶囊），再跟一条文字。图片需要中文字体 `assets/NotoSansSC.ttf`（`CHART_FONT` 可改），下载方式见 [assets/README.md](../assets/README.md)；没有字体时退化为纯文字。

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
| `./dormwatch --ping` | 发一条测试消息，验证 QQ 机器人 |
| `./dormwatch qq-listen` | 连 QQ 网关，打印群/单聊 openid 或频道 channel_id |
| `./dormwatch bot` | 常驻聊天机器人：查余额、改阈值（需配合 systemd） |
| `./dormwatch probe` | 体检凭证：电费/水费各测一次，写 `probe.log`，不发送 |

> `--dry-run` 走完整的查询和判断流程，但既不推消息，也不写 `state.json`，所以可以随时跑、不会把告警或日报标记成“已发送”。
> `probe` 只要有凭证就能跑，不需要 QQ；任一项失败时退出码为 1，方便 systemd / cron 发现。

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
systemctl --user enable --now dormwatch-bot.service   # 聊天机器人（可选）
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

**凭证过期了怎么办**：程序连续 3 轮失败会往 QQ 发「余额监控失效」，按提示重新取 `COOKIE`，更新 `.env`，然后：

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
| `QQ 接口返回 HTTP 401（code=10001）` | AppID/AppSecret 错，或服务器 IP 不在白名单 | 核对开发设置，把公网 IP 加进 IP 白名单 |
| `QQ 接口返回 40034105` | 群主没开「主动推送消息能力」 | 群设置 → 机器人 → 打开主动推送 |
| `QQ 接口返回 40034100` | 主动消息触发频控 | 调大 `INTERVAL_SECS`，等配额恢复 |
| `QQ 接口返回 40034101 / 40054003` | 机器人不在群里 | 重新把机器人拉进群 |
| `QQ 接口返回 11241 invalid appid` | AppID 配错 | 检查 `.env` |
| `qq-listen` 连不上网关 | 网络/白名单 | 确认服务器能访问 `api.sgroup.qq.com`，IP 已加白 |
| `probe` 退出码 1 | 电费或水费至少一项失败 | 看 `probe.log` 行末括号里的原因；三项都 ok 时退出码是 0 |

---

## 9. 安全

- `.env`、`state.json`、`probe.log` 都在 `.gitignore` 里，**不要 `git add -f`**，也不要打包上传；
- `COOKIE` = 你的登录态，`ALI_USER_ID` = 你的水费凭证，`QQ_APP_SECRET` = 机器人控制权，泄露等于把账号给别人；
- 只查询自己的房间，别改成别人的 `LOCATION_ID`；
- 轮询间隔不要低于 5 分钟，既没必要也容易触发对方限流。
