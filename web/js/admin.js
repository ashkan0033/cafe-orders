(async function () {
  const {
    api, toast, formatToman, toFa, esc,
    showModal, closeModal, confirmModal,
    statusLabel, statusBadgeClass, payMethodLabel,
    connectSSE, renderBrand,
  } = window.Cafe;

  let info = {};
  let section = "overview";
  let pinBuf = "";
  let sseClose = null;
  let reportPeriod = "daily";
  let reportRef = new Date().toISOString().slice(0, 10);

  document.getElementById("loginLogo").innerHTML = Icon("coffee");
  document.getElementById("hubLink").innerHTML = `${Icon("home", "icon-sm")}<span>اتصال</span>`;
  document.getElementById("themeToggleBtn").innerHTML =
    document.documentElement.getAttribute("data-theme") === "dark" ? Icon("sun") : Icon("moon");
  document.getElementById("themeToggleBtn").onclick = window.Cafe.toggleTheme;
  document.getElementById("logoutBtn").innerHTML = Icon("logout");

  const navMeta = {
    overview: ["chart", "نمای کلی"],
    orders: ["receipt", "سفارش‌ها و صندوق"],
    menu: ["coffee", "منو و موجودی"],
    categories: ["layers", "دسته‌بندی‌ها"],
    tables: ["table", "میزها"],
    staff: ["users", "کارکنان"],
    reports: ["flame", "گزارش فروش"],
    settings: ["settings", "تنظیمات و پشتیبان"],
  };
  document.querySelectorAll("#adminNav .admin-nav-btn").forEach((b) => {
    const [ic, label] = navMeta[b.dataset.sec];
    b.innerHTML = `${Icon(ic, "icon-sm")}<span>${label}</span>`;
    b.onclick = () => {
      section = b.dataset.sec;
      document.querySelectorAll("#adminNav .admin-nav-btn").forEach((x) => x.classList.toggle("active", x === b));
      renderSection();
    };
  });

  document.getElementById("logoutBtn").onclick = async () => {
    await api("/api/auth/logout", { method: "POST" }).catch(() => {});
    if (sseClose) sseClose();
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
    const len = Math.max(4, pinBuf.length);
    document.getElementById("pinDots").innerHTML = Array.from({ length: len }, (_, i) => `<span class="pin-dot ${i < pinBuf.length ? "filled" : ""}"></span>`).join("");
  }
  async function attemptLogin() {
    const pin = pinBuf;
    try {
      await api("/api/auth/login", { method: "POST", body: { role: "admin", pin } });
      pinBuf = "";
      renderPinDots();
      await enterApp();
    } catch (err) {
      pinBuf = "";
      renderPinDots();
      document.getElementById("pinError").textContent = err.message;
    }
  }

  async function renderSection() {
    const main = document.getElementById("adminMain");
    main.innerHTML = `<div class="stack"><div class="skeleton"></div><div class="skeleton"></div></div>`;
    try {
      if (section === "overview") await renderOverview(main);
      else if (section === "orders") await renderOrders(main);
      else if (section === "menu") await renderMenu(main);
      else if (section === "categories") await renderCategories(main);
      else if (section === "tables") await renderTables(main);
      else if (section === "staff") await renderStaff(main);
      else if (section === "reports") await renderReports(main);
      else if (section === "settings") await renderSettings(main);
    } catch (err) {
      if (err.status === 401 || err.status === 403) { showLogin(); return; }
      main.innerHTML = `<div class="empty-state">${Icon("alert", "icon-lg")}<div>${esc(err.message)}</div></div>`;
    }
  }

  async function renderOverview(main) {
    const ov = await api("/api/admin/overview");
    const today = ov.today || {};
    const month = ov.month || {};
    const maxQty = Math.max(1, ...(today.best_sellers || []).map((x) => x.quantity));
    main.innerHTML = `
      <div class="stack-lg">
        <div class="row-between wrap">
          <h1>نمای کلی کافه</h1>
          <span class="badge badge-accent">نسخه ${toFa(info.version || "1.0.0")}</span>
        </div>
        <div class="stats-grid">
          <div class="stat-card"><div class="small muted">فروش امروز</div><div class="stat-val price">${formatToman(today.net_sales)}</div><div class="xs muted">${toFa(today.order_count)} فاکتور تسویه‌شده</div></div>
          <div class="stat-card"><div class="small muted">فروش این ماه</div><div class="stat-val">${formatToman(month.net_sales)}</div><div class="xs muted">${toFa(month.order_count)} فاکتور</div></div>
          <div class="stat-card"><div class="small muted">سفارش‌های باز</div><div class="stat-val">${toFa(ov.open_count)}</div><div class="xs muted">در حال سرویس یا آماده‌سازی</div></div>
          <div class="stat-card"><div class="small muted">وضعیت میزها</div><div class="stat-val">${toFa(ov.busy_table)} / ${toFa(ov.total_table)}</div><div class="xs muted">میز مشغول</div></div>
        </div>
        <div class="card stack">
          <h2>پرفروش‌ترین‌های امروز</h2>
          ${(today.best_sellers || []).length === 0
            ? `<div class="empty-state">${Icon("chart")}<span>هنوز فاکتور تسویه‌شده‌ای برای امروز ثبت نشده</span></div>`
            : (today.best_sellers || []).slice(0, 6).map((b) => `
                <div class="bar-row">
                  <div class="row-between small"><span>${esc(b.name)}</span><span class="muted">${toFa(b.quantity)} عدد · ${formatToman(b.revenue)}</span></div>
                  <div class="bar-track"><div class="bar-fill" style="width:${Math.round((b.quantity / maxQty) * 100)}%"></div></div>
                </div>
              `).join("")}
        </div>
      </div>
    `;
  }

  async function renderOrders(main) {
    const res = await api("/api/admin/orders?filter=all");
    const orders = res.orders || [];
    main.innerHTML = `
      <div class="stack-lg">
        <div class="row-between wrap">
          <h1>سفارش‌ها و صندوق</h1>
          <button class="btn btn-sm" id="ordRefresh">${Icon("refresh", "icon-sm")}<span>به‌روزرسانی</span></button>
        </div>
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr><th>شماره</th><th>میز / منبع</th><th>تحویل به</th><th>وضعیت</th><th>جمع کل</th><th>پرداخت</th><th>عملیات</th></tr>
            </thead>
            <tbody>
              ${orders.length === 0 ? `<tr><td colspan="7" style="text-align:center;color:var(--muted);padding:28px">هنوز سفارشی ثبت نشده است</td></tr>` :
                orders.map((o) => `
                  <tr>
                    <td class="mono">#${toFa(o.order_number)}</td>
                    <td><strong>${esc(o.table_name)}</strong>${o.source === "qr" ? ` <span class="badge badge-violet">بارکد</span>` : ""}</td>
                    <td class="small muted">${esc(o.delivered_by_name || "—")}</td>
                    <td><span class="badge ${statusBadgeClass(o.status)}">${statusLabel(o.status)}</span></td>
                    <td class="price">${formatToman(o.total)}</td>
                    <td>${o.paid ? `<span class="badge badge-ok">${payMethodLabel(o.payment_method)}</span>` : o.status === "cancelled" ? "—" : `<span class="badge badge-warn">باز</span>`}</td>
                    <td>
                      <div class="row" style="gap:6px">
                        <button class="btn btn-sm" data-pay="${o.id}">${o.paid ? "جزئیات" : "تسویه / تخفیف"}</button>
                        <button class="btn btn-sm" data-print="${o.id}" title="چاپ رسید">${Icon("printer", "icon-sm")}</button>
                      </div>
                    </td>
                  </tr>
                `).join("")}
            </tbody>
          </table>
        </div>
      </div>
    `;
    main.querySelector("#ordRefresh").onclick = () => renderOrders(main);
    main.querySelectorAll("[data-pay]").forEach((b) => {
      b.onclick = () => openPayModal(Number(b.dataset.pay), () => renderOrders(main));
    });
    main.querySelectorAll("[data-print]").forEach((b) => {
      b.onclick = () => printOrderReceipt(Number(b.dataset.print));
    });
  }

  async function openPayModal(orderId, onDone) {
    const res = await api(`/api/admin/orders/${orderId}`);
    const o = res.order;
    const bd = showModal(`
      <div class="stack-lg">
        <div class="row-between">
          <div>
            <h2>${esc(o.table_name)} · فاکتور #${toFa(o.order_number)}</h2>
            <div class="xs muted">${o.paid ? "تسویه‌شده" : "در انتظار پرداخت"}</div>
          </div>
          <button class="btn btn-icon btn-ghost" id="pmClose">${Icon("x")}</button>
        </div>
        <div class="card-subtle stack" style="gap:6px">
          ${(o.items || []).map((it) => `
            <div class="row-between small">
              <span>${toFa(it.quantity)}× ${esc(it.name)}</span>
              <span class="mono">${formatToman(it.line_total)}</span>
            </div>
          `).join("")}
          <div class="row-between" style="border-top:1px dashed var(--border);padding-top:8px">
            <span class="muted small">جمع اقلام</span>
            <strong>${formatToman(o.subtotal)}</strong>
          </div>
        </div>
        ${o.status !== "cancelled" ? `
          <div class="row" style="gap:10px">
            <div class="field grow">
              <label for="pmDiscType">نوع تخفیف</label>
              <select id="pmDiscType" class="select">
                <option value="none" ${o.discount_type === "none" ? "selected" : ""}>بدون تخفیف</option>
                <option value="percent" ${o.discount_type === "percent" ? "selected" : ""}>درصدی (%)</option>
                <option value="fixed" ${o.discount_type === "fixed" ? "selected" : ""}>مبلغ ثابت (تومان)</option>
              </select>
            </div>
            <div class="field grow">
              <label for="pmDiscVal">مقدار تخفیف</label>
              <input id="pmDiscVal" type="number" min="0" value="${o.discount_value || 0}" class="input mono">
            </div>
          </div>
          <div class="field">
            <label for="pmMethod">روش پرداخت</label>
            <select id="pmMethod" class="select">
              <option value="pos" ${(o.payment_method === "pos" || o.payment_method === "card" || !o.payment_method) ? "selected" : ""}>دستگاه پوز (کارت‌خوان)</option>
              <option value="transfer" ${o.payment_method === "transfer" ? "selected" : ""}>کارت به کارت</option>
              <option value="cash" ${o.payment_method === "cash" ? "selected" : ""}>نقدی</option>
              <option value="mixed" ${o.payment_method === "mixed" ? "selected" : ""}>ترکیبی</option>
            </select>
          </div>
          <div class="field">
            <label for="pmRef">کد پیگیری / توضیح پرداخت (اختیاری)</label>
            <input id="pmRef" class="input" value="${esc(o.payment_ref || "")}" placeholder="مثلاً شماره پیگیری کارت به کارت">
          </div>
          <div class="row-between">
            <span class="muted">مبلغ قابل پرداخت</span>
            <span id="pmNet" class="h2 price">${formatToman(o.total)}</span>
          </div>
          <div class="row" style="gap:8px;flex-wrap:wrap">
            <button class="btn btn-primary grow" id="pmSettle">${Icon("creditCard", "icon-sm")}<span>ثبت پرداخت و تسویه</span></button>
            <button class="btn" id="pmSaveDisc">ذخیره تخفیف</button>
            <button class="btn" id="pmPrint">${Icon("printer", "icon-sm")}<span>رسید</span></button>
          </div>
          ${!o.paid ? `<button class="btn btn-danger btn-sm" id="pmCancel">لغو سفارش</button>` : ""}
        ` : `<div class="badge badge-danger">این سفارش لغو شده است</div>`}
      </div>
    `);
    bd.querySelector("#pmClose").onclick = closeModal;
    const recalc = () => {
      const dt = bd.querySelector("#pmDiscType")?.value;
      const dv = Math.max(0, Number(bd.querySelector("#pmDiscVal")?.value || 0));
      let disc = 0;
      if (dt === "percent") disc = Math.floor((o.subtotal * Math.min(100, dv)) / 100);
      else if (dt === "fixed") disc = Math.min(o.subtotal, dv);
      const net = Math.max(0, o.subtotal - disc);
      const netEl = bd.querySelector("#pmNet");
      if (netEl) netEl.textContent = formatToman(net);
    };
    bd.querySelector("#pmDiscType")?.addEventListener("change", recalc);
    bd.querySelector("#pmDiscVal")?.addEventListener("input", recalc);

    const submit = async (markPaid) => {
      try {
        await api(`/api/admin/orders/${o.id}/pay`, {
          method: "POST",
          body: {
            discount_type: bd.querySelector("#pmDiscType").value,
            discount_value: Number(bd.querySelector("#pmDiscVal").value || 0),
            mark_paid: markPaid,
            payment_method: bd.querySelector("#pmMethod").value,
            payment_ref: (bd.querySelector("#pmRef")?.value || "").trim(),
          },
        });
        toast(markPaid ? "تسویه با موفقیت ثبت شد" : "تخفیف ذخیره شد", "ok");
        closeModal();
        onDone && onDone();
      } catch (err) {
        toast(err.message, "danger");
      }
    };
    bd.querySelector("#pmSettle")?.addEventListener("click", () => submit(true));
    bd.querySelector("#pmSaveDisc")?.addEventListener("click", () => submit(false));
    bd.querySelector("#pmPrint")?.addEventListener("click", () => printOrderReceipt(o.id));
    bd.querySelector("#pmCancel")?.addEventListener("click", async () => {
      const ok = await confirmModal("لغو سفارش", "آیا از لغو این سفارش مطمئن هستید؟", "تایید لغو", true);
      if (!ok) return;
      await api(`/api/admin/orders/${o.id}/cancel`, { method: "POST", body: { reason: "لغو توسط مدیر" } });
      toast("سفارش لغو شد", "ok");
      closeModal();
      onDone && onDone();
    });
  }

  async function printOrderReceipt(orderId) {
    const res = await api(`/api/admin/orders/${orderId}`);
    const o = res.order;
    const printArea = document.getElementById("printArea");
    const dateStr = new Date(o.created_at).toLocaleString("fa-IR");
    printArea.innerHTML = `
      <div class="receipt-box">
        <div style="text-align:center">
          ${info.logo_url ? `<img src="${esc(info.logo_url)}" class="receipt-logo" alt="">` : ""}
          <div style="font-size:1.15rem;font-weight:700">${esc(info.cafe_name)}</div>
          <div style="font-size:0.78rem;color:#555">${esc(dateStr)}</div>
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
        <div style="display:flex;justify-content:space-between"><span>جمع کل:</span><span>${formatToman(o.subtotal)}</span></div>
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

  async function renderMenu(main) {
    const [catsRes, itemsRes] = await Promise.all([api("/api/admin/categories"), api("/api/admin/menu")]);
    const cats = catsRes.categories || [];
    const items = itemsRes.items || [];
    main.innerHTML = `
      <div class="stack-lg">
        <div class="row-between wrap">
          <h1>مدیریت منو و موجودی</h1>
          <button class="btn btn-primary btn-sm" id="addItemBtn">${Icon("plus", "icon-sm")}<span>افزودن آیتم</span></button>
        </div>
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr><th>تصویر</th><th>نام</th><th>دسته‌بندی</th><th>قیمت</th><th>موجودی</th><th>عملیات</th></tr>
            </thead>
            <tbody>
              ${items.map((it) => `
                <tr>
                  <td>${it.image_file ? `<img src="/uploads/${esc(it.image_file)}" style="width:46px;height:46px;object-fit:cover;border-radius:10px">` : `<div class="brand-logo" style="width:46px;height:46px">${Icon("coffee", "icon-sm")}</div>`}</td>
                  <td><strong>${esc(it.name)}</strong><div class="xs muted">${esc(it.description)}</div></td>
                  <td>${esc(it.category_name)}</td>
                  <td class="price">${formatToman(it.price)}</td>
                  <td>
                    <button class="btn btn-sm ${it.available ? "btn-ok" : "btn-danger"}" data-avail="${it.id}" data-cur="${it.available ? 1 : 0}">
                      ${it.available ? "موجود" : "ناموجود"}
                    </button>
                  </td>
                  <td>
                    <div class="row" style="gap:6px">
                      <button class="btn btn-sm" data-edit="${it.id}">${Icon("edit", "icon-sm")}</button>
                      <button class="btn btn-sm btn-danger" data-del="${it.id}">${Icon("trash", "icon-sm")}</button>
                    </div>
                  </td>
                </tr>
              `).join("")}
            </tbody>
          </table>
        </div>
      </div>
    `;
    main.querySelector("#addItemBtn").onclick = () => openMenuModal(null, cats, () => renderMenu(main));
    main.querySelectorAll("[data-avail]").forEach((b) => {
      b.onclick = async () => {
        const next = b.dataset.cur !== "1";
        await api(`/api/admin/menu/${b.dataset.avail}/availability`, { method: "PATCH", body: { available: next } });
        toast(next ? "آیتم موجود شد" : "آیتم ناموجود شد", "ok");
        renderMenu(main);
      };
    });
    main.querySelectorAll("[data-edit]").forEach((b) => {
      const it = items.find((x) => x.id === Number(b.dataset.edit));
      b.onclick = () => openMenuModal(it, cats, () => renderMenu(main));
    });
    main.querySelectorAll("[data-del]").forEach((b) => {
      b.onclick = async () => {
        const ok = await confirmModal("حذف آیتم", "آیا از حذف این آیتم از منو مطمئن هستید؟", "حذف", true);
        if (!ok) return;
        await api(`/api/admin/menu/${b.dataset.del}`, { method: "DELETE" });
        toast("آیتم حذف شد", "ok");
        renderMenu(main);
      };
    });
  }

  function openMenuModal(item, cats, onDone) {
    let uploadedFile = item ? item.image_file : "";
    const bd = showModal(`
      <form id="menuForm" class="stack-lg">
        <div class="row-between">
          <h2>${item ? "ویرایش آیتم" : "افزودن آیتم جدید"}</h2>
          <button type="button" class="btn btn-icon btn-ghost" id="mmClose">${Icon("x")}</button>
        </div>
        <div class="field"><label>نام آیتم</label><input id="mmName" class="input" value="${esc(item?.name || "")}" required></div>
        <div class="row" style="gap:10px">
          <div class="field grow"><label>دسته‌بندی</label>
            <select id="mmCat" class="select">${cats.map((c) => `<option value="${c.id}" ${item?.category_id === c.id ? "selected" : ""}>${esc(c.name)}</option>`).join("")}</select>
          </div>
          <div class="field grow"><label>قیمت (تومان)</label><input id="mmPrice" type="number" min="0" step="1000" class="input mono" value="${item?.price ?? ""}" required></div>
        </div>
        <div class="field"><label>توضیحات کوتاه</label><input id="mmDesc" class="input" value="${esc(item?.description || "")}"></div>
        <div class="field">
          <label>تصویر آیتم</label>
          <div class="row">
            <div id="mmImgPrev" class="brand-logo" style="width:58px;height:58px;border-radius:12px">
              ${uploadedFile ? `<img src="/uploads/${esc(uploadedFile)}" style="width:100%;height:100%;object-fit:cover;border-radius:12px">` : Icon("image")}
            </div>
            <label class="btn btn-sm" style="cursor:pointer">${Icon("upload", "icon-sm")}<span>آپلود تصویر</span><input id="mmFile" type="file" accept="image/*" class="hidden"></label>
          </div>
        </div>
        <button type="submit" class="btn btn-primary btn-block">ذخیره</button>
      </form>
    `);
    bd.querySelector("#mmClose").onclick = closeModal;
    bd.querySelector("#mmFile").onchange = async (e) => {
      const f = e.target.files[0];
      if (!f) return;
      const fd = new FormData();
      fd.append("file", f);
      try {
        const up = await api("/api/admin/upload", { method: "POST", body: fd });
        uploadedFile = up.file;
        bd.querySelector("#mmImgPrev").innerHTML = `<img src="${esc(up.url)}" style="width:100%;height:100%;object-fit:cover;border-radius:12px">`;
        toast("تصویر آپلود شد", "ok");
      } catch (err) {
        toast(err.message, "danger");
      }
    };
    bd.querySelector("#menuForm").onsubmit = async (e) => {
      e.preventDefault();
      const body = {
        category_id: Number(bd.querySelector("#mmCat").value),
        name: bd.querySelector("#mmName").value.trim(),
        description: bd.querySelector("#mmDesc").value.trim(),
        price: Math.round(Number(bd.querySelector("#mmPrice").value || 0)),
        image_file: uploadedFile,
        available: item ? item.available : true,
        sort_order: item ? item.sort_order : 0,
      };
      if (item) await api(`/api/admin/menu/${item.id}`, { method: "PUT", body });
      else await api("/api/admin/menu", { method: "POST", body });
      toast("ذخیره شد", "ok");
      closeModal();
      onDone();
    };
  }

  async function renderCategories(main) {
    const res = await api("/api/admin/categories");
    const cats = res.categories || [];
    main.innerHTML = `
      <div class="stack-lg">
        <div class="row-between"><h1>دسته‌بندی‌ها</h1><button class="btn btn-primary btn-sm" id="addCatBtn">${Icon("plus", "icon-sm")}<span>دسته جدید</span></button></div>
        <div class="table-wrap"><table class="data-table"><thead><tr><th>نام</th><th>ترتیب</th><th>وضعیت</th><th>ویرایش</th></tr></thead><tbody>
          ${cats.map((c) => `<tr><td><strong>${esc(c.name)}</strong></td><td class="mono">${toFa(c.sort_order)}</td><td><span class="badge ${c.active ? "badge-ok" : "badge-muted"}">${c.active ? "فعال" : "غیرفعال"}</span></td><td><button class="btn btn-sm" data-ec="${c.id}">${Icon("edit", "icon-sm")}</button></td></tr>`).join("")}
        </tbody></table></div>
      </div>
    `;
    const open = (c) => {
      const bd = showModal(`
        <form id="cf" class="stack-lg">
          <div class="row-between"><h2>${c ? "ویرایش دسته" : "دسته جدید"}</h2><button type="button" class="btn btn-icon btn-ghost" id="cx">${Icon("x")}</button></div>
          <div class="field"><label>نام دسته‌بندی</label><input id="cn" class="input" value="${esc(c?.name || "")}" required></div>
          <div class="field"><label>ترتیب نمایش</label><input id="cs" type="number" class="input mono" value="${c?.sort_order ?? 1}"></div>
          ${c ? `<label class="row"><input id="ca" type="checkbox" ${c.active ? "checked" : ""}><span>فعال</span></label>` : ""}
          <button type="submit" class="btn btn-primary btn-block">ذخیره</button>
        </form>
      `);
      bd.querySelector("#cx").onclick = closeModal;
      bd.querySelector("#cf").onsubmit = async (e) => {
        e.preventDefault();
        const body = { name: bd.querySelector("#cn").value.trim(), sort_order: Number(bd.querySelector("#cs").value || 0), active: c ? bd.querySelector("#ca").checked : true };
        if (c) await api(`/api/admin/categories/${c.id}`, { method: "PUT", body });
        else await api("/api/admin/categories", { method: "POST", body });
        closeModal(); renderCategories(main);
      };
    };
    main.querySelector("#addCatBtn").onclick = () => open(null);
    main.querySelectorAll("[data-ec]").forEach((b) => { b.onclick = () => open(cats.find((x) => x.id === Number(b.dataset.ec))); });
  }

  async function renderTables(main) {
    const res = await api("/api/admin/tables");
    const tables = res.tables || [];
    main.innerHTML = `
      <div class="stack-lg">
        <div class="row-between wrap">
          <div>
            <h1>مدیریت میزها و بارکد سفارش</h1>
            <div class="xs muted">هر میز یک بارکد اختصاصی دارد تا مشتری بدون سالن‌دار مستقیم سفارش ثبت کند.</div>
          </div>
          <div class="row" style="gap:8px">
            <button class="btn btn-sm" id="printAllQRBtn">${Icon("printer", "icon-sm")}<span>چاپ بارکد همه میزها</span></button>
            <button class="btn btn-primary btn-sm" id="addTblBtn">${Icon("plus", "icon-sm")}<span>میز جدید</span></button>
          </div>
        </div>
        <div class="tables-grid">
          ${tables.map((t) => `
            <div class="table-tile ${t.open_order_id ? "busy" : ""}">
              <div class="row-between"><strong>${esc(t.name)}</strong><span class="badge ${t.active ? "badge-ok" : "badge-muted"}">${t.active ? "فعال" : "غیرفعال"}</span></div>
              <div class="xs muted">شماره ${toFa(t.number)} · ${toFa(t.seats)} نفره</div>
              <div class="row" style="gap:6px;margin-top:6px">
                <button class="btn btn-sm grow" data-et="${t.id}">ویرایش</button>
                <button class="btn btn-sm" data-qr="${t.id}" title="نمایش بارکد میز">QR</button>
              </div>
            </div>
          `).join("")}
        </div>
      </div>
    `;
    const open = (t) => {
      const nextNum = tables.reduce((m, x) => Math.max(m, x.number), 0) + 1;
      const bd = showModal(`
        <form id="tf" class="stack-lg">
          <div class="row-between"><h2>${t ? "ویرایش میز" : "افزودن میز"}</h2><button type="button" class="btn btn-icon btn-ghost" id="tx">${Icon("x")}</button></div>
          <div class="row" style="gap:10px">
            <div class="field grow"><label>شماره میز</label><input id="tn" type="number" class="input mono" value="${t?.number ?? nextNum}" required></div>
            <div class="field grow"><label>ظرفیت (نفر)</label><input id="ts" type="number" class="input mono" value="${t?.seats ?? 4}" required></div>
          </div>
          <div class="field"><label>نام نمایشی</label><input id="tname" class="input" value="${esc(t?.name || `میز ${nextNum}`)}" required></div>
          ${t ? `<label class="row"><input id="ta" type="checkbox" ${t.active ? "checked" : ""}><span>فعال</span></label>` : ""}
          <button type="submit" class="btn btn-primary btn-block">ذخیره</button>
        </form>
      `);
      bd.querySelector("#tx").onclick = closeModal;
      bd.querySelector("#tf").onsubmit = async (e) => {
        e.preventDefault();
        const body = { number: Number(bd.querySelector("#tn").value), name: bd.querySelector("#tname").value.trim(), seats: Number(bd.querySelector("#ts").value), active: t ? bd.querySelector("#ta").checked : true };
        if (t) await api(`/api/admin/tables/${t.id}`, { method: "PUT", body });
        else await api("/api/admin/tables", { method: "POST", body });
        closeModal(); renderTables(main);
      };
    };
    const showTableQR = (t) => {
      const url = `${info.lan_url}/t/${t.qr_token}`;
      const bd = showModal(`
        <div class="stack-lg" style="text-align:center;align-items:center">
          <div class="row-between" style="width:100%"><h2>بارکد ${esc(t.name)}</h2><button class="btn btn-icon btn-ghost" id="qx">${Icon("x")}</button></div>
          <div class="qr-frame"><img src="/api/qr/table/${esc(t.qr_token)}.png" alt="QR"></div>
          <div class="xs mono muted">${esc(url)}</div>
          <button class="btn btn-primary btn-block" id="qPrint">${Icon("printer", "icon-sm")}<span>چاپ کارت این میز</span></button>
        </div>
      `);
      bd.querySelector("#qx").onclick = closeModal;
      bd.querySelector("#qPrint").onclick = () => printTableQRCards([t]);
    };
    const printTableQRCards = (list) => {
      const printArea = document.getElementById("printArea");
      printArea.innerHTML = `<div style="display:grid;grid-template-columns:repeat(2,1fr);gap:18px;padding:12px">${list.map((t) => `
        <div style="border:1.5px solid #cbd5e1;border-radius:14px;padding:16px;text-align:center;page-break-inside:avoid;background:#fff;color:#0f172a">
          <div style="font-weight:700;font-size:1.1rem;margin-bottom:4px">${esc(info.cafe_name)}</div>
          <div style="font-weight:700;font-size:1.35rem;color:#059669;margin-bottom:10px">${esc(t.name)}</div>
          <img src="/api/qr/table/${esc(t.qr_token)}.png" style="width:170px;height:170px;margin:0 auto">
          <div style="font-size:0.82rem;margin-top:8px;color:#475569">برای مشاهده منو و ثبت سفارش اسکن کنید</div>
        </div>
      `).join("")}</div>`;
      window.print();
    };
    main.querySelector("#addTblBtn").onclick = () => open(null);
    main.querySelector("#printAllQRBtn").onclick = () => printTableQRCards(tables.filter((t) => t.active));
    main.querySelectorAll("[data-et]").forEach((b) => { b.onclick = () => open(tables.find((x) => x.id === Number(b.dataset.et))); });
    main.querySelectorAll("[data-qr]").forEach((b) => { b.onclick = () => showTableQR(tables.find((x) => x.id === Number(b.dataset.qr))); });
  }

  async function renderStaff(main) {
    const res = await api("/api/admin/staff");
    const staff = res.staff || [];
    const roleLabel = (r) => r === "admin" ? "مدیر" : r === "waiter" ? "سالن‌دار" : r === "cashier" ? "صندوق‌دار" : "آشپزخانه";
    main.innerHTML = `
      <div class="stack-lg">
        <div class="row-between wrap">
          <h1>کارکنان و مدیریت رمزها</h1>
          <button class="btn btn-primary btn-sm" id="addStBtn">${Icon("plus", "icon-sm")}<span>کاربر جدید</span></button>
        </div>

        <form id="myPinForm" class="card stack" style="border-color:var(--border-strong)">
          <div class="row-between wrap">
            <div>
              <h3>تغییر سریع رمز ورود مدیر (حساب شما)</h3>
              <div class="xs muted">رمز جدید بلافاصله جایگزین و به‌صورت هش‌شده ذخیره می‌شود.</div>
            </div>
            <div class="row" style="gap:8px">
              <input id="myNewPin" type="password" inputmode="numeric" minlength="4" maxlength="10" class="input mono" style="width:170px" placeholder="رمز جدید (۴+ رقم)" required>
              <button type="submit" class="btn btn-primary btn-sm">به‌روزرسانی رمز</button>
            </div>
          </div>
        </form>

        <div class="table-wrap"><table class="data-table"><thead><tr><th>نام</th><th>نقش</th><th>وضعیت</th><th>عملیات</th></tr></thead><tbody>
          ${staff.map((u) => `<tr><td><strong>${esc(u.name)}</strong></td><td><span class="badge ${u.role === "admin" ? "badge-violet" : u.role === "cashier" ? "badge-info" : "badge-accent"}">${roleLabel(u.role)}</span></td><td><span class="badge ${u.active ? "badge-ok" : "badge-muted"}">${u.active ? "فعال" : "غیرفعال"}</span></td><td><div class="row" style="gap:6px"><button class="btn btn-sm" data-pin="${u.id}">تغییر رمز</button><button class="btn btn-sm" data-eu="${u.id}">${Icon("edit", "icon-sm")}</button></div></td></tr>`).join("")}
        </tbody></table></div>
      </div>
    `;
    main.querySelector("#myPinForm").onsubmit = async (e) => {
      e.preventDefault();
      const pin = main.querySelector("#myNewPin").value.trim();
      if (pin.length < 4) { toast("رمز باید حداقل ۴ کاراکتر باشد", "warn"); return; }
      try {
        await api("/api/admin/change-pin", { method: "POST", body: { pin } });
        main.querySelector("#myNewPin").value = "";
        toast("رمز مدیر با موفقیت تغییر کرد", "ok");
      } catch (err) { toast(err.message, "danger"); }
    };
    const openPINModal = (u) => {
      const bd = showModal(`
        <form id="pf" class="stack-lg">
          <div class="row-between"><h2>تغییر رمز · ${esc(u.name)}</h2><button type="button" class="btn btn-icon btn-ghost" id="px">${Icon("x")}</button></div>
          <div class="field"><label>رمز عبور جدید (حداقل ۴ رقم)</label><input id="pn" type="password" inputmode="numeric" minlength="4" maxlength="10" class="input mono" required autofocus></div>
          <button type="submit" class="btn btn-primary btn-block">ذخیره رمز جدید</button>
        </form>
      `);
      bd.querySelector("#px").onclick = closeModal;
      bd.querySelector("#pf").onsubmit = async (e) => {
        e.preventDefault();
        try {
          await api(`/api/admin/staff/${u.id}/pin`, { method: "POST", body: { pin: bd.querySelector("#pn").value.trim() } });
          toast(`رمز «${u.name}» با موفقیت تغییر کرد`, "ok");
          closeModal();
        } catch (err) { toast(err.message, "danger"); }
      };
    };
    const open = (u) => {
      const bd = showModal(`
        <form id="uf" class="stack-lg">
          <div class="row-between"><h2>${u ? "ویرایش کاربر" : "کاربر جدید"}</h2><button type="button" class="btn btn-icon btn-ghost" id="ux">${Icon("x")}</button></div>
          <div class="field"><label>نام</label><input id="un" class="input" value="${esc(u?.name || "")}" required></div>
          <div class="field"><label>نقش</label><select id="ur" class="select">
            <option value="waiter" ${u?.role === "waiter" ? "selected" : ""}>سالن‌دار</option>
            <option value="cashier" ${u?.role === "cashier" ? "selected" : ""}>صندوق‌دار</option>
            <option value="kitchen" ${u?.role === "kitchen" ? "selected" : ""}>آشپزخانه</option>
            <option value="admin" ${u?.role === "admin" ? "selected" : ""}>مدیر</option>
          </select></div>
          <div class="field"><label>${u ? "رمز جدید (خالی بماند اگر تغییر نکند)" : "رمز عبور (حداقل ۴ رقم)"}</label><input id="up" type="password" inputmode="numeric" class="input mono" ${u ? "" : "required minlength='4'"}></div>
          ${u ? `<label class="row"><input id="ua" type="checkbox" ${u.active ? "checked" : ""}><span>فعال</span></label>` : ""}
          <button type="submit" class="btn btn-primary btn-block">ذخیره</button>
        </form>
      `);
      bd.querySelector("#ux").onclick = closeModal;
      bd.querySelector("#uf").onsubmit = async (e) => {
        e.preventDefault();
        const body = { name: bd.querySelector("#un").value.trim(), role: bd.querySelector("#ur").value, pin: bd.querySelector("#up").value.trim(), active: u ? bd.querySelector("#ua").checked : true };
        if (u) await api(`/api/admin/staff/${u.id}`, { method: "PUT", body });
        else await api("/api/admin/staff", { method: "POST", body });
        toast("ذخیره شد", "ok"); closeModal(); renderStaff(main);
      };
    };
    main.querySelector("#addStBtn").onclick = () => open(null);
    main.querySelectorAll("[data-eu]").forEach((b) => { b.onclick = () => open(staff.find((x) => x.id === Number(b.dataset.eu))); });
    main.querySelectorAll("[data-pin]").forEach((b) => { b.onclick = () => openPINModal(staff.find((x) => x.id === Number(b.dataset.pin))); });
  }

  async function renderReports(main) {
    const r = await api(`/api/admin/reports?period=${reportPeriod}&ref=${encodeURIComponent(reportRef)}`);
    const maxQty = Math.max(1, ...(r.best_sellers || []).map((x) => x.quantity));
    main.innerHTML = `
      <div class="stack-lg">
        <div class="row-between wrap">
          <h1>گزارش فروش و پرفروش‌ها</h1>
          <div class="row" style="gap:8px">
            <button class="chip ${reportPeriod === "daily" ? "active" : ""}" id="rpDaily">روزانه</button>
            <button class="chip ${reportPeriod === "monthly" ? "active" : ""}" id="rpMonthly">ماهانه</button>
            <input id="rpRef" type="${reportPeriod === "monthly" ? "month" : "date"}" class="input mono" style="width:170px" value="${esc(reportRef)}">
          </div>
        </div>
        <div class="stats-grid">
          <div class="stat-card"><div class="small muted">فروش خالص</div><div class="stat-val price">${formatToman(r.net_sales)}</div></div>
          <div class="stat-card"><div class="small muted">تخفیف‌ها</div><div class="stat-val">${formatToman(r.discount_total)}</div></div>
          <div class="stat-card"><div class="small muted">تعداد فاکتور</div><div class="stat-val">${toFa(r.order_count)}</div></div>
          <div class="stat-card"><div class="small muted">دستگاه پوز / کارت به کارت / نقدی / ترکیبی</div><div class="xs muted">${formatToman(r.pos_total ?? r.card_total)} · ${formatToman(r.transfer_total)} · ${formatToman(r.cash_total)} · ${formatToman(r.mixed_total)}</div></div>
        </div>
        <div class="card stack">
          <h2>پرفروش‌ترین آیتم‌ها</h2>
          ${(r.best_sellers || []).length === 0 ? `<div class="empty-state">${Icon("chart")}<span>داده‌ای برای این بازه وجود ندارد</span></div>` :
            r.best_sellers.map((b) => `
              <div class="bar-row">
                <div class="row-between small"><strong>${esc(b.name)}</strong><span class="muted">${toFa(b.quantity)} عدد · ${formatToman(b.revenue)}</span></div>
                <div class="bar-track"><div class="bar-fill" style="width:${Math.round((b.quantity / maxQty) * 100)}%"></div></div>
              </div>
            `).join("")}
        </div>
      </div>
    `;
    main.querySelector("#rpDaily").onclick = () => { reportPeriod = "daily"; reportRef = new Date().toISOString().slice(0, 10); renderReports(main); };
    main.querySelector("#rpMonthly").onclick = () => { reportPeriod = "monthly"; reportRef = new Date().toISOString().slice(0, 7); renderReports(main); };
    main.querySelector("#rpRef").onchange = (e) => { reportRef = e.target.value; renderReports(main); };
  }

  async function renderSettings(main) {
    info = await api("/api/info");
    main.innerHTML = `
      <div class="stack-lg">
        <h1>تنظیمات و پشتیبان‌گیری</h1>
        <form id="stForm" class="card stack-lg">
          <h2>اطلاعات کافه و رسید</h2>
          <div class="field"><label>نام کافه</label><input id="stName" class="input" value="${esc(info.cafe_name)}" required></div>
          <div class="field"><label>پاورقی رسید چاپی</label><input id="stFooter" class="input" value="${esc(info.receipt_footer || "")}"></div>
          <div class="row" style="gap:10px">
            <div class="field grow"><label>هشدار تاخیر آشپزخانه (دقیقه)</label><input id="stWarn" type="number" min="1" class="input mono" value="${info.late_warn_min || 10}"></div>
            <div class="field grow"><label>تاخیر بحرانی (دقیقه)</label><input id="stCrit" type="number" min="2" class="input mono" value="${info.late_crit_min || 15}"></div>
          </div>
          <div class="field">
            <label>لوگوی کافه</label>
            <div class="row">
              <div id="stLogoPrev" class="brand-logo" style="width:58px;height:58px">${info.logo_url ? `<img src="${esc(info.logo_url)}" style="width:100%;height:100%;object-fit:cover;border-radius:12px">` : Icon("coffee")}</div>
              <label class="btn btn-sm" style="cursor:pointer">${Icon("upload", "icon-sm")}<span>تغییر لوگو</span><input id="stLogoFile" type="file" accept="image/*" class="hidden"></label>
            </div>
          </div>
          <button type="submit" class="btn btn-primary" style="width:fit-content">ذخیره تنظیمات</button>
        </form>

        <div class="card stack-lg">
          <h2>پشتیبان‌گیری و بازیابی پایگاه داده</h2>
          <p class="small muted" style="margin:0">مسیر ذخیره امن داده‌ها روی ویندوز: <span class="mono">${esc(info.data_dir)}</span></p>
          <div class="row wrap" style="gap:10px">
            <a href="/api/admin/backup" class="btn btn-primary">${Icon("download", "icon-sm")}<span>دانلود فایل پشتیبان</span></a>
            <label class="btn" style="cursor:pointer">${Icon("upload", "icon-sm")}<span>بازیابی از فایل پشتیبان</span><input id="restoreFile" type="file" accept=".db,.sqlite" class="hidden"></label>
          </div>
        </div>
      </div>
    `;
    let newLogoFile = null;
    main.querySelector("#stLogoFile").onchange = async (e) => {
      const f = e.target.files[0];
      if (!f) return;
      const fd = new FormData();
      fd.append("file", f);
      const up = await api("/api/admin/upload", { method: "POST", body: fd });
      newLogoFile = up.file;
      main.querySelector("#stLogoPrev").innerHTML = `<img src="${esc(up.url)}" style="width:100%;height:100%;object-fit:cover;border-radius:12px">`;
    };
    main.querySelector("#stForm").onsubmit = async (e) => {
      e.preventDefault();
      const body = {
        cafe_name: main.querySelector("#stName").value.trim(),
        receipt_footer: main.querySelector("#stFooter").value.trim(),
        late_warn_min: Number(main.querySelector("#stWarn").value || 10),
        late_crit_min: Number(main.querySelector("#stCrit").value || 15),
      };
      if (newLogoFile !== null) body.logo_file = newLogoFile;
      await api("/api/admin/settings", { method: "PUT", body });
      info = await api("/api/info");
      renderBrand(info);
      toast("تنظیمات ذخیره شد", "ok");
    };
    main.querySelector("#restoreFile").onchange = async (e) => {
      const f = e.target.files[0];
      if (!f) return;
      const ok = await confirmModal("بازیابی پشتیبان", "اطلاعات فعلی با فایل پشتیبان جایگزین می‌شود. ادامه می‌دهید؟", "بازیابی", true);
      if (!ok) { e.target.value = ""; return; }
      const fd = new FormData();
      fd.append("backup", f);
      try {
        await api("/api/admin/restore", { method: "POST", body: fd });
        toast("بازیابی با موفقیت انجام شد", "ok");
        setTimeout(() => location.reload(), 800);
      } catch (err) {
        toast(err.message, "danger");
      }
    };
  }

  function showLogin() {
    document.getElementById("loginView").classList.remove("hidden");
    document.getElementById("appView").classList.add("hidden");
    renderPinPad();
  }

  async function enterApp() {
    document.getElementById("loginView").classList.add("hidden");
    document.getElementById("appView").classList.remove("hidden");
    await renderSection();
    if (sseClose) sseClose();
    sseClose = connectSSE({
      "order.created": () => { if (section === "overview" || section === "orders") renderSection(); },
      "order.updated": () => { if (section === "overview" || section === "orders") renderSection(); },
    });
  }

  try {
    info = await api("/api/info");
    if (!info.setup_done) { location.href = "/setup"; return; }
    renderBrand(info);
    document.getElementById("loginTitle").textContent = "مدیریت | " + info.cafe_name;
    const me = await api("/api/auth/me");
    if (me.authenticated && me.user.role === "admin") await enterApp();
    else showLogin();
  } catch (_) {
    showLogin();
  }
})();
