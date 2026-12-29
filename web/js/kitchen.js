(async function () {
  const { api, toast, toFa, esc, elapsedText, elapsedMinutes, connectSSE, renderBrand } = window.Cafe;

  let orders = [];
  let lateWarnMin = 10;
  let lateCritMin = 15;
  let soundEnabled = false;
  let audioCtx = null;
  let pinBuf = "";
  let sseClose = null;
  let tickTimer = null;

  document.getElementById("loginLogo").innerHTML = Icon("coffee");
  document.getElementById("themeToggleBtn").innerHTML =
    document.documentElement.getAttribute("data-theme") === "dark" ? Icon("sun") : Icon("moon");
  document.getElementById("themeToggleBtn").onclick = window.Cafe.toggleTheme;
  document.getElementById("logoutBtn").innerHTML = Icon("logout");

  function renderSoundBtn() {
    const btn = document.getElementById("soundBtn");
    btn.className = soundEnabled ? "btn btn-sm btn-ok" : "btn btn-sm";
    btn.innerHTML = `${Icon(soundEnabled ? "bell" : "bellOff", "icon-sm")}<span>${soundEnabled ? "صدای هشدار فعال" : "فعال‌سازی صدا"}</span>`;
  }
  renderSoundBtn();

  function playAlertChime() {
    if (!soundEnabled) return;
    try {
      if (!audioCtx) audioCtx = new (window.AudioContext || window.webkitAudioContext)();
      const now = audioCtx.currentTime;
      [660, 880].forEach((freq, i) => {
        const osc = audioCtx.createOscillator();
        const gain = audioCtx.createGain();
        osc.type = "sine";
        osc.frequency.setValueAtTime(freq, now + i * 0.16);
        gain.gain.setValueAtTime(0.001, now + i * 0.16);
        gain.gain.exponentialRampToValueAtTime(0.22, now + i * 0.16 + 0.02);
        gain.gain.exponentialRampToValueAtTime(0.001, now + i * 0.16 + 0.35);
        osc.connect(gain);
        gain.connect(audioCtx.destination);
        osc.start(now + i * 0.16);
        osc.stop(now + i * 0.16 + 0.36);
      });
    } catch (_) {}
  }

  document.getElementById("soundBtn").onclick = () => {
    soundEnabled = !soundEnabled;
    if (soundEnabled) {
      if (!audioCtx) audioCtx = new (window.AudioContext || window.webkitAudioContext)();
      if (audioCtx.state === "suspended") audioCtx.resume();
      playAlertChime();
      toast("هشدار صوتی برای سفارش جدید فعال شد", "ok");
    }
    renderSoundBtn();
  };

  document.getElementById("logoutBtn").onclick = async () => {
    await api("/api/auth/logout", { method: "POST" }).catch(() => {});
    if (sseClose) sseClose();
    if (tickTimer) clearInterval(tickTimer);
    location.reload();
  };

  function renderPinPad() {
    const pad = document.getElementById("pinPad");
    const keys = ["1", "2", "3", "4", "5", "6", "7", "8", "9", "C", "0", "B"];
    pad.innerHTML = keys
      .map((k) => `<button type="button" class="pin-key" data-k="${k}">${k === "B" ? Icon("backspace") : k === "C" ? "پاک" : k}</button>`)
      .join("");
    pad.querySelectorAll(".pin-key").forEach((btn) => {
      btn.onclick = () => {
        const k = btn.dataset.k;
        document.getElementById("pinError").textContent = "";
        if (k === "C") pinBuf = "";
        else if (k === "B") pinBuf = pinBuf.slice(0, -1);
        else if (pinBuf.length < 8) pinBuf += k;
        renderPinDots();
        if (pinBuf.length === 4) attemptLogin();
      };
    });
    renderPinDots();
  }
  function renderPinDots() {
    const wrap = document.getElementById("pinDots");
    const len = Math.max(4, pinBuf.length);
    wrap.innerHTML = Array.from({ length: len }, (_, i) => `<span class="pin-dot ${i < pinBuf.length ? "filled" : ""}"></span>`).join("");
  }
  async function attemptLogin() {
    const pin = pinBuf;
    try {
      await api("/api/auth/login", { method: "POST", body: { role: "kitchen", pin } });
      pinBuf = "";
      renderPinDots();
      await enterApp();
    } catch (err) {
      pinBuf = "";
      renderPinDots();
      document.getElementById("pinError").textContent = err.message;
    }
  }

  async function loadOrders() {
    try {
      const res = await api("/api/kitchen/orders");
      orders = res.orders || [];
      lateWarnMin = res.late_warn_min || 10;
      lateCritMin = res.late_crit_min || 15;
      renderColumns();
    } catch (err) {
      if (err.status === 401) showLogin();
    }
  }

  function ticketHTML(o) {
    const mins = elapsedMinutes(o.created_at);
    const lateCls = mins >= lateCritMin ? "late-crit" : mins >= lateWarnMin ? "late-warn" : "";
    const timerCls = mins >= lateCritMin ? "badge-danger" : mins >= lateWarnMin ? "badge-warn" : "badge-muted";
    let actionBtn = "";
    if (o.status === "new") {
      actionBtn = `<button class="btn btn-primary btn-block" data-id="${o.id}" data-next="preparing">شروع آماده‌سازی</button>`;
    } else if (o.status === "preparing") {
      actionBtn = `<button class="btn btn-ok btn-block" data-id="${o.id}" data-next="ready">آماده سرو شد</button>`;
    } else if (o.status === "ready") {
      actionBtn = `<button class="btn btn-block" data-id="${o.id}" data-next="served">تحویل داده شد</button>`;
    }
    return `
      <article class="kds-ticket status-${o.status} ${lateCls}">
        <div class="row-between">
          <div class="row">
            <h2>${esc(o.table_name)}</h2>
            <span class="xs muted mono">#${toFa(o.order_number)}</span>
          </div>
          <span class="badge ${timerCls} mono" data-timer="${o.created_at}">${elapsedText(o.created_at)}</span>
        </div>
        ${o.note ? `<div class="small" style="color:var(--warn)">یادداشت: ${esc(o.note)}</div>` : ""}
        <div class="kds-items">
          ${(o.items || []).map((it) => `
            <div class="kds-item">
              <div><span class="kds-qty">${toFa(it.quantity)}</span><strong>${esc(it.name)}</strong></div>
              ${it.note ? `<span class="xs muted">${esc(it.note)}</span>` : ""}
            </div>
          `).join("")}
        </div>
        ${actionBtn}
      </article>
    `;
  }

  function renderColumns() {
    const cNew = orders.filter((o) => o.status === "new");
    const cPrep = orders.filter((o) => o.status === "preparing");
    const cReady = orders.filter((o) => o.status === "ready");
    document.getElementById("cntNew").textContent = toFa(cNew.length);
    document.getElementById("cntPrep").textContent = toFa(cPrep.length);
    document.getElementById("cntReady").textContent = toFa(cReady.length);

    const empty = (txt) => `<div class="empty-state">${Icon("check")}<span>${txt}</span></div>`;
    document.getElementById("colNew").innerHTML = cNew.length ? cNew.map(ticketHTML).join("") : empty("سفارش جدیدی نیست");
    document.getElementById("colPrep").innerHTML = cPrep.length ? cPrep.map(ticketHTML).join("") : empty("در حال حاضر خالی است");
    document.getElementById("colReady").innerHTML = cReady.length ? cReady.map(ticketHTML).join("") : empty("مورد آماده سرو نیست");

    document.querySelectorAll("[data-next]").forEach((btn) => {
      btn.onclick = async () => {
        btn.disabled = true;
        try {
          await api(`/api/kitchen/orders/${btn.dataset.id}/status`, {
            method: "POST",
            body: { status: btn.dataset.next },
          });
          await loadOrders();
        } catch (err) {
          toast(err.message, "danger");
          btn.disabled = false;
        }
      };
    });
  }

  function updateTimers() {
    document.querySelectorAll("[data-timer]").forEach((el) => {
      const iso = el.dataset.timer;
      el.textContent = elapsedText(iso);
      const mins = elapsedMinutes(iso);
      el.className = "badge mono " + (mins >= lateCritMin ? "badge-danger" : mins >= lateWarnMin ? "badge-warn" : "badge-muted");
      const card = el.closest(".kds-ticket");
      if (card) {
        card.classList.toggle("late-crit", mins >= lateCritMin);
        card.classList.toggle("late-warn", mins >= lateWarnMin && mins < lateCritMin);
      }
    });
  }

  function showLogin() {
    document.getElementById("loginView").classList.remove("hidden");
    document.getElementById("appView").classList.add("hidden");
    renderPinPad();
  }

  async function enterApp() {
    document.getElementById("loginView").classList.add("hidden");
    document.getElementById("appView").classList.remove("hidden");
    await loadOrders();
    if (tickTimer) clearInterval(tickTimer);
    tickTimer = setInterval(updateTimers, 1000);
    if (sseClose) sseClose();
    sseClose = connectSSE(
      {
        "order.created": () => { loadOrders(); playAlertChime(); toast("سفارش جدید دریافت شد", "warn"); },
        "order.updated": () => loadOrders(),
      },
      (online) => {
        document.getElementById("connDot").className = "dot " + (online ? "dot-ok" : "dot-danger");
        document.getElementById("connText").textContent = online ? "اتصال زنده برقرار" : "قطع اتصال";
      }
    );
  }

  try {
    const info = await api("/api/info");
    if (!info.setup_done) { location.href = "/setup"; return; }
    renderBrand(info);
    document.getElementById("loginTitle").textContent = "آشپزخانه | " + info.cafe_name;
    const me = await api("/api/auth/me");
    if (me.authenticated && (me.user.role === "kitchen" || me.user.role === "admin")) {
      await enterApp();
    } else {
      showLogin();
    }
  } catch (_) {
    showLogin();
  }
})();
