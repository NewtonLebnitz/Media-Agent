"""Read-only measurements, bounded in time and image area. No models or remote input."""
import base64
import io
import math
import re
import tempfile
from pathlib import Path
import scheduler
from verify import ffmpeg
from source_map import Unmapped

MAX_PIXELS=16000000


def db(value):
    return round(20*math.log10(value),4) if value>0 else None


def read_meter(log):
    # Only the final FFmpeg summary, never an intermediate momentary meter value.
    tail=log.rsplit("Summary:",1)
    if len(tail)!=2:
        return {}
    def pick(label,unit):
        match=re.search(r"\b"+label+r":\s*([+-]?\d+\.?\d*)\s*"+unit,tail[1])
        return float(match[1]) if match else None
    loudness=pick("I","LUFS")
    return dict(lufs=loudness if loudness is not None and loudness>-70 else None,
                true_peak_dbtp=pick("Peak","dBFS"))


def pcm(samples, rate, start):
    import numpy as np
    n=len(samples)
    if not n:
        raise ValueError("No samples in the chosen time window.")
    block=rate//50
    frames=(n+block-1)//block
    muted=[]
    envelope=[]
    energy=maximum=0.
    peak_time=over=0
    last=None
    # Half-second chunks keep the high precision working set independent of duration.
    for offset in range(0,n,block*25):
        raw=np.abs(samples[offset:offset+block*25].astype(np.float64))
        if not np.isfinite(raw).all():
            raise ValueError("Non-finite audio.")
        energy+=float((raw*raw).sum())
        peaks=raw.max(axis=1)
        over+=int((peaks>=1.).sum())
        k=int(peaks.argmax())
        if peaks[k]>maximum:
            maximum=float(peaks[k])
            peak_time=offset+k
        for j in range(0,len(raw),block):
            peak=float(peaks[j:j+block].max())
            at=offset+j
            envelope.append(peak)
            if peak<=.01:
                if last is None:
                    last=at
            elif last is not None:
                if at-last>=rate*.25:
                    muted.append([start+round(1000*last/rate),start+round(1000*at/rate)])
                last=None
    if last is not None and n-last>=rate*.25:
        muted.append([start+round(1000*last/rate),start+round(1000*n/rate)])
    size=math.ceil(frames/320)
    waveform=[round(max(envelope[i:i+size]),5) for i in range(0,len(envelope),size)]
    return dict(start_ms=start,end_ms=start+round(n*1000/rate),rms_dbfs=db(math.sqrt(energy/samples.size)),
                peak_dbfs=db(maximum),peak_ms=start+round(1000*peak_time/rate),full_scale_frames=over,
                waveform=waveform,quiet_ms=muted,quiet_total_ms=sum(b-a for a,b in muted))


def listen(project, record, start, length):
    info=record["verification"]
    audio=info.get("audio")
    if not audio:
        return {"status":"no_audio"}
    channels=audio.get("channels",0)
    if channels not in (1,2):
        return {"status":"multichannel"}
    if start>=info["seconds"]:
        return {"status":"outside"}
    import numpy as np
    duration=min(length,info["seconds"]-start)
    with tempfile.TemporaryDirectory(dir=scheduler.HOME,prefix="diff-") as folder:
        out=Path(folder)/"signal.f32"
        result=ffmpeg("-ss",start,"-t",duration,"-i",project.artifact(record),
                      "-map",f"0:{audio['index']}","-vn","-sn","-dn",
                      "-af",f"atrim=duration={duration:.6f},asetpts=PTS-STARTPTS,ebur128=peak=true:framelog=verbose",
                      "-ar",48000,"-ac",channels,"-f","f32le",out,loglevel="info")
        if not out.stat().st_size:
            return {"status":"outside"}
        if out.stat().st_size>4*channels*48000*(duration+1):
            raise ValueError("Audio sample exceeded inspection window.")
        buf=np.memmap(out,mode="r",dtype="<f4")
        try:
            measured=pcm(buf.reshape(-1,channels),48000,round(start*1000))
        finally:
            del buf
    return dict(status="measured",channels=channels,**measured,**read_meter(result.stderr))


def audio_pair(project,a,b,start,length):
    from storage import ensure_space
    ensure_space(project.root,int((length+1)*48000*2*4))
    result={"a":listen(project,a,start,length),"b":listen(project,b,start,length)}
    if all(r["status"]=="measured" for r in result.values()):
        x,y=result["a"],result["b"]
        result["delta"]={k:round(y[k]-x[k],4) for k in ("rms_dbfs","peak_dbfs","lufs","true_peak_dbtp","quiet_total_ms")
                         if x.get(k) is not None and y.get(k) is not None}
    return result


def preview(image):
    from PIL import Image
    image.thumbnail((880,620),Image.Resampling.LANCZOS)
    data=io.BytesIO()
    image.save(data,"PNG",compress_level=2)
    return base64.b64encode(data.getvalue()).decode("ascii")


