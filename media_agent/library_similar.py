"""Small opt-in visual shortlist. No cache, deduplication, linking or automatic choice."""
import itertools
from statistics import pstdev
import budget
import library_catalog as catalog
import scheduler
from library_notes import require


def fingerprint(path):
    from PIL import Image,ImageOps
    with Image.open(path) as img:
        require(img.width*img.height<=16000000 and not getattr(img,"is_animated",False),
                "This pilot supports single images up to 16 megapixels.")
        img.draft("RGB",(256,256))
        thumb=ImageOps.exif_transpose(img)
        shape=thumb.width/thumb.height
        thumb.thumbnail((256,256),Image.Resampling.LANCZOS)
        rgba=thumb.convert("RGBA")
        matte=Image.new("RGB",rgba.size,"white")
        matte.paste(rgba,mask=rgba.getchannel("A"))
        gray=matte.convert("L").resize((17,16),Image.Resampling.LANCZOS)
        bits=0
        for y in range(16):
            for x in range(16):
                bits=bits*2+int(gray.getpixel((x,y))>gray.getpixel((x+1,y)))
        blocks=matte.resize((16,16),Image.Resampling.BOX).tobytes()
        return bits,blocks,pstdev(gray.tobytes()),shape


def compare(project,opts):
    require(2<=len(opts.version)<=8 and len(set(opts.version))==len(opts.version),
            "Select 2 to 8 distinct explicit image versions.")
    items,_=catalog.inventory(project)
    require(all(k in items and items[k][0]["kind"]=="image" for k in opts.version),
            "Select available images in the active project.")
    records=[items[k][1] for k in opts.version]
    require(sum(items[k][0]["bytes"] for k in opts.version)<=256*1024**2,
            "Image selection exceeds 256 MiB.")
    proof=[]
    vectors={}
    with scheduler.admitted(project,opts,budget.estimate([r["verification"] for r in records])):
        for v in opts.version:
            row,r=items[v]
            check,_=catalog.verify(project,row,r)
            vectors[v]=fingerprint(project.artifact(r))
            check()
            proof.append(check)
        pairs=[]
        for a,b in itertools.combinations(opts.version,2):
            x,p,s,ar=vectors[a]
            y,q,t,br=vectors[b]
            dist=(x^y).bit_count()
            delta=sum(abs(i-j) for i,j in zip(p,q))/len(p)
            exact=items[a][0]["sha256"]==items[b][0]["sha256"]
            direct=a in items[b][0]["inputs"] or b in items[a][0]["inputs"]
            hint="exact" if exact else "low_detail" if min(s,t)<8 else (
                "similar" if dist<=26 and delta<=20 and abs(ar/br-1)<.04 else "no_suggestion")
            pairs.append(dict(left=a,right=b,hint=hint,direct_derivation=direct,
                              different_bits=dist,total_bits=256,mean_rgb_difference=round(delta,2)))
        for check in proof:
            check()
    return dict(pilot=True,compared=len(pairs),pairs=pairs,
                scope="Visual shortlist only. Check local details, provenance and intended use. No files merged.")
