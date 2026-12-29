(async function () {
  const { api, renderBrand, toast } = window.Cafe;
  document.getElementById("themeToggleBtn").innerHTML =
    document.documentElement.getAttribute("data-theme") === "dark" ? Icon("sun") : Icon("moon");
  document.getElementById("themeToggleBtn").onclick = window.Cafe.toggleTheme;

  document.getElementById("copyLanBtn").innerHTML = `${Icon("copy", "icon-sm")}<span>کپی آدرس</span>`;
  document.getElementById("linkWaiter").innerHTML = `${Icon("phone", "icon-sm")}<span>ورود سالن‌دار (موبایل)</span>`;
  document.getElementById("linkKitchen").innerHTML = `${Icon("monitor", "icon-sm")}<span>نمایشگر آشپزخانه</span>`;
  document.getElementById("linkAdmin").innerHTML = `${Icon("settings", "icon-sm")}<span>مدیریت و صندوق</span>`;

  let info = {};
  try {
    info = await api("/api/info");
    if (!info.setup_done) {
      location.href = "/setup";
      return;
    }
    renderBrand(info);
    document.title = info.cafe_name + " | مرکز اتصال";
    document.getElementById("lanUrlText").textContent = info.lan_url;
    document.getElementById("qrSub").textContent = info.waiter_url;
    document.getElementById("dataDirText").textContent = "محل ذخیره امن اطلاعات: " + info.data_dir;
  } catch (e) {
    toast("خطا در دریافت اطلاعات سرور", "danger");
  }

  document.getElementById("copyLanBtn").onclick = async () => {
    try {
      await navigator.clipboard.writeText(info.waiter_url || info.lan_url || "");
      toast("آدرس کپی شد", "ok");
    } catch (_) {
      toast("کپی خودکار پشتیبانی نشد", "warn");
    }
  };

  document.querySelectorAll("[data-qr]").forEach((btn) => {
    btn.onclick = () => {
      document.querySelectorAll("[data-qr]").forEach((b) => b.classList.remove("active"));
      btn.classList.add("active");
      const t = btn.dataset.qr;
      document.getElementById("qrImg").src = `/api/qr.png?target=${t}&_=${Date.now()}`;
      if (t === "waiter") {
        document.getElementById("qrTitle").textContent = "اسکن با دوربین گوشی سالن‌دار";
        document.getElementById("qrSub").textContent = info.waiter_url || "";
      } else if (t === "kitchen") {
        document.getElementById("qrTitle").textContent = "اسکن برای تبلت یا نمایشگر آشپزخانه";
        document.getElementById("qrSub").textContent = info.kitchen_url || "";
      } else {
        document.getElementById("qrTitle").textContent = "صفحه اصلی انتخاب بخش";
        document.getElementById("qrSub").textContent = info.lan_url || "";
      }
    };
  });
})();
