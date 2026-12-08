package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// fakeUtterance 模擬一次 listen：錄到 pcm，daemon 回 transcript（空字串代表
// 沒等到結果），最後以 runErr 結束。回傳紀錄目錄。
func fakeUtterance(t *testing.T, yaml string, pcm []byte, transcript string, runErr error) string {
	t.Helper()
	dir := t.TempDir()
	useConfig(t, yaml+"log-dir: "+dir+"\n")
	post, err := newPostprocess()
	if err != nil {
		t.Fatal(err)
	}
	p := wyoming.ASRProgram{Name: "fake", Version: "1", Models: []wyoming.ASRModel{{Name: "m1", Installed: true}}}
	lg, err := newUtteranceLog("tcp://example:10300", p)
	if err != nil || lg == nil {
		t.Fatalf("newUtteranceLog：%v, %v", lg, err)
	}
	if _, err := io.ReadAll(lg.tee(bytes.NewReader(pcm))); err != nil {
		t.Fatal(err)
	}
	if transcript != "" {
		emit := lg.observe(func(next func(map[string]any) error) func(map[string]any) error {
			return postprocessed(post, next)
		}, func(map[string]any) error { return nil })
		if err := emit(map[string]any{"event": "done", "id": "20261130-153012-ab12", "text": transcript}); err != nil {
			t.Fatal(err)
		}
	}
	lg.finish(runErr)
	return dir
}

func readEntries(t *testing.T, path string) []logEntry {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // 測試的暫存目錄
	if err != nil {
		t.Fatal(err)
	}
	var out []logEntry
	for line := range bytes.SplitSeq(bytes.TrimSpace(b), []byte("\n")) {
		var e logEntry
		if err := json.Unmarshal(line, &e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

// 說過的每句話都會留下，所以要使用者自己打開。
func TestLogOffByDefault(t *testing.T) {
	useConfig(t, "uri: tcp://127.0.0.1:10300\n")
	lg, err := newUtteranceLog("tcp://127.0.0.1:10300", wyoming.ASRProgram{})
	if lg != nil || err != nil {
		t.Errorf("預設不該記錄：%v, %v", lg, err)
	}
}

// 紀錄是訓練資料：要有原始錄音、後處理前後的結果，id 要跟 done 對得上，
// 也要分得出是哪個後端、哪個語系與 intent。
func TestLogKeepsAudioAndBothTexts(t *testing.T) {
	pcm := bytes.Repeat([]byte{1, 2}, wyoming.Rate) // 1 秒
	dir := fakeUtterance(t, "log: true\nlanguage: zh-TW\nintent: launcher\npostprocess:\n  - type: replace\n    pairs:\n      - {from: 火爐, to: 火狐}\n", pcm, "打開火爐", nil)

	entries := readEntries(t, filepath.Join(dir, "2026-11.jsonl"))
	if len(entries) != 1 {
		t.Fatalf("得到 %d 筆", len(entries))
	}
	e := entries[0]
	if e.Type != "result" || e.ID != "20261130-153012-ab12" || e.Error != "" {
		t.Errorf("得到 %+v", e)
	}
	if e.Raw == nil || *e.Raw != "打開火爐" || e.Text == nil || *e.Text != "打開火狐" {
		t.Errorf("raw／text 錯誤：%+v", e)
	}
	if e.Language != "zh-TW" || e.Intent != "launcher" || e.DurationMS != 1000 {
		t.Errorf("得到 %+v", e)
	}
	if e.Backend != (logBackend{URI: "tcp://example:10300", Name: "fake", Version: "1", Model: "m1"}) {
		t.Errorf("backend 錯誤：%+v", e.Backend)
	}
	got, err := readWAV(filepath.Join(dir, e.Audio))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, pcm) {
		t.Error("wav 的內容跟錄到的不同")
	}
	assertNoTemp(t, dir)
}

// 取消代表使用者不要這句話，不留下任何東西。
func TestLogSkipsCanceled(t *testing.T) {
	dir := fakeUtterance(t, "log: true\n", []byte{1, 2, 3, 4}, "", errCanceled)
	if names := listDir(t, dir); len(names) != 0 {
		t.Errorf("取消的不該留下檔案：%v", names)
	}
}

// 辨識失敗也要留下錄音，日後可以重新辨識。
func TestLogKeepsFailures(t *testing.T) {
	pcm := []byte{1, 2, 3, 4}
	dir := fakeUtterance(t, "log: true\n", pcm, "", errors.New("daemon 回報錯誤：boom"))
	var jsonl string
	for _, n := range listDir(t, dir) {
		if filepath.Ext(n) == ".jsonl" {
			jsonl = n
		}
	}
	if jsonl == "" {
		t.Fatal("沒有紀錄檔")
	}
	e := readEntries(t, filepath.Join(dir, jsonl))[0]
	if e.Error != "daemon 回報錯誤：boom" || e.Raw != nil || e.ID == "" {
		t.Errorf("得到 %+v", e)
	}
	if got, err := readWAV(filepath.Join(dir, e.Audio)); err != nil || !bytes.Equal(got, pcm) {
		t.Errorf("錄音沒留下：%v", err)
	}
	assertNoTemp(t, dir)
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

func assertNoTemp(t *testing.T, dir string) {
	t.Helper()
	if m, _ := filepath.Glob(filepath.Join(dir, ".rec-*")); len(m) != 0 {
		t.Errorf("暫存檔沒清掉：%v", m)
	}
}
