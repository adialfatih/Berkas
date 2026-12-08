"use strict";
// File Saya: antrean unggah, seret-lepas dari PC, dan pindah item dengan diseret.
const area = document.querySelector("#upload-area");
const currentFolder = area.dataset.folder || "0";
const currentName = area.dataset.folderName;
const results = document.querySelector("#upload-results");
const panel = document.querySelector("#transfers");
const panelTitle = document.querySelector("#transfer-title");
const notice = document.querySelector("#upload-notice");
const overlay = document.querySelector("#drop-overlay");
const overlayText = document.querySelector("#drop-overlay-text");
const files = document.querySelector("#file-picker");
const folders = document.querySelector("#folder-picker");
const ITEM_TYPE = "application/x-berkas-item";
const pending = [];
const entries = [];
let running = false;
let noticeTimer;
// Sisa kuota menurut server; dikurangi file yang sedang mengantre agar file yang
// pasti melebihi batas tidak perlu dikirim.
let quotaLeft = Number(area.dataset.quotaLeft);
let queuedBytes = 0;

function message(text, sticky) {
  clearTimeout(noticeTimer);
  notice.textContent = text;
  notice.hidden = !text;
  if (text && !sticky) noticeTimer = setTimeout(() => { notice.hidden = true; }, 6000);
}

function icon(name) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("class", "icon");
  svg.setAttribute("aria-hidden", "true");
  const use = document.createElementNS("http://www.w3.org/2000/svg", "use");
  use.setAttribute("href", "/assets/icons.svg#" + name);
  svg.append(use);
  return svg;
}

function updatePanel() {
  const done = entries.filter(e => e.state === "done").length;
  const failed = entries.filter(e => e.state === "failed").length;
  const active = entries.length - done - failed;
  panelTitle.textContent = active ? `Mengunggah ${done + failed + 1} dari ${entries.length}` :
    failed ? `${done} tersimpan, ${failed} gagal` : `${done} item tersimpan`;
}

async function send(job, progress) {
  const file = job.openFile ? await job.openFile() : null;
  if (file && !job.counted) {
    if (queuedBytes + file.size > quotaLeft) {
      throw new Error("Kuota penyimpanan 10 GB tidak cukup untuk file ini.");
    }
    queuedBytes += file.size;
    job.counted = file.size;
  }
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    if (!file) {
      xhr.open("POST", "/folder");
    } else {
      xhr.open("POST", "/unggah?" + new URLSearchParams({folder: job.folder, path: job.path}));
      xhr.setRequestHeader("X-File-Size", String(file.size));
      xhr.setRequestHeader("X-Upload-ID", job.token);
      xhr.upload.onprogress = event => {
        if (event.lengthComputable) progress.value = event.loaded / Math.max(1, event.total);
      };
    }
    xhr.onload = () => {
      if (xhr.status === 204) return resolve();
      const login = new URL(xhr.responseURL).pathname === "/login";
      const explanation = login ? "Masuk kembali untuk melanjutkan." :
        (xhr.getResponseHeader("Content-Type") || "").startsWith("text/plain") ? xhr.responseText.trim() : "Server gagal menyimpan item.";
      reject(new Error(explanation));
    };
    xhr.onerror = xhr.onabort = () => reject(new Error("Koneksi terputus."));
    xhr.send(!file ? new URLSearchParams({folder: job.folder, name: job.path, import: "1"}) : file);
  });
}

async function refreshList() {
  const response = await fetch(location.href, {credentials: "same-origin"});
  if (!response.ok) throw new Error();
  const html = new DOMParser().parseFromString(await response.text(), "text/html");
  const list = html.querySelector("#file-list");
  if (!list) throw new Error();
  document.querySelector("#file-list").replaceWith(list);
  const storage = html.querySelector(".storage");
  if (storage) document.querySelector(".storage")?.replaceWith(storage);
  quotaLeft = Number(html.querySelector("#upload-area")?.dataset.quotaLeft ?? quotaLeft);
}

// Perubahan dari modal (hapus, ganti nama, pindah, bagikan) memperbarui daftar tanpa memuat ulang.
document.addEventListener("berkas:changed", event => {
  event.preventDefault();
  refreshList().catch(() => message("Muat ulang halaman untuk melihat isi folder terbaru.", true));
});

async function processQueue() {
  if (running) return;
  running = true;
  while (pending.length) {
    const entry = pending.shift();
    const {job, progress, status, retry, li} = entry;
    entry.state = "active";
    status.textContent = "Mengunggah…";
    updatePanel();
    try {
      await send(job, progress);
      if (job.counted) { quotaLeft -= job.counted; queuedBytes -= job.counted; job.counted = 0; }
      progress.value = 1;
      entry.state = "done";
      li.className = "done";
      status.textContent = job.folder === currentFolder ? "Tersimpan" : "Tersimpan di " + job.folderName;
      retry.remove();
    } catch (error) {
      if (job.counted) { queuedBytes -= job.counted; job.counted = 0; }
      entry.state = "failed";
      li.className = "failed";
      status.textContent = "Gagal. " + error.message;
      retry.hidden = false;
    }
    updatePanel();
  }
  try { await refreshList(); }
  catch { message("Muat ulang halaman untuk melihat isi folder terbaru.", true); }
  running = false;
  if (pending.length) processQueue();
}

