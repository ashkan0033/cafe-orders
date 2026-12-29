(async function () {
  const {
    api, toast, formatToman, toFa, esc, uuid,
    showModal, closeModal, confirmModal,
    statusLabel, statusBadgeClass, elapsedText,
    connectSSE, renderBrand,
  } = window.Cafe;

  const UNSENT_KEY = "cafe_unsent_orders_v1";
  let info = {};
  let tables = [];
  let categories = [];
  let menuItems = [];
  let openOrders = [];
  let selectedTable = null;
  let activeCategory = 0; // 0 = all
  let searchQuery = "";
  let cart = []; // { item_id, name, price, quantity, note }
  let orderNote = "";
  let pinBuf = "";
  let currentTab = "tables";
  let sseClose = null;
  let retrying = false;

  // Bind static icons
  document.getElementById("loginLogo").innerHTML = Icon("coffee");
  document.getElementById("themeToggleBtn").innerHTML =
    document.documentElement.getAttribute("data-theme") === "dark" ? Icon("sun") : Icon("moon");
  document.getElementById("themeToggleBtn").onclick = window.Cafe.toggleTheme;
  document.getElementById("logoutBtn").innerHTML = Icon("logout");
  document.getElementById("searchIcon").innerHTML = Icon("search", "icon-sm");
  document.getElementById("refreshTablesBtn").innerHTML = `${Icon("refresh", "icon-sm")}<span>به‌روزرسانی</span>`;
  document.getElementById("refreshOrdersBtn").innerHTML = `${Icon("refresh", "icon-sm")}<span>به‌روزرسانی</span>`;
  document.getElementById("unsentIcon").innerHTML = Icon("wifiOff");
  document.getElementById("navTables").innerHTML = `${Icon("table", "icon-sm")}<span>میزها</span>`;
  document.getElementById("navMenu").innerHTML = `${Icon("menu", "icon-sm")}<span>منو</span>`;
  document.getElementById("navOrders").innerHTML = `${Icon("clock", "icon-sm")}<span>وضعیت</span><span id="ordersBadge" class="nav-badge hidden">0</span>`;

  function getUnsent() {
    try { return JSON.parse(localStorage.getItem(UNSENT_KEY) || "[]"); } catch (_) { return []; }
  }
  function saveUnsent(list) {
    localStorage.setItem(UNSENT_KEY, JSON.stringify(list));
    updateUnsentBanner();
  }

  // PIN Pad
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
    let h = "";
    for (let i = 0; i < len; i++) {
      h += `<span class="pin-dot ${i < pinBuf.length ? "filled" : ""}"></span>`;
    }
    wrap.innerHTML = h;
  }
  async function attemptLogin() {
    const pin = pinBuf;
    try {
      await api("/api/auth/login", { method: "POST", body: { role: "waiter", pin } });
      pinBuf = "";
      renderPinDots();
      await enterApp();
    } catch (err) {
      pinBuf = "";
      renderPinDots();
      document.getElementById("pinError").textContent = err.message;
    }
  }

  document.getElementById("logoutBtn").onclick = async () => {
    await api("/api/auth/logout", { method: "POST" }).catch(() => {});
    if (sseClose) sseClose();
    location.reload();
  };

  function switchTab(tab) {
    currentTab = tab;
    document.getElementById("tabTables").classList.toggle("hidden", tab !== "tables");
    document.getElementById("tabMenu").classList.toggle("hidden", tab !== "menu");
    document.getElementById("tabOrders").classList.toggle("hidden", tab !== "orders");
    document.querySelectorAll(".nav-item").forEach((b) => b.classList.toggle("active", b.dataset.tab === tab));
    updateCartBar();
    if (tab === "orders") renderOrders();
  }
  document.querySelectorAll(".nav-item").forEach((b) => {
    b.onclick = () => switchTab(b.dataset.tab);
  });
  document.getElementById("changeTableBtn").onclick = () => switchTab("tables");
  document.getElementById("refreshTablesBtn").onclick = loadTables;
  document.getElementById("refreshOrdersBtn").onclick = loadOrders;
  document.getElementById("retryAllBtn").onclick = () => retryUnsentQueue(false);
  document.getElementById("menuSearch").addEventListener("input", (e) => {
    searchQuery = e.target.value.trim().toLowerCase();
    renderMenu();
  });

  async function loadTables() {
    try {
      const res = await api("/api/waiter/tables");
      tables = res.tables || [];
      if (selectedTable) {
        selectedTable = tables.find((t) => t.id === selectedTable.id) || null;
      }
      renderTables();
      updateSelectedTableBanner();
    } catch (err) {
      if (err.status === 401) showLogin();
      else toast("خطا در دریافت میزها", "danger");
    }
  }
  async function loadMenu() {
    try {
      const res = await api("/api/waiter/menu");
      categories = res.categories || [];
      menuItems = res.items || [];
      renderCategories();
      renderMenu();
    } catch (err) {
      if (err.status === 401) showLogin();
      else toast("خطا در دریافت منو", "danger");
    }
  }
  async function loadOrders() {
    try {
      const res = await api("/api/waiter/orders");
      openOrders = res.orders || [];
      renderOrders();
      updateOrdersBadge();
    } catch (err) {
      if (err.status === 401) showLogin();
    }
  }

  function updateOrdersBadge() {
    const badge = document.getElementById("ordersBadge");
    const unsentCount = getUnsent().length;
    const readyCount = openOrders.filter((o) => o.status === "ready").length;
    const total = unsentCount + readyCount;
    badge.textContent = toFa(total);
    badge.classList.toggle("hidden", total === 0);
  }

  function updateUnsentBanner() {
    const list = getUnsent();
    const banner = document.getElementById("unsentBanner");
    banner.classList.toggle("hidden", list.length === 0);
    if (list.length > 0) {
      document.getElementById("unsentTitle").textContent = `${toFa(list.length)} سفارش ارسال‌نشده روی گوشی`;
    }
    updateOrdersBadge();
  }

  function renderTables() {
    const grid = document.getElementById("tablesGrid");
    const busyCount = tables.filter((t) => t.open_order_id).length;
    document.getElementById("tablesMeta").textContent = `${toFa(busyCount)} میز مشغول از ${toFa(tables.length)} میز`;
    if (tables.length === 0) {
      grid.innerHTML = `<div class="empty-state" style="grid-column:1/-1">${Icon("table", "icon-lg")}<div>هنوز میزی تعریف نشده است</div></div>`;
      return;
    }
    grid.innerHTML = tables
      .map((t) => {
        const busy = !!t.open_order_id;
        return `
          <button class="table-tile ${busy ? "busy" : ""}" data-tid="${t.id}">
            <div class="row-between" style="width:100%">
              <span class="table-num">${esc(t.name)}</span>
              <span class="badge ${busy ? statusBadgeClass(t.open_status) : "badge-ok"}">
                ${busy ? statusLabel(t.open_status) : "آزاد"}
              </span>
            </div>
            <div class="stack" style="gap:2px;width:100%">
              ${busy
                ? `<div class="price small">${formatToman(t.open_total)}</div><div class="xs muted">${toFa(t.open_item_count)} آیتم · ${elapsedText(t.open_started_at)}</div>`
                : `<div class="xs muted">${toFa(t.seats)} نفره · آماده سفارش</div>`}
            </div>
          </button>`;
      })
      .join("");
    grid.querySelectorAll(".table-tile").forEach((el) => {
      el.onclick = () => {
        const id = Number(el.dataset.tid);
        selectedTable = tables.find((t) => t.id === id) || null;
        updateSelectedTableBanner();
        switchTab("menu");
      };
    });
  }

  function updateSelectedTableBanner() {
    const b = document.getElementById("selectedTableBadge");
    const s = document.getElementById("selectedTableSub");
    if (!selectedTable) {
      b.textContent = "میزی انتخاب نشده";
      s.textContent = "";
    } else if (selectedTable.open_order_id) {
      b.textContent = `${selectedTable.name} (افزودن به سفارش باز)`;
      s.textContent = `مبلغ فعلی: ${formatToman(selectedTable.open_total)}`;
    } else {
      b.textContent = `${selectedTable.name} (سفارش جدید)`;
      s.textContent = "";
    }
  }

  function renderCategories() {
    const wrap = document.getElementById("catChips");
    const allBtn = `<button class="chip ${activeCategory === 0 ? "active" : ""}" data-cid="0">همه</button>`;
    wrap.innerHTML =
      allBtn +
      categories
        .map((c) => `<button class="chip ${activeCategory === c.id ? "active" : ""}" data-cid="${c.id}">${esc(c.name)}</button>`)
        .join("");
    wrap.querySelectorAll(".chip").forEach((el) => {
      el.onclick = () => {
        activeCategory = Number(el.dataset.cid);
        renderCategories();
        renderMenu();
      };
    });
  }

  function cartQtyForItem(itemId) {
    return cart.filter((c) => c.item_id === itemId).reduce((acc, c) => acc + c.quantity, 0);
  }

  function renderMenu() {
    const grid = document.getElementById("menuGrid");
    const filtered = menuItems.filter((it) => {
      if (activeCategory && it.category_id !== activeCategory) return false;
      if (searchQuery) {
        const hay = (it.name + " " + (it.description || "") + " " + (it.category_name || "")).toLowerCase();
        if (!hay.includes(searchQuery)) return false;
      }
      return true;
    });
    if (filtered.length === 0) {
      grid.innerHTML = `<div class="empty-state" style="grid-column:1/-1">${Icon("search", "icon-lg")}<div>موردی مطابق جستجو پیدا نشد</div></div>`;
      return;
    }
    grid.innerHTML = filtered
      .map((it) => {
        const q = cartQtyForItem(it.id);
        return `
          <div class="menu-card">
            ${it.image_file
              ? `<img class="menu-thumb" src="/uploads/${esc(it.image_file)}" alt="${esc(it.name)}" loading="lazy">`
              : `<div class="menu-thumb">${Icon("coffee", "icon-lg")}</div>`}
            <div class="menu-body">
              <div class="row-between">
                <h3>${esc(it.name)}</h3>
                ${q > 0 ? `<span class="badge badge-accent">${toFa(q)}×</span>` : ""}
              </div>
              ${it.description ? `<div class="xs muted">${esc(it.description)}</div>` : ""}
              <div class="menu-footer">
                <span class="price small">${formatToman(it.price)}</span>
                <div class="row" style="gap:6px">
                  <button class="btn btn-sm" data-note="${it.id}" title="توضیح و تعداد">${Icon("edit", "icon-sm")}</button>
                  <button class="btn btn-sm btn-primary" data-add="${it.id}">${Icon("plus", "icon-sm")}</button>
                </div>
              </div>
            </div>
          </div>`;
      })
      .join("");
    grid.querySelectorAll("[data-add]").forEach((btn) => {
      btn.onclick = () => addToCart(Number(btn.dataset.add), 1, "");
    });
    grid.querySelectorAll("[data-note]").forEach((btn) => {
      btn.onclick = () => openItemModal(Number(btn.dataset.note));
    });
  }

  function addToCart(itemId, qty, note) {
    const item = menuItems.find((m) => m.id === itemId);
    if (!item) return;
    note = (note || "").trim();
    const existing = cart.find((c) => c.item_id === itemId && c.note === note);
    if (existing) existing.quantity += qty;
    else cart.push({ item_id: item.id, name: item.name, price: item.price, quantity: qty, note });
    updateCartBar();
    renderMenu();
    toast(`${item.name} به سبد اضافه شد`, "ok");
  }

  function openItemModal(itemId) {
    const item = menuItems.find((m) => m.id === itemId);
    if (!item) return;
    let qty = 1;
    const bd = showModal(`
      <div class="stack-lg">
        <div class="row-between">
          <div>
            <h2>${esc(item.name)}</h2>
            <div class="price small">${formatToman(item.price)}</div>
          </div>
          <button class="btn btn-icon btn-ghost" id="imClose">${Icon("x")}</button>
        </div>
        <div class="field">
          <label>تعداد</label>
          <div class="row" style="justify-content:center;gap:18px">
            <button type="button" class="btn btn-icon" id="imMinus">${Icon("minus")}</button>
            <span id="imQty" style="font-size:1.4rem;font-weight:700;min-width:36px;text-align:center">۱</span>
            <button type="button" class="btn btn-icon btn-primary" id="imPlus">${Icon("plus")}</button>
          </div>
        </div>
        <div class="field">
          <label for="imNote">یادداشت برای آشپزخانه (اختیاری)</label>
          <input id="imNote" class="input" placeholder="مثلاً: کم‌شکر، شیر بادام، بدون یخ">
        </div>
        <button id="imConfirm" class="btn btn-primary btn-block">افزودن به سفارش</button>
      </div>
    `, true);
    bd.querySelector("#imClose").onclick = closeModal;
    bd.querySelector("#imMinus").onclick = () => {
      if (qty > 1) { qty--; bd.querySelector("#imQty").textContent = toFa(qty); }
    };
    bd.querySelector("#imPlus").onclick = () => {
      if (qty < 50) { qty++; bd.querySelector("#imQty").textContent = toFa(qty); }
    };
    bd.querySelector("#imConfirm").onclick = () => {
      const note = bd.querySelector("#imNote").value.trim();
      addToCart(item.id, qty, note);
      closeModal();
    };
  }

  function cartTotal() {
    return cart.reduce((s, c) => s + c.price * c.quantity, 0);
  }
  function cartCount() {
    return cart.reduce((s, c) => s + c.quantity, 0);
  }
  function updateCartBar() {
    const bar = document.getElementById("cartBar");
    const cnt = cartCount();
    bar.classList.toggle("hidden", cnt === 0 || currentTab === "orders");
    if (cnt > 0) {
      document.getElementById("cartBarLeft").innerHTML = `${Icon("cart", "icon-sm")}<span>مشاهده سبد (${toFa(cnt)})</span>`;
      document.getElementById("cartBarTotal").textContent = formatToman(cartTotal());
    }
  }
  document.getElementById("cartBar").onclick = openCartModal;

  function openCartModal() {
    if (cart.length === 0) return;
    const render = () => {
      const bd = showModal(`
        <div class="stack-lg">
          <div class="row-between">
            <div>
              <h2>سبد سفارش</h2>
              <div class="xs muted">${selectedTable ? esc(selectedTable.name) : "میزی انتخاب نشده"}</div>
            </div>
            <button class="btn btn-icon btn-ghost" id="cmClose">${Icon("x")}</button>
          </div>
          <div class="stack" style="gap:8px">
            ${cart.map((c, idx) => `
              <div class="card-subtle row-between">
                <div class="grow">
                  <div class="h3">${esc(c.name)}</div>
                  ${c.note ? `<div class="xs muted">یادداشت: ${esc(c.note)}</div>` : ""}
                  <div class="xs price">${formatToman(c.price * c.quantity)}</div>
                </div>
                <div class="row" style="gap:6px">
                  <button class="btn btn-sm btn-icon" style="width:38px;height:38px" data-dec="${idx}">${Icon("minus", "icon-sm")}</button>
                  <span style="min-width:22px;text-align:center;font-weight:700">${toFa(c.quantity)}</span>
                  <button class="btn btn-sm btn-icon" style="width:38px;height:38px" data-inc="${idx}">${Icon("plus", "icon-sm")}</button>
                </div>
              </div>
            `).join("")}
          </div>
          <div class="field">
            <label for="cmNote">یادداشت کلی سفارش</label>
            <input id="cmNote" class="input" value="${esc(orderNote)}" placeholder="اختیاری">
          </div>
          <div class="row-between">
            <span class="muted">جمع کل</span>
            <span class="h2 price">${formatToman(cartTotal())}</span>
          </div>
          <div class="row" style="gap:10px">
            <button class="btn btn-danger" id="cmClear">${Icon("trash", "icon-sm")}</button>
            <button class="btn btn-primary grow" id="cmSend">${selectedTable && selectedTable.open_order_id ? "افزودن به میز و ارسال" : "ثبت و ارسال به آشپزخانه"}</button>
          </div>
        </div>
      `, true);
      bd.querySelector("#cmClose").onclick = closeModal;
      bd.querySelector("#cmNote").oninput = (e) => { orderNote = e.target.value; };
      bd.querySelector("#cmClear").onclick = () => {
        cart = [];
        orderNote = "";
        updateCartBar();
        renderMenu();
        closeModal();
      };
      bd.querySelectorAll("[data-inc]").forEach((b) => {
        b.onclick = () => { cart[Number(b.dataset.inc)].quantity++; updateCartBar(); renderMenu(); render(); };
      });
      bd.querySelectorAll("[data-dec]").forEach((b) => {
        b.onclick = () => {
          const i = Number(b.dataset.dec);
          if (cart[i].quantity > 1) cart[i].quantity--;
          else cart.splice(i, 1);
          updateCartBar();
          renderMenu();
          if (cart.length === 0) closeModal(); else render();
        };
      });
      bd.querySelector("#cmSend").onclick = submitCartOrder;
    };
    render();
  }

  async function submitCartOrder() {
    if (!selectedTable) {
      closeModal();
      toast("ابتدا یک میز انتخاب کنید", "warn");
      switchTab("tables");
      return;
    }
    const payload = {
      client_order_id: uuid(),
      table_id: selectedTable.id,
      note: orderNote.trim(),
      items: cart.map((c) => ({ item_id: c.item_id, quantity: c.quantity, note: c.note })),
    };
    const meta = {
      table_name: selectedTable.name,
      total: cartTotal(),
      item_count: cartCount(),
      created_at: new Date().toISOString(),
    };
    const btn = document.getElementById("cmSend");
    if (btn) { btn.disabled = true; btn.textContent = "در حال ارسال..."; }
    try {
      await api("/api/waiter/orders", { method: "POST", body: payload, timeout: 7000 });
      cart = [];
      orderNote = "";
      updateCartBar();
      renderMenu();
      closeModal();
      toast("سفارش با موفقیت به آشپزخانه ارسال شد", "ok");
      await Promise.all([loadTables(), loadOrders()]);
      switchTab("orders");
    } catch (err) {
      if (err.status && err.status >= 400 && err.status < 500 && err.status !== 408 && err.status !== 429) {
        toast(err.message, "danger");
        if (btn) { btn.disabled = false; btn.textContent = "ارسال مجدد"; }
        return;
      }
      // Network/timeout failure: keep safely in local unsent queue with SAME client_order_id
      const list = getUnsent();
      list.unshift({ payload, meta });
      saveUnsent(list);
      cart = [];
      orderNote = "";
      updateCartBar();
      renderMenu();
      closeModal();
      toast("اتصال قطع شد! سفارش روی گوشی ذخیره شد و با علامت «ارسال‌نشده» نمایش داده می‌شود.", "warn");
      switchTab("orders");
    }
  }

  async function retryUnsentQueue(silent = false) {
    if (retrying) return;
    const list = getUnsent();
    if (list.length === 0) return;
    retrying = true;
    const remaining = [];
    let sent = 0;
    for (const entry of list) {
      try {
        await api("/api/waiter/orders", { method: "POST", body: entry.payload, timeout: 6000 });
        sent++;
      } catch (err) {
        if (err.status && err.status >= 400 && err.status < 500 && err.status !== 408 && err.status !== 429) {
          toast(`خطا در ارسال ${entry.meta.table_name}: ${err.message}`, "danger");
        } else {
          remaining.push(entry);
        }
      }
    }
    saveUnsent(remaining);
    retrying = false;
    if (sent > 0) {
      toast(`${toFa(sent)} سفارش ارسال‌نشده با موفقیت ثبت شد`, "ok");
      await Promise.all([loadTables(), loadOrders()]);
    } else if (!silent && remaining.length > 0) {
      toast("سرور هنوز در دسترس نیست. سفارش‌ها محفوظ هستند.", "warn");
    }
    renderOrders();
  }

  function renderOrders() {
    const unsentWrap = document.getElementById("unsentList");
    const unsent = getUnsent();
    unsentWrap.innerHTML = unsent
      .map((u, idx) => `
        <div class="card" style="border-color:var(--warn)">
          <div class="row-between">
            <div class="row">
              <span class="badge badge-warn">ارسال‌نشده</span>
              <h3>${esc(u.meta.table_name)}</h3>
            </div>
            <span class="price small">${formatToman(u.meta.total)}</span>
          </div>
          <div class="xs muted" style="margin:8px 0">${toFa(u.meta.item_count)} آیتم در صف ارسال مجدد بدون تکرار</div>
          <div class="row" style="gap:8px">
            <button class="btn btn-sm btn-primary grow" data-retry="${idx}">${Icon("refresh", "icon-sm")}<span>ارسال مجدد</span></button>
            <button class="btn btn-sm btn-danger" data-drop="${idx}">${Icon("trash", "icon-sm")}</button>
          </div>
        </div>
      `)
      .join("");
    unsentWrap.querySelectorAll("[data-retry]").forEach((b) => {
      b.onclick = () => retryUnsentQueue(false);
    });
    unsentWrap.querySelectorAll("[data-drop]").forEach((b) => {
      b.onclick = async () => {
        const ok = await confirmModal("حذف سفارش ارسال‌نشده", "آیا از حذف این سفارش محلی مطمئن هستید؟", "حذف", true);
        if (!ok) return;
        const l = getUnsent();
        l.splice(Number(b.dataset.drop), 1);
        saveUnsent(l);
        renderOrders();
      };
    });

    const wrap = document.getElementById("openOrdersList");
    if (openOrders.length === 0 && unsent.length === 0) {
      wrap.innerHTML = `<div class="empty-state">${Icon("check", "icon-lg")}<div>در حال حاضر سفارش بازی وجود ندارد</div></div>`;
      return;
    }
    wrap.innerHTML = openOrders
      .map((o) => `
        <div class="card stack" style="gap:10px">
          <div class="row-between">
            <div class="row">
              <h3>${esc(o.table_name)}</h3>
              <span class="xs muted mono">#${toFa(o.order_number)}</span>
            </div>
            <span class="badge ${statusBadgeClass(o.status)}">${statusLabel(o.status)}</span>
          </div>
          <div class="stack" style="gap:4px">
            ${(o.items || []).map((it) => `
              <div class="row-between small">
                <span>${toFa(it.quantity)}× ${esc(it.name)} ${it.note ? `<span class="muted">(${esc(it.note)})</span>` : ""}</span>
                <span class="muted mono">${formatToman(it.line_total)}</span>
              </div>
            `).join("")}
          </div>
          <div class="row-between" style="border-top:1px solid var(--border);padding-top:10px">
            <span class="price">${formatToman(o.total)}</span>
            <div class="row" style="gap:8px">
              <button class="btn btn-sm" data-addtable="${o.table_id}">افزودن آیتم</button>
              <button class="btn btn-sm btn-danger" data-cancel="${o.id}">لغو</button>
            </div>
          </div>
        </div>
      `)
      .join("");
    wrap.querySelectorAll("[data-addtable]").forEach((b) => {
      b.onclick = () => {
        selectedTable = tables.find((t) => t.id === Number(b.dataset.addtable)) || null;
        updateSelectedTableBanner();
        switchTab("menu");
      };
    });
    wrap.querySelectorAll("[data-cancel]").forEach((b) => {
      b.onclick = async () => {
        const ok = await confirmModal("لغو سفارش", "آیا از لغو کامل این سفارش مطمئن هستید؟ این عمل قابل بازگشت نیست.", "تایید لغو", true);
        if (!ok) return;
        try {
          await api(`/api/waiter/orders/${b.dataset.cancel}/cancel`, { method: "POST", body: { reason: "لغو توسط سالن‌دار" } });
          toast("سفارش لغو شد", "ok");
          await Promise.all([loadTables(), loadOrders()]);
        } catch (err) {
          toast(err.message, "danger");
        }
      };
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
    updateUnsentBanner();
    await Promise.all([loadTables(), loadMenu(), loadOrders()]);
    retryUnsentQueue(true);

    if (sseClose) sseClose();
    sseClose = connectSSE(
      {
        "order.created": () => { loadTables(); loadOrders(); },
        "order.updated": () => { loadTables(); loadOrders(); },
        "table.updated": () => { loadTables(); },
        "menu.updated": () => { loadMenu(); },
      },
      (online) => {
        const dot = document.getElementById("connDot");
        const txt = document.getElementById("connText");
        dot.className = "dot " + (online ? "dot-ok" : "dot-danger");
        txt.textContent = online ? "آنلاین" : "قطع اتصال";
        if (online) retryUnsentQueue(true);
      }
    );
  }

  window.addEventListener("online", () => retryUnsentQueue(true));

  try {
    info = await api("/api/info");
    if (!info.setup_done) { location.href = "/setup"; return; }
    renderBrand(info);
    document.getElementById("loginTitle").textContent = "ورود سالن‌دار | " + info.cafe_name;
    const me = await api("/api/auth/me");
    if (me.authenticated && (me.user.role === "waiter" || me.user.role === "admin")) {
      await enterApp();
    } else {
      showLogin();
    }
  } catch (_) {
    showLogin();
  }
})();
