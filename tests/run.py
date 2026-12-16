"""Serial self-test of an isolated source copy. No network downloads or personal media."""
import argparse
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time
import wave

ROOT = Path(__file__).resolve().parents[1]
QUICK = ("library_intent", "deep_known", "evidence", "handoff", "images_smoke", "library_web")
MORE = ("projects", "queue_guard", "library_legacy", "library_race", "library_limits",
        "library_safety", "library_recovery", "library_abort", "edition_preview",
        "edition_upgrade", "editions", "works", "selection_race", "incident_jobs",
        "incident_recovery", "incident_journal")


def check(args):
    run = args.only or (QUICK + MORE if args.full else QUICK)
    if not __debug__ or os.environ.get("PYTHONOPTIMIZE"):
        raise SystemExit("Run without optimization. Tests require assertions.")
    lab = ROOT / ".runtime" / "test-runs"
    if lab.resolve() != lab:
        raise SystemExit("Refusing redirected test directory.")
    lab.mkdir(parents=True, exist_ok=True)
    failed = []
    with tempfile.TemporaryDirectory(dir=lab, prefix="source-") as name:
        copy = Path(name)
        for directory in ("media_agent", "tests"):
            shutil.copytree(ROOT / directory, copy / directory,
                            ignore=shutil.ignore_patterns("__pycache__", "*.wav", "*.pyc"))
        # Old test filenames are compatibility labels. The 400 Hz reference tone lets gain tests distinguish branches.
        for filename, frames in (("mandarin.wav", 89472), ("jfk.wav", 176000)):
            with wave.open(str(copy / "tests" / filename), "wb") as sound:
                sound.setparams((1, 2, 16000, frames, "NONE", "not compressed"))
                import math
                import struct
                period = b"".join(struct.pack("<h", round(4000*math.sin(i*math.pi/20))) for i in range(40))
                sound.writeframes((period * (frames//40 + 1))[:2 * frames])
        env = os.environ.copy()
        env.pop("CODEX_THREAD_ID", None)
        env.update(TEMP=name, TMP=name, PYTHONNOUSERSITE="1", PYTHONUTF8="1",
                   PYTHONDONTWRITEBYTECODE="1", OPENCV_FOR_THREADS_NUM="1",
                   MAGICK_TEMPORARY_PATH=name, MAGICK_THREAD_LIMIT="1", OPENBLAS_NUM_THREADS="1",
                   OMP_NUM_THREADS="1", NO_PROXY="localhost,127.0.0.1",
                   XDG_CACHE_HOME=name, XDG_CONFIG_HOME=name)
        for test in run:
            start = time.monotonic()
            cmd = [sys.executable, "-B", str(copy / "tests" / (test + ".py"))]
            p = subprocess.run(cmd, cwd=copy, env=env, capture_output=True, encoding="utf8", errors="replace")
            print("PASS" if not p.returncode else "FAIL", test, round(time.monotonic() - start, 2), flush=True)
            if p.returncode:
                print(p.stderr[-1600:], flush=True)
                failed.append(test)
    if failed:
        raise SystemExit("Failed: " + ", ".join(failed))
    print(f"{len(run)} groups passed")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--full", action="store_true")
    mode.add_argument("--only", choices=QUICK + MORE, nargs="+")
    check(parser.parse_args())
