package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// chartRenderer 把一次余额查询画成一张 960x640 的 PNG。
// 字体用 Noto Sans SC / 文泉驿微米黑这类中文字体，路径由 CHART_FONT 指定。
type chartRenderer struct {
	faces map[int]font.Face
}

var chartSizes = []float64{20, 24, 28, 44, 68}

func newChartRenderer(path string) (*chartRenderer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取字体失败：%w", err)
	}

	var f *sfnt.Font
	if col, err := sfnt.ParseCollection(data); err == nil && col.NumFonts() > 0 {
		f, err = col.Font(0)
		if err != nil {
			return nil, err
		}
	} else {
		f, err = sfnt.Parse(data)
		if err != nil {
			return nil, fmt.Errorf("解析字体失败：%w", err)
		}
	}

	r := &chartRenderer{faces: map[int]font.Face{}}
	for _, size := range chartSizes {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{
			Size: size, DPI: 72, Hinting: font.HintingFull,
		})
		if err != nil {
			return nil, err
		}
		r.faces[int(size)] = face
	}
	return r, nil
}

var (
	chartBG      = color.RGBA{0xF1, 0xF4, 0xF9, 0xFF}
	chartCard    = color.RGBA{0xFF, 0xFF, 0xFF, 0xFF}
	chartDark    = color.RGBA{0x1C, 0x23, 0x33, 0xFF}
	chartGray    = color.RGBA{0x8A, 0x93, 0xA6, 0xFF}
	chartTrack   = color.RGBA{0xEC, 0xEF, 0xF5, 0xFF}
	chartElec    = color.RGBA{0xF5, 0x9E, 0x0B, 0xFF}
	chartWater   = color.RGBA{0x3B, 0x82, 0xF6, 0xFF}
	chartGreen   = color.RGBA{0x18, 0xA0, 0x58, 0xFF}
	chartRed     = color.RGBA{0xD9, 0x36, 0x3E, 0xFF}
	chartGreenBG = color.RGBA{0xE8, 0xF7, 0xEE, 0xFF}
	chartRedBG   = color.RGBA{0xFD, 0xEC, 0xEC, 0xFF}
)

