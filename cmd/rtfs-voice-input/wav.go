package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"

	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// readWAV 讀出 wav 檔的 PCM 資料；只接受 16 kHz、16-bit、單聲道 PCM。
func readWAV(path string) ([]byte, error) {
	b, err := os.ReadFile(path) //nolint:gosec // 讀使用者指定的檔案正是這個子指令的用途
	if err != nil {
		return nil, err
	}
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, errors.New("不是 wav 檔")
	}
	var gotFmt bool
	for p := 12; p+8 <= len(b); {
		id := string(b[p : p+4])
		size := int(binary.LittleEndian.Uint32(b[p+4 : p+8]))
		body := b[p+8 : min(p+8+size, len(b))]
		switch id {
		case "fmt ":
			if len(body) < 16 {
				return nil, errors.New("wav 的 fmt 區段不完整")
			}
			format := binary.LittleEndian.Uint16(body[0:2])
			channels := binary.LittleEndian.Uint16(body[2:4])
			rate := binary.LittleEndian.Uint32(body[4:8])
			bits := binary.LittleEndian.Uint16(body[14:16])
			if format != 1 || channels != wyoming.Channels || rate != wyoming.Rate || bits != wyoming.Width*8 {
				return nil, fmt.Errorf("wav 格式是 format=%d、%d Hz、%d-bit、%d 聲道；需要 PCM、16000 Hz、16-bit、單聲道（可用 ffmpeg -ar 16000 -ac 1 -c:a pcm_s16le 轉換）",
					format, rate, bits, channels)
			}
			gotFmt = true
		case "data":
			if !gotFmt {
				return nil, errors.New("wav 的 data 區段出現在 fmt 之前")
			}
			return body, nil
		}
		p += 8 + size + size%2
	}
	return nil, errors.New("wav 檔裡找不到 data 區段")
}
