"""Offline smoke test of a real terminal on a temporary text project."""
import os
import pathlib
import subprocess
import sys
import tempfile
import time

PROGRAM = pathlib.Path(sys.argv[1]).resolve()


def smoke(work, home):
    args = [str(PROGRAM), "--home", str(home)]
    result = subprocess.run([*args, "--demo"], cwd=work, check=True, capture_output=True, timeout=30)
    assert b"Verified: 2 changes" in result.stdout
    result = subprocess.run([*args, "-p", "/files"], cwd=work, check=True, capture_output=True, timeout=15)
    assert "说明.md" in result.stdout.decode() and b"ignored" not in result.stdout
    result = subprocess.run([*args, "-p", "/apply"], cwd=work, capture_output=True, timeout=15)
    assert result.returncode != 0
    result = subprocess.run([*args, "--live", "-p", "hello"], cwd=work, stdin=subprocess.DEVNULL, capture_output=True, timeout=15)
    assert result.returncode != 0 and b"interactive terminal" in result.stderr
    print("Offline demo, Unicode discovery and non-interactive apply/live guards passed")
    if sys.platform != "linux":
        return

    import pty
    import select

    master, slave = pty.openpty()
    child = subprocess.Popen(args, cwd=work, stdin=slave, stdout=slave, stderr=slave)
    os.close(slave)

    def send(text):
        os.write(master, (text + "\r").encode())

    def wait(text):
        end = time.monotonic() + 12
        got = bytearray()
        while time.monotonic() < end:
            if select.select([master], [], [], 0.25)[0]:
                got.extend(os.read(master, 65536))
                if text.encode() in got:
                    return
        raise AssertionError((text, got[-600:]))

    try:
        wait("Offline")
        send("/read 说明.md")
        wait("Original text")
        send("/edit 说明.md :: Original :: Revised")
        wait('+ "Revised text"')
        send("/write extra.txt :: 新文件")
        wait('[2] 说明.md')
        send("/select 2")
        wait('+ "Revised text"')
        assert (work / "说明.md").read_text() == "Original text"
        send("应用")
        wait("Applied and read back")
        assert (work / "说明.md").read_text() == "Revised text"
        assert not (work / "extra.txt").exists()
        os.write(master, b"\x1b")
        wait("Stopped.")
        send("/quit")
        assert child.wait(timeout=10) == 0
    finally:
        if child.poll() is None:
            child.kill()
            child.wait(timeout=10)
        os.close(master)
    subprocess.run([*args, "-p", "/session"], cwd=work, check=True, capture_output=True, timeout=10)
    resumed = subprocess.run([*args, "-c"], cwd=work, input=b"/diff\n/quit\n", capture_output=True, timeout=10, check=True)
    assert b"extra.txt" in resumed.stderr and "说明.md" not in resumed.stderr.decode()
    print("Terminal edit, create, selection, apply, Escape and project-local continue passed")


with tempfile.TemporaryDirectory() as tmp:
    base = pathlib.Path(tmp)
    project = base / "work"
    project.mkdir()
    (project / "说明.md").write_text("Original text", encoding="utf8")
    (project / ".ignored").write_text("excluded", encoding="utf8")
    smoke(project, base / "private")
