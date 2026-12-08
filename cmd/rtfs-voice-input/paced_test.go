package main

import (
	"bytes"
	"io"
	"testing"
	"time"
)

// 串流後端要在「講完」時才拿到最後一段音訊，量出的等待時間才代表真實情況；
// 所以讀完 300 ms 的音訊至少要花 300 ms。
func TestPacedReaderTakesAudioDuration(t *testing.T) {
	audio := make([]byte, bytesPerSecond*3/10)
	start := time.Now()
	got, err := io.ReadAll(newPacedReader(t.Context(), bytes.NewReader(audio)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, audio) {
		t.Fatal("內容被改動")
	}
	if d := time.Since(start); d < 300*time.Millisecond || d > time.Second {
		t.Fatalf("花了 %s，應約為 300ms", d)
	}
}

// recording 要等真的有音訊才送，rtfs 才不會在麥克風還沒開始收音時就顯示「錄音中」；
// 而且只能送一次。
func TestOnFirstReadFiresOnceWhenDataArrives(t *testing.T) {
	pr, pw := io.Pipe()
	var calls int
	r := onFirstRead(pr, func() { calls++ })
	got := make(chan int)
	go func() {
		buf := make([]byte, 4)
		n1, _ := r.Read(buf)
		n2, _ := r.Read(buf)
		got <- n1 + n2
	}()
	time.Sleep(50 * time.Millisecond)
	if calls != 0 {
		t.Fatal("還沒有音訊就觸發了")
	}
	_, _ = pw.Write([]byte{1, 2})
	_, _ = pw.Write([]byte{3})
	if n := <-got; n != 3 || calls != 1 {
		t.Fatalf("讀到 %d bytes，觸發 %d 次", n, calls)
	}
}
