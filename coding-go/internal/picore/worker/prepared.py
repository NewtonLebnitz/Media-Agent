"""Optional Linux operator template for a reviewed, pure Go snapshot. No credentials."""
import ctypes as c
import errno
import fcntl
import gzip
import json
import os
import pathlib
import re
import resource
import shutil
import subprocess
import sys
import tempfile

P = pathlib.Path
BASE = P(__file__).resolve().parent.parent
LAB = BASE / "review"
UID = int("@UID@")
SDK = BASE / "tools/go"


def need(ok):
    if not ok:
        raise RuntimeError("check setup failed")


def child(root, argv):
    # Nothing from the SSH environment is inherited by the Go process.
    lib = c.CDLL("libseccomp.so.2")
    libc = c.CDLL(None)
    lib.seccomp_init.restype = c.c_void_p
    lib.seccomp_rule_add.argtypes = [c.c_void_p, c.c_uint32, c.c_int, c.c_uint]
    lib.seccomp_load.argtypes = [c.c_void_p]
    ctx = lib.seccomp_init(0x7fff0000)
    need(ctx)
    for name in ("socket","socketpair","ptrace","process_vm_readv","process_vm_writev",
                 "io_uring_setup","bpf","perf_event_open","keyctl","setsid","setpgid"):
        nr = lib.seccomp_syscall_resolve_name(name.encode())
        need(nr >= 0 and lib.seccomp_rule_add(ctx, 0x50000 | errno.EPERM, nr, 0) == 0)
    need(libc.prctl(38, 1, 0, 0, 0) == 0)  # PR_SET_NO_NEW_PRIVS
    os.chroot(root)
    os.chdir("/work")
    os.setgroups([])
    os.setgid(UID)
    os.setuid(UID)
    need(os.getresuid() == (UID, UID, UID) and os.getresgid() == (UID, UID, UID))
    for kind, n in [(resource.RLIMIT_CPU, 96), (resource.RLIMIT_NOFILE, 128),
                    (resource.RLIMIT_NPROC, 64), (resource.RLIMIT_CORE, 0),
                    (resource.RLIMIT_FSIZE, 100 << 20)]:
        resource.setrlimit(kind, (n, n))
    need(lib.seccomp_load(ctx) == 0)
    os.execve("/sdk/bin/go", argv, dict(
        HOME="/tmp", TMPDIR="/tmp", GOCACHE="/tmp/cache", GOPATH="/tmp/gopath",
        GOENV="off", GOWORK="off", GOFLAGS="-mod=vendor -buildvcs=false",
        PATH="/sdk/bin", GOROOT="/sdk", CGO_ENABLED="0", GOSUMDB="off",
        GOMAXPROCS="1", GOMEMLIMIT="112MiB", GOPROXY="off", GOTOOLCHAIN="local",
        GOTELEMETRY="off", GOVCS="*:off", LANG="C.UTF-8"))


def indexed_request(data):
    import hashlib
    req = json.loads(data)
    need(set(req) == {"base", "changes", "op", "target", "focus"})
    folder = P(__file__).resolve().parent
    root = folder / "upstream"
    manifest = (folder / "bundle.json").read_bytes()
    need(hashlib.sha256(manifest).hexdigest() == "@BUNDLE@")
    meta = json.loads(manifest)
    need(req["base"] == meta["Base"])
    visible = set(meta["Visible"])
    known = meta["Files"]
    actual = {}
    need(root.is_dir() and not root.is_symlink())
    for path in root.rglob("*"):
        need(not path.is_symlink())
        if path.is_file():
            need(path.stat().st_nlink == 1)
            actual[path.relative_to(root).as_posix()] = hashlib.sha256(path.read_bytes()).hexdigest()
        else:
            need(path.is_dir())
    need(actual == known)
    need(visible.issubset(known))
    delta = req.pop("changes")
    need(type(delta) is dict and len(delta) <= 512)
    folded = {n.casefold(): n for n in known}
    size = 0
    for n, v in delta.items():
        need(type(v) is str and len(v.encode()) <= 256 << 10)
        size += len(v.encode())
        need(size <= 4 << 20)
        need(re.fullmatch(r"(?:[A-Za-z0-9_+-][A-Za-z0-9_+.-]*/)*[A-Za-z0-9_+-][A-Za-z0-9_+.-]*\.go", n))
        need(len(n) <= 300 and n.count("/") <= 16)
        need(all(part.casefold() not in ("vendor", "node_modules") for part in n.split("/")))
        need(folded.setdefault(n.casefold(), n) == n)
        if n in known:
            need(n in visible and not n.lower().endswith("_test.go"))
    req["files"] = delta
    print("verified " + hashlib.sha256(data).hexdigest(), flush=True)
    return req


