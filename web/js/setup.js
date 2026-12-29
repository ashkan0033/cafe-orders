(function () {
  const { api, toast } = window.Cafe;
  document.getElementById("brandLogo").innerHTML = Icon("coffee");
  document.getElementById("logoPreview").innerHTML = Icon("image");
  document.getElementById("pickLogoLabel").innerHTML = `${Icon("upload", "icon-sm")} <span>انتخاب تصویر</span>`;
  document.getElementById("themeToggleBtn").innerHTML =
    document.documentElement.getAttribute("data-theme") === "dark" ? Icon("sun") : Icon("moon");
  document.getElementById("themeToggleBtn").onclick = window.Cafe.toggleTheme;

  document.getElementById("logoFile").addEventListener("change", (e) => {
    const f = e.target.files[0];
    if (!f) return;
    const url = URL.createObjectURL(f);
    document.getElementById("logoPreview").innerHTML = `<img src="${url}" style="width:100%;height:100%;object-fit:cover;border-radius:14px">`;
  });

  document.getElementById("setupForm").addEventListener("submit", async (e) => {
    e.preventDefault();
    const btn = document.getElementById("submitSetupBtn");
    const adminPin = document.getElementById("adminPin").value.trim();
    const waiterPin = document.getElementById("waiterPin").value.trim();
    const kitchenPin = document.getElementById("kitchenPin").value.trim();
    const cashierPin = document.getElementById("cashierPin").value.trim();

    if (adminPin.length < 4 || waiterPin.length < 4 || kitchenPin.length < 4) {
      toast("هر رمز باید حداقل ۴ کاراکتر باشد", "warn");
      return;
    }
    if (cashierPin && cashierPin.length < 4) {
      toast("رمز صندوق‌دار باید حداقل ۴ کاراکتر باشد یا خالی بماند", "warn");
      return;
    }
    if (adminPin === waiterPin || adminPin === kitchenPin || (cashierPin && adminPin === cashierPin)) {
      toast("رمز مدیر باید با رمز سایر بخش‌ها متفاوت باشد", "warn");
      return;
    }

    const fd = new FormData();
    fd.append("cafe_name", document.getElementById("cafeName").value.trim());
    fd.append("admin_pin", adminPin);
    fd.append("waiter_pin", waiterPin);
    fd.append("kitchen_pin", kitchenPin);
    if (cashierPin) fd.append("cashier_pin", cashierPin);
    fd.append("table_count", document.getElementById("tableCount").value);
    fd.append("seed_menu", document.getElementById("seedMenu").checked ? "1" : "0");
    const logo = document.getElementById("logoFile").files[0];
    if (logo) fd.append("logo", logo);

    btn.disabled = true;
    btn.textContent = "در حال ذخیره...";
    try {
      await api("/api/setup", { method: "POST", body: fd });
      toast("راه‌اندازی با موفقیت انجام شد", "ok");
      setTimeout(() => { location.href = "/"; }, 600);
    } catch (err) {
      toast(err.message, "danger");
      btn.disabled = false;
      btn.textContent = "تکمیل راه‌اندازی و ورود";
    }
  });
})();
