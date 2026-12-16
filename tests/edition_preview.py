"""Read-only playback, 110 consecutive requests and artifact isolation in a private workspace."""
import json
import subprocess
import urllib.error
import urllib.request
from pathlib import Path

from lab import BASE, temporary, env_for
from v202_lab import Lab


def test(lab):
    actor="author"
    def call(*args,**kw):
        return lab.run(actor,*args,**kw)
    call("project","create","Review")
    w=call("work","create","广播")["id"]
    other=call("work","create","其他作品")["id"]
    def sound(work,name):
        return call("import","@",BASE/"tests"/name,"--ticket",work,"--work",work,"--rev",0)["version"]["id"]
    first=sound(w,"mandarin.wav")
    second=sound(other,"jfk.wav")
    marker="<b>不应变成网页标签</b>"
    b=call("branch","create",w,"字幕","--from",first,"--why",marker,"--rev",0)
    srt=lab.root/"check.srt"
    srt.write_bytes("1\n00:00:00,600 --> 00:00:01,900\n开放时间\n".encode())
    captions=call("captions","@","--from",first,"--srt",srt,"--work",w,"--rev",0,
                  "--branch",b["id"],"--head",b["head"],"--epoch",0,"--ticket","caption",
                  "--title","字幕","--why","保留原声")
    latest=call("resume")["current_branch"]
    pair=(w,b["head"],latest["head"])
    delta=call("branch","compare",*pair)
    assert delta["same_media_bytes"] and not delta["same_attachments"]
    assert "attachments" in delta["changes"]
    folder=Path(captions["path"]).parent
    opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with subprocess.Popen([*lab.cli,"branch","view",*pair],cwd=lab.root,env=env_for(actor),
                           stdout=subprocess.PIPE,stderr=subprocess.PIPE) as p:
        try:
            url=p.stdout.readline().decode().strip()
            assert url.startswith("http://127.0.0.1:")
            def get(path,status=200,**headers):
                req=urllib.request.Request(url+path,headers=headers)
                try:
                    with opener.open(req,timeout=4) as r:
                        assert r.code==status
                        return r.read()
                except urllib.error.HTTPError as error:
                    assert error.code==status
            raw=get("versions.json")
            data=json.loads(raw)
            assert second.encode() not in raw and other.encode() not in raw
            assert len(data["versions"])==2 and marker in raw.decode()
            assert marker.encode() not in get("")
            assert "开放时间" in data["editions"]["history"][1]["captions"]
            for file in ("editions.js","preview.js","editions.css","preview.css"):
                assert get(file)==(BASE/"media_agent/web"/file).read_bytes()
            for i in range(110):
                assert get("versions.json")==raw
            prefix="media/"+latest["version"]+"/"
            assert get(prefix+"media.wav",206,Range="bytes=4-65")==Path(captions["path"]).read_bytes()[4:66]
            served=get(prefix+"captions.srt")
            assert served==(folder/"captions.srt").read_bytes()
            assert served.decode("utf8").splitlines()==srt.read_text("utf8").splitlines()
            get(prefix+"media.wav",416,Range="bytes=9000000000-")
            get(prefix+"manifest.json",404)
            get("media/"+second+"/media.wav",404)
            get(prefix+"%2e%2e%2fmanifest.json",404)
            get("versions.json",403,Host="example.invalid")
        finally:
            if p.poll() is None:
                p.terminate()
            p.wait(10)
    caption=folder/"captions.srt"
    caption.write_bytes(b"tamper")
    call("branch","compare",*pair,refusal="modified")
    print("PASS same audio different captions, 110 responses, subtitle content, range, host, isolation, tamper")


if __name__=="__main__":
    with temporary() as d:
        test(Lab(d))
