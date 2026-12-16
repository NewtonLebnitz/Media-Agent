"use strict";
const get=id=>document.getElementById(id);
function make(tag,text,style){
  const el=document.createElement(tag);
  if(text!=null)el.textContent=text;
  if(style)el.className=style;
  return el;
}
function button(text,action,style){
  const node=make("button",text,style);
  node.type="button";
  node.onclick=action;
  return node;
}
const div=style=>make("div",null,style);
const info=s=>make("p",s,"note");
const sec=ms=>(ms/1000).toFixed(3);
const interval=t=>t.map(sec).join(" – ")+" s";
const mediaName={video:"Video",audio:"Recording",image:"Image"};
const method={still:"Image reviewed",frame:"Sampled frame",heard:"Listen",watched:"Watched"};
const clean=s=>s.normalize("NFKC").toLocaleLowerCase().replace(/[^\p{L}\p{N}]+/gu,"");
const path=(v,file)=>"media/"+v.id+"/"+encodeURIComponent(file);
const load=async()=>{const r=await fetch("versions.json");if(!r.ok)throw Error();return r.json()};
async function start(){
  const data=await load(),lib=data.library,rows=lib.items;
  const versions=new Map(data.versions.map(v=>[v.id,v])),lookup=new Map(rows.map(r=>[r.version,r]));
  const rules=Object.fromEntries(Object.entries(lib.rules).map(([k,v])=>[k,new RegExp(v,"u")]));
  function polarity(n,term){
    if(n.unclear?.some(x=>clean(x)===term))return "uncertain";
    if(n.denied?.some(x=>clean(x)===term))return "absent";
    const states=new Set();
    for(const field of [n.fact,n.quote,n.text]){
      if(!field)continue;
      for(const part of field.split(rules.split)){
        const line=clean(part),index=line.indexOf(term);
        if(index<0)continue;
        const pre=line.slice(0,index),post=line.slice(index+term.length);
        if(rules.maybe.test(pre)||rules.afterMaybe.test(post))states.add("uncertain");
        else if(rules.negative.test(pre)||rules.afterNegative.test(post))states.add("absent");
        else if(["frame","watched","still"].includes(n.method)&&rules.reference.test(pre))states.add("uncertain");
        else states.add("present");
      }
    }
    if(!states.size&&!n.tags?.some(x=>clean(x).includes(term)))return null;
    return n.uncertain||states.size>1?"uncertain":[...states][0]||"present";
  }
  const tags=new Set(rows.flatMap(r=>r.notes.flatMap(n=>n.tags)));
  const title=key=>lookup.get(key)?.title||key;
  get("project").textContent=data.project;
  const metrics=[[rows.length,"Verified versions"],[rows.filter(x=>x.notes.length).length,"With notes"],
    [rows.flatMap(x=>x.notes).filter(n=>n.candidate).length,"Suggestions"],
    [new Set(rows.filter(r=>r.duplicates.length).map(r=>r.sha256)).size,"Duplicate groups"]];
  for(const [count,label] of metrics)get("summary").append(make("b",count+" "+label));
  get("summary").append(make("span","Showing "+rows.length+" / "+lib.matching+" items · Notes only cover reviewed sections"));
  if(lib.partial)get("summary").append(make("span","Partial results · Skipped "+lib.unavailable.length+" items. Return to Codex to check missing sections.","warn"));
  for(const t of Array.from(tags).sort())get("tags").append(new Option(t,t));
  let selected=rows.find(r=>r.notes.some(n=>n.candidate))?.version||rows[0].version;
  let mode="All",stop=()=>{};
  const filters=["All","Candidates","Unreviewed","Duplicates"];
  for(const f of filters)get("filters").append(button(f,()=>{mode=f;render()}));
  const inputs=["search","medium","tags","match","track","stance","skip"];
  for(const id of inputs)get(id).oninput=()=>render();
  function reset(key){
    mode="All";
    for(const id of inputs){
      if(get(id).tagName==="SELECT")get(id).selectedIndex=0;else get(id).value="";
    }
    selected=key;render();
  }
  function relatedButton(key,label){
    if(!lookup.has(key))return info(label+" · "+key);
    return button(label,()=>reset(key));
  }
  function tile(r){
    const v=versions.get(r.version),el=button("",()=>{selected=r.version;render()},"tile");
    el.setAttribute("aria-current",String(selected===r.version));
    if(r.kind==="audio")el.append(make("span","▂▅▇▃▆▂","thumb voice"));
    else{
      const thumb=make(r.kind==="image"?"img":"video",null,"thumb");
      thumb.setAttribute("aria-hidden","true");
      if(r.kind==="video"){thumb.preload="metadata";thumb.muted=true;thumb.playsInline=true;}
      else{thumb.loading="lazy";thumb.alt="";}
      thumb.src=path(v,v.artifact)+(r.kind==="video"?"#t=0.1":"");
      el.append(thumb);
    }
    const copy=div();
    copy.append(make("strong",r.title),make("small",[mediaName[r.kind],r.duration_ms?sec(r.duration_ms)+" s":r.width+" × "+r.height,
      r.notes.length?r.notes.length+" notes":"Unreviewed",r.duplicates.length?"Duplicate":""].filter(Boolean).join(" · ")));
    el.append(copy);
    return el;
  }
  function render(){
    stop();
    const words=id=>get(id).value.trim().split(/\s+/).map(clean).filter(Boolean);
    const terms=words("search"),excluded=words("skip"),tag=get("tags").value,medium=get("medium").value;
    const q=terms.length,track=get("track").value,stance=get("stance").value;
    const active=q||excluded.length||tag||track||stance!=="present";
    function matches(n){
      if(excluded.some(t=>["present","uncertain"].includes(polarity(n,t))))return false;
      if(!terms.length)return stance==="all"||(n.uncertain?"uncertain":"present")===stance;
      const pass=t=>{const s=polarity(n,t);return !!s&&(stance==="all"||s===stance)};
      return get("match").value==="all"?terms.every(pass):terms.some(pass);
    }
    const candidate=n=>n.candidate&&!n.uncertain&&terms.every(t=>{
      const state=polarity(n,t);return !state||state==="present";
    });
    const test=n=>(!tag||n.tags.includes(tag))&&(mode!=="Candidates"||candidate(n))
      &&(!track||track===n.method||track==="visual"&&["frame","still","watched"].includes(n.method))&&matches(n);
    const showCues=!tag&&mode!=="Candidates"&&(!track||track==="srt");
    for(const el of get("filters").children)el.setAttribute("aria-pressed",String(el.textContent===mode));
    const shown=rows.filter(r=>(!medium||medium===r.kind)&&(mode!=="Duplicates"||r.duplicates.length)
      &&(mode!=="Unreviewed"||!r.notes.length)&&(r.notes.some(test)||
        (!active&&mode!=="Candidates"||showCues&&r.cues.some(matches))));
    get("count").textContent=shown.length+" / "+rows.length+" items · Page filter";
    if(!shown.some(r=>r.version===selected))selected=shown[0]?.version;
    const detail=get("detail");
    detail.replaceChildren();
    get("items").replaceChildren(...shown.map(tile));
    if(!shown.length){
      const msg=!q&&stance==="absent"?"Enter a term to check, such as ‘venue name’.":mode==="Candidates"&&stance==="absent"?"Negative matches are excluded from suggestions. Choose ‘All’ to review the source.":"Unreviewed sections may contain a match. Ask Codex to expand the search or check a specific file.";
      detail.append(make("h2","No matches"),info(msg),
        button("Clear filters",()=>reset(rows[0].version)));
      return;
    }
    const r=lookup.get(selected),v=versions.get(selected);
    const works=Array.from(new Set(r.works.map(w=>w.title)));
    const heading=div("between");
    heading.append(make("h2",r.title),make("span",r.notes.length?"Revision "+r.revision_number:"Unreviewed","pill"));
    detail.append(heading,info([works.join(", "),mediaName[r.kind],r.width?r.width+" × "+r.height:"",
      r.duration_ms?sec(r.duration_ms)+" s":"",r.has_srt?"Has SRT":""].filter(Boolean).join(" / ")));
    const stage=div("stage");
    const media=make(r.kind==="image"?"img":r.kind);
    const status=make("p","","note");
    let timer=null,limit=null,serial=0;
    stop=()=>{serial++;clearTimeout(timer);limit=null;if(media.pause)media.pause()};
    function watch(){
      clearTimeout(timer);
      if(limit===null||media.paused)return;
      if(media.currentTime>=limit){media.pause();media.currentTime=limit;limit=null;return}
      timer=setTimeout(watch,Math.max(10,Math.min(250,1000*(limit-media.currentTime)/media.playbackRate)));
    }
    function seek(ms,end=null){
      stop();
      const request=serial;
      const go=()=>{
        if(request!==serial||!media.isConnected)return;
        media.currentTime=ms/1000;
        limit=end==null?null:Math.min(media.duration,end/1000);
        status.textContent=end==null?"Sample time "+sec(ms)+" s · Paused":"Range "+interval([ms,end]);
        if(limit!==null)media.play().then(watch).catch(()=>{if(request===serial)status.textContent="Playback failed. Check the format."});
        stage.scrollIntoView({block:"nearest"});
      };
      if(media.readyState)go();else media.addEventListener("loadedmetadata",go,{once:true});
    }
    if(r.kind!=="image"){
      media.controls=true;media.preload="metadata";media.playsInline=true;
      media.ontimeupdate=media.onplaying=media.onratechange=watch;
      media.onended=()=>{limit=null};
      if(r.kind==="video"&&v.sidecars.includes("captions.vtt")){
        const track=make("track");track.kind="captions";track.label="Captions";track.default=true;
        track.src=path(v,"captions.vtt");media.append(track);
      }
    }else media.alt=r.title;
    media.onerror=()=>{status.textContent="Preview unavailable. Check the file and browser format support."};
    media.src=path(v,v.artifact);
    stage.append(media);
    detail.append(stage,status);
    const c=r.coverage,cover=div("cover");
    if(r.kind==="image")cover.append(info(c.still?"Image reviewed":"Image not yet reviewed"));
    for(const [field,name] of [["heard","Heard"],["watched","Watched"]]){
      if(c[field+"_percent"]==null)continue;
      const box=div(),bar=div("bar");
      box.append(info(name+" "+sec(c[field+"_ms"])+" s · "+c[field+"_percent"]+"%"));
      for(const [a,b] of c[field+"_ranges"]){
        const part=make("span");part.style.left=a/r.duration_ms*100+"%";part.style.width=(b-a)/r.duration_ms*100+"%";bar.append(part);
      }
      box.append(bar);cover.append(box);
    }
    detail.append(cover);
    if(r.kind==="video"){
      detail.append(info("Sampled frames "+c.frames_ms.length+" · Click a marker to seek. Samples do not count as continuous viewing."));
      const strip=div("chapter");
      for(const t of c.frames_ms){
        const marker=button("",()=>seek(t));marker.style.left=t/r.duration_ms*100+"%";
        marker.title="Seek "+sec(t)+" s";marker.setAttribute("aria-label",marker.title);strip.append(marker);
      }
      detail.append(strip);
    }
    const links=div("pills");
    if(r.duplicates.length)links.append(make("span","Matches "+r.duplicates.length+" identical snapshots · Notes saved separately","warn"));
    for(const key of r.duplicates)links.append(relatedButton(key,"View copy · "+key.slice(-6)));
    for(const x of r.related)links.append(relatedButton(x.version,"Related · "+title(x.version)+" / "+x.shared_tags.join(", ")));
    detail.append(links);
    const notes=r.notes.filter(test);
    const paired=new Map();
    const cues=showCues?r.cues.filter(matches).filter(x=>{
      const link=notes.find(n=>n.method==="heard"&&n.ms[0]===x.ms[0]&&n.ms[1]===x.ms[1]
        &&terms.every(t=>polarity(n,t)===polarity(x,t)));
      if(!link||!q||paired.has(link.id))return true;
      paired.set(link.id,x.text);return false;
    }):[];
    if(cues.length){
      const box=make("details");box.open=!!q;
      box.append(make("summary","Caption text · "+cues.length+" lines"));
      for(const x of cues){
        const part=div("row line");part.append(button(interval(x.ms),()=>seek(...x.ms)),make("span",x.text));box.append(part);
      }
      detail.append(box);
    }else if(!["none","srt"].includes(r.subtitle_status))detail.append(info("No searchable caption file · "+r.subtitle_status));
    detail.append(make("h3","Observations and suggestions · "+notes.length));
    if(!notes.length)detail.append(info(r.notes.length?"No notes match the filter.":"Ask Codex to inspect the picture or listen to the audio."));
    for(const n of notes){
      const box=make("article",null,"observation"),top=div("row");
      if(n.ms)top.append(button(method[n.method]+" "+interval(n.ms),()=>seek(...n.ms),"go"));
      else if(n.method==="frame")top.append(button("View frame "+sec(n.at_ms)+" s",()=>seek(n.at_ms),"go"));
      else top.append(make("span",method[n.method],"pill"));
      if(candidate(n))top.append(make("span","Candidates","pill"));
      const states=terms.map(t=>polarity(n,t));
      if(n.uncertain||states.includes("uncertain"))top.append(make("span","Uncertain","warn"));
      if(states.includes("absent"))top.append(make("span","Negative wording","warn"));
      if(paired.has(n.id))top.append(make("span","Audio + Captions","pill"));
      for(const t of n.tags)top.append(make("span",t,"tag"));
      box.append(top,make("strong",n.fact));
      if(n.quote)box.append(make("blockquote",n.quote));
      if(paired.has(n.id))box.append(info("Matching caption · "+paired.get(n.id)));
      if(n.quality)box.append(info("Technical notes · "+n.quality));
      if(n.value)box.append(info("Value · "+n.value));
      if(n.idea&&(!n.candidate||candidate(n)))box.append(make("p","Suggestion · "+n.idea,"pitch"));
      if(n.risk)box.append(make("p","Caution · "+n.risk,"warn"));
      detail.append(box);
    }
    const source=make("details");source.append(make("summary","Version, sources and uses"));
    if(r.notes.length)source.append(info(r.history_protected?"History verified. The latest revision matches its separate record.":"This older record has no separate check for the latest revision."));
    source.append(info("Version "+r.version),info("SHA-256 "+r.sha256),info("File or operation "+r.name));
    for(const key of r.inputs)source.append(relatedButton(key,"Source · "+title(key)));
    if(!r.used_by.length)source.append(info("No direct edits found in verified project records."));
    for(const x of r.used_by)source.append(relatedButton(x.version,"Used by "+(x.work||"This project")+" · "+title(x.version)));
    for(const p of r.timeline?.parts||[])source.append(info(interval(p.at_ms)+" ← "+interval(p.source_ms)+" "+r.timeline.sources[p.source].join(", ")));
    if(r.timeline?.reason)source.append(info("Source ranges unavailable · "+r.timeline.reason));
    detail.append(source);
  }
  render();
}
start().catch(()=>{get("error").textContent="Cannot load this page. Verify the selected files again."});
