"use strict";
// Evidence is immutable and belongs only to the explicitly verified pair.
function refreshDeep(data) {
  const host=byId("deep"), d=data.editions.deep;
  host.replaceChildren();
  host.hidden=!d;
  if(!d) return;
  const selects=["before","after"].map(byId);
  const roles=["a","b"];
  const pair=[d.before,d.after];
  const append=(...items)=>host.append(...items);
  const label={kept:"Same position",added:"Added",removed:"Removed",shifted:"Shifted",reordered:"Reordered",
    ambiguous:"Ambiguous",crosses_cut:"Cut or incomplete coverage",split:"Split",merged:"Merged",text:"Text changed",
    timing:"Timing changed",text_timing:"Text and timing changed"};
  const title=(i)=>revisionName(data.editions.history.find(r=>r.version===pair[i]));
  const sec=n=>(n/1000).toFixed(3);
  const span=r=>r.map(sec).join(" – ")+" s";
  const item=(s,c="muted")=>node("p",s,c);
  const block=(c="")=>node("div","",c);
  const btn=editionButton;
  const pills=(...values)=>{
    const group=block("badges");
    for (const s of values) group.append(node("span",s));
    return group;
  };
  const alert=(result)=>item("Unresolved · "+(result.reason||result.status)+". Check the record and review the files.","warn");
  append(node("h2","Detailed comparison · / "+title(0)+"   →   "+title(1)));
  if(selects.some((el,i)=>el.value!==pair[i])) {
    append(item("This selection changed. The previous analysis only applies to the verified pair."),
      btn("Restore verified pair",()=>selects.forEach((el,i)=>{el.value=pair[i];el.onchange();})));
    return;
  }
  if(d.image) {
    const x=d.image;
    if(x.status!=="measured"){append(alert(x));return;}
    append(pills("Overlap "+x.width+" × "+x.height,"Visible changes "+x.visible_changed.toLocaleString()+" px",
      "Alpha changes "+x.alpha_changed+" px","Color changes under transparent pixels "+x.hidden_changed+" px"));
    const layout=block("photoPair"), tools=block("switches"), pane=block("curtain");
    const stack=block("stack"), actions=block("actions");
    stack.style.aspectRatio=x.width+" / "+x.height;
    stack.style.width=Math.min(2,Math.max(.2,x.width/x.height))*440+"px";
    const imgs=["left","right","heat"].map((k,i)=>{
      const im=node("img");
      im.src="data:image/png;base64,"+x[k];
      im.alt=["Left","Right","Difference map"][i];
      im.draggable=false;
      stack.append(im);
      return im;
    });
    const bar=block("bar");
    stack.append(bar);
    pane.append(stack);
    const slider=node("input"), amount=node("output");
    slider.type="range";slider.min="0";slider.max="100";slider.value="75";
    slider.setAttribute("aria-label","Split position");
    function paint(){
      const n=slider.value;
      amount.textContent="Left "+n+"% · Right "+(100-n)+"%";
      imgs[1].style.clipPath="inset(0 0 0 "+n+"%)";
      imgs[0].style.clipPath="inset(0 "+(100-n)+"% 0 0)";
      bar.style.left=n+"%";
      bar.hidden=n==="0"||n==="100"||!imgs[2].hidden;
    }
    imgs[2].hidden=true;
    slider.oninput=paint;
    const heat=btn("Show difference map",()=>{
      imgs[2].hidden=!imgs[2].hidden;
      slider.disabled=!imgs[2].hidden;
      heat.textContent=imgs[2].hidden?"Show difference map":"Split view";
      paint();
    });
    const zoom=btn("Zoom 2×",()=>{
      const on=pane.classList.toggle("zoom");
      zoom.textContent=on?"Reset zoom":"Zoom 2×";
      pane.scrollLeft=on?(pane.scrollWidth-pane.clientWidth)*Number(slider.value)/100:0;
      pane.scrollTop=on?(pane.scrollHeight-pane.clientHeight)/2:0;
    });
    actions.append(heat,zoom);
    paint();
    tools.append(amount,slider,actions,item("Drag the divider to compare the same point. Brighter pixels show a larger RGBA channel difference. Scroll to pan when zoomed in."));
    for(const r of x.regions) {
      tools.append(node("strong","Selection · "+r.box.join(" / ")),
        item("Near white "+r.a.white.toLocaleString()+" → "+r.b.white.toLocaleString()+" · Changed outside "+r.outside+" px","focus"));
    }
    tools.append(item("Mean brightness in overlap "+x.a.luma+" → "+x.b.luma+" · Near white "+x.a.white+" → "+x.b.white),
      item("Source overlap ["+x.source_box.join(", ")+"] · Changed bounds "+(x.source_bounds?"["+x.source_bounds.join(", ")+"]":"None")+". Coordinates are left, top, right and bottom. The right and bottom edges are excluded."));
    layout.append(pane,tools);
    append(layout);
    return;
  }
  const players=["before","after"].map(s=>byId(s+"-media").querySelector("video,audio"));
  const status=item("Select a time to play a range. A is on the left. B is on the right.","focus");
  status.setAttribute("role","status");
  const stop=()=>players.forEach(p=>p?.pause());
  const play=(i,range,caption)=>{
    const [start,end]=range;
    const name=caption||"AB"[i]+" "+span(range);
    return btn(name,()=>{
      stop();
      const p=players[i];
      status.textContent="Range "+title(i)+" "+span(range);
      p.playExcerpt(start/1000,end/1000);
      if(p.tagName==="VIDEO") p.scrollIntoView({block:"center"});
    });
  };
  const panel=block("actions");
  panel.append(btn("Stop",stop),status);
  append(panel);
  const m=d.timeline;
  const sourceKey=k=>Object.keys(d.sources).indexOf(k)+1;
  if(m.status==="mapped"){
    const counts=new Map();
    for(const row of m.rows) counts.set(row.kind,(counts.get(row.kind)||0)+1);
    append(pills(...Array.from(counts,([k,n])=>label[k]+" × "+n)),item("Aligned by source using the edit history. A match only confirms the same source range."));
    for(const r of m.rows) {
      const line=block("evidence");
      line.append(node("strong",label[r.kind]),node("span","Source "+sourceKey(r.source)+" "+span(r.source_ms)));
      roles.forEach((s,i)=>{
        const region=block("actions");
        if(!r[s].length)region.append(node("span","—"));
        for(const interval of r[s])region.append(play(i,interval));
        line.append(region);
      });
      append(line);
    }
    roles.forEach((s,i)=>{
      const sound=d.sound_map?.[s],row=m[s];
      const cuts=sound?.joints_ms||row.joints_ms;
      const joins=block("actions");
      joins.append(item("AB"[i]+" · Unmapped "+row.uncovered_ms+" ms"+(sound?" · Unmapped audio "+sound.uncovered_ms+" ms":"")));
      const length=data.versions.find(v=>v.id===pair[i]).seconds*1000;
      if(sound&&row.joints_ms.length) joins.append(item("Video cuts "+row.joints_ms.map(sec).join(" / ")+" s"));
      for(const at of cuts)joins.append(play(i,[Math.max(0,at-900),Math.min(length,at+900)],"Listen "+"AB"[i]+" Join "+sec(at)+" s"));
      append(joins);
    });
    const sourceList=node("details");
    sourceList.append(node("summary","Source IDs and checksums"));
    for(const [k,v] of Object.entries(d.sources))sourceList.append(item("Source "+sourceKey(k)+" "+v.join(", ")+" SHA-256 "+k));
    append(sourceList);
    if(d.sound_map?.reason)append(alert(d.sound_map));
  }else append(alert(m));
  const cues=d.subtitles;
  if(cues.status==="srt"&&cues.rows.length){
    const filter=node("input");
    filter.type="search";
    filter.placeholder="Find caption text";
    filter.setAttribute("aria-label","Find caption text");
    const result=block(),total=item("");
    const head=block("actions");
    head.append(node("h3","Caption changes"),filter,total);append(head,result);
    filter.oninput=()=>{
      result.replaceChildren();
      let n=0;
      for(const r of cues.rows) {
        if(!r.a.concat(r.b).some(c=>c.text.toLowerCase().includes(filter.value.trim().toLowerCase())))continue;
        n++;
        const line=block("cue"), tags=block();
        tags.append(node("strong",r.kind==="kept"?"Unchanged":label[r.kind]));
        if(r.delta_ms&&r.delta_ms.some(Boolean)) tags.append(item("Start and end offsets "+r.delta_ms.join(" / ")+" ms"));
        line.append(tags);
        roles.forEach((s,i)=>{
          const cell=block();
          if(!r[s].length)cell.append(node("span","—"));
          for(const c of r[s])cell.append(node("p",c.text),play(i,c.ms));
          line.append(cell);
        });
        result.append(line);
      }
      total.textContent=n+" / "+cues.rows.length+" groups";
    };
    filter.oninput();
  }else if(cues.status!=="srt")append(alert(cues));
  const sound=block("soundPair");
  append(node("h3","Audio levels"),item("Levels use each cut’s own timeline. Different content can explain a change in level. Quiet sections use 20 ms windows with peaks ≤ −40 dBFS for at least 250 ms."),sound);
  roles.forEach((s,i)=>{
    const a=d.audio[s], cell=block("meter");
    sound.append(cell);
    cell.append(node("strong",title(i)));
    if(a.status!=="measured"){cell.append(alert(a));return;}
    const canvas=node("canvas");
    canvas.width=680;canvas.height=106;
    canvas.setAttribute("aria-label","AB"[i]+" Channel peaks");
    const ctx=canvas.getContext("2d"), w=canvas.width/a.waveform.length;
    ctx.fillStyle=i?"#ffc07d":"#72e0cb";
    a.waveform.forEach((p,j)=>{const h=Math.max(1,Math.min(1,p)*52);ctx.fillRect(j*w,53-h,Math.max(1,w-.7),2*h);});
    cell.append(item(span([a.start_ms,a.end_ms])+" · "+a.channels+" channels"),canvas);
    const fmt=v=>v??"No data";
    cell.append(pills(fmt(a.lufs)+" LUFS",fmt(a.true_peak_dbtp)+" dBTP","RMS "+fmt(a.rms_dbfs)+" dBFS"),
      item("Peak "+fmt(a.peak_dbfs)+" dBFS · Full-scale frames "+a.full_scale_frames+" · Total quiet time "+a.quiet_total_ms+" ms"));
    if(a.peak_dbfs!==null)cell.append(play(i,[Math.max(a.start_ms,a.peak_ms-650),Math.min(a.end_ms,a.peak_ms+650)],"Play peak "+sec(a.peak_ms)+" s"));
    if(a.quiet_ms.length){
      const list=node("details");
      list.append(node("summary","Quiet ranges · "+a.quiet_ms.length));
      for(const t of a.quiet_ms)list.append(play(i,t));
      cell.append(list);
    }
  });
  if(d.audio.delta?.rms_dbfs!=null)append(item("Right minus left · RMS "+d.audio.delta.rms_dbfs+" dB","focus"));
}