// Render 生成余额图。elec/water 为数值，err 表示查询失败。
func (r *chartRenderer) Render(
	room string,
	elec float64, elecErr error,
	water float64, waterRemain string, waterErr error,
	elecThr, waterThr float64,
	at time.Time,
) ([]byte, error) {
	const W, H = 960, 720
	img := image.NewRGBA(image.Rect(0, 0, W, H))

	// 背景 + 卡片 + 一点投影
	fill(img, chartBG)
	fillRound(img, 34, 40, W-30, H-24, 40, color.NRGBA{0x1C, 0x23, 0x33, 0x14})
	fillRound(img, 32, 32, W-32, H-32, 36, chartCard)

	r.textBold(img, 44, "宿舍余额", 76, 108, chartDark)
	r.text(img, 24, room+" · "+at.Format("01-02 15:04"), 76, 150, chartGray)

	elemY := 200
	waterY := 420
	r.row(img, 76, 884, elemY, "电费", elec, elecErr, "", elecThr, chartElec)
	r.row(img, 76, 884, waterY, "水费", water, waterErr, "剩余 "+waterRemain+" m³", waterThr, chartWater)

	r.text(img, 20, "数据来自校园平台，每 25 分钟自动刷新", 76, 662, chartGray)

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// row 画一行：标签 + 大数字 + 状态胶囊 + 进度条 + 阈值刻度。
func (r *chartRenderer) row(
	dst *image.RGBA, x0, x1, y int,
	label string, value float64, err error, note string,
	threshold float64, accent color.RGBA,
) {
	r.text(dst, 28, label, float64(x0), float64(y+30), chartGray)
	if note != "" {
		r.text(dst, 20, note, float64(x0)+float64(r.width(28, label))+16, float64(y+30), chartGray)
	}

	valueText := fmt.Sprintf("%.2f", value)
	if err != nil {
		valueText = "查询失败"
		r.text(dst, 68, valueText, float64(x0), float64(y+118), chartRed)
	} else {
		end := r.textBold(dst, 68, valueText, float64(x0), float64(y+118), chartDark)
		r.text(dst, 28, "元", end+12, float64(y+118), chartGray)
	}

	// 状态胶囊
	pill := "正常"
	pillBG, pillFG := chartGreenBG, chartGreen
	if err != nil || value < threshold {
		pill = "偏低"
		pillBG, pillFG = chartRedBG, chartRed
	}
	pw := r.width(20, pill) + 36
	px := x1 - pw
	fillRound(dst, float64(px), float64(y+4), float64(x1), float64(y+40), 18, pillBG)
	r.text(dst, 20, pill, float64(px)+18, float64(y+31), pillFG)

	// 进度条
	barY := y + 148
	trackW := x1 - x0
	fillRound(dst, float64(x0), float64(barY), float64(x1), float64(barY+18), 9, chartTrack)

	ratio := 0.0
	if err == nil && threshold > 0 {
		ratio = value / (threshold * 3)
	}
	if ratio > 1 {
		ratio = 1
	}
	if ratio > 0 {
		fillRound(dst, float64(x0), float64(barY), float64(x0)+float64(trackW)*ratio, float64(barY+18), 9, accent)
	}

	// 阈值刻度：条的三分之一处
	markX := float64(x0) + float64(trackW)/3
	fillRound(dst, markX-1, float64(barY-6), markX+1, float64(barY+24), 1, color.RGBA{0xC3, 0xC9, 0xD6, 0xFF})
	thrLabel := fmt.Sprintf("阈值 %.0f 元", threshold)
	r.text(dst, 20, thrLabel, markX-float64(r.width(20, thrLabel))/2, float64(barY+50), chartGray)
}

func (r *chartRenderer) width(size int, s string) int {
	return font.MeasureString(r.faces[size], s).Ceil()
}

func (r *chartRenderer) text(dst *image.RGBA, size int, s string, x, y float64, c color.RGBA) float64 {
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(c),
		Face: r.faces[size],
		Dot:  fixed.Point26_6{X: fixed.Int26_6(int(x * 64)), Y: fixed.Int26_6(int(y * 64))},
	}
	d.DrawString(s)
	return float64(d.Dot.X) / 64
}

// textBold 用三次轻微偏移模拟粗体，省得再带一份 Bold 字体。
func (r *chartRenderer) textBold(dst *image.RGBA, size int, s string, x, y float64, c color.RGBA) float64 {
	end := r.text(dst, size, s, x, y, c)
	r.text(dst, size, s, x+1.8, y, c)
	r.text(dst, size, s, x+0.9, y+0.9, c)
	return end + 1.8
}

func fill(dst *image.RGBA, c color.RGBA) {
	b := dst.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			dst.SetRGBA(x, y, c)
		}
	}
}

func fillRound(dst *image.RGBA, x0, y0, x1, y1, rad float64, c color.Color) {
	var z vector.Rasterizer
	z.Reset(dst.Bounds().Dx(), dst.Bounds().Dy())
	z.MoveTo(float32(x0+rad), float32(y0))
	z.LineTo(float32(x1-rad), float32(y0))
	z.QuadTo(float32(x1), float32(y0), float32(x1), float32(y0+rad))
	z.LineTo(float32(x1), float32(y1-rad))
	z.QuadTo(float32(x1), float32(y1), float32(x1-rad), float32(y1))
	z.LineTo(float32(x0+rad), float32(y1))
	z.QuadTo(float32(x0), float32(y1), float32(x0), float32(y1-rad))
	z.LineTo(float32(x0), float32(y0+rad))
	z.QuadTo(float32(x0), float32(y0), float32(x0+rad), float32(y0))
	z.ClosePath()
	z.Draw(dst, dst.Bounds(), image.NewUniform(c), image.Point{})
}