def execute(req):
    files, op, target, focus = (req[k] for k in ("files","op","target","focus"))
    need(0 <= len(files) <= 512 and sum(len(x.encode()) for x in files.values()) <= 128 << 20)
    need(re.fullmatch(r"\.(?:/[a-zA-Z0-9_+-]+)*(?:/\.\.\.)?", target))
    need(focus == "-" or re.fullmatch("Test[A-Za-z0-9_]+", focus))
    need(op in ("test","build") and os.getuid() == 0 and LAB.resolve() == LAB)
    argv = ["go", op, "-p=1"]
    if op == "test":
        argv += ["-count=1", "-timeout=85s", "-json", "-parallel=1"]
        if focus != "-":
            argv += ["-run", "^" + focus + "$"]
    else:
        argv += ["-o", "/tmp/output/"]
    argv += [target]
    os.umask(0o077)
    need((LAB / "seed").is_dir())
    with open(LAB / "lock", "a") as lock, tempfile.TemporaryDirectory(dir=LAB) as name:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        root = P(name)
        work = root / "work"
        temp = root / "tmp"
        shutil.copytree(P(__file__).resolve().parent / "upstream",work)
        for path, body in files.items():
            need(len(path)<=300 and all(x not in ("",".","..") for x in path.split("/")))
            need(len(body.encode()) <= 2 << 20)
            dest = work / path
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_text(body, encoding="utf8")
            dest.chmod(0o444)
        for d, _, _ in os.walk(work):
            os.chmod(d, 0o555)
        subprocess.run(["/bin/cp","-al",str(SDK),str(root / "sdk")], check=True)
        temp.mkdir()
        (temp / "output").mkdir()
        mode = temp / ".config/go/telemetry/mode"
        mode.parent.mkdir(parents=True)
        mode.write_text("off\n", encoding="ascii")
        cache = P(__file__).resolve().parent/"trusted-cache"
        cold = not cache.exists()
        if cold:
            need(not files and op == "test" and target == "./..." and focus == "-")
            shutil.copytree(LAB / "seed", temp / "cache")
        else:
            shutil.copytree(cache, temp / "cache")
        for p in [temp, *temp.rglob("*")]:
            os.chown(p, UID, UID)
        (root / "dev").mkdir()
        (root / "dev").chmod(0o555)
        # No device nodes on the host. An empty disposable file is enough for these tests.
        null = root / "dev/null"
        null.touch()
        os.chown(null, UID, UID)
        root.chmod(0o755)
        for f in work.rglob("*"):
            if f.is_file():
                f.chmod(0o444)
        raw = tempfile.TemporaryFile(dir=LAB) if op=="test" else None
        pid = os.fork()
        if pid == 0:
            try:
                if raw is not None:
                    os.dup2(raw.fileno(),1)
                os.closerange(3,65536)
                child(root, argv)
            except BaseException as e:
                print("Runner failed:", e, file=sys.stderr, flush=True)
                os._exit(125)
        rc = os.waitstatus_to_exitcode(os.waitpid(pid,0)[1])
        if raw is not None:
            need(0 < raw.tell() <= 24 << 20)
            raw.seek(0)
        if cold and rc == 0:
            # Only pristine compilations can seed later runs. Never promote
            # caches from a patch, build, focused test or a failed run.
            need(not (temp / "cache").is_symlink())
            shutil.copytree(temp / "cache", root / "seed", symlinks=True)
            for item in (root / "seed").rglob("*"):
                need(not item.is_symlink() and (item.is_file() or item.is_dir()))
            (root / "seed").rename(cache)
        with gzip.GzipFile(fileobj=sys.stdout.buffer, mode="wb", compresslevel=3) as sink:
            if raw is not None:
                shutil.copyfileobj(raw, sink)
                raw.close()
        return rc if rc >= 0 else 125


if __name__ == "__main__":
    try:
        data = sys.stdin.buffer.read((26 << 20) + 1)
        need(len(data) <= 26 << 20)
        result = execute(indexed_request(data))
    except Exception:
        print("Worker rejected this check", file=sys.stderr)
        result = 125
    sys.exit(result)
