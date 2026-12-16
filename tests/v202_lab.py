"""Small CLI harness. Never inject a test identity into the desktop workspace."""
import json
import subprocess
import sys
from pathlib import Path

from lab import stage, env_for, test_root


class Lab:
    def __init__(self, directory):
        self.root = Path(directory).resolve()
        self.cli = stage(self.root)
        self.ok = self.blocked = 0

    def run(self, thread, *args, refusal=None):
        assert self.root.parent == test_root() and self.root.name.startswith("test-")
        p = subprocess.run([*self.cli, *map(str, args)], env=env_for(thread), cwd=self.root,
                           capture_output=True, encoding="utf-8", timeout=90)
        if refusal:
            assert p.returncode and refusal in p.stderr and "Traceback" not in p.stderr, (args, p.stderr, p.stdout[:300])
            self.blocked += 1
            return
        assert p.returncode == 0, (args, p.stderr)
        self.ok += 1
        return json.loads(p.stdout)

    def inject(self, thread, body, code):
        assert self.root.parent == test_root() and self.root.name.startswith("test-")
        setup = """
import sys, os, shutil
from pathlib import Path
sys.path.insert(0,str(Path.cwd()/'media_agent'))
import registry as r
if r.ROOT != Path.cwd() or not r.ROOT.name.startswith("test-"):
    raise RuntimeError("Disposable CLI required")
with r.connection() as db:
    project,_=r.require(db,r.thread_key(),"@")
"""
        p = subprocess.run([sys.executable, "-B", "-X", "utf8", "-c", setup + body], cwd=self.root,
                           env=env_for(thread), capture_output=True, encoding="utf-8", timeout=15)
        assert p.returncode == code, (p.stdout, p.stderr)
