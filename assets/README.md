# 余额图字体

余额图（`chart.go`）需要一个中文字体，默认读 `assets/NotoSansSC.ttf`（`CHART_FONT` 可改）。
字体文件较大，不放进仓库，首次部署时执行：

```bash
mkdir -p assets
curl -L -o assets/NotoSansSC.ttf \
  "https://raw.githubusercontent.com/google/fonts/main/ofl/notosanssc/NotoSansSC%5Bwght%5D.ttf"
```

- 字体：Noto Sans SC（SIL Open Font License 1.1）
- 来源：https://github.com/google/fonts/tree/main/ofl/notosanssc
- 没有字体也能跑，只是「余额」只回文字，不附图片（日志里会有一条 `余额图不可用`）。
