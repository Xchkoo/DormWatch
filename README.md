# DormWatch

> 宿舍电费 / 水费余额监控，低余额往 QQ 推预警。

Go 实现，除连 QQ 网关用的一个 WebSocket 库（`gorilla/websocket`）外只用标准库，编译出来就是一个静态二进制，扔到服务器上就能跑。

接口是怎么摸出来的，见 [docs/REVERSE_ENGINEERING.md](docs/REVERSE_ENGINEERING.md)（已脱敏，不含任何可用凭证）。

> 代码里的接口地址是照某一所学校写的。换学校要改 `api.go` 顶部的两个 base URL（`elecBaseURL` / `waterBaseURL`）以及登录方式；其余逻辑通用。

## 能干什么

- 每 25 分钟查一次电费（实时）和水费（每天 00:00 更新）
- 电费低于阈值 / 水费低于阈值 → QQ 机器人推一条消息
- 余额回升后自动重置告警，不会反复刷屏
- 可选每天定时发一条余额日报
- 连续 3 轮查询失败 → 推一条「监控失效，去更新 COOKIE」，不会静默死掉
- 状态落盘，重启不丢

## 快速开始（本机先验证）

```bash
cp .env.example .env
# 1) q.qq.com 创建机器人 → 开发设置拿 AppID / AppSecret
# 2) 把机器人拉进群（或频道），跑 ./dormwatch qq-listen 拿目标 ID → QQ_TARGET_ID
# 3) 填 COOKIE / LOCATION_ID / ALI_USER_ID / WATER_ADDR
./dormwatch --once --dry-run     # 只打印，不发消息、不改状态
./dormwatch --ping               # 发一条测试消息，验证 QQ 机器人
```

## QQ 机器人怎么建

