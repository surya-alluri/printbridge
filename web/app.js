"use strict";
const $ = (s, el=document) => el.querySelector(s);
const $$ = (s, el=document) => [...el.querySelectorAll(s)];

const state = {
  status: null, printers: [], defaultPrinter: "",
  uploadToken: null, files: [], rotate: 0,
  settings: null, printerStatus: {}, wizardStep: 0, wizardPrinter: "",
  selectedPages: new Set(), previewPage: 1, lpdPrinters: [],
};

const MEDIA_LABELS = {
  "iso_a4_210x297mm":"A4 · 210×297", "iso_a5_148x210mm":"A5 · 148×210",
  "iso_a6_105x148mm":"A6 · 105×148", "iso_a3_297x420mm":"A3 · 297×420",
  "na_letter_8.5x11in":"Letter · 8.5×11in", "na_legal_8.5x14in":"Legal · 8.5×14in",
  "na_executive_7.25x10.5in":"Executive", "oe_photo-l_3.5x5in":"Photo L · 3.5×5in",
  "na_index-4x6_4x6in":"Photo 4×6in", "oe_photo-2l_5x7in":"Photo 5×7in",
  "jpn_hagaki_100x148mm":"Hagaki postcard", "iso_b5_176x250mm":"B5",
  "na_govt-letter_8x10in":"8×10in",
};
const DEFAULT_MEDIA = Object.keys(MEDIA_LABELS);

async function api(path, opts={}) {
  const headers = {...(opts.headers||{})};
  const pin = localStorage.getItem("pb_pin");
  if (pin) document.cookie = "pb_pin=" + encodeURIComponent(pin) + "; path=/; SameSite=Strict";
  if (pin) headers["X-PrintBridge-PIN"] = pin;
  const res = await fetch(path, {...opts, headers});
  const data = await res.json().catch(() => ({}));
  if (res.status === 401 && data.pinRequired) {
    $("#pin-gate").classList.remove("hidden");
    throw new Error("PIN required");
  }
  if (!res.ok) throw new Error(data.error || ("Request failed ("+res.status+")"));
  return data;
}
const postJSON = (path, body) => api(path, {method:"POST", headers:{"Content-Type":"application/json"}, body:JSON.stringify(body||{})});

