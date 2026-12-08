"use strict";
const checked = document.querySelector("time[datetime]");
if (checked) {
  checked.textContent = new Intl.DateTimeFormat("id-ID", {
    dateStyle: "long",
    timeStyle: "long"
  }).format(new Date(checked.dateTime));
}

// Pop-over menus close on Escape or a click outside, and focus their first field.
document.addEventListener("click", event => {
  for (const open of document.querySelectorAll("details.popover[open]")) {
    if (!open.contains(event.target)) open.open = false;
  }
});
document.addEventListener("keydown", event => {
  if (event.key !== "Escape") return;
  for (const open of document.querySelectorAll("details.popover[open]")) {
    open.open = false;
    open.querySelector("summary").focus();
  }
});
function enhancePopovers(root) {
  for (const menu of root.querySelectorAll("details.popover")) {
    menu.addEventListener("toggle", () => {
      if (menu.open) menu.querySelector("input:not([type=hidden])")?.focus();
    });
  }
}

// Filter a list of labels by the text typed into an input with data-filter.
function enhanceFilters(root) {
  for (const input of root.querySelectorAll("input[data-filter]")) {
    input.addEventListener("input", () => {
      const term = input.value.trim().toLowerCase();
      for (const label of document.querySelectorAll(input.dataset.filter)) {
        label.hidden = term !== "" && !label.textContent.toLowerCase().includes(term);
      }
    });
  }
}

// ---- Pratinjau gambar ----
// Tautan dengan data-preview membuka gambar dalam jendela di atas halaman.
// Tanpa JavaScript, atau dengan Ctrl/Shift-klik, tautan tetap mengunduh file.
function svgIcon(name) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("class", "icon");
  svg.setAttribute("aria-hidden", "true");
  const use = document.createElementNS("http://www.w3.org/2000/svg", "use");
  use.setAttribute("href", "/assets/icons.svg#" + name);
  svg.append(use);
  return svg;
}

let viewer = null;

function buildViewer() {
  const dialog = document.createElement("dialog");
  dialog.className = "viewer";
  dialog.setAttribute("aria-labelledby", "viewer-title");
  const head = document.createElement("header");
  const title = document.createElement("strong");
  title.id = "viewer-title";
  const counter = document.createElement("span");
  counter.className = "counter";
  const download = document.createElement("a");
  download.className = "button primary";
  download.setAttribute("download", "");
  download.append(svgIcon("download"), "Unduh");
  const close = document.createElement("button");
  close.type = "button";
  close.className = "icon-button";
  close.title = "Tutup (Esc)";
  close.setAttribute("aria-label", "Tutup pratinjau");
  close.append(svgIcon("x"));
  head.append(title, counter, download, close);
  const stage = document.createElement("div");
  stage.className = "stage";
  const prev = document.createElement("button");
  prev.type = "button";
  prev.className = "nav prev";
  prev.setAttribute("aria-label", "Gambar sebelumnya");
  prev.append(svgIcon("chevron-left"));
  const next = document.createElement("button");
  next.type = "button";
  next.className = "nav next";
  next.setAttribute("aria-label", "Gambar berikutnya");
  next.append(svgIcon("chevron-right"));
  const img = document.createElement("img");
  const status = document.createElement("p");
  status.className = "viewer-status";
  status.setAttribute("role", "status");
  stage.append(prev, img, next, status);
  dialog.append(head, stage);
  document.body.append(dialog);

  const state = {dialog, title, counter, download, img, status, prev, next, list: [], index: 0};
  function show(index) {
    state.index = (index + state.list.length) % state.list.length;
    const link = state.list[state.index];
    title.textContent = link.dataset.name || link.textContent.trim();
    counter.textContent = state.list.length > 1 ? `${state.index + 1} / ${state.list.length}` : "";
    download.href = link.getAttribute("href");
    status.textContent = "Memuat gambar…";
    status.hidden = false;
    img.hidden = true;
    img.alt = "Pratinjau " + title.textContent;
    img.src = link.dataset.preview;
  }
  img.onload = () => { status.hidden = true; img.hidden = false; };
  img.onerror = () => {
    img.hidden = true;
    status.hidden = false;
    status.textContent = "Gambar tidak dapat ditampilkan. Gunakan tombol Unduh untuk membukanya.";
  };
  prev.onclick = () => show(state.index - 1);
  next.onclick = () => show(state.index + 1);
  close.onclick = () => dialog.close();
  // Klik pada area gelap di luar gambar menutup pratinjau.
  stage.addEventListener("click", event => { if (event.target === stage) dialog.close(); });
  dialog.addEventListener("click", event => { if (event.target === dialog) dialog.close(); });
  dialog.addEventListener("keydown", event => {
    if (event.key === "ArrowLeft" && state.list.length > 1) show(state.index - 1);
    if (event.key === "ArrowRight" && state.list.length > 1) show(state.index + 1);
  });
  dialog.addEventListener("close", () => { img.removeAttribute("src"); });
  state.show = show;
  return state;
}

