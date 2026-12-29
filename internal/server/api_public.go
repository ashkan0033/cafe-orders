package server

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"cafe-orders/internal/auth"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"version":    AppVersion,
		"uptime_sec": int64(time.Since(s.startedAt).Seconds()),
		"clients":    s.Hub.ClientCount(),
	})
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	st, err := s.Store.GetSettings()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای خواندن تنظیمات"})
		return
	}
	ip := clientIP(r)
	isLocal := ip == "127.0.0.1" || ip == "::1"
	writeJSON(w, http.StatusOK, map[string]any{
		"cafe_name":      st.CafeName,
		"logo_url":       uploadURL(st.LogoFile),
		"setup_done":     st.SetupDone,
		"late_warn_min":  st.LateWarnMin,
		"late_crit_min":  st.LateCritMin,
		"receipt_footer": st.ReceiptFooter,
		"currency_label": st.CurrencyLabel,
		"lan_url":        s.LanURL,
		"waiter_url":     s.LanURL + "/waiter",
		"kitchen_url":    s.LanURL + "/kitchen",
		"cashier_url":    s.LanURL + "/cashier",
		"admin_url":      s.LanURL + "/admin",
		"clients":        s.Hub.ClientCount(),
		"uptime_sec":     int64(time.Since(s.startedAt).Seconds()),
		"is_local":       isLocal,
		"port":           s.Port,
		"version":        AppVersion,
		"data_dir":       s.Store.DataDir,
	})
}

func (s *Server) handleQRCode(w http.ResponseWriter, r *http.Request) {
	target := r.URL.Query().Get("target")
	var url string
	switch target {
	case "waiter":
		url = s.LanURL + "/waiter"
	case "kitchen":
		url = s.LanURL + "/kitchen"
	case "cashier":
		url = s.LanURL + "/cashier"
	case "admin":
		url = s.LanURL + "/admin"
	default:
		url = s.LanURL
	}
	png, err := qrcode.Encode(url, qrcode.Medium, 320)
	if err != nil {
		http.Error(w, "qr generation failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(png)
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	var logoFile string
	var cafeName, adminPIN, waiterPIN, kitchenPIN, cashierPIN string
	tableCount := 8
	seedMenu := true

	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر است"})
			return
		}
		cafeName = r.FormValue("cafe_name")
		adminPIN = r.FormValue("admin_pin")
		waiterPIN = r.FormValue("waiter_pin")
		kitchenPIN = r.FormValue("kitchen_pin")
		cashierPIN = r.FormValue("cashier_pin")
		_, _ = fmt.Sscanf(r.FormValue("table_count"), "%d", &tableCount)
		if r.FormValue("seed_menu") == "0" || r.FormValue("seed_menu") == "false" {
			seedMenu = false
		}
		file, header, err := r.FormFile("logo")
		if err == nil {
			defer file.Close()
			saved, saveErr := s.saveUploadedImage(file, header.Filename)
			if saveErr != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": saveErr.Error()})
				return
			}
			logoFile = saved
		}
	} else {
		var body struct {
			CafeName   string `json:"cafe_name"`
			AdminPIN   string `json:"admin_pin"`
			WaiterPIN  string `json:"waiter_pin"`
			KitchenPIN string `json:"kitchen_pin"`
			CashierPIN string `json:"cashier_pin"`
			TableCount int    `json:"table_count"`
			SeedMenu   *bool  `json:"seed_menu"`
		}
		if err := readJSON(r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "فرمت اطلاعات نامعتبر است"})
			return
		}
		cafeName = body.CafeName
		adminPIN = body.AdminPIN
		waiterPIN = body.WaiterPIN
		kitchenPIN = body.KitchenPIN
		cashierPIN = body.CashierPIN
		if body.TableCount > 0 {
			tableCount = body.TableCount
		}
		if body.SeedMenu != nil {
			seedMenu = *body.SeedMenu
		}
	}

	if err := s.Store.CompleteSetup(cafeName, logoFile, adminPIN, waiterPIN, kitchenPIN, cashierPIN, tableCount, seedMenu); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.Hub.Broadcast("settings.updated", map[string]any{"setup_done": true})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleLocalShutdown(w http.ResponseWriter, r *http.Request) {
	ip := net.ParseIP(clientIP(r))
	if ip == nil || !ip.IsLoopback() {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "توقف سرور فقط از روی کامپیوتر میزبان مجاز است"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	if s.OnShutdown != nil {
		go func() {
			time.Sleep(250 * time.Millisecond)
			s.OnShutdown()
		}()
	}
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Role string `json:"role"`
		PIN  string `json:"pin"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر است"})
		return
	}
	role := strings.TrimSpace(body.Role)
	if role != auth.RoleAdmin && role != auth.RoleWaiter && role != auth.RoleKitchen && role != auth.RoleCashier {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "نقش نامعتبر است"})
		return
	}
	key := clientIP(r) + "|" + role
	if allowed, retry := s.Limiter.Check(key); !allowed {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":       fmt.Sprintf("تعداد تلاش‌های ناموفق بیش از حد است. لطفاً %d ثانیه دیگر تلاش کنید.", retry),
			"retry_after": retry,
		})
		return
	}

	// Admin PIN strictly must be role=admin; waiter/kitchen accept their own role OR admin.
	var user, err = s.Store.FindUserByPIN(role, body.PIN)
	if err == nil && user == nil && role != auth.RoleAdmin {
		user, err = s.Store.FindUserByPIN(auth.RoleAdmin, body.PIN)
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای بررسی رمز"})
		return
	}
	if user == nil {
		locked, retry := s.Limiter.Fail(key)
		if locked {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error":       fmt.Sprintf("ورود به مدت %d ثانیه قفل شد.", retry),
				"retry_after": retry,
			})
			return
		}
		rem := s.Limiter.RemainingAttempts(key)
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error":     fmt.Sprintf("رمز اشتباه است (%d تلاش باقی‌مانده)", rem),
			"remaining": rem,
		})
		return
	}

	s.Limiter.Reset(key)
	st, err := s.Store.GetSettings()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای نشست"})
		return
	}
	sess := auth.Session{
		UserID: user.ID,
		Name:   user.Name,
		Role:   user.Role,
	}
	tok, err := auth.SignSession(st.SessionSecret, sess)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای ساخت نشست"})
		return
	}
	auth.SetSessionCookie(w, tok)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"user": map[string]any{"id": user.ID, "name": user.Name, "role": user.Role},
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	auth.ClearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	st, err := s.Store.GetSettings()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای داخلی"})
		return
	}
	sess, ok := auth.ReadSessionFromRequest(r, st.SessionSecret)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"user":          map[string]any{"id": sess.UserID, "name": sess.Name, "role": sess.Role},
	})
}

func uploadURL(name string) string {
	if strings.TrimSpace(name) == "" {
		return ""
	}
	return "/uploads/" + filepath.Base(name)
}

func (s *Server) saveUploadedImage(src io.Reader, origName string) (string, error) {
	ext := strings.ToLower(filepath.Ext(origName))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
	default:
		return "", fmt.Errorf("فرمت تصویر پشتیبانی نمی‌شود (png, jpg, webp)")
	}
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	filename := hex.EncodeToString(b) + ext
	dstPath := filepath.Join(s.Store.UploadsDir(), filename)
	dst, err := os.Create(dstPath)
	if err != nil {
		return "", err
	}
	defer dst.Close()
	if _, err := io.Copy(dst, io.LimitReader(src, 6<<20)); err != nil {
		_ = os.Remove(dstPath)
		return "", err
	}
	return filename, nil
}
