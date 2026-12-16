"use strict";

const node = (name, text, className) => {
  const element = document.createElement(name);
  if (text) element.textContent = text;
  if (className) element.className = className;
  return element;
};

const mediaUrl = (version, file) => "media/" + version.id + "/" + encodeURIComponent(file);

function copyButton(text, value, status) {
  const button = node("button", text);
  button.onclick = async () => {
    try {
      await navigator.clipboard.writeText(value());
      status.textContent = "Copied";
    } catch {
      status.textContent = value();
    }
  };
  return button;
}

function imagePreview(container, version) {
  const photo = node("div", null, "photo");
  const img = node("img");
  img.src = mediaUrl(version, version.artifact);
  img.alt = "Selected image";
  img.draggable = false;
  const selection = node("div", null, "selection");
  selection.hidden = true;
  photo.append(img, selection);
  const status = node("p", "Drag to select", "status");
  const commands = node("div", null, "controls");
  let rect = "";
  let anchor = null;
  const copy = copyButton("Copy selection", () => rect, status);
  copy.disabled = true;
  commands.append(copy);
  container.append(photo, status, commands);

  function point(event) {
    const bounds = img.getBoundingClientRect();
    const clamp = (value) => Math.max(0, Math.min(1, value));
    return [clamp((event.clientX - bounds.left) / bounds.width),
            clamp((event.clientY - bounds.top) / bounds.height)];
  }
  function update(event) {
    const [x, y] = point(event);
    const [left, top] = [Math.min(x, anchor[0]), Math.min(y, anchor[1])];
    const [right, bottom] = [Math.max(x, anchor[0]), Math.max(y, anchor[1])];
    const px = Math.round(left * img.naturalWidth);
    const py = Math.round(top * img.naturalHeight);
    const w = Math.round(right * img.naturalWidth) - px;
    const h = Math.round(bottom * img.naturalHeight) - py;
    selection.style.left = px * 100 / img.naturalWidth + "%";
    selection.style.top = py * 100 / img.naturalHeight + "%";
    selection.style.width = w * 100 / img.naturalWidth + "%";
    selection.style.height = h * 100 / img.naturalHeight + "%";
    rect = "--rect " + [px, py, w, h].join(" ");
    copy.disabled = w < 1 || h < 1;
    status.textContent = rect;
  }
  photo.onpointerdown = (event) => {
    if (event.button !== 0 || !img.naturalWidth) return;
    photo.setPointerCapture(event.pointerId);
    anchor = point(event);
    selection.hidden = false;
    update(event);
  };
  photo.onpointermove = (event) => { if (anchor) update(event); };
  photo.onpointerup = (event) => {
    if (anchor) update(event);
    anchor = null;
  };
  photo.onpointercancel = () => { anchor = null; };
  img.onerror = () => { status.textContent = "Image format unavailable. Download to view."; };
}