document.addEventListener("click", event => {
  const link = event.target.closest?.("a[data-preview]");
  if (!link || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
  event.preventDefault();
  viewer ??= buildViewer();
  // Satu entri per file, sesuai urutan di halaman.
  const seen = new Set();
  viewer.list = Array.from(document.querySelectorAll("a[data-preview]")).filter(a => {
    if (seen.has(a.dataset.preview)) return false;
    seen.add(a.dataset.preview);
    return true;
  });
  const multiple = viewer.list.length > 1;
  viewer.prev.hidden = viewer.next.hidden = !multiple;
  if (!viewer.dialog.open) viewer.dialog.showModal();
  viewer.show(viewer.list.findIndex(a => a.dataset.preview === link.dataset.preview));
});

// Gambar pratinjau di halaman detail yang gagal dibaca diganti keterangan.
function enhanceImages(root) {
  for (const img of root.querySelectorAll(".image-card img")) {
    const fail = () => {
      const note = document.createElement("p");
      note.className = "muted";
      note.textContent = "Gambar tidak dapat ditampilkan. Unduh file untuk membukanya.";
      img.closest(".image-card").replaceChildren(note);
    };
    if (img.complete && !img.naturalWidth) fail(); else img.addEventListener("error", fail);
  }
}

// ---- Tampilkan/sembunyikan kata sandi ----
function enhanceReveal(root) {
  for (const button of root.querySelectorAll("button[data-reveal]")) {
    button.addEventListener("click", () => {
      const input = button.closest(".field").querySelector("input");
      const show = input.type === "password";
      input.type = show ? "text" : "password";
      button.setAttribute("aria-pressed", String(show));
      const label = show ? "Sembunyikan kata sandi" : "Tampilkan kata sandi";
      button.setAttribute("aria-label", label);
      button.title = label;
      input.focus();
    });
  }
}

// ---- Pengukur kekuatan kata sandi ----
// Perkiraan kasar untuk membantu pegawai; aturan wajib tetap diperiksa server.
const COMMON = ["password", "sandi", "admin", "qwerty", "123456", "654321", "abcdef", "kantor", "rahasia", "berkas", "12345"];
const SEQUENCES = ["abcdefghijklmnopqrstuvwxyz", "0123456789", "qwertyuiop", "asdfghjkl", "zxcvbnm"];

function passwordReport(password, username, fallback) {
  const lower = password.toLowerCase();
  const classes = [/[a-z]/, /[A-Z]/, /[0-9]/, /[^A-Za-z0-9]/].filter(re => re.test(password)).length;
  let charset = 0;
  if (/[a-z]/.test(password)) charset += 26;
  if (/[A-Z]/.test(password)) charset += 26;
  if (/[0-9]/.test(password)) charset += 10;
  if (/[^A-Za-z0-9]/.test(password)) charset += 33;
  let bits = password.length * Math.log2(Math.max(charset, 1));
  let commonHits = 0;
  for (const word of COMMON) if (lower.includes(word)) { commonHits += word.length; bits -= word.length * 3; }
  for (const seq of SEQUENCES) {
    for (let i = 0; i + 4 <= seq.length; i++) {
      const part = seq.slice(i, i + 4);
      if (lower.includes(part) || lower.includes([...part].reverse().join(""))) bits -= 8;
    }
  }
  const repeats = lower.match(/(.)\1{2,}/g) || [];
  bits -= repeats.reduce((n, run) => n + run.length * 3, 0);
  const distinct = new Set(lower).size;
  const rules = {
    length: [...password].length >= 12,
    mix: classes >= 3,
    username: !(username.length >= 3 && lower.includes(username.toLowerCase())),
    common: !(fallback && lower.includes(fallback.toLowerCase())) && commonHits * 2 < [...password].length && distinct >= 6,
  };
  let level = bits < 35 ? 0 : bits < 50 ? 1 : bits < 65 ? 2 : bits < 85 ? 3 : 4;
  if (!rules.length || !rules.username || !rules.common) level = Math.min(level, 1);
  return {level, rules, required: rules.length && rules.username && rules.common};
}

const LEVELS = ["Sangat lemah", "Lemah", "Cukup", "Kuat", "Sangat kuat"];
function enhancePasswords(root) {
  for (const form of root.querySelectorAll("form[data-password-form]")) {
    const input = form.querySelector("input[data-strength]");
    const confirm = form.querySelector("input[data-confirm]");
    const meter = form.querySelector(".meter");
    const label = form.querySelector(".meter-label");
    const match = form.querySelector(".match");
    const submit = form.querySelector("[data-submit]");
    function update() {
      const value = input.value;
      const from = input.dataset.usernameFrom && form.querySelector(input.dataset.usernameFrom);
      const report = passwordReport(value, from ? from.value : input.dataset.username || "", input.dataset.default || "");
      meter.dataset.level = value ? String(report.level + 1) : "0";
      label.textContent = value ? "Kekuatan: " + LEVELS[report.level] : "Kekuatan: belum diisi";
      label.dataset.level = value ? String(report.level + 1) : "0";
      for (const item of form.querySelectorAll(".rules li")) {
        item.classList.toggle("ok", Boolean(value) && report.rules[item.dataset.rule]);
      }
      const same = confirm.value !== "" && confirm.value === value;
      match.textContent = confirm.value === "" ? "" : same ? "Konfirmasi cocok." : "Konfirmasi belum sama.";
      match.classList.toggle("ok", same);
      const ready = report.required && report.level >= 2 && same;
      submit.disabled = !ready;
      submit.title = ready ? "" : "Penuhi aturan kata sandi dan samakan konfirmasi terlebih dahulu.";
    }
    input.addEventListener("input", update);
    confirm.addEventListener("input", update);
    if (input.dataset.usernameFrom) form.querySelector(input.dataset.usernameFrom)?.addEventListener("input", update);
    update();
  }
}

// Fitur yang dipasang per elemen; dipanggil lagi untuk isi modal.
function enhance(root) {
  enhancePopovers(root);
  enhanceFilters(root);
  enhanceImages(root);
  enhanceReveal(root);
  enhancePasswords(root);
}
enhance(document);

// ---- Pemberitahuan singkat ----
let toastTimer;
function toast(text) {
  let box = document.querySelector("#app-toast");
  if (!box) {
    box = document.createElement("p");
    box.id = "app-toast";
    box.className = "toast";
    box.setAttribute("role", "status");
    document.body.append(box);
  }
  clearTimeout(toastTimer);
  box.textContent = text;
  box.hidden = false;
  toastTimer = setTimeout(() => { box.hidden = true; }, 5000);
}

// ---- Halaman dalam modal ----
// Tautan dengan data-modal (Detail akses, Bagikan, Atur, Hapus, Penyimpanan)
// membuka halaman server di jendela modal. Formulir di dalamnya dikirim di
// latar belakang; bila server mengarahkan kembali ke File Saya, modal ditutup
// dan daftar diperbarui. Tanpa JavaScript, tautan tetap membuka halaman biasa.
const SUCCESS = [
  [/\/hapus$/, "Item dihapus."],
  [/\/nama$/, "Nama item diganti."],
  [/\/pindah$/, "Item dipindahkan."],
  [/\/bagikan$/, "Pengaturan berbagi disimpan."],
];
let modal = null;

function buildModal() {
  const dialog = document.createElement("dialog");
  dialog.className = "page-modal";
  dialog.setAttribute("aria-label", "Jendela detail");
  const close = document.createElement("button");
  close.type = "button";
  close.className = "icon-button modal-close";
  close.title = "Tutup (Esc)";
  close.setAttribute("aria-label", "Tutup");
  close.append(svgIcon("x"));
  const body = document.createElement("div");
  body.className = "modal-body";
  dialog.append(close, body);
  document.body.append(dialog);
  const state = {dialog, body, dirty: false, message: "", busy: false, target: ""};
  close.onclick = () => dialog.close();
  // Klik di luar kotak modal (area gelap) menutupnya.
  dialog.addEventListener("click", event => { if (event.target === dialog) dialog.close(); });
  dialog.addEventListener("close", () => {
    body.replaceChildren();
    if (state.dirty) {
      const handled = !document.dispatchEvent(new CustomEvent("berkas:changed", {cancelable: true, detail: {message: state.message}}));
      if (!handled) location.assign(state.target || location.href);
      else if (state.message) toast(state.message);
    }
    state.dirty = false;
    state.message = "";
    state.target = "";
  });
  body.addEventListener("click", event => {
    const link = event.target.closest("a[href]");
    if (!link || link.hasAttribute("download") || link.dataset.preview || event.ctrlKey || event.metaKey || event.shiftKey) return;
    const url = new URL(link.href, location.href);
    if (url.origin !== location.origin) return;
    // Kembali ke halaman di belakang modal cukup menutup modal.
    if (url.pathname === "/saya" || url.pathname === location.pathname) { event.preventDefault(); dialog.close(); return; }
    if (url.pathname.startsWith("/item/") || url.pathname === "/penyimpanan") {
      event.preventDefault();
      load(url.pathname + url.search);
    }
  });
  body.addEventListener("submit", event => {
    const form = event.target;
    if (form.method.toLowerCase() !== "post") return;
    event.preventDefault();
    load(form.action, {method: "POST", body: new URLSearchParams(new FormData(form, event.submitter))});
  });
  return state;
}

function modalError(text) {
  modal.body.querySelector(".modal-error")?.remove();
  const box = document.createElement("p");
  box.className = "alert modal-error";
  box.setAttribute("role", "alert");
  box.append(svgIcon("alert"), Object.assign(document.createElement("span"), {textContent: text}));
  modal.body.prepend(box);
}

async function load(url, init) {
  if (modal.busy) return;
  modal.busy = true;
  modal.body.classList.add("loading");
  if (!modal.body.children.length) {
    const wait = document.createElement("p");
    wait.className = "muted modal-wait";
    wait.textContent = "Memuat…";
    modal.body.append(wait);
  }
  try {
    let response;
    try {
      response = await fetch(url, {credentials: "same-origin", ...init});
    } catch {
      modalError("Koneksi terputus. Coba lagi.");
      return;
    }
    const final = new URL(response.url);
    if (final.pathname === "/login" || final.pathname === "/akun") { location.href = final.pathname; return; }
    if (init?.method === "POST" && response.ok && response.redirected) {
      modal.dirty = true;
      modal.message = SUCCESS.find(([re]) => re.test(new URL(url, location.href).pathname))?.[1] || "";
    }
    if (response.redirected && (final.pathname === "/saya" || final.pathname === location.pathname)) {
      modal.target = response.url;
      modal.dialog.close();
      return;
    }
    const type = response.headers.get("Content-Type") || "";
    if (!type.startsWith("text/html")) {
      modalError((await response.text()).trim() || "Permintaan gagal. Coba lagi.");
      return;
    }
    const doc = new DOMParser().parseFromString(await response.text(), "text/html");
    const main = doc.querySelector("main#konten");
    if (!main) { location.href = response.url; return; }
    // Salin daftar simpul dulu: adoptNode memindahkannya dari daftar asal.
    modal.body.replaceChildren(...[...main.childNodes].map(node => document.adoptNode(node)));
    modal.dialog.classList.toggle("compact", Boolean(modal.body.querySelector(".confirm-box")));
    enhance(modal.body);
    (modal.body.querySelector("input:not([type=hidden]):not([type=checkbox]), .confirm-box .delete, h1") || modal.body).focus?.();
  } finally {
    modal.busy = false;
    modal.body.classList.remove("loading");
  }
}

// Dialog yang sudah ada di halaman (mis. "Tentang" di halaman login).
document.addEventListener("click", event => {
  const opener = event.target.closest?.("[data-dialog]");
  const dialog = opener && document.getElementById(opener.dataset.dialog);
  if (!dialog || event.ctrlKey || event.metaKey || event.shiftKey) return;
  event.preventDefault();
  if (!dialog.dataset.ready) {
    dialog.dataset.ready = "1";
    dialog.addEventListener("click", e => { if (e.target === dialog || e.target.closest("[data-close]")) dialog.close(); });
    dialog.addEventListener("close", () => opener.focus());
  }
  dialog.showModal();
  dialog.querySelector(".modal-body").scrollTop = 0;
  dialog.querySelector("h2")?.focus();
});

function openModal(url) {
  modal ??= buildModal();
  modal.body.replaceChildren();
  modal.dialog.classList.remove("compact");
  if (!modal.dialog.open) modal.dialog.showModal();
  load(url);
}

document.addEventListener("click", event => {
  const link = event.target.closest?.("a[data-modal]");
  if (!link || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
  event.preventDefault();
  openModal(link.getAttribute("href"));
});

// Formulir GET bertanda data-modal (mis. hapus file terpilih) membuka hasilnya di modal.
document.addEventListener("submit", event => {
  const form = event.target;
  if (!form.matches?.("form[data-modal]") || form.method.toLowerCase() !== "get" || form.closest("dialog")) return;
  event.preventDefault();
  const url = new URL(form.action, location.href);
  url.search = new URLSearchParams(new FormData(form)).toString();
  openModal(url.pathname + url.search);
});

// Pantau file: pilih semua dan tombol hapus yang hanya aktif bila ada pilihan.
const bulk = document.querySelector("#bulk");
if (bulk) {
  const boxes = () => [...bulk.querySelectorAll('input[name="id"]')];
  const all = bulk.querySelector("#check-all");
  const button = bulk.querySelector("#bulk-delete");
  const label = button.querySelector("span");
  const sync = () => {
    const n = boxes().filter(b => b.checked).length;
    button.disabled = n === 0;
    label.textContent = n ? `Hapus ${n} file terpilih` : "Hapus terpilih";
    all.checked = n > 0 && n === boxes().length;
    all.indeterminate = n > 0 && n < boxes().length;
    for (const b of boxes()) b.closest("tr").classList.toggle("selected", b.checked);
  };
  all.addEventListener("change", () => { for (const b of boxes()) b.checked = all.checked; sync(); });
  bulk.addEventListener("change", event => { if (event.target.name === "id") sync(); });
  sync();
}
