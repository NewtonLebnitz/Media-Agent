import json
import os
import shutil
import subprocess
from pathlib import Path

from store import ROOT


BATCH_CROP = """
import json
from gi.repository import Gio, Gimp
with open("crop.json", encoding="utf-8") as stream:
    x, y, width, height = json.load(stream)
mode = Gimp.RunMode.NONINTERACTIVE
image = Gimp.file_load(mode, Gio.File.new_for_path("source.png"))
assert image is not None and image.crop(width, height, x, y), "GIMP crop failed"
assert Gimp.file_save(mode, image, Gio.File.new_for_path("result.png"), None), "GIMP export failed"
"""


def executable():
    app = ROOT / ".runtime" / "tools" / "gimp-portable" / "App"
    options = [
        exe for exe in app.rglob("gimp-console-*.exe")
        if not any("arm64" in part.lower() for part in exe.relative_to(app).parts)
    ]
    return next(iter(sorted(options)), None)


def crop(image, icc, rect, output, work):
    import scheduler
    gimp = executable()
    if not gimp:
        raise ValueError("Portable GIMP is missing. Run setup.ps1 -PortableGimp.")
    profile = ROOT / ".runtime" / "gimp-profile"
    profile.mkdir(exist_ok=True)
    env = os.environ.copy()
    windows = Path(os.environ.get("WINDIR", "C:/Windows"))
    env.update({
        "GIMP3_DIRECTORY": str(profile), "XDG_CONFIG_HOME": str(profile),
        "XDG_CACHE_HOME": str(profile), "XDG_DATA_HOME": str(profile),
        "TEMP": str(work), "TMP": str(work), "GEGL_THREADS": "1",
        "PATH": os.pathsep.join(map(str, [gimp.parent, windows / "System32", windows])),
    })
    image.save(work / "source.png", icc_profile=icc)
    (work / "crop.json").write_text(json.dumps(rect), encoding="utf-8")
    (work / "edit.py").write_text(BATCH_CROP, encoding="utf-8")
    try:
        result = subprocess.run([
            str(gimp), "--new-instance", "--no-interface", "--no-fonts",
            "--no-splash", "--console-messages", "--stack-trace-mode=never",
            "--batch-interpreter=python-fu-eval", "--batch=exec(open('edit.py').read())", "--quit",
        ], cwd=work, env=env, stdin=subprocess.DEVNULL, capture_output=True,
            encoding="utf-8", errors="replace", timeout=240, **scheduler.child_settings())
    except subprocess.TimeoutExpired as error:
        detail = (error.stderr or b"").decode("utf-8", errors="replace").strip()[-1000:]
        raise ValueError(f"GIMP did not complete the batch within 240 seconds. {detail}") from error
    rendered = work / "result.png"
    if result.returncode or not rendered.is_file():
        raise ValueError(f"GIMP batch crop failed: {(result.stdout + result.stderr).strip()[-1500:]}")
    shutil.copyfile(rendered, output)
