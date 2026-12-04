package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRenderChart(t *testing.T) {
	var r *chartRenderer
	var err error
	for _, p := range []string{os.Getenv("DW_FONT"), "assets/NotoSansSC.ttf", "assets/wqy-microhei.ttc"} {
		if p == "" {
			continue
		}
		r, err = newChartRenderer(p)
		if err == nil {
			break
		}
	}
	if r == nil {
		t.Skipf("没有可用字体，跳过：%v", err)
	}
	raw, err := r.Render("北7号楼1534室", 15.16, nil, 6.00, "0.15", nil, 10, 5, time.Date(2026, 12, 5, 2, 40, 0, 0, time.Local))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 960 || img.Bounds().Dy() != 720 {
		t.Fatalf("尺寸不对：%v", img.Bounds())
	}
	out := filepath.Join(os.TempDir(), "dormwatch-chart.png")
	if err := os.WriteFile(out, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("chart written to %s (%d bytes)", out, len(raw))
}
