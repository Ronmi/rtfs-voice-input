package main

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"

	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// serveInfo 開一個只回 info 的 daemon，回傳它的位址。
func serveInfo(t *testing.T, p wyoming.ASRProgram) string {
	t.Helper()
	l, err := new(net.ListenConfig).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				if _, err := wyoming.Read(bufio.NewReader(conn)); err != nil {
					return
				}
				e, _ := wyoming.Info{ASR: []wyoming.ASRProgram{p}}.Event()
				_ = wyoming.Write(conn, e)
			}()
		}
	}()
	return "tcp://" + l.Addr().String()
}

// rtfs 靠 status 決定要不要顯示語音功能、能不能用 VAD 模式：
// 能用時要帶出 VAD 能力，不能用時不是執行失敗，而是 ok=false 加上給人看的原因。
func TestStatus(t *testing.T) {
	ha := wyoming.ASRProgram{Name: "rtfs-voice-input-ha", Version: version, Installed: true}
	ha.SetVAD(wyoming.VADAlways)
	got := status(context.Background(), serveInfo(t, ha))
	if got["ok"] != true || got["vad"] != wyoming.VADAlways || got["name"] != "rtfs-voice-input-ha" || got["streaming"] != false {
		t.Errorf("可用的 daemon：got %v", got)
	}

	old := ha
	old.Version = "0.0.0-old"
	got = status(context.Background(), serveInfo(t, old))
	if got["ok"] != false || !strings.Contains(got["error"].(string), "重啟服務") {
		t.Errorf("版本不符要算不能用並提示重啟：got %v", got)
	}

	l, err := new(net.ListenConfig).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	uri := "tcp://" + l.Addr().String()
	_ = l.Close()
	got = status(context.Background(), uri)
	if got["ok"] != false || !strings.Contains(got["error"].(string), "連不到") {
		t.Errorf("連不上：got %v", got)
	}
}

// optional 的 daemon 還沒有辦法要求它開 VAD，listen --vad 接受的話會一直錄下去。
func TestListenVADNeedsAlways(t *testing.T) {
	for m, ok := range map[wyoming.VADMode]bool{wyoming.VADNever: false, wyoming.VADOptional: false, wyoming.VADAlways: true} {
		var p wyoming.ASRProgram
		p.SetVAD(m)
		if err := checkVAD(p); (err == nil) != ok {
			t.Errorf("%s: got %v", m, err)
		}
	}
}

// rtfs 靠 autostop 知道按住說話可能被提前結束（例如 HA STT v2），才能提示使用者；
// 不會自己停的 daemon 不能讓 rtfs 以為會。
func TestRecordingAutostop(t *testing.T) {
	for m, want := range map[wyoming.VADMode]bool{wyoming.VADNever: false, wyoming.VADOptional: false, wyoming.VADAlways: true} {
		var p wyoming.ASRProgram
		p.SetVAD(m)
		if got := recordingEvent(p); got["event"] != "recording" || got["autostop"] != want {
			t.Errorf("%s: got %v", m, got)
		}
	}
}
