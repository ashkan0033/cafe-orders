// Shared helpers: API fetch, Persian digits, Toman formatting, theme, toast, modal, SSE
window.Cafe = (function () {
  const FA_DIGITS = "۰۱۲۳۴۵۶۷۸۹";
  function toFa(v) {
    return String(v ?? "").replace(/\d/g, (d) => FA_DIGITS[Number(d)]);
  }
  function formatToman(n) {
    const num = Math.round(Number(n) || 0);
    return toFa(num.toLocaleString("en-US")) + " تومان";
  }
  function formatNum(n) {
    return toFa((Number(n) || 0).toLocaleString("en-US"));
  }
  function uuid() {
    if (window.crypto && crypto.randomUUID) return crypto.randomUUID();
    return "id-" + Date.now().toString(36) + "-" + Math.random().toString(36).slice(2, 10);
  }
  function esc(str) {
    return String(str ?? "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  function applyTheme(t) {
    const theme = t === "light" ? "light" : "dark";
    document.documentElement.setAttribute("data-theme", theme);
    localStorage.setItem("cafe_theme", theme);
    const btn = document.getElementById("themeToggleBtn");
    if (btn) btn.innerHTML = theme === "dark" ? Icon("sun") : Icon("moon");
  }
  function initTheme() {
    const saved = localStorage.getItem("cafe_theme") || "dark";
    applyTheme(saved);
  }
  function toggleTheme() {
    const cur = document.documentElement.getAttribute("data-theme") || "dark";
    applyTheme(cur === "dark" ? "light" : "dark");
  }

  function toast(msg, kind = "") {
    let wrap = document.getElementById("toastWrap");
    if (!wrap) {
      wrap = document.createElement("div");
      wrap.id = "toastWrap";
      wrap.className = "toast-wrap";
      document.body.appendChild(wrap);
    }
    const el = document.createElement("div");
    el.className = "toast " + kind;
    const iconName = kind === "ok" ? "check" : kind === "danger" ? "alert" : kind === "warn" ? "clock" : "bell";
    el.innerHTML = `${Icon(iconName, "icon-sm")}<span>${esc(msg)}</span>`;
    wrap.appendChild(el);
    setTimeout(() => {
      el.style.opacity = "0";
      el.style.transition = "opacity 0.25s ease";
      setTimeout(() => el.remove(), 260);
    }, 3200);
  }

  async function api(url, opts = {}) {
    const cfg = {
      method: opts.method || "GET",
      headers: opts.headers ? { ...opts.headers } : {},
      credentials: "same-origin",
    };
    if (opts.body !== undefined && !(opts.body instanceof FormData)) {
      cfg.headers["Content-Type"] = "application/json";
      cfg.body = JSON.stringify(opts.body);
    } else if (opts.body instanceof FormData) {
      cfg.body = opts.body;
    }
    const ctrl = new AbortController();
    const timer = setTimeout(() => ctrl.abort(), opts.timeout || 10000);
    cfg.signal = ctrl.signal;
    try {
      const res = await fetch(url, cfg);
      const text = await res.text();
      let data = {};
      try { data = text ? JSON.parse(text) : {}; } catch (_) {}
      if (!res.ok) {
        const err = new Error(data.error || "خطای ارتباط با سرور");
        err.status = res.status;
        err.data = data;
        throw err;
      }
      return data;
    } finally {
      clearTimeout(timer);
    }
  }

  function showModal(html, sheet = false) {
    closeModal();
    const bd = document.createElement("div");
    bd.className = "modal-backdrop";
    bd.id = "activeModal";
    bd.innerHTML = `<div class="modal ${sheet ? "modal-sheet" : ""}" role="dialog" aria-modal="true">${html}</div>`;
    bd.addEventListener("click", (e) => {
      if (e.target === bd) closeModal();
    });
    document.body.appendChild(bd);
    return bd;
  }
  function closeModal() {
    const m = document.getElementById("activeModal");
    if (m) m.remove();
  }

  function confirmModal(title, message, confirmLabel = "تایید", danger = false) {
    return new Promise((resolve) => {
      const bd = showModal(`
        <div class="stack-lg">
          <div class="row-between">
            <h2>${esc(title)}</h2>
            <button class="btn btn-icon btn-ghost" id="cfClose">${Icon("x")}</button>
          </div>
          <p class="muted" style="margin:0">${esc(message)}</p>
          <div class="row" style="justify-content:flex-end">
            <button class="btn" id="cfCancel">انصراف</button>
            <button class="btn ${danger ? "btn-danger" : "btn-primary"}" id="cfOk">${esc(confirmLabel)}</button>
          </div>
        </div>
      `);
      const done = (val) => { closeModal(); resolve(val); };
      bd.querySelector("#cfOk").onclick = () => done(true);
      bd.querySelector("#cfCancel").onclick = () => done(false);
      bd.querySelector("#cfClose").onclick = () => done(false);
      bd.addEventListener("click", (e) => { if (e.target === bd) done(false); });
    });
  }

  function statusLabel(status) {
    switch (status) {
      case "new": return "جدید";
      case "preparing": return "در حال آماده‌سازی";
      case "ready": return "آماده سرو";
      case "served": return "تحویل‌شده";
      case "cancelled": return "لغوشده";
      default: return status;
    }
  }
  function statusBadgeClass(status) {
    switch (status) {
      case "new": return "badge-accent";
      case "preparing": return "badge-warn";
      case "ready": return "badge-ok";
      case "served": return "badge-muted";
      case "cancelled": return "badge-danger";
      default: return "badge-muted";
    }
  }
  function payMethodLabel(m) {
    switch (m) {
      case "cash": return "نقدی";
      case "pos": return "دستگاه پوز";
      case "card": return "دستگاه پوز";
      case "transfer": return "کارت به کارت";
      case "mixed": return "ترکیبی";
      default: return "—";
    }
  }
  function elapsedText(iso) {
    const ms = Math.max(0, Date.now() - new Date(iso).getTime());
    const totalSec = Math.floor(ms / 1000);
    const min = Math.floor(totalSec / 60);
    const sec = totalSec % 60;
    return `${toFa(String(min).padStart(2, "0"))}:${toFa(String(sec).padStart(2, "0"))}`;
  }
  function elapsedMinutes(iso) {
    return Math.max(0, (Date.now() - new Date(iso).getTime()) / 60000);
  }

  function connectSSE(handlers, onStateChange) {
    let es = null;
    let closed = false;
    function start() {
      if (closed) return;
      es = new EventSource("/api/events");
      es.onopen = () => onStateChange && onStateChange(true);
      es.onerror = () => {
        onStateChange && onStateChange(false);
        es.close();
        setTimeout(start, 2500);
      };
      Object.keys(handlers).forEach((ev) => {
        es.addEventListener(ev, (e) => {
          let data = {};
          try { data = JSON.parse(e.data); } catch (_) {}
          handlers[ev](data);
        });
      });
    }
    start();
    return () => { closed = true; if (es) es.close(); };
  }

  function renderBrand(info) {
    const nameEl = document.getElementById("brandName");
    const logoEl = document.getElementById("brandLogo");
    if (nameEl && info.cafe_name) nameEl.textContent = info.cafe_name;
    if (logoEl) {
      if (info.logo_url) {
        logoEl.outerHTML = `<img id="brandLogo" class="brand-logo" src="${esc(info.logo_url)}" alt="${esc(info.cafe_name)}">`;
      } else {
        logoEl.innerHTML = Icon("coffee");
      }
    }
  }

  initTheme();

  return {
    toFa, formatToman, formatNum, uuid, esc,
    initTheme, toggleTheme, applyTheme,
    toast, api, showModal, closeModal, confirmModal,
    statusLabel, statusBadgeClass, payMethodLabel,
    elapsedText, elapsedMinutes, connectSSE, renderBrand,
  };
})();