function iconFor(path, isFolder) {
  if (isFolder) return "folder";
  const ext = path.split(".").pop().toLowerCase();
  const groups = {
    "file-image": "jpg jpeg png gif bmp webp svg tif tiff heic", "file-pdf": "pdf",
    "file-doc": "doc docx odt rtf txt md", "file-sheet": "xls xlsx ods csv", "file-slides": "ppt pptx odp",
    "file-archive": "zip rar 7z tar gz tgz bz2 xz", "file-video": "mp4 mkv avi mov wmv webm",
    "file-audio": "mp3 wav ogg flac m4a aac",
  };
  for (const [name, list] of Object.entries(groups)) if (list.split(" ").includes(ext)) return name;
  return "file";
}

function enqueue(path, openFile, target) {
  const li = document.createElement("li");
  const badge = document.createElement("span");
  badge.className = "type-icon " + iconFor(path, !openFile);
  badge.append(icon(iconFor(path, !openFile)));
  const title = document.createElement("strong");
  title.textContent = path;
  title.title = path;
  const progress = document.createElement("progress");
  progress.max = 1;
  progress.setAttribute("aria-label", "Progres " + path);
  const status = document.createElement("span");
  status.setAttribute("role", "status");
  const retry = document.createElement("button");
  retry.type = "button";
  retry.className = "retry";
  retry.append(icon("refresh"), "Coba lagi");
  li.append(badge, title, retry, progress, status);
  results.append(li);
  panel.hidden = false;
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  const token = Array.from(bytes, b => b.toString(16).padStart(2, "0")).join("");
  const entry = {job: {path, openFile, token, folder: target.id, folderName: target.name}, progress, status, retry, li, state: "waiting"};
  entries.push(entry);
  function start() {
    retry.hidden = true;
    li.className = "";
    entry.state = "waiting";
    status.textContent = "Menunggu";
    progress.value = 0;
    pending.push(entry);
    updatePanel();
    processQueue();
  }
  retry.onclick = start;
  start();
}

// Browsers expose empty directories as handles/entries, but omit them from FileList.
async function walkHandle(handle, path, target) {
  if (handle.kind === "file") { enqueue(path, () => handle.getFile(), target); return; }
  let empty = true;
  for await (const child of handle.values()) {
    empty = false;
    await walkHandle(child, path + "/" + child.name, target);
  }
  if (empty) enqueue(path, null, target);
}

async function walkEntry(entry, path, target) {
  if (entry.isFile) {
    enqueue(path, () => new Promise((resolve, reject) => entry.file(resolve, reject)), target);
    return;
  }
  const reader = entry.createReader();
  let empty = true;
  for (;;) {
    const group = await new Promise((resolve, reject) => reader.readEntries(resolve, reject));
    if (!group.length) break;
    empty = false;
    for (const child of group) await walkEntry(child, path + "/" + child.name, target);
  }
  if (empty) enqueue(path, null, target);
}

const here = () => ({id: currentFolder, name: currentName});

function selected(input) {
  for (const file of input.files) enqueue(file.webkitRelativePath || file.name, () => file, here());
  input.value = "";
}
document.querySelector("#choose-files").onclick = () => files.click();
files.onchange = () => selected(files);
folders.onchange = () => selected(folders);
document.querySelector("#choose-folder").onclick = async () => {
  if (!window.showDirectoryPicker) { folders.click(); return; }
  try {
    const handle = await window.showDirectoryPicker();
    await walkHandle(handle, handle.name, here());
  } catch (error) {
    if (error.name !== "AbortError") message("Folder gagal dibaca. Tarik folder ke halaman ini untuk mencoba kembali.");
  }
};
document.querySelector("#transfer-close").onclick = () => {
  if (running || pending.length) { message("Unggahan masih berjalan. Panel ditutup setelah selesai."); return; }
  panel.hidden = true;
  results.replaceChildren();
  entries.length = 0;
};
window.addEventListener("beforeunload", event => {
  if (running || pending.length) event.preventDefault();
});

// ---- Seret dan lepas ----
let dragged = null;      // item File Saya yang sedang diseret
let depth = 0;           // dragenter/dragleave bersarang untuk overlay
let highlighted = null;

function dropTargetAt(element) {
  const target = element?.closest?.("[data-drop-folder]");
  if (!target) return null;
  return {element: target, id: target.dataset.dropFolder, name: target.dataset.dropName || target.textContent.trim()};
}

