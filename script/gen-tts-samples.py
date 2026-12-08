"""用 HA Cloud TTS 產生測試音檔（16 kHz、16-bit、單聲道 wav）與正確答案 expected.tsv。

需要 ffmpeg；HA 的網址與 token 讀 ~/.config/rtfs-voice-input/config.yaml。
用法：python3 script/gen-tts-samples.py
"""
import os, subprocess, sys
sys.path.insert(0, os.path.dirname(__file__))
from ha_api import call

OUT = os.path.expanduser("~/.local/share/rtfs-voice-input/samples/tts")
SENTENCES = {
    "teams": "打開 Teams",
    "drum": "我要練鼓了",
    "kevin": "Kevin，我跟你說喔",
    "firefox": "幫我搜尋 Firefox 的設定",
    "meeting": "明天下午三點提醒我開會",
    "merge": "把這個 PR merge 到 master branch",
    "nightmarket": "今天天氣很好，我們晚上去夜市吃東西吧",
    "vscode": "開啟 VS Code 然後執行 npm install",
}
VOICES = ["HsiaoChenNeural", "YunJheNeural"]

os.makedirs(OUT, exist_ok=True)
rows = []
for name, text in SENTENCES.items():
    for voice in VOICES:
        res = call("POST", "/api/tts_get_url", {"engine_id": "tts.home_assistant_cloud",
            "message": text, "language": "zh-TW", "options": {"voice": voice}})
        audio = call("GET", res["path"], raw=True)
        wav = f"{name}-{voice}.wav"
        subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-i", "-", "-ar", "16000", "-ac", "1",
                        "-c:a", "pcm_s16le", os.path.join(OUT, wav)], input=audio, check=True)
        rows.append(f"{wav}\t{text}")
        print(wav)
open(os.path.join(OUT, "expected.tsv"), "w").write("\n".join(rows) + "\n")
