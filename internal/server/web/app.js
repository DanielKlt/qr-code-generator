"use strict";

const $ = (id) => document.getElementById(id);
const form = $("form");
let overlay = "scan-me";
let previewUrl = null;
let timer = null;
let seq = 0;

function fillSelect(el, values, def) {
  el.replaceChildren(...values.map((v) => new Option(v, v, false, v === def)));
}

function params(format) {
  const fd = new FormData(form);
  fd.delete("logo");
  if ($("transparent").checked) fd.set("bg", "transparent");
  fd.set("overlay", overlay);
  fd.set("format", format);
  return fd;
}

function apiLink(format) {
  const q = new URLSearchParams(params(format));
  return `${location.origin}/api/qr?${q}`;
}

async function render(format = "png", download = false) {
  const fd = params(format);
  const logo = $("logo").files[0];
  if (logo) fd.set("logo", logo);
  if (download) fd.set("download", "1");
  const res = await fetch("/api/qr", { method: "POST", body: fd });
  if (!res.ok) {
    const body = await res.json().catch(() => ({ error: res.statusText }));
    throw new Error(body.error || res.statusText);
  }
  return res.blob();
}

async function refresh() {
  const mine = ++seq;
  try {
    const blob = await render("png");
    if (mine !== seq) return;
    if (previewUrl) URL.revokeObjectURL(previewUrl);
    previewUrl = URL.createObjectURL(blob);
    $("preview").src = previewUrl;
    $("thumb").src = previewUrl;
    $("preview").hidden = false;
    $("error").hidden = true;
  } catch (e) {
    if (mine !== seq) return;
    $("error").textContent = e.message;
    $("error").hidden = false;
  }
}

function schedule() {
  clearTimeout(timer);
  timer = setTimeout(refresh, 200);
}

async function download(format) {
  try {
    const blob = await render(format, true);
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = `qr-code.${format}`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  } catch (e) {
    $("error").textContent = e.message;
    $("error").hidden = false;
  }
}

function selectPreset(p) {
  overlay = p.id;
  for (const b of $("presets").children) b.setAttribute("aria-checked", String(b.dataset.id === p.id));
  // The preset decides label, frame and icon; the user can change them afterwards.
  $("label").value = "";
  $("label").placeholder = p.label || "no label";
  $("frame").value = p.frame;
  $("icon").value = p.icon;
  schedule();
}

async function init() {
  const opts = await (await fetch("/api/options")).json();
  fillSelect($("frame"), opts.frames, "bottom");
  fillSelect($("icon"), opts.icons.filter((i) => i !== "logo"), "none");
  fillSelect($("style"), opts.styles, "square");
  fillSelect($("level"), opts.levels, "M");
  for (const p of opts.presets) {
    const b = document.createElement("button");
    b.type = "button";
    b.role = "radio";
    b.dataset.id = p.id;
    b.textContent = p.label || "None";
    b.addEventListener("click", () => selectPreset(p));
    $("presets").append(b);
  }
  selectPreset(opts.presets.find((p) => p.id === overlay));
}

form.addEventListener("input", (e) => {
  if (e.target.id === "size") $("sizeOut").value = e.target.value;
  if (e.target.id === "margin") $("marginOut").value = e.target.value;
  if (e.target.id === "fg") $("frame_color").value = e.target.value;
  schedule();
});
form.addEventListener("submit", (e) => e.preventDefault());
$("dlPng").addEventListener("click", () => download("png"));
$("dlSvg").addEventListener("click", () => download("svg"));
$("dlPngBar").addEventListener("click", () => download("png"));
$("dlSvgBar").addEventListener("click", () => download("svg"));
$("thumbBtn").addEventListener("click", () => $("previewCard").scrollIntoView({ behavior: "smooth" }));

// Phones: once the preview has scrolled away, show the bottom bar with a live thumbnail
// (the bar is only displayed by the phone media query).
if ("IntersectionObserver" in window) {
  new IntersectionObserver(([entry]) => {
    const show = !entry.isIntersecting;
    $("mobileBar").hidden = !show;
    document.body.classList.toggle("has-bar", show);
  }, { threshold: 0.15 }).observe($("previewCard"));
}

$("copyLink").addEventListener("click", async () => {
  const link = apiLink("png");
  try {
    await navigator.clipboard.writeText(link);
    $("copyLink").textContent = "Copied";
  } catch {
    prompt("API link", link);
  }
  setTimeout(() => ($("copyLink").textContent = "Copy API link"), 1500);
});

init().catch((e) => {
  $("error").textContent = `Could not load options: ${e.message}`;
  $("error").hidden = false;
});