function highlight(target) {
  if (highlighted === target?.element) return;
  highlighted?.classList.remove("drop-target");
  highlighted = target?.element || null;
  highlighted?.classList.add("drop-target");
}

function fromComputer(event) {
  return !dragged && Array.from(event.dataTransfer?.types || []).includes("Files");
}

function canMoveInto(target) {
  return dragged && target && target.id !== dragged.id && target.id !== currentFolder;
}

function showOverlay(target) {
  overlay.hidden = false;
  overlayText.textContent = "Lepaskan untuk mengunggah ke " + (target ? target.name : currentName);
}

function endDrag() {
  depth = 0;
  overlay.hidden = true;
  highlight(null);
  document.querySelector(".drag-source")?.classList.remove("drag-source");
  dragged = null;
}

document.addEventListener("dragstart", event => {
  const row = event.target.closest?.(".row[data-id]");
  if (!row) return;
  dragged = {id: row.dataset.id, name: row.dataset.name, kind: row.dataset.kind};
  row.classList.add("drag-source");
  event.dataTransfer.effectAllowed = "move";
  event.dataTransfer.setData(ITEM_TYPE, row.dataset.id);
  event.dataTransfer.setData("text/plain", row.dataset.name);
  const ghost = document.createElement("div");
  ghost.className = "drag-ghost";
  ghost.append(icon(row.dataset.kind === "folder" ? "folder" : "file"), row.dataset.name);
  document.body.append(ghost);
  event.dataTransfer.setDragImage(ghost, 16, 16);
  setTimeout(() => ghost.remove());
});
document.addEventListener("dragend", endDrag);

document.addEventListener("dragenter", event => {
  if (fromComputer(event)) { depth++; showOverlay(dropTargetAt(event.target)); }
});
document.addEventListener("dragleave", event => {
  if (fromComputer(event) && --depth <= 0) endDrag();
});
document.addEventListener("dragover", event => {
  const target = dropTargetAt(event.target);
  if (fromComputer(event)) {
    event.preventDefault();
    event.dataTransfer.dropEffect = "copy";
    highlight(target);
    showOverlay(target);
  } else if (canMoveInto(target)) {
    event.preventDefault();
    event.dataTransfer.dropEffect = "move";
    highlight(target);
  } else {
    highlight(null);
  }
});
document.addEventListener("drop", async event => {
  const target = dropTargetAt(event.target);
  if (fromComputer(event)) {
    event.preventDefault();
    // Read drag data while the drop event still owns it.
    const items = Array.from(event.dataTransfer.items, item => item.webkitGetAsEntry?.()).filter(Boolean);
    const plain = Array.from(event.dataTransfer.files);
    const into = target ? {id: target.id, name: target.name} : here();
    endDrag();
    try {
      if (items.length) {
        for (const entry of items) await walkEntry(entry, entry.name, into);
      } else {
        for (const file of plain) enqueue(file.name, () => file, into);
      }
    } catch { message("Sebagian isi folder gagal dibaca. Pilih kembali item yang belum terkirim.", true); }
    return;
  }
  if (canMoveInto(target)) {
    event.preventDefault();
    const item = dragged;
    endDrag();
    await moveItem(item, target);
  }
});

function submitForm(action, fields) {
  const form = document.createElement("form");
  form.method = "post";
  form.action = action;
  for (const [name, value] of Object.entries(fields)) {
    const input = document.createElement("input");
    input.type = "hidden";
    input.name = name;
    input.value = value;
    form.append(input);
  }
  document.body.append(form);
  form.submit();
}

async function moveItem(item, target) {
  const action = `/item/${item.id}/pindah`;
  let response;
  try {
    response = await fetch(action, {method: "POST", body: new URLSearchParams({folder: target.id}), redirect: "manual", credentials: "same-origin"});
  } catch {
    message("Koneksi terputus. Item belum dipindahkan.", true);
    return;
  }
  if (response.type === "opaqueredirect") {
    try {
      await refreshList();
      message(`"${item.name}" dipindahkan ke ${target.name}.`);
    } catch { message("Muat ulang halaman untuk melihat isi folder terbaru.", true); }
    return;
  }
  if (response.ok) {
    // Pemindahan mengubah akses penerima: buka halaman tinjauan dari server.
    if (running || pending.length) {
      message("Pemindahan ini mengubah akses penerima. Tunggu unggahan selesai, lalu seret kembali untuk meninjau.", true);
      return;
    }
    submitForm(action, {folder: target.id});
    return;
  }
  const text = (response.headers.get("Content-Type") || "").startsWith("text/plain") ? (await response.text()).trim() : "";
  message("Gagal memindahkan. " + (text || "Coba lagi melalui menu Atur."), true);
}
