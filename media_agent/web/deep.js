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
  const label={kept:"位置保留",added:"新增",removed:"删去",shifted:"随剪辑平移",reordered:"顺序变化",
    ambiguous:"对应不唯一",crosses_cut:"跨切点或覆盖不全",split:"拆句",merged:"并句",text:"改字",
    timing:"改时间",text_timing:"改字与时间"};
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
  const alert=(result)=>item("此项未判定 · "+(result.reason||result.status)+"。请核对记录和实物。","warn");
  append(node("h2","深度对比　/　"+title(0)+"   →   "+title(1)));
  if(selects.some((el,i)=>el.value!==pair[i])) {
    append(item("所选稿件已变化，已收起原来的分析。其他组合需要重新核验。"),
      btn("恢复已核验的两稿",()=>selects.forEach((el,i)=>{el.value=pair[i];el.onchange();})));
    return;
  }
  if(d.image) {
    const x=d.image;
    if(x.status!=="measured"){append(alert(x));return;}
    append(pills("共同区域 "+x.width+" × "+x.height,"可见变化 "+x.visible_changed.toLocaleString()+" px",
      "透明度变化 "+x.alpha_changed+" px","完全透明处色值变化 "+x.hidden_changed+" px"));
    const layout=block("photoPair"), tools=block("switches"), pane=block("curtain");
    const stack=block("stack"), actions=block("actions");
    stack.style.aspectRatio=x.width+" / "+x.height;
    stack.style.width=Math.min(2,Math.max(.2,x.width/x.height))*440+"px";
    const imgs=["left","right","heat"].map((k,i)=>{
      const im=node("img");
      im.src="data:image/png;base64,"+x[k];
      im.alt=["左稿","右稿","差异热图"][i];
      im.draggable=false;
      stack.append(im);
      return im;
    });
    const bar=block("bar");
    stack.append(bar);
    pane.append(stack);
    const slider=node("input"), amount=node("output");
    slider.type="range";slider.min="0";slider.max="100";slider.value="75";
    slider.setAttribute("aria-label","左右分界位置");
    function paint(){
      const n=slider.value;
      amount.textContent="左稿 "+n+"%　右稿 "+(100-n)+"%";
      imgs[1].style.clipPath="inset(0 0 0 "+n+"%)";
      imgs[0].style.clipPath="inset(0 "+(100-n)+"% 0 0)";
      bar.style.left=n+"%";
      bar.hidden=n==="0"||n==="100"||!imgs[2].hidden;
    }
    imgs[2].hidden=true;
    slider.oninput=paint;
    const heat=btn("显示差异热图",()=>{
      imgs[2].hidden=!imgs[2].hidden;
      slider.disabled=!imgs[2].hidden;
      heat.textContent=imgs[2].hidden?"显示差异热图":"返回分屏";
      paint();
    });
    const zoom=btn("放大 2 倍",()=>{
      const on=pane.classList.toggle("zoom");
      zoom.textContent=on?"恢复大小":"放大 2 倍";
      pane.scrollLeft=on?(pane.scrollWidth-pane.clientWidth)*Number(slider.value)/100:0;
      pane.scrollTop=on?(pane.scrollHeight-pane.clientHeight)/2:0;
    });
    actions.append(heat,zoom);
    paint();
    tools.append(amount,slider,actions,item("拖动分界看同一位置。热图越亮，RGBA 最大通道差越大。放大后可滚动。"));
    for(const r of x.regions) {
      tools.append(node("strong","选区　"+r.box.join(" / ")),
        item("近白像素 "+r.a.white.toLocaleString()+" → "+r.b.white.toLocaleString()+"　区外变化 "+r.outside+" px","focus"));
    }
    tools.append(item("共同区域均值亮度 "+x.a.luma+" → "+x.b.luma+"　·　近白 "+x.a.white+" → "+x.b.white),
      item("原图交集 ["+x.source_box.join(", ")+"]　变化外框 "+(x.source_bounds?"["+x.source_bounds.join(", ")+"]":"无")+"。坐标为左、上、右、下，右下不含。"));
    layout.append(pane,tools);
    append(layout);
    return;
  }
  const players=["before","after"].map(s=>byId(s+"-media").querySelector("video,audio"));
  const status=item("点击时间即可回放对应选段。A 为左稿，B 为右稿。","focus");
  status.setAttribute("role","status");
  const stop=()=>players.forEach(p=>p?.pause());
  const play=(i,range,caption)=>{
    const [start,end]=range;
    const name=caption||"AB"[i]+"　"+span(range);
    return btn(name,()=>{
      stop();
      const p=players[i];
      status.textContent="选段 "+title(i)+"　"+span(range);
      p.playExcerpt(start/1000,end/1000);
      if(p.tagName==="VIDEO") p.scrollIntoView({block:"center"});
    });
  };
  const panel=block("actions");
  panel.append(btn("停止回放",stop),status);
  append(panel);
  const m=d.timeline;
  const sourceKey=k=>Object.keys(d.sources).indexOf(k)+1;
  if(m.status==="mapped"){
    const counts=new Map();
    for(const row of m.rows) counts.set(row.kind,(counts.get(row.kind)||0)+1);
    append(pills(...Array.from(counts,([k,n])=>label[k]+" × "+n)),item("依据编辑记录按同一来源对齐。位置保留仅说明取用区间相同。"));
    for(const r of m.rows) {
      const line=block("evidence");
      line.append(node("strong",label[r.kind]),node("span","原素材 "+sourceKey(r.source)+"　"+span(r.source_ms)));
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
      joins.append(item("AB"[i]+"　未映射 "+row.uncovered_ms+" ms"+(sound?"　·　声音未映射 "+sound.uncovered_ms+" ms":"")));
      const length=data.versions.find(v=>v.id===pair[i]).seconds*1000;
      if(sound&&row.joints_ms.length) joins.append(item("画面切点 "+row.joints_ms.map(sec).join(" / ")+" s"));
      for(const at of cuts)joins.append(play(i,[Math.max(0,at-900),Math.min(length,at+900)],"回听 "+"AB"[i]+" 接缝 "+sec(at)+" s"));
      append(joins);
    });
    const sourceList=node("details");
    sourceList.append(node("summary","来源版本与校验值"));
    for(const [k,v] of Object.entries(d.sources))sourceList.append(item("原素材 "+sourceKey(k)+"　"+v.join("、")+"　SHA-256 "+k));
    append(sourceList);
    if(d.sound_map?.reason)append(alert(d.sound_map));
  }else append(alert(m));
  const cues=d.subtitles;
  if(cues.status==="srt"&&cues.rows.length){
    const filter=node("input");
    filter.type="search";
    filter.placeholder="查找字幕原话";
    filter.setAttribute("aria-label","查找字幕原话");
    const result=block(),total=item("");
    const head=block("actions");
    head.append(node("h3","逐句字幕"),filter,total);append(head,result);
    filter.oninput=()=>{
      result.replaceChildren();
      let n=0;
      for(const r of cues.rows) {
        if(!r.a.concat(r.b).some(c=>c.text.toLowerCase().includes(filter.value.trim().toLowerCase())))continue;
        n++;
        const line=block("cue"), tags=block();
        tags.append(node("strong",r.kind==="kept"?"未变":label[r.kind]));
        if(r.delta_ms&&r.delta_ms.some(Boolean)) tags.append(item("起止偏移 "+r.delta_ms.join(" / ")+" ms"));
        line.append(tags);
        roles.forEach((s,i)=>{
          const cell=block();
          if(!r[s].length)cell.append(node("span","—"));
          for(const c of r[s])cell.append(node("p",c.text),play(i,c.ms));
          line.append(cell);
        });
        result.append(line);
      }
      total.textContent=n+" / "+cues.rows.length+" 组";
    };
    filter.oninput();
  }else if(cues.status!=="srt")append(alert(cues));
  const sound=block("soundPair");
  append(node("h3","声音与动态"),item("按各稿绝对时间测量。内容不同时，电平差不能直接解释为增益。低声段按 20 ms 分块，峰值 ≤ −40 dBFS，持续至少 250 ms。"),sound);
  roles.forEach((s,i)=>{
    const a=d.audio[s], cell=block("meter");
    sound.append(cell);
    cell.append(node("strong",title(i)));
    if(a.status!=="measured"){cell.append(alert(a));return;}
    const canvas=node("canvas");
    canvas.width=680;canvas.height=106;
    canvas.setAttribute("aria-label","AB"[i]+" 声道峰值包络");
    const ctx=canvas.getContext("2d"), w=canvas.width/a.waveform.length;
    ctx.fillStyle=i?"#ffc07d":"#72e0cb";
    a.waveform.forEach((p,j)=>{const h=Math.max(1,Math.min(1,p)*52);ctx.fillRect(j*w,53-h,Math.max(1,w-.7),2*h);});
    cell.append(item(span([a.start_ms,a.end_ms])+"　·　"+a.channels+" 声道"),canvas);
    const fmt=v=>v??"无读数";
    cell.append(pills(fmt(a.lufs)+" LUFS",fmt(a.true_peak_dbtp)+" dBTP","RMS "+fmt(a.rms_dbfs)+" dBFS"),
      item("峰值 "+fmt(a.peak_dbfs)+" dBFS　满刻度采样帧 "+a.full_scale_frames+"　低声共 "+a.quiet_total_ms+" ms"));
    if(a.peak_dbfs!==null)cell.append(play(i,[Math.max(a.start_ms,a.peak_ms-650),Math.min(a.end_ms,a.peak_ms+650)],"回听峰值 "+sec(a.peak_ms)+" s"));
    if(a.quiet_ms.length){
      const list=node("details");
      list.append(node("summary","低声区间 · "+a.quiet_ms.length));
      for(const t of a.quiet_ms)list.append(play(i,t));
      cell.append(list);
    }
  });
  if(d.audio.delta?.rms_dbfs!=null)append(item("右稿减左稿　RMS "+d.audio.delta.rms_dbfs+" dB","focus"));
}
