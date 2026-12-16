"""Short local samples. No background service, no third party monitoring package."""
import ctypes as c
import os
import shutil
import time
from ctypes import wintypes as w

from store import ROOT
from storage import RESERVE

MIB = 1024**2
THREADS = min(2, max(1, (os.cpu_count() or 2) // 4))
CPU_LIMIT = 90


class Memory(c.Structure):
    _fields_ = [("size", w.DWORD), ("load", w.DWORD), ("total", c.c_uint64),
                ("avail", c.c_uint64), ("other", c.c_uint64 * 5)]


def capacity():
    m = Memory()
    m.size = c.sizeof(m)
    if not c.windll.kernel32.GlobalMemoryStatusEx(c.byref(m)):
        raise c.WinError()
    return m.avail // MIB, shutil.disk_usage(ROOT).free


def counters():
    idle, kernel, user = (c.c_uint64() for _ in range(3))
    if not c.windll.kernel32.GetSystemTimes(c.byref(idle), c.byref(kernel), c.byref(user)):
        raise c.WinError()
    return idle.value, kernel.value + user.value


def measure():
    i, t = counters()
    time.sleep(0.16)
    j, u = counters()
    available, free = capacity()
    cpu = max(0, min(100, round(100 * (1 - (j-i) / (u-t)), 1))) if u > t else None
    return dict(cpu_percent=cpu, available_mib=available, disk_free_bytes=free)


def estimate(media=(), *, operation="", gimp=False):
    # Heuristic headroom for decoded frames, masks or filter buffers, not a peak guarantee.
    items = list(media)
    ram = 640 if gimp else 256
    seconds = 0
    pixels = 0
    for item in items:
        info = item.get("video") or item
        count = int(info.get("width", 0)) * int(info.get("height", 0))
        pixels = max(pixels, count)
        seconds += item.get("seconds", 0)
        if count:
            multiplier = 160 if operation == "cutout" else 48 if item.get("kind") == "image" else 96
            ram = max(ram, 192 + (count * multiplier + MIB-1) // MIB)
    return dict(required_mib=1024 + ram, max_pixels=pixels, input_seconds=round(seconds, 3),
                codec_threads=THREADS, heavy_limit=1, disk_reserve_bytes=RESERVE)


def assess(plan, sample):
    reasons = []
    if sample["cpu_percent"] is None or sample["cpu_percent"] >= CPU_LIMIT:
        reasons.append("cpu")
    if sample["available_mib"] < plan["required_mib"]:
        reasons.append("memory")
    if sample["disk_free_bytes"] < RESERVE:
        reasons.append("disk")
    return {**plan, **sample, "wait_for": reasons, "suggested_new_heavy": int(not reasons)}
