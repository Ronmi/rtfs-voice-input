package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
)

// recorder 用 pw-record 錄下 16 kHz、16-bit、單聲道的原始 PCM。
// Read 只有在呼叫過 Stop 之後才回傳 io.EOF；pw-record 自己結束時回傳錯誤。
type recorder struct {
	cmd      *exec.Cmd
	out      io.ReadCloser
	stderr   bytes.Buffer
	stopped  atomic.Bool
	waitOnce sync.Once
	waitErr  error
}

func startRecorder(ctx context.Context) (*recorder, error) {
	r := &recorder{}
	r.cmd = exec.CommandContext(ctx, "pw-record", "--raw", "--rate", "16000", "--channels", "1", "--format", "s16", "-")
	r.cmd.Stderr = &r.stderr
	out, err := r.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	r.out = out
	if err := r.cmd.Start(); err != nil {
		return nil, fmt.Errorf("無法啟動 pw-record：%w", err)
	}
	return r, nil
}

func (r *recorder) Read(p []byte) (int, error) {
	n, err := r.out.Read(p)
	if err == io.EOF && !r.stopped.Load() {
		r.wait()
		msg := strings.TrimSpace(r.stderr.String())
		if msg == "" {
			msg = fmt.Sprint(r.waitErr)
		}
		return n, fmt.Errorf("錄音意外結束：%s", msg)
	}
	return n, err
}

// Stop 結束錄音；已錄到的資料仍可讀完。
func (r *recorder) Stop() {
	r.stopped.Store(true)
	_ = r.cmd.Process.Signal(os.Interrupt) // 已經結束的話也沒關係
}

// Close 確保 pw-record 已結束。
func (r *recorder) Close() {
	r.stopped.Store(true)
	_ = r.cmd.Process.Kill() // 已經結束的話也沒關係
	r.wait()
}

func (r *recorder) wait() {
	r.waitOnce.Do(func() { r.waitErr = r.cmd.Wait() })
}
