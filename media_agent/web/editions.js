"use strict";
// Render only text and local media. The server publishes a read-only snapshot.
const byId = id => document.getElementById(id);
const kindText = {anchor:"起点",edit:"创作稿",step:"技术步骤",preview:"预览",conflict:"冲突候选"};
const noteText = {request:"原始要求",suggestion:"建议",decision:"已决定",feedback:"反馈",review:"实际检查",pending:"待解决"};
const depText = {missing:"有输入缺失",snapshot:"原始快照",font_required:"重新排字需核对字体",
  older_history_unknown:"早期过程未知",direct_inputs_present_replay_unverified:"直接输入存在，未验证完整重做"};
const opText = {import:"导入",trim:"截取",gain:"音量",region:"局部调整",color:"调色",grade:"调色",
  rollback:"恢复副本",text:"加字",concat:"拼接",crop:"裁剪",captions:"添加字幕","remove-pauses":"去停顿",
  sharpen:"锐化",cutout:"抠图",transcode:"转码"};
const revisionName = r => r ? "R"+r.seq+"  "+r.title : "未记录";
const mediaSize = s => [s.width ? s.width+" × "+s.height : "",s.seconds ? s.seconds.toFixed(3)+" 秒" : "",
  s.cues ? s.cues+" 句字幕" : ""].filter(Boolean).join(" · ");
