"""用 rtfs-voice-input transcribe 跑一組測試音檔，輸出辨識結果與耗時。

用法：bench.py [--realtime] BIN URI SAMPLE_DIR [LANGUAGE]
SAMPLE_DIR 裡要有 expected.tsv（每行「檔名<Tab>正確答案」）。
--realtime：照實際說話的速度送出音訊，耗時改成「音訊送完之後還要等多久」，
也就是放開按鍵後的等待時間；串流後端要用這個模式才量得準。
不是 16 kHz、16-bit、單聲道的 wav 會先用 ffmpeg 轉成暫存檔（不動原始檔），
轉檔時間不算在耗時裡。
要帶 intent 時設環境變數 RTFS_VOICE_INPUT_INTENT（例如 launcher），transcribe 會讀取。
雲端後端怕碰到每分鐘的請求上限（429）時設 BENCH_DELAY（秒），每句之間先等一下，不算在耗時裡。
"""
import json, os, subprocess, sys, tempfile, time, wave

def standard(path):
    with wave.open(path) as w:
        return w.getframerate() == 16000 and w.getsampwidth() == 2 and w.getnchannels() == 1

def duration(path):
    with wave.open(path) as w:
        return w.getnframes() / w.getframerate()

args = sys.argv[1:]
realtime = args[:1] == ["--realtime"]
if realtime:
    args = args[1:]
bin_, uri, d = args[:3]
lang = args[3] if len(args) > 3 else ""
total = 0.0
delay = float(os.environ.get("BENCH_DELAY", "0"))
with tempfile.TemporaryDirectory() as tmp:
    for n, line in enumerate(open(os.path.join(d, "expected.tsv")), 1):
        if not line.strip():
            continue
        if "\t" not in line:
            sys.exit(f"expected.tsv 第 {n} 行沒有 Tab：{line!r}")
        wav, want = line.rstrip("\n").split("\t", 1)
        path = os.path.join(d, wav)
        if not standard(path):
            conv = os.path.join(tmp, wav)
            subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-i", path, "-ar", "16000", "-ac", "1",
                            "-c:a", "pcm_s16le", conv], check=True)
            path = conv
        cmd = [bin_, "transcribe", "--uri", uri, path] + (["--language", lang] if lang else [])
        if realtime:
            cmd.append("--realtime")
        if delay:
            time.sleep(delay)
        t = time.monotonic()
        p = subprocess.run(cmd, capture_output=True, text=True)
        dt = time.monotonic() - t
        if realtime:
            dt -= duration(path)
        total += dt
        got = "ERR " + p.stderr.strip() if p.returncode else json.loads(p.stdout.strip().splitlines()[-1])["text"]
        print(f"{dt:5.2f}s  {wav:32} {want}  →  {got}")
print(f"total {total:.1f}s")
