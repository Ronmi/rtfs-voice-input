#!/bin/bash
# 啟動 wyoming-faster-whisper、等它就緒、用 bench.py 跑測試音檔，最後停掉 server。
# 用法：script/fwbench.sh PORT [wyoming-faster-whisper 的參數...]
# 例如：script/fwbench.sh 10307 --stt-library faster-whisper --model small-int8 --language zh --cpu-threads 2
# 環境變數：RVI（rtfs-voice-input 執行檔，預設 rtfs-voice-input）、
#           SAMPLES（測試音檔目錄，預設 ~/.local/share/rtfs-voice-input/samples/tts）、
#           REALTIME=1（照實際說話的速度送出，量放開按鍵後的等待時間）
set -e
B=~/.local/share/rtfs-voice-input
RVI=${RVI:-rtfs-voice-input}
SAMPLES=${SAMPLES:-$B/samples/tts}
p=$1; shift
log=$(mktemp)
"$B/venvs/wyoming-faster-whisper/bin/wyoming-faster-whisper" --uri "tcp://127.0.0.1:$p" --data-dir "$B/models" "$@" > "$log" 2>&1 &
pid=$!
trap 'kill $pid 2>/dev/null; wait $pid 2>/dev/null; rm -f "$log"' EXIT
for _ in $(seq 1 600); do
	ss -ltn | grep -q "127.0.0.1:$p " && break
	kill -0 $pid 2>/dev/null || { cat "$log"; exit 1; }
	sleep 1
done
python3 -I "$(dirname "$0")/bench.py" ${REALTIME:+--realtime} "$RVI" "tcp://127.0.0.1:$p" "$SAMPLES"
echo "RSS: $(( $(ps -o rss= -p $pid) / 1024 )) MB"