function editionButton(title, click) {
  const btn = node("button",title);
  btn.type="button";
  btn.onclick=click;
  return btn;
}
function describeEdition(el,row,e) {
  const s=e.summary[row.version];
  el.append(node("strong",revisionName(row)),node("p",row.reason,"why"));
  if (!s) return;
  el.append(node("p",[opText[s.operation]||s.operation,mediaSize(s)].filter(Boolean).join(" · "),"detail"));
  for (const n of row.notes) el.append(node("p",(noteText[n.kind]||n.kind)+"　"+n.body,"decision"));
  if (row.captions) {
    const subtitles=node("details");
    subtitles.append(node("summary","查看字幕时间与文字"));
    subtitles.append(node("pre",row.captions,"transcript"));
    el.append(subtitles);
  }
  const d=node("details");
  d.append(node("summary","操作、文件与选稿依据"));
  const params=Object.entries(s.parameters).filter(([,v])=>v!=null)
    .map(([k,v])=>k+" = "+JSON.stringify(v)).join("　");
  if (params) d.append(node("p",params));
  if (s.ranges) d.append(node("p","输入区间（秒） "+JSON.stringify(s.ranges)));
  d.append(node("p","稿件 "+row.id),node("p","媒体 "+row.version),node("p","SHA-256 "+s.media_hash));
  for (const input of s.sources) d.append(node("p","输入 "+input));
  for (const n of e.marks.filter(n=>n.version===row.version))
    d.append(node("p",n.role+" · "+n.note+" · "+n.stamp.slice(0,10)));
  d.append(node("p",(row.verified?"打开页面时已核验文件指纹":"打开页面时未全量复核此文件")+" · "+
    (depText[row.dependencies?.status]||"需核对依赖")));
  el.append(d);
}
function refreshComparison(data) {
  refreshDeep(data);
  const e=data.editions;
  const root=byId("overview");
  root.replaceChildren();
  root.hidden=false;
  const [a,b]=["before","after"].map(side=>e.history.find(r=>r.version===byId(side).value));
  if (!a||!b) { root.append(node("p","请在左右两侧各选一稿。")); return; }
  const ix=new Map(e.history.map(r=>[r.id,r]));
  function path(r) {
    const found=new Set();
    while(r&&!found.has(r.id)){ found.add(r.id);r=ix.get(r.parent); }
    return [...found];
  }
  const parents=new Set(path(a));
  const shared=ix.get(path(b).find(id=>parents.has(id)));
  const x=e.summary[a.version],y=e.summary[b.version];
  const chips=node("div",null,"chips");
  const delta=(x.seconds && y.seconds)?Math.round((y.seconds-x.seconds)*1000)/1000:null;
  const flags=[a===b?"正在查看同一稿":shared?"共同起点 R"+shared.seq:"共同起点未知",
    x.media_hash===y.media_hash?"主文件字节相同":"主文件有变化",
    Object.keys({...x.attachments,...y.attachments}).some(k=>x.attachments[k]!==y.attachments[k])?"附件有变化":"附件无变化"];
  if (delta!==null) flags.push(delta?(delta>0?"时长增加 ":"时长缩短 ")+Math.abs(delta)+" 秒":"时长一致");
  if (x.width && y.width && (x.width!==y.width||x.height!==y.height)) flags.push("画幅尺寸改变");
  if (JSON.stringify(x.sources)!==JSON.stringify(y.sources)) flags.push("输入来源或顺序改变");
  if (JSON.stringify(x.ranges)!==JSON.stringify(y.ranges)) flags.push("输入时间区间改变");
  if (x.operation!==y.operation) flags.push("末步操作不同");
  if (JSON.stringify(x.parameters)!==JSON.stringify(y.parameters)) flags.push("末步参数改变");
  for (const label of flags) chips.append(node("span",label));
  root.append(chips);
  const descriptions=node("div",null,"grid");
  for (const row of [a,b]) {
    const el=node("div",null,"summary-card");
    describeEdition(el,row,e);
    descriptions.append(el);
  }
  root.append(descriptions);
  const swap=editionButton("交换左右",()=>{
    const l=byId("before"),r=byId("after");
    [l.value,r.value]=[r.value,l.value]; l.onchange();r.onchange();
  });
  const controls=node("div",null,"controls");
  controls.append(swap,node("span","对比已保存的输出和末步操作。旧稿未知的过程不会推断。","detail"));
  root.append(controls);
}
function renderHistory(data) {
  const e=data.editions, area=byId("editions");
  area.hidden=false;
  document.title=e.work.title+" · 版本对比";
  document.querySelector("h1").textContent=e.work.title+" / 版本对比";
  byId("before-title").textContent="A　对照稿";
  byId("after-title").textContent="B　比较稿";
  const byRev=new Map(e.history.map(r=>[r.id,r]));
  const names=new Map(e.branches.map(b=>[b.id,b.name]));
  const versionLabel=v=>!v?"尚未选择":revisionName(e.history.find(r=>r.version===v));
  const status=node("p","工作稿　"+versionLabel(e.work.working)+"　 /　确认稿　"+versionLabel(e.work.approved)+
    "　 ·　只读快照，重新打开可刷新","detail");
  byId("overview").before(status);
  const tabs=node("div",null,"controls");
  const log=node("div",null,"rows");
  const steps=node("input"); steps.type="checkbox"; steps.id="steps";
  const label=node("label"," 显示技术步骤");label.prepend(steps);
  const query=node("input"); query.type="search";query.placeholder="搜索标题、原因或反馈";
  query.setAttribute("aria-label",query.placeholder);
  const toolbar=node("div",null,"controls");toolbar.append(query,label);
  const desc=node("p",null,"detail");
  area.append(node("h2","创作历史"),tabs,desc,toolbar,log);
  let selected=null;
  function render() {
    log.replaceChildren();
    desc.textContent=selected?selected.reason+"　·　从 R"+byRev.get(selected.base).seq+" 开始":"沿父稿编号追溯来源，预览和冲突候选均不会取代分支当前稿。";
    for (const row of [...e.history].reverse()) {
      if (!steps.checked && row.kind==="step") continue;
      if (selected && row.origin!==selected.id && row.id!==selected.base) continue;
      const title=revisionName(row);
      if (![title,row.reason,row.version,...row.notes.map(n=>n.body)].join(" ").toLowerCase().includes(query.value.toLowerCase().trim())) continue;
      const item=node("div",null,"line");
      const part=node("div",null,"record");
      const parent=byRev.get(row.parent);
      const heads=e.branches.filter(b=>b.head===row.id).map(b=>b.name+(b.archived?"（已归档）":" 当前稿"));
      const owned=e.branches.some(b=>b.id===row.origin && b.head===row.id);
      const tags=[kindText[row.kind],owned?"":names.get(row.origin),...heads,
        row.version===e.work.working?"工作稿":"",row.version===e.work.approved?"确认稿":"",
        row.unavailable?"文件异常":"",row.stamp.slice(0,10)].filter(Boolean);
      part.append(node("strong",title),node("p",tags.join(" · "),"detail"),node("p",row.reason,"why"));
      const buttons=node("div",null,"controls");
      for (const [side,title] of [["before","放左侧"],["after","放右侧"]]) {
        const btn=editionButton(title,()=>{
          const s=byId(side);s.value=row.version;s.onchange();byId("overview").scrollIntoView({block:"start"});
        });
        btn.disabled=!!row.unavailable;
        buttons.append(btn);
      }
      item.append(node("span",parent?"↳ R"+parent.seq:"起点","origin"),part,buttons);
      log.append(item);
    }
    if (!log.childElementCount) log.append(node("p","未找到匹配的版本。"));
  }
  for (const b of [null,...e.branches]) {
    const button=editionButton(b?b.name+(b.archived?" · 已归档":""):"全部分支",()=>{
      selected=b;
      for (const el of tabs.children) el.setAttribute("aria-pressed",String(el===button));
      render();
    });
    button.setAttribute("aria-pressed",String(!b));
    tabs.append(button);
  }
  steps.onchange=query.oninput=render;
  render();
}