function avPreview(container, version, initialTime) {
  const player = node(version.kind);
  const controls = node("div", null, "controls");
  player.controls = true;
  player.preload = "metadata";
  player.src = mediaUrl(version, version.artifact);
  if (Number.isFinite(initialTime) && initialTime > 0 && initialTime < version.seconds) {
    if (version.kind === "video") {
      // The native paused overlay covers hard subtitles in a side-by-side comparison.
      player.controls = false;
      player.preload = "auto";
      const resume = node("button", "Play from " + initialTime + " s");
      resume.onclick = () => player.play().catch(() => { player.controls = true; });
      player.addEventListener("play", () => {
        player.controls = true;
        resume.remove();
      }, {once: true});
      controls.append(resume);
    }
    player.addEventListener("loadedmetadata", () => {
      player.currentTime = initialTime;
    }, { once: true });
  }
  if (version.kind === "video" && version.sidecars.includes("captions.vtt")) {
    const track = node("track");
    track.kind = "captions";
    track.label = "Captions";
    track.src = mediaUrl(version, "captions.vtt");
    track.default = true;
    player.append(track);
  }
  const status = node("p", null, "status");
  const inputs = ["Start", "End"].map((label, index) => {
    const field = node("input");
    field.type = "number";
    field.step = "0.001";
    field.min = "0";
    field.max = version.seconds;
    field.setAttribute("aria-label", label + " in seconds");
    field.value = index ? version.seconds.toFixed(3) : "0";
    const wrapper = node("label", label + " ");
    wrapper.append(field);
    const set = node("button", "Set from playback · " + label);
    set.onclick = () => { field.value = player.currentTime.toFixed(3); };
    controls.append(wrapper, set);
    return field;
  });
  function range() {
    const [start, end] = inputs.map((field) => field.valueAsNumber);
    if (!(start >= 0 && end > start && end <= version.seconds + 0.001)) {
      status.textContent = "Enter a valid start and end in seconds.";
      return null;
    }
    return [start, end];
  }
  const play = node("button", "Play range");
  let stopAt = null;
  let stopTimer;
  function checkEnd() {
    clearTimeout(stopTimer);
    if (stopAt === null || player.paused) return;
    const remaining = stopAt - player.currentTime;
    if (remaining > 0) {
      stopTimer = setTimeout(checkEnd, Math.max(5, remaining * 1000 / player.playbackRate));
      return;
    }
    player.pause();
    player.currentTime = stopAt;
    stopAt = null;
  }
  play.onclick = () => {
    const selected = range();
    if (!selected) return;
    player.currentTime = selected[0];
    stopAt = selected[1];
    player.play().then(checkEnd).catch(() => { status.textContent = "Playback unavailable in this browser."; });
  };
  player.playExcerpt = (start,end) => {
    if (!player.isConnected) return;
    inputs[0].value=start.toFixed(3);
    inputs[1].value=Math.min(end,version.seconds).toFixed(3);
    play.click();
  };
  player.ontimeupdate = checkEnd;
  player.onplaying = checkEnd;
  player.onratechange = checkEnd;
  player.onended = () => { stopAt = null; };
  player.onerror = () => { status.textContent = "Unsupported format. Download the file or transcode it."; };
  const copy = node("button", "Copy time range");
  copy.onclick = async () => {
    const selected = range();
    if (!selected) return;
    const value = "--start " + selected[0] + " --end " + selected[1];
    try { await navigator.clipboard.writeText(value); } catch {}
    status.textContent = value;
  };
  controls.append(play, copy);
  container.append(player, controls, status);
}

async function init() {
  const response = await fetch("versions.json");
  if (!response.ok) throw new Error();
  const data = await response.json();
  const params = new URLSearchParams(location.search);
  document.getElementById("project").textContent = data.project;
  const titles = new Map((data.editions?.history || []).map(row =>
    [row.version, "R" + row.seq + " · " + row.title]));
  for (const name of ["before", "after"]) {
    const select = document.getElementById(name);
    const container = document.getElementById(name + "-media");
    select.append(new Option("Choose a version", ""));
    for (const version of [...data.versions].reverse()) {
      const brief=titles.get(version.id);
      const label = [...(version.labels || []), brief || version.operation, brief ? null : version.id].filter(Boolean).join(" · ");
      select.append(new Option(label, version.id));
    }
    select.value = data[name] || "";
    select.onchange = () => {
      container.querySelector("video, audio")?.pause();
      container.replaceChildren();
      const version = data.versions.find((item) => item.id === select.value);
      if (!version) { if (data.editions) refreshComparison(data); return; }
      if (version.kind === "image") imagePreview(container, version);
      else avPreview(container, version,
        version.id === data[name] ? Number(params.get(name + "Time")) : 0);
      const links = node("div", null, "controls");
      const primary = node("a", "Download media");
      primary.href = mediaUrl(version, version.artifact);
      primary.download = version.artifact;
      links.append(primary);
      for (const file of version.sidecars) {
        const link = node("a", file);
        link.href = mediaUrl(version, file);
        links.append(link);
      }
      container.append(links);
      if (data.editions) refreshComparison(data);
    };
    select.onchange();
  }
  if (data.editions) renderHistory(data);
}

init().catch(() => {
  document.getElementById("page-error").textContent = "Could not read project versions.";
});
