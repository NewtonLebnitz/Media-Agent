"use strict";
// Render only text and local media. The server publishes a read-only snapshot.
const byId = id => document.getElementById(id);
const kindText = {anchor:"Start",edit:"Edit",step:"Intermediate step",preview:"Preview",conflict:"Conflict"};
const noteText = {request:"Request",suggestion:"Suggestion",decision:"Decision",feedback:"Feedback",review:"Review",pending:"Open question"};
const depText = {missing:"Missing input",snapshot:"Original snapshot",font_required:"Check fonts before rendering text again",
  older_history_unknown:"Earlier steps unknown",direct_inputs_present_replay_unverified:"Direct inputs available. Full replay unverified."};
const opText = {import:"Import",trim:"Trim",gain:"Gain",region:"Local adjustment",color:"Color",grade:"Color",
  rollback:"Restored copy",text:"Text",concat:"Join",crop:"Crop",captions:"Captions","remove-pauses":"Shorten pauses",
  sharpen:"Sharpen",cutout:"Cutout",transcode:"Transcode"};
const revisionName = r => r ? "R"+r.seq+"  "+r.title : "Unknown";
const mediaSize = s => [s.width ? s.width+" × "+s.height : "",s.seconds ? s.seconds.toFixed(3)+" s" : "",
  s.cues ? s.cues+" captions" : ""].filter(Boolean).join(" · ");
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
  for (const n of row.notes) el.append(node("p",(noteText[n.kind]||n.kind)+" "+n.body,"decision"));
  if (row.captions) {
    const subtitles=node("details");
    subtitles.append(node("summary","Caption text and timing"));
    subtitles.append(node("pre",row.captions,"transcript"));
    el.append(subtitles);
  }
  const d=node("details");
  d.append(node("summary","Operation, files and selection"));
  const params=Object.entries(s.parameters).filter(([,v])=>v!=null)
    .map(([k,v])=>k+" = "+JSON.stringify(v)).join(" ");
  if (params) d.append(node("p",params));
  if (s.ranges) d.append(node("p","Input ranges (s) "+JSON.stringify(s.ranges)));
  d.append(node("p","Revision "+row.id),node("p","Media "+row.version),node("p","SHA-256 "+s.media_hash));
  for (const input of s.sources) d.append(node("p","Input "+input));
  for (const n of e.marks.filter(n=>n.version===row.version))
    d.append(node("p",n.role+" · "+n.note+" · "+n.stamp.slice(0,10)));
  d.append(node("p",(row.verified?"File hash verified on open":"File not fully verified on open")+" · "+
    (depText[row.dependencies?.status]||"Check dependencies")));
  el.append(d);
}
function refreshComparison(data) {
  refreshDeep(data);
  const e=data.editions;
  const root=byId("overview");
  root.replaceChildren();
  root.hidden=false;
  const [a,b]=["before","after"].map(side=>e.history.find(r=>r.version===byId(side).value));
  if (!a||!b) { root.append(node("p","Select a revision on each side.")); return; }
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
  const flags=[a===b?"Same revision":shared?"Common source R"+shared.seq:"Unknown common source",
    x.media_hash===y.media_hash?"Identical primary files":"Primary files differ",
    Object.keys({...x.attachments,...y.attachments}).some(k=>x.attachments[k]!==y.attachments[k])?"Sidecars differ":"Same sidecars"];
  if (delta!==null) flags.push(delta?(delta>0?"Longer by ":"Shorter by ")+Math.abs(delta)+" s":"Same duration");
  if (x.width && y.width && (x.width!==y.width||x.height!==y.height)) flags.push("Frame size changed");
  if (JSON.stringify(x.sources)!==JSON.stringify(y.sources)) flags.push("Input or order changed");
  if (JSON.stringify(x.ranges)!==JSON.stringify(y.ranges)) flags.push("Input ranges changed");
  if (x.operation!==y.operation) flags.push("Last operation changed");
  if (JSON.stringify(x.parameters)!==JSON.stringify(y.parameters)) flags.push("Final parameters changed");
  for (const label of flags) chips.append(node("span",label));
  root.append(chips);
  const descriptions=node("div",null,"grid");
  for (const row of [a,b]) {
    const el=node("div",null,"summary-card");
    describeEdition(el,row,e);
    descriptions.append(el);
  }
  root.append(descriptions);
  const swap=editionButton("Swap sides",()=>{
    const l=byId("before"),r=byId("after");
    [l.value,r.value]=[r.value,l.value]; l.onchange();r.onchange();
  });
  const controls=node("div",null,"controls");
  controls.append(swap,node("span","Compare saved files and the last operation. Earlier steps may be unknown.","detail"));
  root.append(controls);
}
function renderHistory(data) {
  const e=data.editions, area=byId("editions");
  area.hidden=false;
  document.title=e.work.title+" · Compare revisions";
  document.querySelector("h1").textContent=e.work.title+" / Compare revisions";
  byId("before-title").textContent="A · Reference";
  byId("after-title").textContent="B · Comparison";
  const byRev=new Map(e.history.map(r=>[r.id,r]));
  const names=new Map(e.branches.map(b=>[b.id,b.name]));
  const versionLabel=v=>!v?"None selected":revisionName(e.history.find(r=>r.version===v));
  const status=node("p","Working · "+versionLabel(e.work.working)+" / Approved · "+versionLabel(e.work.approved)+
    " · Read only. Reopen to refresh.","detail");
  byId("overview").before(status);
  const tabs=node("div",null,"controls");
  const log=node("div",null,"rows");
  const steps=node("input"); steps.type="checkbox"; steps.id="steps";
  const label=node("label"," Show intermediate steps");label.prepend(steps);
  const query=node("input"); query.type="search";query.placeholder="Search titles, reasons or feedback";
  query.setAttribute("aria-label",query.placeholder);
  const toolbar=node("div",null,"controls");toolbar.append(query,label);
  const desc=node("p",null,"detail");
  area.append(node("h2","Revision history"),tabs,desc,toolbar,log);
  let selected=null;
  function render() {
    log.replaceChildren();
    desc.textContent=selected?selected.reason+" · Based on R"+byRev.get(selected.base).seq:"Trace each revision to its parent. Previews and conflicts leave the branch head unchanged.";
    for (const row of [...e.history].reverse()) {
      if (!steps.checked && row.kind==="step") continue;
      if (selected && row.origin!==selected.id && row.id!==selected.base) continue;
      const title=revisionName(row);
      if (![title,row.reason,row.version,...row.notes.map(n=>n.body)].join(" ").toLowerCase().includes(query.value.toLowerCase().trim())) continue;
      const item=node("div",null,"line");
      const part=node("div",null,"record");
      const parent=byRev.get(row.parent);
      const heads=e.branches.filter(b=>b.head===row.id).map(b=>b.name+(b.archived?" (archived)":" Head"));
      const owned=e.branches.some(b=>b.id===row.origin && b.head===row.id);
      const tags=[kindText[row.kind],owned?"":names.get(row.origin),...heads,
        row.version===e.work.working?"Working":"",row.version===e.work.approved?"Approved":"",
        row.unavailable?"File error":"",row.stamp.slice(0,10)].filter(Boolean);
      part.append(node("strong",title),node("p",tags.join(" · "),"detail"),node("p",row.reason,"why"));
      const buttons=node("div",null,"controls");
      for (const [side,title] of [["before","Set left"],["after","Set right"]]) {
        const btn=editionButton(title,()=>{
          const s=byId(side);s.value=row.version;s.onchange();byId("overview").scrollIntoView({block:"start"});
        });
        btn.disabled=!!row.unavailable;
        buttons.append(btn);
      }
      item.append(node("span",parent?"↳ R"+parent.seq:"Start","origin"),part,buttons);
      log.append(item);
    }
    if (!log.childElementCount) log.append(node("p","No matching revisions."));
  }
  for (const b of [null,...e.branches]) {
    const button=editionButton(b?b.name+(b.archived?" · Archived":""):"All branches",()=>{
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
