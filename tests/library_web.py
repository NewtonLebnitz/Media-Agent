"""Loopback snapshot tests. Use one selected recording, never publish other project media."""
import json
from pathlib import Path
import subprocess
import urllib.request
import urllib.error
from lab import BASE,temporary,env_for
from v202_lab import Lab


def run(lab):
    def cmd(*args,**kw):
        return lab.run("owner",*args,**kw)
    cmd("project","create","只读")
    original=BASE/"tests/mandarin.wav"
    v=cmd("import","@",original,"--ticket","first")["version"]["id"]
    private=cmd("import","@",BASE/"tests/jfk.wav","--ticket","private")["version"]["id"]
    text=lab.root/"check.srt"
    text.write_text("1\n00:00:00,600 --> 00:00:01,900\n开放时间\n","utf8")
    output=cmd("captions","@","--from",v,"--srt",text,"--ticket","zh")
    z=output["version"]["id"]
    assert cmd("library","find","--term","开放时间")["hits"][0]["origin"]=="srt"
    assert cmd("library","show",v)["used_by"][0]["version"]==z
    assert cmd("library","scan",v)["item"]["used_by"][0]["version"]==z
    opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with subprocess.Popen([*lab.cli,"library","view","--version",z],env=env_for("owner"),cwd=lab.root,
                          stdout=subprocess.PIPE,stderr=subprocess.PIPE,encoding="utf8") as proc:
        try:
            url=proc.stdout.readline().strip()
            assert url.startswith("http://127.0.0.1:"),proc.stderr.read()[-400:]
            def get(path,status=200,**headers):
                try:
                    with opener.open(urllib.request.Request(url+path,headers=headers),timeout=6) as res:
                        assert res.status==status
                        assert "frame-ancestors 'none'" in res.headers["Content-Security-Policy"]
                        assert res.headers["Cache-Control"]=="no-store"
                        return res.read()
                except urllib.error.HTTPError as exc:
                    assert exc.code==status,(path,exc.code,status)
            info=get("versions.json")
            assert private.encode() not in info
            records=json.loads(info)
            assert len(records["versions"])==1 and records["library"]["items"][0]["version"]==z
            for f in ("","library.css","library.js"):
                assert get(f)==(BASE/"media_agent/web"/(f or "library.html")).read_bytes()
            prefix=f'media/{z}/'
            assert get(prefix+"media.wav",206,Range="bytes=4-21")==original.read_bytes()[4:22]
            get(prefix+"media.wav",416,Range="bytes=9000000000-")
            get(f"media/{private}/media.wav",404)
            get(prefix+"manifest.json",404)
            get(prefix+"%2e%2e%2fmanifest.json",404)
            get("versions.json",403,Host="foreign.invalid")
            get("../versions.json",404)
            get("preview.js",404)
            assert not cmd("queue","list")["busy"]
            srt=Path(output["path"]).with_name("captions.srt")
            assert get(prefix+"captions.srt")==srt.read_bytes()
            srt.write_bytes(b"changed")
            get(prefix+"captions.srt",409)
            cmd("library","show",z,refusal="modified")
            failed=cmd("library","find","--term","开放时间")
            assert failed["partial"] and not failed["hits"]
        finally:
            if proc.poll() is None:proc.terminate()
            proc.wait(10)
    print("PASS loopback, ranges, host, random prefix, explicit files only, summary, captions, released slot, changed SRT")


if __name__=="__main__":
    with temporary() as temp:
        run(Lab(temp))
