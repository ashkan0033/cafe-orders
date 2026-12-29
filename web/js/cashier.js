(async function () {
  const {
    api, toast, formatToman, toFa, esc,
    confirmModal, statusLabel, statusBadgeClass, payMethodLabel,
    elapsedText, connectSSE, renderBrand,
  } = window.Cafe;

  let info = {};
  let openOrders = [];
  let allOrders = [];
  let summary = {};
  let selectedOrderId = null;
  let selectedPayMethod = "pos";
  let discountType = "none";
  let discountValue = 0;
  let paymentRef = "";
  let pinBuf = "";
  let sseClose = null;
  let activeView = "open";

  document.getElementById("loginLogo").innerHTML = Icon("wallet");
  document.getElementById("hubLink").innerHTML = `${Icon("home", "icon-sm")}<span>اتصال</span>`;
  document.getElementById("refreshBtn").innerHTML = `${Icon("refresh", "icon-sm")}<span>به‌روزرسانی</span>`;
  document.getElementById("emptyBillIcon").innerHTML = Icon("receipt", "icon-lg");
  document.getElementById("themeToggleBtn").innerHTML =
    document.documentElement.getAttribute("data-theme") === "dark" ? Icon("sun") : Icon("moon");
  document.getElementById("themeToggleBtn").onclick = window.Cafe.toggleTheme;
  document.getElementById("logoutBtn").innerHTML = Icon("logout");

  document.getElementById("logoutBtn").onclick = async () => {
    await api("/api/auth/logout", { method: "POST" }).catch(() => {});
    if (sseClose) sseClose();
    location.reload();
  };

  document.getElementById("tabOpenBtn").onclick = () => {
    activeView = "open";
    document.getElementById("tabOpenBtn").classList.add("active");
    document.getElementById("tabSettledBtn").classList.remove("active");
    document.getElementById("openView").classList.remove("hidden");
    document.getElementById("settledView").classList.add("hidden");
  };
  document.getElementById("tabSettledBtn").onclick = () => {
    activeView = "settled";
    document.getElementById("tabSettledBtn").classList.add("active");
    document.getElementById("tabOpenBtn").classList.remove("active");
    document.getElementById("openView").classList.add("hidden");
    document.getElementById("settledView").classList.remove("hidden");
    renderSettled();
  };
  document.getElementById("refreshBtn").onclick = loadAll;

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
    const len = Math.max(4, pinBuf.length);
    document.getElementById("pinDots").innerHTML = Array.from({ length: len }, (_, i) => `<span class="pin-dot ${i < pinBuf.length ? "filled" : ""}"></span>`).join("");
  }
  async function attemptLogin() {
    const pin = pinBuf;
    try {
      await api("/api/auth/login", { method: "POST", body: { role: "cashier", pin } });
      pinBuf = "";
      renderPinDots();
      await enterApp();
    } catch (err) {
      pinBuf = "";
      renderPinDots();
      document.getElementById("pinError").textContent = err.message;
    }
  }

  async function loadAll() {
    try {
      const [sumRes, openRes, allRes] = await Promise.all([
        api("/api/cashier/summary"),
        api("/api/cashier/orders?filter=open"),
        api("/api/cashier/orders?filter=all"),
      ]);
      summary = sumRes.today || {};
      openOrders = openRes.orders || [];
      allOrders = allRes.orders || [];
      if (selectedOrderId && !openOrders.find((o) => o.id === selectedOrderId)) {
        selectedOrderId = null;
      }
      renderSummary();
      renderOpenTables();
      renderBillPanel();
      if (activeView === "settled") renderSettled();
    } catch (err) {
      if (err.status === 401 || err.status === 403) showLogin();
      else toast("خطا در دریافت اطلاعات صندوق", "danger");
    }
  }

  function renderSummary() {
    const t = summary;
    document.getElementById("summaryCards").innerHTML = `
      <div class="stat-card"><div class="small muted">مجموع فروش امروز</div><div class="stat-val price">${formatToman(t.net_sales)}</div><div class="xs muted">${toFa(t.order_count)} فاکتور تسویه‌شده</div></div>
      <div class="stat-card"><div class="small muted">دستگاه پوز</div><div class="stat-val" style="color:var(--info)">${formatToman(t.pos_total ?? t.card_total)}</div><div class="xs muted">کارت‌خوان</div></div>
      <div class="stat-card"><div class="small muted">کارت به کارت</div><div class="stat-val" style="color:var(--violet)">${formatToman(t.transfer_total)}</div><div class="xs muted">واریز بانکی</div></div>
      <div class="stat-card"><div class="small muted">نقدی</div><div class="stat-val">${formatToman(t.cash_total)}</div><div class="xs muted">دریافت نقدی صندوق</div></div>
    `;
  }

  function renderOpenTables() {
    document.getElementById("openTablesHeading").textContent =
      `میزهای در انتظار تسویه (${toFa(openOrders.length)})`;
    const grid = document.getElementById("openTablesGrid");
    if (openOrders.length === 0) {
      grid.innerHTML = `<div class="empty-state" style="grid-column:1/-1">${Icon("check", "icon-lg")}<div>در حال حاضر همه میزها تسویه شده‌اند</div></div>`;
      return;
    }
    grid.innerHTML = openOrders
      .map((o) => {
        const active = o.id === selectedOrderId;
        const qty = (o.items || []).reduce((s, it) => s + it.quantity, 0);
        return `
          <button class="table-tile busy" data-oid="${o.id}" style="${active ? "border-color:var(--accent);box-shadow:0 0 0 2px var(--accent-soft);" : ""}">
            <div class="row-between" style="width:100%">
              <span class="table-num">${esc(o.table_name)}</span>
              <span class="badge ${statusBadgeClass(o.status)}">${statusLabel(o.status)}</span>
            </div>
            <div class="stack" style="gap:2px;width:100%">
              <div class="price">${formatToman(o.total)}</div>
              <div class="xs muted">#${toFa(o.order_number)} · ${toFa(qty)} آیتم · ${elapsedText(o.created_at)}</div>
            </div>
          </button>
        `;
      })
      .join("");
    grid.querySelectorAll("[data-oid]").forEach((el) => {
      el.onclick = () => {
        selectedOrderId = Number(el.dataset.oid);
        const ord = openOrders.find((x) => x.id === selectedOrderId);
        discountType = ord?.discount_type || "none";
        discountValue = ord?.discount_value || 0;
        paymentRef = ord?.payment_ref || "";
        selectedPayMethod = ord?.payment_method || "pos";
        renderOpenTables();
        renderBillPanel();
      };
    });
  }

  function calcNet(subtotal) {
    let disc = 0;
    if (discountType === "percent") disc = Math.floor((subtotal * Math.min(100, Math.max(0, discountValue))) / 100);
    else if (discountType === "fixed") disc = Math.min(subtotal, Math.max(0, discountValue));
    return { disc, net: Math.max(0, subtotal - disc) };
  }

  function renderBillPanel() {
    const panel = document.getElementById("billPanel");
    const ord = openOrders.find((o) => o.id === selectedOrderId);
    if (!ord) {
      panel.innerHTML = `
        <div class="empty-state" style="border:none;background:transparent">
          ${Icon("receipt", "icon-lg")}
          <div class="h3">یک میز باز انتخاب کنید</div>
          <div class="xs muted">برای بررسی اقلام، ثبت تخفیف، انتخاب روش پرداخت و چاپ رسید روی یکی از میزهای باز بزنید.</div>
        </div>
      `;
      return;
    }
    const { disc, net } = calcNet(ord.subtotal);
    const methods = [
      ["pos", "creditCard", "دستگاه پوز"],
      ["transfer", "send", "کارت به کارت"],
      ["cash", "cash", "نقدی"],
      ["mixed", "wallet", "ترکیبی"],
    ];

    panel.innerHTML = `
      <div class="row-between">
        <div>
          <h2>${esc(ord.table_name)}</h2>
          <div class="xs muted">فاکتور #${toFa(ord.order_number)} · ثبت توسط ${esc(ord.waiter_name || "سالن‌دار")}</div>
        </div>
        <span class="badge ${statusBadgeClass(ord.status)}">${statusLabel(ord.status)}</span>
      </div>

      <div class="card-subtle stack" style="gap:8px;max-height:240px;overflow-y:auto">
        ${(ord.items || []).map((it) => `
          <div class="row-between small">
            <div>
              <strong>${toFa(it.quantity)}× ${esc(it.name)}</strong>
              ${it.note ? `<div class="xs muted">${esc(it.note)}</div>` : ""}
            </div>
            <span class="mono">${formatToman(it.line_total)}</span>
          </div>
        `).join("")}
      </div>

      <div class="row" style="gap:10px">
        <div class="field grow">
          <label for="cbDiscType">تخفیف</label>
          <select id="cbDiscType" class="select">
            <option value="none" ${discountType === "none" ? "selected" : ""}>بدون تخفیف</option>
            <option value="percent" ${discountType === "percent" ? "selected" : ""}>درصدی (%)</option>
            <option value="fixed" ${discountType === "fixed" ? "selected" : ""}>مبلغ ثابت (تومان)</option>
          </select>
        </div>
        <div class="field grow">
          <label for="cbDiscVal">مقدار</label>
          <input id="cbDiscVal" type="number" min="0" value="${discountValue}" class="input mono">
        </div>
      </div>

      <div class="field">
        <label>روش پرداخت</label>
        <div class="pay-methods-grid">
          ${methods.map(([val, ic, label]) => `
            <button type="button" class="pay-method-btn ${selectedPayMethod === val ? "active" : ""}" data-pm="${val}">
              ${Icon(ic, "icon-sm")}<span>${label}</span>
            </button>
          `).join("")}
        </div>
      </div>

      <div class="field ${selectedPayMethod === "transfer" || selectedPayMethod === "mixed" ? "" : "hidden"}" id="refWrap">
        <label for="cbRef">کد پیگیری / توضیح پرداخت (اختیاری)</label>
        <input id="cbRef" class="input" value="${esc(paymentRef)}" placeholder="مثلاً ۴ رقم آخر کارت یا شماره پیگیری">
      </div>

      <div class="card-subtle stack" style="gap:6px">
        <div class="row-between small"><span class="muted">جمع اقلام</span><span class="mono">${formatToman(ord.subtotal)}</span></div>
        <div class="row-between small ${disc > 0 ? "" : "hidden"}" id="discRow"><span class="muted">تخفیف</span><span id="discAmtText" class="mono" style="color:var(--warn)">-${formatToman(disc)}</span></div>
        <div class="row-between" style="border-top:1px dashed var(--border);padding-top:8px">
          <strong>مبلغ قابل پرداخت</strong>
          <span id="netAmtText" class="h1 price">${formatToman(net)}</span>
        </div>
      </div>

      <div class="stack" style="gap:8px">
        <button id="cbSettleBtn" class="btn btn-primary btn-block">${Icon("check", "icon-sm")}<span>ثبت پرداخت و آزادکردن میز</span></button>
        <div class="row" style="gap:8px">
          <button id="cbPrintBtn" class="btn grow">${Icon("printer", "icon-sm")}<span>چاپ رسید</span></button>
          <button id="cbCancelBtn" class="btn btn-danger">${Icon("trash", "icon-sm")}<span>لغو</span></button>
        </div>
      </div>
    `;

    const updateTotalsUI = () => {
      const { disc: d, net: n } = calcNet(ord.subtotal);
      panel.querySelector("#discRow").classList.toggle("hidden", d <= 0);
      panel.querySelector("#discAmtText").textContent = "-" + formatToman(d);
      panel.querySelector("#netAmtText").textContent = formatToman(n);
    };

    panel.querySelector("#cbDiscType").onchange = (e) => {
      discountType = e.target.value;
      if (discountType === "none") {
        discountValue = 0;
        panel.querySelector("#cbDiscVal").value = 0;
      }
      updateTotalsUI();
    };
    panel.querySelector("#cbDiscVal").oninput = (e) => {
      discountValue = Math.max(0, Number(e.target.value || 0));
      updateTotalsUI();
    };
    panel.querySelectorAll("[data-pm]").forEach((btn) => {
      btn.onclick = () => {
        selectedPayMethod = btn.dataset.pm;
        panel.querySelectorAll("[data-pm]").forEach((b) => b.classList.toggle("active", b === btn));
        panel.querySelector("#refWrap").classList.toggle("hidden", selectedPayMethod !== "transfer" && selectedPayMethod !== "mixed");
      };
    });
    panel.querySelector("#cbRef")?.addEventListener("input", (e) => { paymentRef = e.target.value; });

    panel.querySelector("#cbSettleBtn").onclick = async () => {
      const btn = panel.querySelector("#cbSettleBtn");
      btn.disabled = true;
      btn.textContent = "در حال ثبت تسویه...";
      try {
        await api(`/api/cashier/orders/${ord.id}/pay`, {
          method: "POST",
          body: {
            discount_type: discountType,
            discount_value: Math.round(discountValue),
            mark_paid: true,
            payment_method: selectedPayMethod,
            payment_ref: paymentRef.trim(),
          },
        });
        toast(`${ord.table_name} با روش «${payMethodLabel(selectedPayMethod)}» تسویه شد`, "ok");
        selectedOrderId = null;
        await loadAll();
      } catch (err) {
        toast(err.message, "danger");
        btn.disabled = false;
        btn.textContent = "ثبت پرداخت و آزادکردن میز";
      }
    };

    panel.querySelector("#cbPrintBtn").onclick = () => printOrderReceipt(ord.id);
    panel.querySelector("#cbCancelBtn").onclick = async () => {
      const ok = await confirmModal("لغو سفارش", `آیا از لغو کامل سفارش ${ord.table_name} مطمئن هستید؟`, "تایید لغو", true);
      if (!ok) return;
      try {
        await api(`/api/cashier/orders/${ord.id}/cancel`, { method: "POST", body: { reason: "لغو توسط صندوق‌دار" } });
        toast("سفارش لغو شد", "ok");
        selectedOrderId = null;
        await loadAll();
      } catch (err) {
        toast(err.message, "danger");
      }
    };
  }

  function renderSettled() {
    const todayPrefix = new Date().toISOString().slice(0, 10);
    const settled = allOrders.filter((o) => o.paid && (o.paid_at || "").slice(0, 10) === todayPrefix);
    const wrap = document.getElementById("settledTableWrap");
    if (settled.length === 0) {
      wrap.innerHTML = `<div class="empty-state" style="border:none">${Icon("receipt", "icon-lg")}<div>هنوز فاکتوری امروز تسویه نشده است</div></div>`;
      return;
    }
    wrap.innerHTML = `
      <table class="data-table">
        <thead>
          <tr><th>شماره</th><th>میز</th><th>روش پرداخت</th><th>توضیح / پیگیری</th><th>مبلغ نهایی</th><th>چاپ</th></tr>
        </thead>
        <tbody>
          ${settled.map((o) => `
            <tr>
              <td class="mono">#${toFa(o.order_number)}</td>
              <td><strong>${esc(o.table_name)}</strong></td>
              <td><span class="badge badge-info">${payMethodLabel(o.payment_method)}</span></td>
              <td class="xs muted">${esc(o.payment_ref || "—")}</td>
              <td class="price">${formatToman(o.total)}</td>
              <td><button class="btn btn-sm" data-pr="${o.id}">${Icon("printer", "icon-sm")}</button></td>
            </tr>
          `).join("")}
        </tbody>
      </table>
    `;
    wrap.querySelectorAll("[data-pr]").forEach((b) => {
      b.onclick = () => printOrderReceipt(Number(b.dataset.pr));
    });
  }

  async function printOrderReceipt(orderId) {
    const res = await api(`/api/cashier/orders/${orderId}`);
    const o = res.order;
    const printArea = document.getElementById("printArea");
    const dateStr = new Date(o.created_at).toLocaleString("fa-IR");
    printArea.innerHTML = `
      <div class="receipt-box">
        <div style="text-align:center">
          ${info.logo_url ? `<img src="${esc(info.logo_url)}" class="receipt-logo" alt="">` : ""}
          <div style="font-size:1.15rem;font-weight:700">${esc(info.cafe_name)}</div>
          <div style="font-size:0.78rem;color:#475569">${esc(dateStr)}</div>
          <div style="margin-top:4px">فاکتور #${toFa(o.order_number)} · ${esc(o.table_name)}</div>
        </div>
        <hr>
        ${(o.items || []).map((it) => `
          <div style="display:flex;justify-content:space-between;gap:8px;margin:4px 0">
            <span>${toFa(it.quantity)}× ${esc(it.name)}</span>
            <span>${formatToman(it.line_total)}</span>
          </div>
        `).join("")}
        <hr>
        <div style="display:flex;justify-content:space-between"><span>جمع اقلام:</span><span>${formatToman(o.subtotal)}</span></div>
        ${o.discount_amount > 0 ? `<div style="display:flex;justify-content:space-between"><span>تخفیف:</span><span>-${formatToman(o.discount_amount)}</span></div>` : ""}
        <div style="display:flex;justify-content:space-between;font-weight:700;font-size:1rem;margin-top:6px">
          <span>قابل پرداخت:</span><span>${formatToman(o.total)}</span>
        </div>
        ${o.paid ? `<div style="margin-top:4px;font-size:0.8rem">پرداخت: ${payMethodLabel(o.payment_method)}${o.payment_ref ? ` (${esc(o.payment_ref)})` : ""}</div>` : ""}
        <hr>
        <div style="text-align:center;font-size:0.8rem">${esc(info.receipt_footer || "از حضور گرم شما سپاسگزاریم")}</div>
      </div>
    `;
    window.print();
  }

  function showLogin() {
    document.getElementById("loginView").classList.remove("hidden");
    document.getElementById("appView").classList.add("hidden");
    renderPinPad();
  }

  async function enterApp() {
    document.getElementById("loginView").classList.add("hidden");
    document.getElementById("appView").classList.remove("hidden");
    await loadAll();
    if (sseClose) sseClose();
    sseClose = connectSSE(
      {
        "order.created": () => { loadAll(); toast("سفارش جدید ثبت شد", "info"); },
        "order.updated": () => loadAll(),
        "table.updated": () => loadAll(),
      },
      (online) => {
        document.getElementById("connDot").className = "dot " + (online ? "dot-ok" : "dot-danger");
        document.getElementById("connText").textContent = online ? "اتصال زنده برقرار" : "قطع اتصال";
      }
    );
  }

  try {
    info = await api("/api/info");
    if (!info.setup_done) { location.href = "/setup"; return; }
    renderBrand(info);
    document.getElementById("loginTitle").textContent = "صندوق‌دار | " + info.cafe_name;
    const me = await api("/api/auth/me");
    if (me.authenticated && (me.user.role === "cashier" || me.user.role === "admin")) {
      await enterApp();
    } else {
      showLogin();
    }
  } catch (_) {
    showLogin();
  }
})();
