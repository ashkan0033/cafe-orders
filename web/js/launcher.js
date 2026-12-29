(async function () {
  const { api, renderBrand, toast, confirmModal, toFa, connectSSE } = window.Cafe;

  document.getElementById("themeToggleBtn").innerHTML =
    document.documentElement.getAttribute("data-theme") === "dark" ? Icon("sun") : Icon("moon");
  document.getElementById("themeToggleBtn").onclick = window.Cafe.toggleTheme;

  document.getElementById("copyLanBtn").innerHTML = `${Icon("copy", "icon-sm")}<span>کپی آدرس</span>`;
  document.getElementById("shutdownBtn").innerHTML = `${Icon("power", "icon-sm")}<span>خروج از سرور</span>`;
  document.getElementById("icWaiter").innerHTML = Icon("phone", "icon-lg");
  document.getElementById("icCashier").innerHTML = Icon("wallet", "icon-lg");
  document.getElementById("icKitchen").innerHTML = Icon("monitor", "icon-lg");
  document.getElementById("icAdmin").innerHTML = Icon("settings", "icon-lg");

  let info = {};
  let activeQR = "waiter";

  async function refreshInfo() {
    info = await api("/api/info");
    if (!info.setup_done) {
      location.href = "/setup";
      return false;
    }
    renderBrand(info);
    document.title = info.cafe_name + " | مرکز کنترل";
    document.getElementById("lanUrlText").textContent = info.lan_url;
    document.getElementById("dataDirText").textContent = "ذخیره امن داده‌ها: " + info.data_dir;
    document.getElementById("versionText").textContent = "v" + (info.version || "1.1.0");
    if (info.is_local) {
      document.getElementById("shutdownBtn").classList.remove("hidden");
    }
    const cb = document.getElementById("clientsBadge");
    if (typeof info.clients === "number") {
      cb.classList.remove("hidden");
      cb.textContent = `${toFa(info.clients)} دستگاه آنلاین`;
    }
    updateQRText();
    return true;
  }

  function updateQRText() {
    if (activeQR === "waiter") {
      document.getElementById("qrTitle").textContent = "اسکن با دوربین گوشی سالن‌دار";
      document.getElementById("qrSub").textContent = info.waiter_url || "";
    } else if (activeQR === "cashier") {
      document.getElementById("qrTitle").textContent = "اسکن برای تبلت یا سیستم صندوق‌دار";
      document.getElementById("qrSub").textContent = info.cashier_url || "";
    } else if (activeQR === "kitchen") {
      document.getElementById("qrTitle").textContent = "اسکن برای نمایشگر آشپزخانه";
      document.getElementById("qrSub").textContent = info.kitchen_url || "";
    } else {
      document.getElementById("qrTitle").textContent = "صفحه اصلی انتخاب بخش";
      document.getElementById("qrSub").textContent = info.lan_url || "";
    }
  }

  try {
    const ok = await refreshInfo();
    if (!ok) return;
  } catch (e) {
    toast("خطا در ارتباط با سرور محلی", "danger");
  }

  document.getElementById("copyLanBtn").onclick = async () => {
    const url =
      activeQR === "waiter" ? info.waiter_url :
      activeQR === "cashier" ? info.cashier_url :
      activeQR === "kitchen" ? info.kitchen_url : info.lan_url;
    try {
      await navigator.clipboard.writeText(url || info.lan_url || "");
      toast("آدرس کپی شد", "ok");
    } catch (_) {
      toast("کپی خودکار پشتیبانی نشد", "warn");
    }
  };

  document.getElementById("shutdownBtn").onclick = async () => {
    const ok = await confirmModal(
      "توقف سرور کافه",
      "با توقف سرور، ارتباط گوشی‌های سالن‌دار و آشپزخانه قطع می‌شود. تمام سفارش‌ها و اطلاعات به‌صورت کامل ذخیره شده‌اند. آیا ادامه می‌دهید؟",
      "توقف سرور",
      true
    );
    if (!ok) return;
    try {
      await api("/api/server/shutdown", { method: "POST" });
      document.body.innerHTML = `
        <div class="pin-screen">
          <div class="card pin-card stack-lg">
            <h2>سرور با موفقیت متوقف شد</h2>
            <p class="muted small" style="margin:0">می‌توانید این پنجره را ببندید. برای شروع مجدد، فایل برنامه را دوباره باز کنید.</p>
          </div>
        </div>
      `;
    } catch (err) {
      toast(err.message, "danger");
    }
  };

  document.querySelectorAll("[data-qr]").forEach((btn) => {
    btn.onclick = () => {
      document.querySelectorAll("[data-qr]").forEach((b) => b.classList.remove("active"));
      btn.classList.add("active");
      activeQR = btn.dataset.qr;
      document.getElementById("qrImg").src = `/api/qr.png?target=${activeQR}&_=${Date.now()}`;
      updateQRText();
    };
  });

  connectSSE({}, (online) => {
    document.getElementById("serverStatusText").textContent = online ? "سرور محلی فعال است" : "در حال اتصال مجدد...";
    if (online) refreshInfo().catch(() => {});
  });
})();
