// Package daemon 是各種 Go daemon 共用的部分：取得 socket、接受連線。
package daemon

import (
	"context"
	"errors"
	"log/slog"
	"net"

	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// Listen 照 uri 自己 bind。daemon 是登入時就啟動的常駐服務，
// 不用 systemd socket activation（理由見 INTENT.md「daemon 的啟用方式」）。
func Listen(ctx context.Context, uri string) (net.Listener, error) {
	host, err := wyoming.ParseURI(uri)
	if err != nil {
		return nil, err
	}
	var lc net.ListenConfig
	return lc.Listen(ctx, "tcp", host)
}

// Serve 接受連線，每條連線交給 handle 處理，直到 ctx 結束。
func Serve(ctx context.Context, l net.Listener, log *slog.Logger, handle func(context.Context, net.Conn)) error {
	go func() {
		<-ctx.Done()
		_ = l.Close() // 讓 Accept 返回
	}()
	log.Info("開始接受連線", "addr", l.Addr().String())
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil //nolint:nilerr // listener 是我們在 ctx 結束時關掉的，屬於正常結束
			}
			return err
		}
		go handle(ctx, conn)
	}
}
