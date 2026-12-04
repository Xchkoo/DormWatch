package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadStateMissing(t *testing.T) {
	st := LoadState(filepath.Join(t.TempDir(), "absent.json"))
	if st == nil || st.FailCount != 0 || st.ElecAlerted {
		t.Fatalf("不存在的文件应返回空状态，得到 %+v", st)
	}
}

func TestStateRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "state.json")
	in := &State{
		ElecAlerted:  true,
		WaterAlerted: true,
		LastDaily:    "2026-12-04",
		LastErrorDay: "2026-12-01",
		FailCount:    2,
		LastElec:     15.16,
		LastWater:    6,
	}
	if err := in.Save(path); err != nil {
		t.Fatal(err)
	}
	out := LoadState(path)
	if *out != *in {
		t.Fatalf("round trip 不一致：%+v != %+v", out, in)
	}
}

func TestLoadStateCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := LoadState(path)
	if st == nil || st.FailCount != 0 {
		t.Fatalf("损坏的状态文件应退化为空状态，得到 %+v", st)
	}
}
