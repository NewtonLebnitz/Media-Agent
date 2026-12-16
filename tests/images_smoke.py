import hashlib
import json
import subprocess
import sys
import urllib.error
import urllib.request
from pathlib import Path

import numpy as np
from PIL import Image, ImageChops, ImageDraw

from lab import env_for, stage, temporary

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "media_agent"))


def call(*args, fail=False):
    env = env_for(args[1] if len(args) > 1 else None)
    if args[0] == "import":
        subprocess.run([*CLI, "project", "create", args[1]], cwd=LAB, env=env,
                       check=True, capture_output=True, timeout=15)
    result = subprocess.run([*CLI, *map(str, args)], cwd=LAB, env=env,
                            capture_output=True, encoding="utf-8", timeout=90)
    if fail:
        assert result.returncode != 0, (args, result.stdout)
        return result.stderr
    assert result.returncode == 0, (args, result.stdout, result.stderr)
    return json.loads(result.stdout)


def digest(path):
    with Path(path).open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def open_image(result):
    with Image.open(result["path"]) as image:
        return image.convert("RGBA")


def preview(project, version, expected_kind, sidecar=None):
    with subprocess.Popen(
        [*CLI, "preview", project, "--from", version, "--port", "0"],
        stdout=subprocess.PIPE, stderr=subprocess.PIPE, encoding="utf-8", cwd=LAB, env=env_for(project),
    ) as server:
        try:
            url = server.stdout.readline().strip()
            assert url.startswith("http://127.0.0.1:"), server.stderr.read()
            with urllib.request.urlopen(url, timeout=5) as response:
                assert "Media preview" in response.read().decode()
            for resource in ("preview.js", "preview.css"):
                with urllib.request.urlopen(url + resource, timeout=5) as response:
                    assert response.status == 200 and len(response.read()) > 100
            try:
                urllib.request.urlopen(url.rsplit("/", 2)[0] + "/old/versions.json", timeout=5)
            except urllib.error.HTTPError as error:
                assert error.code == 404
            else:
                raise AssertionError("Unrelated preview URL accepted")
            with urllib.request.urlopen(url + "versions.json", timeout=5) as response:
                data = json.load(response)
            assert data["after"] == version
            record = next(item for item in data["versions"] if item["id"] == version)
            assert record["kind"] == expected_kind
            media = url + f"media/{version}/{record['artifact']}"
            request = urllib.request.Request(media, headers={"Range": "bytes=0-15"})
            with urllib.request.urlopen(request, timeout=5) as response:
                assert response.status == 206 and len(response.read()) == 16
            try:
                urllib.request.urlopen(url + f"media/{version}/manifest.json", timeout=5)
            except urllib.error.HTTPError as error:
                assert error.code == 404
            else:
                raise AssertionError("The preview served an unlisted file.")
            if sidecar:
                with urllib.request.urlopen(url + f"media/{version}/{sidecar}", timeout=5) as response:
                    assert response.headers.get_content_type() == "text/vtt"
                    assert response.read().startswith(b"WEBVTT")
        finally:
            server.terminate()
            server.wait(timeout=10)


def test_image(project, fixtures):
    original = fixtures / "图像原件.png"
    target = Image.new("RGB", (320, 240), (32, 74, 126))
    draw = ImageDraw.Draw(target)
    draw.ellipse((82, 50, 247, 195), fill=(239, 116, 45))
    draw.rectangle((150, 87, 210, 144), fill=(252, 159, 83))
    target.save(original)
    original_hash = digest(original)
    base = call("import", project, original)
    base_id = base["version"]["id"]
    assert digest(base["path"]) == original_hash
    crop = call("crop", project, "--from", base_id, "--rect", 40, 20, 240, 195)
    assert open_image(crop).size == (240, 195)
    assert open_image(crop).getpixel((120, 100)) == target.getpixel((160, 120)) + (255,)
    before = open_image(base)
    color = call("color", project, "--from", base_id, "--brightness", 1.25)
    assert open_image(color).getpixel((20, 20))[0] > before.getpixel((20, 20))[0]
    region = call("region", project, "--from", base_id, "--rect", 100, 55, 130, 135,
                  "--brightness", 0.60, "--feather", 10)
    assert open_image(region).getpixel((160, 120))[0] < before.getpixel((160, 120))[0]
    assert ImageChops.difference(open_image(region), before).convert("RGB").getpixel((5, 5)) == (0, 0, 0)
    cutout = call("cutout", project, "--from", base_id, "--rect", 65, 35, 200, 177)
    assert open_image(cutout).getpixel((20, 20))[3] == 0
    assert open_image(cutout).getpixel((160, 120))[3] == 255
    text = call("text", project, "--from", cutout["version"]["id"], "--text", "媒体测试",
                "--at", 12, 8, "--size", 24)
    assert np.count_nonzero(np.asarray(open_image(text).getchannel("A"))[:40]) > 150
    runtime = call("doctor")
    sharp = alternate = None
    if "missing" not in runtime["tools"]["magick"]:
        sharp = call("sharpen", project, "--from", base_id, "--sigma", 1.5)
        assert not np.array_equal(np.asarray(open_image(sharp)), np.asarray(before))
    if runtime["portable_gimp"]:
        alternate = call("crop", project, "--from", base_id, "--rect", 40, 20, 240, 195,
                         "--engine", "gimp")
        assert np.array_equal(np.asarray(open_image(alternate)), np.asarray(open_image(crop)))
    rejected = call("crop", project, "--from", base_id, "--rect", 0, 0, 400, 400, fail=True)
    assert "exceeds" in rejected
    restored = call("rollback", project, base_id)
    assert digest(restored["path"]) == original_hash == digest(original)
    folders = LAB / "projects" / project
    assert not any(p for p in folders.glob(".*-*") if p.name != ".media-project")
    assert (folders / ".media-project").read_text("ascii").strip() == base["version"]["project_id"]
    preview(project, text["version"]["id"], "image")
    return {"project": project, "original": base_id, "crop": crop["path"], "color": color["path"],
            "region": region["path"], "cutout": cutout["path"], "text": text["path"],
            "imagemagick": sharp["path"] if sharp else None,
            "gimp": alternate["path"] if alternate else None,
            "rollback_sha256": original_hash}



if __name__ == "__main__":
    with temporary() as directory:
        LAB=Path(directory)
        CLI=stage(LAB)
        sample=LAB/"assets"
        sample.mkdir()
        test_image("image-check",sample)
        print("PASS image operations, preview and preserved bytes")