def metrics(array):
    import numpy as np
    # alpha > 0 defines visible support. sRGB luma is a code-value estimate.
    v=array[:,:,:3].astype(np.float32)
    alpha=array[:,:,3]
    mask=alpha>0
    high,low=v.max(axis=2),v.min(axis=2)
    luma=(.2126*v[:,:,0]+.7152*v[:,:,1]+.0722*v[:,:,2])[mask]
    sat=((high-low)/np.maximum(high,1))[mask]
    return dict(count=int(mask.sum()),luma_sum=float(luma.sum(dtype=np.float64)),
                square_sum=float(np.square(luma).sum(dtype=np.float64)),sat_sum=float(sat.sum(dtype=np.float64)),
                white=int(((low>=250)&mask).sum()),black=int(((high<=5)&mask).sum()),
                transparent=int((alpha==0).sum()),soft_alpha=int(((alpha>0)&(alpha<255)).sum()))


def finish(m):
    n=m.pop("count")
    total=m.pop("luma_sum")
    square=m.pop("square_sum")
    sat=m.pop("sat_sum")
    return {**m,"visible":n,"luma":round(total/n,3) if n else None,
            "contrast":round(math.sqrt(max(0,square/n-(total/n)**2)),3) if n else None,
            "saturation":round(sat/n,5) if n else None}


def pixels(a,b):
    from PIL import Image
    import numpy as np
    if a.size!=b.size:
        raise ValueError("Comparison requires equal crops.")
    w,h=a.size
    if w*h>MAX_PIXELS:
        raise Unmapped("image_limit")
    heat=Image.new("L",(w,h))
    total=[{},{}]
    changed=alpha=visible=hidden=0
    if w>65536 or h>65536:
        raise Unmapped("image_dimension_limit")
    step_rows=min(128, max(1,524288//w))
    for y in range(0,h,step_rows):
        scheduler.tick("checking_pixels")
        box=(0,y,w,min(y+step_rows,h))
        aa,bb=(np.asarray(img.crop(box)) for img in (a,b))
        diff=np.abs(aa.astype(np.int16)-bb.astype(np.int16))
        strength=diff.max(axis=2)
        changed+=int(np.count_nonzero(strength))
        alpha+=int(np.count_nonzero(diff[:,:,3]))
        under=(aa[:,:,3]==0)&(bb[:,:,3]==0)
        hidden+=int(np.count_nonzero((strength>0)&under))
        strength[under]=0
        visible+=int(np.count_nonzero(strength))
        heat.paste(Image.fromarray(strength.astype('uint8')),(0,y))
        for acc,arr in zip(total,(aa,bb)):
            for k,value in metrics(arr).items():
                acc[k]=acc.get(k,0)+value
    bounds=heat.getbbox()
    # Max pooling avoids disappearing fine changes when downsampling the heat map.
    step=max(1,math.ceil(w/880),math.ceil(h/620))
    d=np.asarray(heat)
    if step>1:
        d=np.pad(d,((0,-h%step),(0,-w%step)))
        d=d.reshape(d.shape[0]//step,step,d.shape[1]//step,step).max(axis=(1,3))
    curve=np.sqrt(d.astype(np.float32)/255.)
    rgb=np.stack((19+235*curve,28+145*curve,36+20*curve),axis=2).astype("uint8")
    return dict(changed=changed,alpha_changed=alpha,visible_changed=visible,hidden_changed=hidden,
                bounds=list(bounds) if bounds else None,a=finish(total[0]),b=finish(total[1]),
                heat=preview(Image.fromarray(rgb)),width=w,height=h)


def image_pair(project,trace,a,b):
    from PIL import Image,ImageOps
    fa,fb=trace.frame(a),trace.frame(b)
    if fa["source"]!=fb["source"]:
        raise Unmapped("different_image_sources")
    boxes=[fa["box"],fb["box"]]
    x,y,r,t=[fn(box[i] for box in boxes) for i,fn in enumerate([max,max,min,min])]
    if r<=x or t<=y:
        raise Unmapped("no_common_area")
    def opened(record,box):
        with Image.open(project.artifact(record)) as im:
            if im.width*im.height>MAX_PIXELS:
                raise Unmapped("image_limit")
            correct=ImageOps.exif_transpose(im)
            if correct.size!=(box[2]-box[0],box[3]-box[1]):
                raise Unmapped("size_changed")
            return correct.crop((x-box[0],y-box[1],r-box[0],t-box[1])).convert("RGBA")
    left=opened(a,boxes[0])
    right=opened(b,boxes[1])
    evidence=pixels(left,right)
    bounds=evidence["bounds"]
    if bounds:
        evidence["source_bounds"]=[bounds[0]+x,bounds[1]+y,bounds[2]+x,bounds[3]+y]
    # Compare the same recorded selection on both sides, even after different crops.
    rects=[]
    for record,box in zip((a,b),boxes):
        if record["operation"]=="region":
            u,v,w,h=record["parameters"]["rect"]
            u+=box[0]-x
            v+=box[1]-y
            area=[max(0,u),max(0,v),min(r-x,u+w),min(t-y,v+h)]
            if area not in rects and area[0]<area[2] and area[1]<area[3]:
                rects.append(area)
    evidence["regions"]=[]
    for area in rects:
        one=pixels(left.crop(area),right.crop(area))
        evidence["regions"].append(dict(box=area,a=one["a"],b=one["b"],
                                       visible_changed=one["visible_changed"],
                                       outside=evidence["visible_changed"]-one["visible_changed"]))
    evidence.update(source_box=[x,y,r,t],left_box=boxes[0],right_box=boxes[1],
                    left=preview(left),right=preview(right))
    return evidence
