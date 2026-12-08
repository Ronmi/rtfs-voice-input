package main

import (
	"context"
	"io"
	"sync"
	"time"

	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// pacedReader 讓音訊照實際時間流出：讀到第 n 個位元組時，至少已經過了
// 這些音訊的長度。用來模擬麥克風。
type pacedReader struct {
	ctx   context.Context
	r     io.Reader
	start time.Time
	read  int64
}

func newPacedReader(ctx context.Context, r io.Reader) *pacedReader {
	return &pacedReader{ctx: ctx, r: r, start: time.Now()}
}

const bytesPerSecond = wyoming.Rate * wyoming.Width * wyoming.Channels

func (p *pacedReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.read += int64(n)
	due := p.start.Add(time.Duration(p.read) * time.Second / bytesPerSecond)
	if wait := time.Until(due); wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-t.C:
		case <-p.ctx.Done():
			return n, p.ctx.Err()
		}
	}
	return n, err
}

// firstReader 在第一次讀到資料時呼叫 fn（只呼叫一次，在資料交出去之前）。
type firstReader struct {
	r    io.Reader
	fn   func()
	once sync.Once
}

func onFirstRead(r io.Reader, fn func()) io.Reader { return &firstReader{r: r, fn: fn} }

func (f *firstReader) Read(b []byte) (int, error) {
	n, err := f.r.Read(b)
	if n > 0 {
		f.once.Do(f.fn)
	}
	return n, err
}