let toastTimer;
function toast(msg) {
  const t = $("#toast");
  t.textContent = msg;
  t.classList.remove("hidden");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => t.classList.add("hidden"), 4200);
}
function esc(s) {
  return String(s ?? "").replace(/[&<>"']/g, c => ({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c]));
}
function fmtSize(n) {
  if (!n) return "";
  if (n < 1024) return n+" B";
  if (n < 1048576) return (n/1024).toFixed(0)+" KB";
  return (n/1048576).toFixed(1)+" MB";
}

/* ---------- navigation ---------- */
const TITLES = {print:"Print", printers:"Printers", queue:"Queue", settings:"Settings"};
function showScreen(name) {
  $$(".nav-btn").forEach(b => b.classList.toggle("active", b.dataset.screen === name));
  $$(".screen").forEach(s => s.classList.toggle("active", s.id === "screen-"+name));
  $("#screen-title").textContent = TITLES[name];
  if (name === "queue") loadJobs();
  if (name === "printers") renderPrinters();
}
$$(".nav-btn").forEach(b => b.addEventListener("click", () => showScreen(b.dataset.screen)));

/* ---------- settings form ---------- */
function segmented(id, value) {
  const el = $(id);
  if (value !== undefined) {
    $$("button", el).forEach(b => b.classList.toggle("active", b.dataset.v === String(value)));
  }
  const active = $("button.active", el);
  return active ? active.dataset.v : "";
}
$$(".segmented").forEach(seg => {
  $$("button", seg).forEach(b => b.addEventListener("click", () => {
    $$("button", seg).forEach(x => x.classList.toggle("active", x === b));
    updateSummary();
  }));
});

function readSettings() {
  return {
    copies: Math.max(1, parseInt($("#set-copies").value || "1", 10)),
    collate: $("#set-collate").checked,
    pageRange: $("#set-pages").value.trim(),
    colorMode: segmented("#set-color"),
    duplex: segmented("#set-duplex"),
    media: $("#set-media").value,
    mediaType: $("#set-mediatype").value,
    mediaSource: "",
    quality: parseInt($("#set-quality").value, 10),
    orientation: $("#set-orientation").value,
    scaling: $("#set-scaling").value,
    numberUp: parseInt($("#set-numberup").value, 10),
    reverse: $("#set-reverse").checked,
    rotate: state.rotate,
    contentOptimize: $("#set-content").value,
  };
}
function applySettings(s) {
  if (!s) return;
  $("#set-copies").value = s.copies || 1;
  $("#set-collate").checked = !!s.collate;
  $("#set-pages").value = s.pageRange || "";
  segmented("#set-color", s.colorMode || "color");
  segmented("#set-duplex", s.duplex || "one-sided");
  if (s.media) ensureMediaOption(s.media), $("#set-media").value = s.media;
  $("#set-mediatype").value = s.mediaType || "";
  $("#set-quality").value = String(s.quality || 4);
  $("#set-orientation").value = s.orientation || "portrait";
  $("#set-scaling").value = s.scaling || "fit";
  $("#set-numberup").value = String(s.numberUp || 1);
  $("#set-reverse").checked = !!s.reverse;
  $("#set-content").value = s.contentOptimize || "auto";
  updateSummary();
}
function ensureMediaOption(media) {
  const sel = $("#set-media");
  if (![...sel.options].some(o => o.value === media)) {
    const o = document.createElement("option");
    o.value = media; o.textContent = MEDIA_LABELS[media] || media;
    sel.appendChild(o);
  }
}
function fillMediaOptions(list) {
  const sel = $("#set-media");
  const current = sel.value;
  sel.innerHTML = "";
  (list && list.length ? list : DEFAULT_MEDIA).forEach(m => ensureMediaOption(m));
  if (current) { ensureMediaOption(current); sel.value = current; }
}

function updateSummary() {
  const s = readSettings();
  const totalPages = state.files.reduce((n,f) => n + (f.pages || 1), 0);
  const pages = state.selectedPages.size ? state.selectedPages.size : totalPages;
  const sheets = state.files.length
    ? Math.ceil(pages / Math.max(1,s.numberUp)) * s.copies : 0;
  const bits = [];
  if (state.files.length) bits.push(`${pages} page${pages===1?"":"s"} × ${s.copies} cop${s.copies===1?"y":"ies"} ≈ ${sheets} sheet${sheets===1?"":"s"}`);
  bits.push(MEDIA_LABELS[s.media] || s.media);
  bits.push(s.colorMode === "monochrome" ? "B/W" : "Colour");
  bits.push(s.duplex === "one-sided" ? "one-sided" : "duplex");
  $("#print-summary").textContent = bits.join(" · ");
  $("#print-btn").disabled = !(state.uploadToken && $("#set-printer").value);
}
["set-copies","set-pages","set-media","set-mediatype","set-quality","set-orientation",
 "set-scaling","set-numberup","set-content","set-collate","set-reverse","set-printer"]
 .forEach(id => $("#"+id).addEventListener("change", updateSummary));
$("#copies-minus").addEventListener("click", () => { $("#set-copies").value = Math.max(1, (+$("#set-copies").value||1)-1); updateSummary(); });
$("#copies-plus").addEventListener("click", () => { $("#set-copies").value = Math.min(99, (+$("#set-copies").value||1)+1); updateSummary(); });

/* ---------- files ---------- */
const dropzone = $("#dropzone"), fileInput = $("#file-input");
dropzone.addEventListener("click", () => fileInput.click());
dropzone.addEventListener("keydown", e => { if (e.key === "Enter" || e.key === " ") fileInput.click(); });
["dragover","dragenter"].forEach(ev => dropzone.addEventListener(ev, e => { e.preventDefault(); dropzone.classList.add("drag"); }));
["dragleave","drop"].forEach(ev => dropzone.addEventListener(ev, e => { e.preventDefault(); dropzone.classList.remove("drag"); }));
dropzone.addEventListener("drop", e => uploadFiles([...e.dataTransfer.files]));
fileInput.addEventListener("change", () => uploadFiles([...fileInput.files]));
async function uploadFiles(files) {
  if (!files.length) return;
  const form = new FormData();
  files.forEach(f => form.append("files", f));
  toast("Preparing file…");
  try {
    const data = await api("/api/upload", {method:"POST", body:form});
    state.uploadToken = data.token;
    state.files = data.files;
    state.rotate = 0;
    state.selectedPages = new Set();
    state.previewPage = 1;
    $("#set-pages").value = "";
    showFileCard(files[0]);
    updateSummary();
    toast("Ready to print");
  } catch (err) { toast(err.message); }
}
function previewURL(page, thumb) {
  return `/api/preview?token=${encodeURIComponent(state.uploadToken)}&page=${page}${thumb ? "&thumb=1" : ""}`;
}
function totalPages() {
  return state.files.reduce((n,f) => n + (f.pages || 1), 0);
}
function canonicalRange(pages) {
  const sorted = [...pages].sort((a,b) => a-b);
  const parts = [];
  let start = sorted[0], prev = sorted[0];
  const flush = () => parts.push(start === prev ? String(start) : start + "-" + prev);
  for (const p of sorted.slice(1)) {
    if (p === prev + 1) prev = p;
    else { flush(); start = prev = p; }
  }
  if (sorted.length) flush();
  return parts.join(",");
}
function syncSelectionToInput() {
  $("#set-pages").value = state.selectedPages.size ? canonicalRange(state.selectedPages) : "";
  $$("#thumbs .thumb").forEach(t => {
    const p = +t.dataset.page;
    t.classList.toggle("selected", state.selectedPages.has(p));
    t.classList.toggle("previewing", p === state.previewPage);
  });
  updateSummary();
}
function renderThumbs() {
  const total = totalPages();
  const card = $("#pages-card");
  if (!state.uploadToken || total < 2) { card.classList.add("hidden"); return; }
  card.classList.remove("hidden");
  const box = $("#thumbs");
  box.innerHTML = "";
  for (let p = 1; p <= total; p++) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "thumb";
    btn.dataset.page = p;
    btn.setAttribute("aria-label", "Page " + p);
    btn.innerHTML = `<span class="tick">✓</span><img loading="lazy" alt="Page ${p} preview" src="${previewURL(p, true)}"><span class="pno">Page ${p}</span>`;
    btn.addEventListener("click", () => {
      state.previewPage = p;
      if (state.selectedPages.has(p)) state.selectedPages.delete(p);
      else state.selectedPages.add(p);
      showLargePreview();
      syncSelectionToInput();
    });
    box.appendChild(btn);
  }
  syncSelectionToInput();
}
function showLargePreview() {
  const box = $("#preview-box");
  box.innerHTML = "";
  const img = document.createElement("img");
  img.src = previewURL(state.previewPage, false);
  img.alt = "Preview of page " + state.previewPage;
  img.style.transform = `rotate(${state.rotate}deg)`;
  img.onerror = () => { box.innerHTML = `<div id="preview-empty">Preview unavailable — install poppler-utils on the Linux computer</div>`; };
  box.appendChild(img);
}
function showFileCard(localFile) {
  $("#file-card").classList.remove("hidden");
  const f = state.files[0];
  $("#file-name").textContent = state.files.length > 1
    ? `${state.files.length} photos` : f.name;
  $("#file-info").textContent = [
    f.kind.toUpperCase(), f.pages ? f.pages+" pages" : "", fmtSize(f.size),
    state.rotate ? "rotated "+state.rotate+"°" : "",
    totalPages() > 1 ? "previewing page "+state.previewPage : "",
  ].filter(Boolean).join(" · ");
  showLargePreview();
  renderThumbs();
}
$("#pages-all-btn").addEventListener("click", () => {
  state.selectedPages.clear(); syncSelectionToInput();
});
$("#pages-odd-btn").addEventListener("click", () => {
  state.selectedPages = new Set();
  for (let p = 1; p <= totalPages(); p += 2) state.selectedPages.add(p);
  syncSelectionToInput();
  toast("Odd pages selected — for manual duplex, print these, flip the stack, then Even only");
});
$("#pages-even-btn").addEventListener("click", () => {
  state.selectedPages = new Set();
  for (let p = 2; p <= totalPages(); p += 2) state.selectedPages.add(p);
  $("#set-reverse").checked = true;
  syncSelectionToInput();
  toast("Even pages selected in reverse — flip the odd stack back into the tray first");
});
$("#set-pages").addEventListener("change", e => {
  const val = e.target.value.trim();
  state.selectedPages = new Set();
  if (val) {
    val.split(",").forEach(part => {
      const m = part.trim().match(/^(\d+)(?:-(\d+))?$/);
      if (!m) return;
      const a = +m[1], b = m[2] ? +m[2] : a;
      for (let p = Math.min(a,b); p <= Math.min(Math.max(a,b), totalPages()); p++)
        if (p >= 1) state.selectedPages.add(p);
    });
  }
  syncSelectionToInput();
});
$("#rotate-btn").addEventListener("click", () => {
  state.rotate = (state.rotate + 90) % 360;
  showFileCard(null);
});
$("#clear-file-btn").addEventListener("click", () => {
  state.uploadToken = null; state.files = []; state.rotate = 0; state.selectedPages = new Set(); $("#pages-card").classList.add("hidden");
  $("#file-card").classList.add("hidden");
  fileInput.value = "";
  updateSummary();
});

$("#print-btn").addEventListener("click", async () => {
  const btn = $("#print-btn");
  btn.disabled = true; btn.textContent = "Sending to printer…";
  try {
    await postJSON("/api/print", {
      token: state.uploadToken,
      printerId: $("#set-printer").value,
      settings: readSettings(),
    });
    toast("Sent to printer");
    state.uploadToken = null; state.files = []; state.selectedPages = new Set();
    $("#file-card").classList.add("hidden");
    $("#pages-card").classList.add("hidden");
    showScreen("queue");
  } catch (err) {
    toast(err.message);
  } finally {
    btn.textContent = "Print";
    updateSummary();
  }
});

/* ---------- presets ---------- */
function renderPresets() {
  const row = $("#presets-row");
  row.innerHTML = "";
  (state.status?.presets || []).forEach(p => {
    const chip = document.createElement("button");
    chip.className = "preset-chip";
    chip.innerHTML = `${esc(p.name)}<span class="del" title="Delete preset">×</span>`;
    chip.addEventListener("click", e => {
      if (e.target.classList.contains("del")) {
        postJSON("/api/presets", {action:"delete", id:p.id}).then(d => {
          state.status.presets = d.presets; renderPresets();
        });
        return;
      }
      applySettings(p.settings);
      toast("Preset applied: " + p.name);
    });
    row.appendChild(chip);
  });
}
$("#save-preset-btn").addEventListener("click", async () => {
  const name = prompt("Preset name", "My preset");
  if (!name) return;
  const d = await postJSON("/api/presets", {action:"save", name, settings:readSettings()});
  state.status.presets = d.presets;
  renderPresets();
  toast("Preset saved");
});

/* ---------- printers ---------- */
function isVirtual(p) {
  return p.virtual || /boomaga|pdf|virtual/i.test(p.name || "");
}
function visiblePrinters() {
  const show = $("#show-virtual")?.checked;
  return state.printers.filter(p => show || !isVirtual(p) || p.id === state.defaultPrinter);
}
async function loadPrinters(discover=false) {
  const data = await api("/api/printers" + (discover ? "?discover=1" : ""));
  state.printers = data.printers || [];
  if (data.lpdPrinters) state.lpdPrinters = data.lpdPrinters;
  state.defaultPrinter = data.defaultPrinter || "";
  const sel = $("#set-printer");
  sel.innerHTML = "";
  const visible = visiblePrinters();
  if (!visible.length) {
    sel.innerHTML = `<option value="">No printer found — open Printers tab</option>`;
  }
  visible.forEach(p => {
    const o = document.createElement("option");
    o.value = p.id; o.textContent = p.name + (p.kind === "cups" ? " (CUPS)" : "");
    sel.appendChild(o);
  });
  if (state.defaultPrinter) sel.value = state.defaultPrinter;
  renderPrinterChip();
  renderPrinters();
  updateSummary();
  if (sel.value) loadPrinterStatus(sel.value);
}
function activePrinter() {
  return state.printers.find(p => p.id === $("#set-printer").value) ||
         state.printers.find(p => p.id === state.defaultPrinter);
}
function renderPrinterChip() {
  const p = activePrinter();
  const chip = $("#printer-chip");
  const rail = $("#rail-printer");
  if (!p) {
    chip.innerHTML = `<span class="dot off"></span>No printer`;
    rail.textContent = "No printer yet — open Printers";
    return;
  }
  const st = state.printerStatus[p.id];
  const on = st && (st.state === "idle" || st.state === "printing");
  chip.innerHTML = `<span class="dot ${st ? (on ? "on" : "off") : ""}"></span>${esc(p.name)}${st ? " · " + esc(st.state) : ""}`;
  rail.innerHTML = `<b>${esc(p.name)}</b><br><span class="muted">${esc(st ? st.state : "status unknown")}</span>`;
}
async function loadPrinterStatus(id) {
  try {
    const st = await api("/api/printers/status?id=" + encodeURIComponent(id));
    state.printerStatus[id] = st;
    if (st.capabilities?.media?.length) fillMediaOptions(st.capabilities.media);
    applyDuplexCapability(st.capabilities);
    const warn = $("#print-warning");
    const reasons = (st.reasons || []).filter(r => r && r !== "none");
    if (st.state === "stopped" || reasons.length) {
      warn.textContent = "Printer says: " + (reasons.join(", ") || st.state) +
        ". Check paper, cover and ink before printing.";
      warn.classList.remove("hidden");
    } else warn.classList.add("hidden");
  } catch (e) {
    state.printerStatus[id] = {state:"unreachable", reasons:[e.message], ink:[]};
  }
  renderPrinterChip();
  renderPrinters();
}
$("#set-printer").addEventListener("change", e => {
  postJSON("/api/printers/default", {id:e.target.value});
  state.defaultPrinter = e.target.value;
  loadPrinterStatus(e.target.value);
  updateSummary();
});

function inkHTML(ink) {
  if (!ink || !ink.length) return `<p class="muted">Ink level not reported by this printer.</p>`;
  return ink.map(i => {
    const pct = i.percent >= 0 ? i.percent : null;
    const color = i.color && i.color.startsWith("#") ? i.color : "var(--orange)";
    return `<div class="ink-row"><span>${esc(i.name)}</span>
      <div class="ink-bar"><div class="ink-fill" style="width:${pct ?? 0}%;background:${esc(color)}"></div></div>
      <span>${pct === null ? (i.low ? "Low" : "—") : pct + "%"}</span></div>`;
  }).join("");
}
function renderPrinters() {
  const list = $("#printer-list");
  if (!list) return;
  renderLPDGuidance();
  const visible = visiblePrinters();
  if (!visible.length) {
    list.innerHTML = `<div class="empty">No printers yet.<br>
      Tap <b>Find printers</b> — make sure the printer is on and on a network this computer can reach.</div>`;
    return;
  }
  list.innerHTML = visible.map(p => {
    const st = state.printerStatus[p.id];
    const dot = !st ? "" : (st.state === "idle" ? "on" : st.state === "printing" ? "busy" : "off");
    const where = p.kind === "cups" ? "CUPS queue on this computer"
      : `${p.kind.toUpperCase()} · ${esc(p.ip || p.host)}${p.port && p.port !== 631 ? ":" + p.port : ""}`;
    return `<article class="printer-card ${p.id === state.defaultPrinter ? "default" : ""}">
      <h3>${esc(p.name)}</h3>
      <div class="muted">${esc(p.model || "")}</div>
      <div class="muted">${where}</div>
      ${p.id === state.defaultPrinter ? `<span class="badge">Default</span>` : ""}
      <div class="status-line"><span class="dot ${dot}"></span>${st ? esc(st.state) : "Checking…"}</div>
      ${st ? inkHTML(st.ink) : ""}
      <div class="printer-actions">
        <button class="btn ghost small" data-act="default" data-id="${p.id}">Make default</button>
        <button class="btn ghost small" data-act="test" data-id="${p.id}">Test page</button>
        <button class="btn ghost small" data-act="status" data-id="${p.id}">Refresh</button>
        <button class="btn ghost small" data-act="remove" data-id="${p.id}">Remove</button>
      </div>
    </article>`;
  }).join("");
  $$("#printer-list [data-act]").forEach(btn => btn.addEventListener("click", async () => {
    const id = btn.dataset.id;
    try {
      if (btn.dataset.act === "default") {
        await postJSON("/api/printers/default", {id});
        state.defaultPrinter = id; $("#set-printer").value = id;
        renderPrinters(); renderPrinterChip(); toast("Default printer set");
      } else if (btn.dataset.act === "test") {
        await postJSON("/api/testpage", {printerId:id});
        toast("Test page sent"); showScreen("queue");
      } else if (btn.dataset.act === "status") {
        await loadPrinterStatus(id);
      } else if (btn.dataset.act === "remove") {
        await postJSON("/api/printers/remove", {id});
        await loadPrinters(false); toast("Printer removed");
      }
    } catch (err) { toast(err.message); }
  }));
}
function renderLPDGuidance() {
  const box = $("#lpd-list");
  if (!box) return;
  const lpd = (state.lpdPrinters || []).filter(d =>
    !state.printers.some(p => p.kind === "cups" && d.ip && (p.name || "").toLowerCase().includes("canon") && /canon/i.test(d.model || d.name || "")));
  if (!lpd.length) { box.innerHTML = ""; return; }
  box.innerHTML = lpd.map(d => `<article class="guidance-card">
    <h3>Found ${esc(d.model || d.name)} — needs its driver first</h3>
    <p class="muted">This printer is on your network (${esc(d.ip || d.host)}) but does not speak
    IPP/AirPrint, so apps cannot print to it directly. It needs the manufacturer's
    Linux driver installed once, as a CUPS queue. Then it appears here like any printer.</p>
    <ol>
      <li>Download the Linux driver for <b>${esc(d.model || d.name)}</b> from the manufacturer's website (for Canon LBP lasers: “UFRII LT Printer Driver for Linux”).</li>
      <li>Install it (double-click the .deb), then add the printer in your system <b>Printers</b> settings using its IP address <b>${esc(d.ip || "")}</b>.</li>
      <li>Come back here and tap <b>Find printers</b> — it will show as a CUPS queue, ready to print.</li>
    </ol>
  </article>`).join("");
}
$("#show-virtual").addEventListener("change", () => { loadPrinters(false); });
$("#discover-btn").addEventListener("click", async e => {
  e.target.disabled = true; e.target.textContent = "Searching…";
  try {
    await loadPrinters(true);
    const real = visiblePrinters().length;
    toast(real ? `Found ${real} printer(s)` :
      state.lpdPrinters.length ? "Found a printer that needs its driver — see guidance below" :
      "No printers found on this network");
    state.printers.forEach(p => loadPrinterStatus(p.id));
  } catch (err) { toast(err.message); }
  e.target.disabled = false; e.target.textContent = "Find printers";
});
$("#scan-btn").addEventListener("click", async e => {
  e.target.disabled = true; e.target.textContent = "Scanning network…";
  try {
    const d = await postJSON("/api/scan", {});
    await loadPrinters(false);
    toast(d.found?.length ? `Scan found ${d.found.length} printer(s)` : "Scan found no IPP printers");
  } catch (err) { toast(err.message); }
  e.target.disabled = false; e.target.textContent = "Scan network";
});
$("#manual-form").addEventListener("submit", async e => {
  e.preventDefault();
  const msg = $("#manual-msg");
  msg.textContent = "Checking printer…";
  try {
    const d = await postJSON("/api/printers/manual", {
      host: $("#manual-host").value.trim(),
      name: $("#manual-name").value.trim(),
      tls: $("#manual-tls").checked,
    });
    msg.textContent = "Added: " + d.printer.name;
    await loadPrinters(false);
    loadPrinterStatus(d.printer.id);
  } catch (err) { msg.textContent = err.message; }
});

/* ---------- queue ---------- */
async function loadJobs() {
  try {
    const d = await api("/api/jobs");
    const list = $("#job-list");
    if (!d.jobs?.length) {
      list.innerHTML = `<div class="empty">No jobs yet. Your print history will appear here.</div>`;
      return;
    }
    list.innerHTML = d.jobs.map(j => `
      <article class="job">
        <div>
          <h3>${esc(j.name)}</h3>
          <div class="muted">${esc(j.printer)} · ${new Date(j.createdAt).toLocaleString()}</div>
          ${j.detail ? `<div class="muted">${esc(j.detail)}</div>` : ""}
        </div>
        <div>
          <div class="job-status ${esc(j.status)}">${esc(j.status)}</div>
          ${["printing","sending","queued"].includes(j.status)
            ? `<button class="btn ghost small" data-cancel="${j.id}">Cancel</button>` : ""}
        </div>
      </article>`).join("");
    $$("#job-list [data-cancel]").forEach(b => b.addEventListener("click", async () => {
      try { await postJSON("/api/jobs/cancel", {id:b.dataset.cancel}); loadJobs(); }
      catch (err) { toast(err.message); }
    }));
  } catch (err) { toast(err.message); }
}
$("#clear-jobs-btn").addEventListener("click", async () => {
  await postJSON("/api/jobs/clear", {}); loadJobs();
});
setInterval(() => {
  if ($("#screen-queue").classList.contains("active")) loadJobs();
}, 4000);

/* ---------- settings ---------- */
function renderSettings() {
  const s = state.status;
  $("#cfg-lan").checked = !!s.lanAccess;
  $("#cfg-retain").checked = !!s.retainFiles;
  $("#cfg-autostart").checked = !!s.autostart;
  $("#cfg-bold").checked = !!s.boldText;
  document.body.classList.toggle("bold-text", !!s.boldText);
  segmented("#cfg-textsize", s.textSize || "normal");
  applyTextSize(s.textSize || "normal");
  segmented("#cfg-theme", s.theme || "dark");
  document.body.classList.toggle("light", s.theme === "light");
  $("#lan-address").textContent = s.lanAccess && s.lanIP
    ? `Open on other devices: http://${s.lanIP}:${s.port}/` : "";
  $("#about-text").textContent =
    `PrintBridge ${s.version} · free & open source (MIT OR Apache-2.0) · ` +
    `CUPS ${s.cupsAvailable ? "found" : "not found"} · PDF renderer ${s.rendererAvailable ? "found" : "not found"} · ` +
    `LibreOffice ${s.libreOfficeAvailable ? "found" : "not found"}`;
  $("#rail-ver").textContent = "v" + s.version + " · no ads · no cloud";
}
$("#save-settings-btn").addEventListener("click", async () => {
  try {
    const pin = $("#cfg-pin").value.trim();
    const body = {
      lanAccess: $("#cfg-lan").checked,
      retainFiles: $("#cfg-retain").checked,
      theme: segmented("#cfg-theme"),
      boldText: $("#cfg-bold").checked,
      textSize: segmented("#cfg-textsize"),
    };
    if (pin !== "") body.pin = pin;
    const d = await postJSON("/api/settings", body);
    await postJSON("/api/autostart", {enabled: $("#cfg-autostart").checked}).catch(()=>{});
    document.body.classList.toggle("light", body.theme === "light");
    document.body.classList.toggle("bold-text", body.boldText);
    applyTextSize(body.textSize);
    $("#settings-msg").textContent = d.restartNeeded
      ? "Saved. Restart PrintBridge (close and reopen from the menu) for Wi-Fi access change."
      : "Saved.";
    state.status = await api("/api/status");
    renderSettings();
  } catch (err) { toast(err.message); }
});
$("#cfg-bold").addEventListener("change", (e) =>
  document.body.classList.toggle("bold-text", e.target.checked));
function applyTextSize(v) {
  document.body.classList.toggle("text-large", v === "large");
  document.body.classList.toggle("text-larger", v === "larger");
}
$$("#cfg-textsize button").forEach(b =>
  b.addEventListener("click", () => applyTextSize(b.dataset.v)));
$("#diag-btn").addEventListener("click", async e => {
  e.target.disabled = true; e.target.textContent = "Checking…";
  try {
    const d = await api("/api/diagnostics");
    $("#diag-results").innerHTML = d.checks.map(c =>
      `<div class="diag-row"><span class="diag-mark ${c.ok ? "ok" : "bad"}">${c.ok ? "✓" : "!"}</span>
       <div><b>${esc(c.name)}</b><br><span class="muted">${esc(c.detail)}</span></div></div>`).join("");
  } catch (err) { toast(err.message); }
  e.target.disabled = false; e.target.textContent = "Run checks";
});
$("#rerun-wizard-btn").addEventListener("click", () => startWizard());

/* ---------- PIN ---------- */
$("#pin-submit").addEventListener("click", async () => {
  const pin = $("#pin-input").value.trim();
  localStorage.setItem("pb_pin", pin);
  try {
    await api("/api/status");
    $("#pin-gate").classList.add("hidden");
    init();
  } catch (e) {
    localStorage.removeItem("pb_pin");
    const m = $("#pin-msg");
    m.textContent = "Wrong PIN. Try again.";
    m.classList.remove("hidden");
  }
});

/* ---------- wizard ---------- */
const WIZARD_STEPS = 4;
function startWizard() {
  state.wizardStep = 0;
  state.wizardPrinter = state.defaultPrinter || "";
  $("#wizard").classList.remove("hidden");
  renderWizard();
}
function closeWizard() { $("#wizard").classList.add("hidden"); }
function renderWizard() {
  const step = state.wizardStep;
  $("#wizard-steps").innerHTML = Array.from({length:WIZARD_STEPS},
    (_,i) => `<span class="${i <= step ? "on" : ""}"></span>`).join("");
  $("#wizard-back").style.visibility = step === 0 ? "hidden" : "visible";
  $("#wizard-next").textContent = step === WIZARD_STEPS - 1 ? "Start printing" : "Continue";
  const body = $("#wizard-body");
  if (step === 0) {
    body.innerHTML = `
      <h2>Print without the ads.</h2>
      <p class="big-promise">PrintBridge sends PDFs and photos straight from this
      computer to your Wi-Fi printer. No Canon app, no ad-filled third-party app,
      no account — and your files never leave your home network.</p>
      <p class="muted">Setup takes about a minute and needs no terminal.</p>`;
  } else if (step === 1) {
    body.innerHTML = `
      <h2>Find your printer</h2>
      <p class="muted">Make sure the printer is switched on. This computer must be able
      to reach the printer's network — if the printer is on a different Wi-Fi that
      this computer cannot reach, move the printer to this network, connect this
      computer to both networks (ethernet or a second Wi-Fi adapter), or add it by
      IP address in the Printers tab if the networks are routed together.</p>
      <div id="wizard-printers"><div class="spinner"></div><p class="muted" style="text-align:center">Searching your network…</p></div>
      <button id="wizard-rescan" class="btn ghost">Search again</button>`;
    $("#wizard-rescan").addEventListener("click", wizardDiscover);
    wizardDiscover();
  } else if (step === 2) {
    const p = state.printers.find(x => x.id === state.wizardPrinter);
    body.innerHTML = `
      <h2>Test it</h2>
      <p class="big-promise">${p ? "Selected: <b>"+esc(p.name)+"</b>" : "No printer selected yet — go back and pick one, or skip and add it later."}</p>
      <p class="muted">Send a test page to confirm everything works.</p>
      <button id="wizard-test" class="btn primary" ${p ? "" : "disabled"}>Print test page</button>
      <p id="wizard-test-msg" class="muted" aria-live="polite"></p>`;
    const btn = $("#wizard-test");
    if (btn) btn.addEventListener("click", async () => {
      btn.disabled = true;
      try {
        await postJSON("/api/printers/default", {id: state.wizardPrinter});
        await postJSON("/api/testpage", {printerId: state.wizardPrinter});
        $("#wizard-test-msg").textContent = "Test page sent — check your printer.";
      } catch (err) {
        $("#wizard-test-msg").textContent = err.message;
      }
      btn.disabled = false;
    });
  } else {
    const s = state.status;
    const addr = s.lanIP ? `http://${s.lanIP}:${s.port}/` : `http://127.0.0.1:${s.port}/`;
    body.innerHTML = `
      <h2>Print from your other devices too</h2>
      <label class="check big-check"><input type="checkbox" id="wizard-lan" ${s.lanAccess ? "checked" : ""}>
        <span><b>Allow printing from devices on home Wi-Fi</b><br>
        <small class="muted">Restart PrintBridge after setup for this to take effect. Add a PIN in Settings to protect it.</small></span>
      </label>
      <label class="check big-check"><input type="checkbox" id="wizard-autostart" ${s.autostart ? "checked" : ""}>
        <span><b>Start PrintBridge when I log in</b></span>
      </label>
      <p class="muted">Then open this address on your other devices and add it to the home screen:</p>
      <div class="kbd-address">${esc(addr)}</div>`;
  }
}
async function wizardDiscover() {
  try {
    await loadPrinters(true);
  } catch (e) { /* shown below */ }
  const box = $("#wizard-printers");
  if (!box) return;
  if (!state.printers.length) {
    box.innerHTML = `<div class="empty">No printers found.<br>
      Check the printer is on and reachable from this computer, then search again —
      or continue and add it by IP address later.</div>`;
    return;
  }
  if (!state.wizardPrinter) state.wizardPrinter = state.defaultPrinter || state.printers[0].id;
  box.innerHTML = state.printers.map(p => `
    <button class="wizard-printer ${p.id === state.wizardPrinter ? "selected" : ""}" data-id="${p.id}">
      <span><b>${esc(p.name)}</b><br><small class="muted">${esc(p.model || "")} ${p.kind === "cups" ? "· CUPS" : "· " + esc(p.ip || p.host || "")}</small></span>
      <span>${p.id === state.wizardPrinter ? "✓" : ""}</span>
    </button>`).join("");
  $$(".wizard-printer", box).forEach(b => b.addEventListener("click", () => {
    state.wizardPrinter = b.dataset.id;
    renderWizard();
  }));
}
$("#wizard-back").addEventListener("click", () => { state.wizardStep--; renderWizard(); });
$("#wizard-skip").addEventListener("click", async () => {
  await postJSON("/api/setup/complete", {}).catch(()=>{});
  closeWizard();
});
$("#wizard-next").addEventListener("click", async () => {
  if (state.wizardStep === 1 && state.wizardPrinter) {
    await postJSON("/api/printers/default", {id: state.wizardPrinter}).catch(()=>{});
    state.defaultPrinter = state.wizardPrinter;
    $("#set-printer").value = state.wizardPrinter;
  }
  if (state.wizardStep === WIZARD_STEPS - 1) {
    const lan = $("#wizard-lan")?.checked;
    const auto = $("#wizard-autostart")?.checked;
    if (lan !== undefined) await postJSON("/api/settings", {lanAccess: lan}).catch(()=>{});
    if (auto !== undefined) await postJSON("/api/autostart", {enabled: auto}).catch(()=>{});
    await postJSON("/api/setup/complete", {}).catch(()=>{});
    closeWizard();
    state.status = await api("/api/status");
    renderSettings(); renderPrinterChip();
    toast("Setup complete — happy printing");
    return;
  }
  state.wizardStep++;
  renderWizard();
});

/* ---------- init ---------- */
async function init() {
  try {
    state.status = await api("/api/status");
  } catch (e) {
    return; // PIN gate handles it
  }
  fillMediaOptions(DEFAULT_MEDIA);
  applySettings(state.status.defaults);
  renderPresets();
  renderSettings();
  await loadPrinters(false);
  // File passed via desktop "Open With"
  const params = new URLSearchParams(location.search);
  const file = params.get("file");
  if (file) {
    try {
      const d = await postJSON("/api/openfile", {path: file});
      state.uploadToken = d.token;
      state.files = d.files;
      showFileCard(null);
      updateSummary();
    } catch (err) { toast(err.message); }
  }
  if (!state.status.setupDone) startWizard();
  else if (!state.printers.length) loadPrinters(true).then(() => {
    state.printers.forEach(p => loadPrinterStatus(p.id));
  });
}
init();

if ("serviceWorker" in navigator) {
  navigator.serviceWorker.register("sw.js").catch(()=>{});
}

/* ---------- duplex capability ---------- */
function applyDuplexCapability(caps) {
  const hint = $("#duplex-hint");
  const sides = caps?.sides || [];
  const known = sides.length > 0;
  const duplexOK = sides.some(v => v.startsWith("two-sided"));
  $$("#set-duplex button").forEach(b => {
    b.disabled = known && !sides.includes(b.dataset.v);
  });
  if (known && !duplexOK) {
    segmented("#set-duplex", "one-sided");
    hint.textContent = "This printer is single-sided. For double-sided: print Odd only, flip the stack back into the tray, then print Even only.";
    hint.classList.remove("hidden");
  } else if (known && duplexOK) {
    hint.textContent = "This printer supports automatic double-sided printing.";
    hint.classList.remove("hidden");
  } else {
    hint.classList.add("hidden");
  }
  updateSummary();
}

/* ---------- paste, drag anywhere, keyboard ---------- */
document.addEventListener("paste", e => {
  const files = [...(e.clipboardData?.files || [])];
  if (files.length) { e.preventDefault(); showScreen("print"); uploadFiles(files); }
});
["dragenter","dragover"].forEach(ev => document.addEventListener(ev, e => {
  if (e.dataTransfer?.types?.includes("Files")) {
    e.preventDefault(); document.body.classList.add("dragging-file");
  }
}));
["dragleave","drop"].forEach(ev => document.addEventListener(ev, e => {
  if (ev === "drop" && e.dataTransfer?.files?.length) {
    e.preventDefault(); showScreen("print"); uploadFiles([...e.dataTransfer.files]);
  }
  document.body.classList.remove("dragging-file");
}));
document.addEventListener("keydown", e => {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "p") {
    const btn = $("#print-btn");
    if (btn && !btn.disabled && $("#screen-print").classList.contains("active")) {
      e.preventDefault(); btn.click();
    }
  }
});
