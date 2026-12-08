"""從 rtfs-voice-input 的設定檔讀 HA 網址與 token，呼叫 HA API（token 不輸出）。

直接執行時列出 HA 上的 STT／TTS entity。設定檔只支援 key: value 的簡單格式。
"""
import json, os, sys, urllib.request

def conf():
    c = {}
    for line in open(os.path.expanduser("~/.config/rtfs-voice-input/config.yaml")):
        k, _, v = line.partition(":")
        if v:
            c[k.strip()] = v.strip()
    return c

def call(method, path, body=None, raw=False):
    c = conf()
    req = urllib.request.Request(c["ha-url"].rstrip("/") + path, method=method,
        data=None if body is None else json.dumps(body).encode(),
        headers={"Authorization": "Bearer " + c["ha-token"], "Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=30) as r:
        data = r.read()
    return data if raw else json.loads(data)

if __name__ == "__main__":
    states = call("GET", "/api/states")
    for s in states:
        if s["entity_id"].startswith(("tts.", "stt.")):
            print(s["entity_id"], json.dumps(s["attributes"], ensure_ascii=False)[:200])
