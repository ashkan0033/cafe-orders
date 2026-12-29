(async function () {
  const {
    api, toast, formatToman, toFa, esc, uuid,
    showModal, closeModal, statusLabel, statusBadgeClass,
    connectSSE, renderBrand,
  } = window.Cafe;

  const token = location.pathname.split("/").filter(Boolean).pop();
  let table = null;
  let categories = [];
  let menuItems = [];
  let activeOrder = null;
  let activeCategory = 0;
  let searchQuery = "";
  let cart = [];
  let orderNote = "";

  document.getElementById("themeToggleBtn").innerHTML =
    document.documentElement.getAttribute("data-theme") === "dark" ? Icon("sun") : Icon("moon");
  document.getElementById("themeToggleBtn").onclick = window.Cafe.toggleTheme;
  document.getElementById("searchIcon").innerHTML = Icon("search", "icon-sm");
  document.getElementById("menuSearch").addEventListener("input", (e) => {
    searchQuery = e.target.value.trim().toLowerCase();
    renderMenu();
  });

  async function loadData() {
    try {
      const res = await api(`/api/public/table/${encodeURIComponent(token)}`);
      table = res.table;
      categories = res.categories || [];
      menuItems = res.items || [];
      activeOrder = res.active_order || null;
      renderBrand({ cafe_name: res.cafe_name, logo_url: res.logo_url });
      document.title = `${res.cafe_name} | ${table.name}`;
      document.getElementById("tableBadge").textContent = table.name;
      renderActiveOrder();
      renderCategories();
      renderMenu();
    } catch (err) {
      document.getElementById("menuGrid").innerHTML = `<div class="empty-state" style="grid-column:1/-1">${Icon("alert", "icon-lg")}<div>${esc(err.message || "خطا در بارگذاری منو")}</div></div>`;
    }
  }

  function renderActiveOrder() {
    const box = document.getElementById("activeOrderBox");
    if (!activeOrder || activeOrder.status === "cancelled" || activeOrder.paid) {
      box.classList.add("hidden");
      return;
    }
    box.classList.remove("hidden");
    const b = document.getElementById("activeStatusBadge");
    b.className = "badge " + statusBadgeClass(activeOrder.status);
    b.textContent = statusLabel(activeOrder.status);
    document.getElementById("activeOrderItems").innerHTML = (activeOrder.items || [])
      .map((it) => `<div class="row-between small"><span>${toFa(it.quantity)}× ${esc(it.name)}</span><span class="muted mono">${formatToman(it.line_total)}</span></div>`)
      .join("");
    document.getElementById("activeOrderTotal").textContent = formatToman(activeOrder.total);
  }

  function renderCategories() {
    const wrap = document.getElementById("catChips");
    wrap.innerHTML =
      `<button class="chip ${activeCategory === 0 ? "active" : ""}" data-cid="0">همه</button>` +
      categories.map((c) => `<button class="chip ${activeCategory === c.id ? "active" : ""}" data-cid="${c.id}">${esc(c.name)}</button>`).join("");
    wrap.querySelectorAll(".chip").forEach((b) => {
      b.onclick = () => { activeCategory = Number(b.dataset.cid); renderCategories(); renderMenu(); };
    });
  }

  function qtyInCart(id) {
    return cart.filter((c) => c.item_id === id).reduce((s, c) => s + c.quantity, 0);
  }

  function renderMenu() {
    const grid = document.getElementById("menuGrid");
    const list = menuItems.filter((it) => {
      if (activeCategory && it.category_id !== activeCategory) return false;
      if (searchQuery) {
        const hay = (it.name + " " + (it.description || "") + " " + (it.category_name || "")).toLowerCase();
        if (!hay.includes(searchQuery)) return false;
      }
      return true;
    });
    if (list.length === 0) {
      grid.innerHTML = `<div class="empty-state" style="grid-column:1/-1">${Icon("search", "icon-lg")}<div>موردی پیدا نشد</div></div>`;
      return;
    }
    grid.innerHTML = list
      .map((it) => {
        const q = qtyInCart(it.id);
        return `
          <div class="menu-card">
            ${it.image_file ? `<img class="menu-thumb" src="/uploads/${esc(it.image_file)}" alt="${esc(it.name)}" loading="lazy">` : `<div class="menu-thumb">${Icon("coffee", "icon-lg")}</div>`}
            <div class="menu-body">
              <div class="row-between"><h3>${esc(it.name)}</h3>${q > 0 ? `<span class="badge badge-accent">${toFa(q)}×</span>` : ""}</div>
              ${it.description ? `<div class="xs muted">${esc(it.description)}</div>` : ""}
              <div class="menu-footer">
                <span class="price small">${formatToman(it.price)}</span>
                <div class="row" style="gap:6px">
                  <button class="btn btn-sm" data-note="${it.id}">${Icon("edit", "icon-sm")}</button>
                  <button class="btn btn-sm btn-primary" data-add="${it.id}">${Icon("plus", "icon-sm")}</button>
                </div>
              </div>
            </div>
          </div>`;
      })
      .join("");
    grid.querySelectorAll("[data-add]").forEach((b) => { b.onclick = () => addToCart(Number(b.dataset.add), 1, ""); });
    grid.querySelectorAll("[data-note]").forEach((b) => { b.onclick = () => openNoteModal(Number(b.dataset.note)); });
  }

  function addToCart(itemId, qty, note) {
    const it = menuItems.find((x) => x.id === itemId);
    if (!it) return;
    note = (note || "").trim();
    const ex = cart.find((c) => c.item_id === itemId && c.note === note);
    if (ex) ex.quantity += qty;
    else cart.push({ item_id: it.id, name: it.name, price: it.price, quantity: qty, note });
    updateCartBar();
    renderMenu();
    toast(`${it.name} اضافه شد`, "ok");
  }

  function openNoteModal(itemId) {
    const it = menuItems.find((x) => x.id === itemId);
    if (!it) return;
    let qty = 1;
    const bd = showModal(`
      <div class="stack-lg">
        <div class="row-between"><div><h2>${esc(it.name)}</h2><div class="price small">${formatToman(it.price)}</div></div><button class="btn btn-icon btn-ghost" id="nmClose">${Icon("x")}</button></div>
        <div class="row" style="justify-content:center;gap:18px">
          <button type="button" class="btn btn-icon" id="nmMinus">${Icon("minus")}</button>
          <span id="nmQty" style="font-size:1.35rem;font-weight:700;min-width:36px;text-align:center">۱</span>
          <button type="button" class="btn btn-icon btn-primary" id="nmPlus">${Icon("plus")}</button>
        </div>
        <div class="field"><label>یادداشت (اختیاری)</label><input id="nmNote" class="input" placeholder="مثلاً: کم‌شکر، بدون یخ"></div>
        <button id="nmOk" class="btn btn-primary btn-block">افزودن به سفارش</button>
      </div>
    `, true);
    bd.querySelector("#nmClose").onclick = closeModal;
    bd.querySelector("#nmMinus").onclick = () => { if (qty > 1) { qty--; bd.querySelector("#nmQty").textContent = toFa(qty); } };
    bd.querySelector("#nmPlus").onclick = () => { if (qty < 20) { qty++; bd.querySelector("#nmQty").textContent = toFa(qty); } };
    bd.querySelector("#nmOk").onclick = () => { addToCart(it.id, qty, bd.querySelector("#nmNote").value); closeModal(); };
  }

  function updateCartBar() {
    const bar = document.getElementById("cartBar");
    const cnt = cart.reduce((s, c) => s + c.quantity, 0);
    const total = cart.reduce((s, c) => s + c.price * c.quantity, 0);
    bar.classList.toggle("hidden", cnt === 0);
    if (cnt > 0) {
      document.getElementById("cartBarLeft").innerHTML = `${Icon("cart", "icon-sm")}<span>ثبت سفارش ${table ? esc(table.name) : ""} (${toFa(cnt)})</span>`;
      document.getElementById("cartBarTotal").textContent = formatToman(total);
    }
  }

  document.getElementById("cartBar").onclick = () => {
    const render = () => {
      const total = cart.reduce((s, c) => s + c.price * c.quantity, 0);
      const bd = showModal(`
        <div class="stack-lg">
          <div class="row-between"><h2>سبد سفارش · ${esc(table.name)}</h2><button class="btn btn-icon btn-ghost" id="cmX">${Icon("x")}</button></div>
          <div class="stack" style="gap:8px">
            ${cart.map((c, idx) => `
              <div class="card-subtle row-between">
                <div class="grow"><strong>${esc(c.name)}</strong>${c.note ? `<div class="xs muted">${esc(c.note)}</div>` : ""}<div class="xs price">${formatToman(c.price * c.quantity)}</div></div>
                <div class="row" style="gap:6px">
                  <button class="btn btn-sm btn-icon" style="width:36px;height:36px" data-dec="${idx}">${Icon("minus", "icon-sm")}</button>
                  <span style="min-width:20px;text-align:center;font-weight:700">${toFa(c.quantity)}</span>
                  <button class="btn btn-sm btn-icon" style="width:36px;height:36px" data-inc="${idx}">${Icon("plus", "icon-sm")}</button>
                </div>
              </div>
            `).join("")}
          </div>
          <div class="field"><label>یادداشت کلی</label><input id="cmN" class="input" value="${esc(orderNote)}" placeholder="اختیاری"></div>
          <div class="row-between"><span class="muted">جمع کل</span><span class="h2 price">${formatToman(total)}</span></div>
          <button id="cmSend" class="btn btn-primary btn-block">ارسال مستقیم به آشپزخانه</button>
        </div>
      `, true);
      bd.querySelector("#cmX").onclick = closeModal;
      bd.querySelector("#cmN").oninput = (e) => { orderNote = e.target.value; };
      bd.querySelectorAll("[data-inc]").forEach((b) => { b.onclick = () => { cart[Number(b.dataset.inc)].quantity++; updateCartBar(); renderMenu(); render(); }; });
      bd.querySelectorAll("[data-dec]").forEach((b) => {
        b.onclick = () => {
          const i = Number(b.dataset.dec);
          if (cart[i].quantity > 1) cart[i].quantity--; else cart.splice(i, 1);
          updateCartBar(); renderMenu(); if (cart.length === 0) closeModal(); else render();
        };
      });
      bd.querySelector("#cmSend").onclick = async () => {
        const btn = bd.querySelector("#cmSend");
        btn.disabled = true; btn.textContent = "در حال ارسال...";
        try {
          await api(`/api/public/table/${encodeURIComponent(token)}/orders`, {
            method: "POST",
            body: { client_order_id: uuid(), note: orderNote.trim(), items: cart.map((c) => ({ item_id: c.item_id, quantity: c.quantity, note: c.note })) },
          });
          cart = []; orderNote = "";
          updateCartBar(); closeModal();
          toast("سفارش شما با موفقیت برای آشپزخانه ارسال شد", "ok");
          await loadData();
        } catch (err) {
          toast(err.message, "danger");
          btn.disabled = false; btn.textContent = "ارسال مجدد";
        }
      };
    };
    render();
  };

  await loadData();
  connectSSE({
    "order.updated": () => loadData(),
    "order.created": () => loadData(),
    "menu.updated": () => loadData(),
  });
})();
