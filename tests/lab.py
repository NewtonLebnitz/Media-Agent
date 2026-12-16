"""Stage a small CLI copy so tests cannot register chats in the user's catalog."""

import os
import shutil
import sys
from pathlib import Path
from tempfile import TemporaryDirectory


BASE = Path(__file__).resolve().parents[1]


def test_root():
    parent = BASE / ".runtime" / "test-runs"
    if parent.resolve() != parent:
        raise RuntimeError("Test directory cannot be redirected.")
    parent.mkdir(parents=True, exist_ok=True)
    return parent


def temporary():
    return TemporaryDirectory(prefix="test-", dir=test_root())


def stage(directory):
    directory = Path(directory).resolve()
    if directory.parent != test_root():
        raise RuntimeError("Invalid isolated test workspace.")
    agent = directory / "media_agent"
    shutil.copytree(BASE / "media_agent", agent, ignore=shutil.ignore_patterns("__pycache__"))
    (directory / "projects").mkdir()
    return [sys.executable, "-B", "-X", "utf8", str(agent / "cli.py")]


def env_for(thread):
    env = os.environ.copy()
    env.pop("CODEX_THREAD_ID", None)
    if thread:
        env["CODEX_THREAD_ID"] = thread
    env.update(PYTHONNOUSERSITE="1", OMP_NUM_THREADS="1", OPENBLAS_NUM_THREADS="1",
               OPENCV_FOR_THREADS_NUM="1", MAGICK_THREAD_LIMIT="1",
               TEMP=str(test_root()), TMP=str(test_root()), MAGICK_TEMPORARY_PATH=str(test_root()))
    return env