1. 登录 [QQ 开放平台](https://q.qq.com/)，创建一个机器人（个人主体只能用在「自己是群主/管理员」的群）；
2. 进 **开发 → 开发设置**，拿 `AppID` 和 `AppSecret`，填进 `.env`；
3. 同一页把你的**服务器公网 IP** 加进 **IP 白名单**（QQ 会校验来源 IP，不加会 401/无权限）；
4. 用手机 QQ 把机器人拉进群；**群主**在群成员列表点机器人 →「设置权限」→ 打开 **主动推送消息能力**（定时推送必须）；
5. 在服务器上跑 `./dormwatch qq-listen`，然后在群里 @ 一次机器人，终端会打印：

   ```
   >>> 把这一行填进 .env：
   QQ_TARGET_TYPE=group
   QQ_TARGET_ID=A1B2C3D4E5F6...
   ```

6. 把这两个值填进 `.env`，`./dormwatch --ping` 验证。

> 频道同理：把机器人拉进频道，@ 一次，`qq-listen` 会打印 `QQ_TARGET_TYPE=channel` 和 `channel_id`。
> 私聊则填 `QQ_TARGET_TYPE=user`，前提是对方在开发设置的白名单里（个人主体只能在「开发体验用户」里加自己）。

### QQ 的几个限制，心里有数

- 主动推送需要**群主授权**，且每个群每天有接收上限（官方给的是 1000 条/天/群），我们 25 分钟一条远远用不到；
- 机器人**必须先把目标 IP 加白名单**，否则拿 token 或发消息会失败；
- 主动消息受频控（未认证 30 条/分钟），告警频率不会触发；
- 机器人不能主动加群，只能由群主/管理员拉进去。

## 在聊天里操作机器人

另跑一个 `dormwatch bot` 进程（`deploy/user/dormwatch-bot.service`），机器人就能回消息：

| 命令 | 谁能用 | 作用 |
|---|---|---|
| `余额` / `/balance` | 所有人 | 立即查一次电费/水费 |
| `状态` | 所有人 | 看当前阈值、间隔、日报设置 |
| `我是谁` | 所有人 | 返回你的 openid，用来配管理员 |
| `帮助` | 所有人 | 命令列表 |
| `/eth 8` | 管理员 | 电费阈值改成 8 元 |
| `/wth 3` | 管理员 | 水费阈值改成 3 元 |
| `/margin 2` | 管理员 | 回差（回升到阈值+2 才重置告警） |
| `/interval 600` | 管理员 | 轮询间隔（秒，最小 300） |
| `/daily 9` / `/daily off` | 管理员 | 日报时间 / 关闭 |

**配管理员**：先私聊机器人发「我是谁」，把返回的 openid 填进 `.env`：

```env
QQ_ADMIN_OPENID=A96E4576...
```

然后 `systemctl --user restart dormwatch-bot`。管理员在**群聊里**的 ID 是 `member_openid`（按群不同），私聊里是 `user_openid`，两者不通用——想两边都能管，就都填进去，逗号分隔。

> 「余额」会回一张 960×720 的卡片图（电量/水量进度、阈值刻度、状态胶囊），需要中文字体：
> `assets/NotoSansSC.ttf`，下载命令见 [assets/README.md](assets/README.md)。没有字体时只回文字。

聊天里改的参数写到 `settings.json`，监控进程每轮重新读，机器人改完会顺手重启监控让它立刻生效。

## 部署到 Linux 服务器

```bash
# 1) 本地交叉编译（Windows / macOS / Linux 都能这么编）
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dormwatch

# 2) 上传
scp dormwatch .env user@server:/opt/dormwatch/

# 3) 服务账号
ssh user@server
sudo useradd -r -s /usr/sbin/nologin dormwatch
sudo chown -R dormwatch:dormwatch /opt/dormwatch
sudo chmod 600 /opt/dormwatch/.env

# 4) systemd
sudo cp deploy/dormwatch.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now dormwatch
sudo journalctl -u dormwatch -f
```

不想用 systemd 的话，`crontab -e` 加一行也行：

```
*/25 * * * * cd /opt/dormwatch && ./dormwatch --once >> monitor.log 2>&1
```

### 没有 root 权限？用 systemd --user

把二进制和 `.env` 放在 `~/DormWatch`，用仓库里的 user 单元，不需要 sudo：

```bash
mkdir -p ~/.config/systemd/user
cp deploy/user/* ~/.config/systemd/user/
loginctl enable-linger "$USER"     # 退出登录后继续跑，重启自动拉起（首次可能需要授权）
systemctl --user daemon-reload
systemctl --user enable --now dormwatch.service
systemctl --user enable --now dormwatch-probe.timer
systemctl --user status dormwatch
journalctl --user -u dormwatch -f
```

> 没有 `enable-linger` 的权限就退回上面的 crontab，效果一样，只是没有自动重启。

## 配置项

必填 7 个，其余都有默认值：

| 变量 | 说明 |
|---|---|
| `QQ_APP_ID` | QQ 开放平台的 AppID |
| `QQ_APP_SECRET` | 对应的 AppSecret |
| `QQ_TARGET_TYPE` | `group` / `user` / `channel` |
| `QQ_TARGET_ID` | 群/单聊 openid，或频道 channel_id（`./dormwatch qq-listen` 可查） |
| `COOKIE` | `JSESSIONID=...`（推荐；与 `IIOT_TOKEN` 二选一） |
| `LOCATION_ID` | 房间**节点 ID**（不是房间号） |
| `ALI_USER_ID` | 支付宝 userId，水费登录用 |
| `WATER_ADDR` | 水表所在房间，如 `北X舍Y楼Z室` |

可选参数（阈值、间隔、沙箱 `QQ_API_BASE` 等）见 **[docs/USAGE.md](docs/USAGE.md)**。

每一项**怎么获取**、可选参数怎么调、出问题怎么查，见 **[docs/USAGE.md](docs/USAGE.md)**。

## 换房间怎么改

`LOCATION_ID` 是平台组织树里房间节点的 ID，要一层层查：

```bash
# 1) 楼栋（organizationId 一般是 1）
curl -s -H "Cookie: $COOKIE" \
  "https://<平台域名>/api/v1.0/locations/search/getRootLocations?organizationId=1"

# 2) 楼层：把 <楼栋id> 换成上一步拿到的 id
curl -s -H "Cookie: $COOKIE" \
  "https://<平台域名>/api/v1.0/locations/search/getLocationsByParent?parentId=<楼栋id>"

# 3) 房间：把 <楼层id> 换成上一步拿到的 id，找到「xxxx室」
curl -s -H "Cookie: $COOKIE" \
  "https://<平台域名>/api/v1.0/locations/search/getLocationsByParent?parentId=<楼层id>"
```

`WATER_ADDR` 是另一套编码（水费系统按中文字符串匹配），写法可能和电费系统不一样，以水费接口里 `piplineName`/`deptAddress` 的返回为准。

## 登录态怎么维护

`COOKIE` 是 Spring Session，**滑动过期**：只要 25 分钟内有请求，会话就一直续着。所以"监控"和"保活"是同一件事。

真掉了（比如服务器停机超过会话超时），程序会推一条「监控失效」，你重新走一次扫码拿 cookie、更新 `.env`、`systemctl restart` 即可。

## 水费为什么走支付宝那套接口

微信小程序的版本每次请求都带一个 `sign`（SHA-256 + 时间戳），服务端校验 `time`，抓包拿到的 URL 半小时后就报「时间参数错误」，没法长期用。

支付宝 H5 走的是完全不同的认证：

```
POST /prod-api/publicApi/login          aliUserId=xxx              -> data.token (JWT)
POST /prod-api/shbusiness/getDeviceMoney  deptAddress=...,token=... -> deviceInfo.leftMoney
```

登录只要 `aliUserId`，之后所有请求只带 token，**没有按次签名，也没有时间窗**。所以水费现在和电费一样能长期自动跑。

> ⚠️ `aliUserId` 实际上等同于这个水费账号的凭证（拿到就能登录查询/充值），别提交到仓库、别外传。

## 凭证体检（probe）

水费走的 `aliUserId` 登录到底能活多久，靠猜没用，得攒数据。

```bash
./dormwatch probe
```

它只做三件事，不发消息、不动 state，往 `probe.log` 追加一行：

```
2026-12-04 22:42:33  elec=ok(15.16)  water_login=ok  water_money=ok(6.00)
```

每天跑一次（systemd timer 已经写好）：

```bash
sudo cp deploy/dormwatch-probe.service deploy/dormwatch-probe.timer /etc/systemd/system/
sudo systemctl enable --now dormwatch-probe.timer
systemctl list-timers dormwatch-probe
```

一周后 `cat probe.log`，如果每天都是 `ok`，基本可以排除“授权窗口”这个假设；哪天开始 `fail`，日志里连错误原因都有。

## 为什么不写 Rust

本来就是这么个规模：2 个 GET、2 个 JSON、1 次比较、1 次 POST。Rust 也能写，但交叉编译到 Linux 要额外折腾 musl 工具链；Go 一条 `GOOS=linux go build` 出静态二进制，服务器上连运行时都不用装。

## 发布前检查

仓库里不应出现任何真实凭证和个人信息。提交前确认：

```bash
go vet ./...                # 静态检查
go test ./...               # 单元测试（不联网）
git status --short          # 确认 .env / state.json / probe.log 不在列表里
git check-ignore -v .env    # 应该输出 .gitignore:.env
```

`.env`、`state.json`、`probe.log` 以及编译产物都已在 `.gitignore` 里，但**别用 `git add -f`**，也别把整个目录打包上传。
