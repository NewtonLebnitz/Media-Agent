"""Exercise a checked-in Go package through the offline terminal, never on the host."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile


def check(program, project, home, modules):
    env = dict(os.environ)
    env.pop("MEDIA_CODE_GO_DOWNLOADS", None)
    if modules is not None:
        env["MEDIA_CODE_GO_DOWNLOADS"] = str(modules)
    command = "go test ./internal/picore -run TestCopyNavigationAndFormatting"
    request = dict(id="target", type="bash", command=command, excludeFromContext=True)
    proc = subprocess.run(
        [str(program), "--offline", "--no-session", "--home", str(home), "--mode",
         "rpc", "--rpc-commands", "test"],
        cwd=project, env=env, input=json.dumps(request) + "\n", text=True,
        encoding="utf8", capture_output=True, timeout=145, check=True,
    )
    events = [json.loads(line) for line in proc.stdout.splitlines()]
    reply, = [e for e in events if e.get("id") == "target"]
    assert reply["success"], reply
    result = reply["data"]
    assert not result["cancelled"] and not result["truncated"], result
    # The runner turns Go compiler text into PR errors, even for an expected
    # refusal. Assertions retain the full diagnostic on unexpected outcomes.
    print(result["output"].partition("\n")[0])
    return result


if __name__ == "__main__":
    program = Path(sys.argv[1]).resolve(strict=True)
    modules = Path(sys.argv[2]).resolve(strict=True)
    project = Path(__file__).resolve().parents[1]
    originals = {f: f.read_bytes() for f in (project / "go.mod", project / "go.sum")}
    with tempfile.TemporaryDirectory() as folder:
        home = Path(folder)
        cold = check(program, project, home, None)
        assert cold["exitCode"] != 0 and "TESTS PASSED" not in cold["output"], cold
        assert "module lookup disabled by GOPROXY=off" in cold["output"], cold
        assert "FAILED OR INCOMPLETE" in cold["output"], cold
        print("Expected refusal verified. Module lookup is disabled without a bundle.")

        # Exercise the Go tool's integrity check without touching the source cache.
        broken = home / "broken"
        prefix = Path("github.com/rivo/uniseg/@v/v0.4.7")
        for ext in (".mod", ".zip"):
            rel = Path(str(prefix) + ext)
            (broken / rel).parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(modules / rel, broken / rel)
        with (broken / (str(prefix) + ".mod")).open("ab") as f:
            f.write(b"\n// changed for the negative check\n")
        invalid = check(program, project, home, broken)
        assert invalid["exitCode"] != 0 and "checksum mismatch" in invalid["output"], invalid

        assert "FAILED OR INCOMPLETE" in invalid["output"], invalid
        print("Expected refusal verified. Go detected a checksum mismatch.")

        warm = check(program, project, home, modules)
        assert warm["exitCode"] == 0 and "TESTS PASSED (1 passed)" in warm["output"], warm
        assert "--- PASS: TestCopyNavigationAndFormatting " in warm["output"], warm
        print("TestCopyNavigationAndFormatting passed with the verified bundle.")
    assert all(f.read_bytes() == data for f, data in originals.items())
    print("Verified the same focused test without and with a read-only offline module set.")
