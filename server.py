#!/usr/bin/env python3
"""
高精度网络对时 + 开售倒计时提醒工具 - 本地 NTP 同步服务（零第三方依赖）
支持 Windows 本机及同一局域网下的安卓手机访问。
"""

from __future__ import annotations

import json
import os
import socket
import struct
import threading
import time
import webbrowser
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any

PORT = int(os.environ.get("COUNTDOWN_PORT", "8765"))
BASE_DIR = Path(__file__).resolve().parent

NTP_EPOCH_DELTA = 2208988800  # 1900-01-01 to 1970-01-01 in seconds
NTP_SERVERS = [
    ("ntp.aliyun.com", "阿里云 NTP"),
    ("ntp.tencent.com", "腾讯云 NTP"),
    ("cn.pool.ntp.org", "中国 NTP Pool"),
    ("time.windows.com", "Windows NTP"),
]


def query_sntp(host: str, timeout: float = 2.0) -> dict[str, Any]:
    """Perform an SNTP (RFC 4330) query using 4-timestamp offset calculation."""
    packet = bytearray(48)
    packet[0] = 0x23  # LI=0, VN=4, Mode=3 (client)

    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
        sock.settimeout(timeout)
        t1_wall = time.time()
        t1_mono = time.perf_counter()
        sock.sendto(packet, (host, 123))
        data, _ = sock.recvfrom(1024)
        t4_mono = time.perf_counter()

    if len(data) < 48:
        raise ValueError("Invalid NTP response length")

    rtt = t4_mono - t1_mono
    t4_wall = t1_wall + rtt

    unpacked = struct.unpack("!12I", data[:48])
    recv_sec, recv_frac = unpacked[8], unpacked[9]
    tx_sec, tx_frac = unpacked[10], unpacked[11]

    t2 = (recv_sec - NTP_EPOCH_DELTA) + (recv_frac / 2**32)
    t3 = (tx_sec - NTP_EPOCH_DELTA) + (tx_frac / 2**32)

    offset = ((t2 - t1_wall) + (t3 - t4_wall)) / 2.0
    server_time_at_t4 = t4_wall + offset

    return {
        "host": host,
        "offset_ms": round(offset * 1000.0, 2),
        "rtt_ms": round(rtt * 1000.0, 2),
        "server_epoch_ms": round(server_time_at_t4 * 1000.0, 2),
        "local_epoch_ms": round(t4_wall * 1000.0, 2),
    }


def query_best_ntp() -> dict[str, Any]:
    """Query NTP servers in order and return the first healthy result (best of 2 samples)."""
    errors: list[str] = []
    for host, label in NTP_SERVERS:
        samples: list[dict[str, Any]] = []
        for _ in range(2):
            try:
                samples.append(query_sntp(host, timeout=1.8))
            except Exception as exc:  # noqa: BLE001
                errors.append(f"{host}: {exc}")
                break
        if samples:
            best = min(samples, key=lambda item: item["rtt_ms"])
            best["label"] = label
            best["source"] = "sntp"
            return best

    # Fallback to local clock if offline
    now_ms = round(time.time() * 1000.0, 2)
    return {
        "host": "local",
        "label": "本机时钟（离线回退）",
        "source": "local",
        "offset_ms": 0.0,
        "rtt_ms": 0.0,
        "server_epoch_ms": now_ms,
        "local_epoch_ms": now_ms,
        "errors": errors,
    }


def get_lan_ips() -> list[str]:
    ips: list[str] = []
    try:
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
            s.connect(("223.5.5.5", 80))
            primary = s.getsockname()[0]
            if primary and not primary.startswith("127."):
                ips.append(primary)
    except OSError:
        pass

    try:
        for info in socket.getaddrinfo(socket.gethostname(), None, socket.AF_INET):
            ip = info[4][0]
            if ip and not ip.startswith("127.") and ip not in ips:
                ips.append(ip)
    except OSError:
        pass
    return ips


class CountdownHandler(SimpleHTTPRequestHandler):
    def __init__(self, *args: Any, **kwargs: Any) -> None:
        super().__init__(*args, directory=str(BASE_DIR), **kwargs)

    def end_headers(self) -> None:
        self.send_header("Cache-Control", "no-store")
        self.send_header("Access-Control-Allow-Origin", "*")
        super().end_headers()

    def do_GET(self) -> None:  # noqa: N802
        if self.path.startswith("/api/ntp"):
            t_recv = time.perf_counter()
            result = query_best_ntp()
            # Compensate for any tiny processing time before sending
            result["server_now_ms"] = round(
                (time.time() * 1000.0) + result["offset_ms"], 2
            )
            result["processing_ms"] = round((time.perf_counter() - t_recv) * 1000.0, 2)
            self._send_json(result)
            return

        if self.path.startswith("/api/info"):
            lan_ips = get_lan_ips()
            self._send_json(
                {
                    "port": PORT,
                    "local_url": f"http://127.0.0.1:{PORT}",
                    "lan_urls": [f"http://{ip}:{PORT}" for ip in lan_ips],
                }
            )
            return

        super().do_GET()

    def _send_json(self, payload: dict[str, Any], status: int = 200) -> None:
        body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, format: str, *args: Any) -> None:  # noqa: A002
        # Keep console clean
        return


def main() -> None:
    server = ThreadingHTTPServer(("0.0.0.0", PORT), CountdownHandler)
    lan_ips = get_lan_ips()
    local_url = f"http://127.0.0.1:{PORT}"

    print("=" * 56)
    print("  高精度网络对时 + 开售倒计时提醒服务 已启动")
    print("=" * 56)
    print(f"  Windows 本机访问 : {local_url}")
    if lan_ips:
        for ip in lan_ips:
            print(f"  安卓手机同Wi-Fi访问: http://{ip}:{PORT}")
    else:
        print("  未检测到局域网 IP，请确认 Wi-Fi 连接")
    print("-" * 56)
    print("  提示：保持此窗口开启以提供毫秒级 UDP NTP 对时。")
    print("  按 Ctrl+C 可停止服务。")
    print("=" * 56)

    if os.environ.get("COUNTDOWN_NO_BROWSER") != "1":
        threading.Timer(0.6, lambda: webbrowser.open(local_url)).start()

    try:
        server.serve_forever()
    except KeyboardInterrupt:
        print("\n服务已停止。")
    finally:
        server.server_close()


if __name__ == "__main__":
    main()
