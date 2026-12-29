package server

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"cafe-orders/internal/auth"
	"cafe-orders/internal/db"
	"cafe-orders/internal/sse"
)

const AppVersion = "1.2.0"

// Server holds dependencies for the HTTP API and embedded web UI.
type Server struct {
	Store       *db.Store
	Hub         *sse.Hub
	Limiter     *auth.RateLimiter
	WebFS       embed.FS
	Port        int
	LanURL      string
	Handler     http.Handler
	OnShutdown  func()
	startedAt   time.Time
}

// New constructs and wires up a Server instance.
func New(store *db.Store, webFS embed.FS, port int) *Server {
	s := &Server{
		Store:     store,
		Hub:       sse.NewHub(),
		Limiter:   auth.NewRateLimiter(auth.MaxPinAttempts, auth.LockoutDuration),
		WebFS:     webFS,
		Port:      port,
		startedAt: time.Now(),
	}
	s.LanURL = fmt.Sprintf("http://%s:%d", DetectLANIP(), port)
	s.Handler = s.routes()
	return s
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	// Static assets from embedded web FS
	for _, dir := range []string{"fonts", "css", "js", "img"} {
		sub, err := fs.Sub(s.WebFS, dir)
		if err == nil {
			mux.Handle("GET /static/"+dir+"/", http.StripPrefix("/static/"+dir+"/", http.FileServer(http.FS(sub))))
		}
	}

	// Uploaded images (logo & menu photos) stored in AppData/uploads
	mux.HandleFunc("GET /uploads/{name}", s.handleServeUpload)

	// HTML pages
	mux.HandleFunc("GET /", s.handleIndexPage)
	mux.HandleFunc("GET /setup", s.handlePage("pages/setup.html"))
	mux.HandleFunc("GET /waiter", s.handlePage("pages/waiter.html"))
	mux.HandleFunc("GET /kitchen", s.handlePage("pages/kitchen.html"))
	mux.HandleFunc("GET /cashier", s.handlePage("pages/cashier.html"))
	mux.HandleFunc("GET /admin", s.handlePage("pages/admin.html"))
	mux.HandleFunc("GET /t/{token}", s.handleGuestTablePage)

	// Guest Table QR self-order APIs (no login required, scoped strictly to the scanned table token)
	mux.HandleFunc("GET /api/qr/table/{token}", s.handleTableQRImage)
	mux.HandleFunc("GET /api/public/table/{token}", s.handlePublicTableInfo)
	mux.HandleFunc("POST /api/public/table/{token}/orders", s.handlePublicTableCreateOrder)

	// Server-Sent Events
	mux.Handle("GET /api/events", s.Hub)

	// Public & Auth APIs
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/info", s.handleInfo)
	mux.HandleFunc("GET /api/qr.png", s.handleQRCode)
	mux.HandleFunc("POST /api/setup", s.handleSetup)
	mux.HandleFunc("POST /api/server/shutdown", s.handleLocalShutdown)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/auth/me", s.handleMe)

	// Waiter APIs (waiter or admin)
	mux.HandleFunc("GET /api/waiter/tables", s.requireRole(auth.RoleWaiter, s.handleWaiterTables))
	mux.HandleFunc("GET /api/waiter/menu", s.requireRole(auth.RoleWaiter, s.handleWaiterMenu))
	mux.HandleFunc("GET /api/waiter/orders", s.requireRole(auth.RoleWaiter, s.handleWaiterOrders))
	mux.HandleFunc("POST /api/waiter/orders", s.requireRole(auth.RoleWaiter, s.handleCreateOrder))
	mux.HandleFunc("POST /api/waiter/orders/{id}/cancel", s.requireRole(auth.RoleWaiter, s.handleCancelOrder))

	// Kitchen APIs (kitchen or admin)
	mux.HandleFunc("GET /api/kitchen/orders", s.requireRole(auth.RoleKitchen, s.handleKitchenOrders))
	mux.HandleFunc("GET /api/kitchen/waiters", s.requireRole(auth.RoleKitchen, s.handleKitchenWaiters))
	mux.HandleFunc("POST /api/kitchen/orders/{id}/status", s.requireRole(auth.RoleKitchen, s.handleUpdateOrderStatus))

	// Cashier APIs (cashier or admin)
	mux.HandleFunc("GET /api/cashier/tables", s.requireRole(auth.RoleCashier, s.handleCashierTables))
	mux.HandleFunc("GET /api/cashier/orders", s.requireRole(auth.RoleCashier, s.handleCashierOrders))
	mux.HandleFunc("GET /api/cashier/orders/{id}", s.requireRole(auth.RoleCashier, s.handleAdminGetOrder))
	mux.HandleFunc("POST /api/cashier/orders/{id}/pay", s.requireRole(auth.RoleCashier, s.handleCashierPayOrder))
	mux.HandleFunc("POST /api/cashier/orders/{id}/cancel", s.requireRole(auth.RoleCashier, s.handleCancelOrder))
	mux.HandleFunc("GET /api/cashier/summary", s.requireRole(auth.RoleCashier, s.handleCashierSummary))

	// Admin APIs (admin only)
	mux.HandleFunc("GET /api/admin/overview", s.requireRole(auth.RoleAdmin, s.handleAdminOverview))
	mux.HandleFunc("GET /api/admin/categories", s.requireRole(auth.RoleAdmin, s.handleAdminListCategories))
	mux.HandleFunc("POST /api/admin/categories", s.requireRole(auth.RoleAdmin, s.handleAdminCreateCategory))
	mux.HandleFunc("PUT /api/admin/categories/{id}", s.requireRole(auth.RoleAdmin, s.handleAdminUpdateCategory))
	mux.HandleFunc("GET /api/admin/menu", s.requireRole(auth.RoleAdmin, s.handleAdminListMenu))
	mux.HandleFunc("POST /api/admin/menu", s.requireRole(auth.RoleAdmin, s.handleAdminCreateMenuItem))
	mux.HandleFunc("PUT /api/admin/menu/{id}", s.requireRole(auth.RoleAdmin, s.handleAdminUpdateMenuItem))
	mux.HandleFunc("PATCH /api/admin/menu/{id}/availability", s.requireRole(auth.RoleAdmin, s.handleAdminToggleAvailability))
	mux.HandleFunc("DELETE /api/admin/menu/{id}", s.requireRole(auth.RoleAdmin, s.handleAdminDeleteMenuItem))
	mux.HandleFunc("GET /api/admin/tables", s.requireRole(auth.RoleAdmin, s.handleAdminListTables))
	mux.HandleFunc("POST /api/admin/tables", s.requireRole(auth.RoleAdmin, s.handleAdminCreateTable))
	mux.HandleFunc("PUT /api/admin/tables/{id}", s.requireRole(auth.RoleAdmin, s.handleAdminUpdateTable))
	mux.HandleFunc("GET /api/admin/staff", s.requireRole(auth.RoleAdmin, s.handleAdminListStaff))
	mux.HandleFunc("POST /api/admin/staff", s.requireRole(auth.RoleAdmin, s.handleAdminCreateStaff))
	mux.HandleFunc("PUT /api/admin/staff/{id}", s.requireRole(auth.RoleAdmin, s.handleAdminUpdateStaff))
	mux.HandleFunc("POST /api/admin/staff/{id}/pin", s.requireRole(auth.RoleAdmin, s.handleAdminChangeStaffPIN))
	mux.HandleFunc("POST /api/admin/change-pin", s.requireRole(auth.RoleAdmin, s.handleAdminChangeOwnPIN))
	mux.HandleFunc("GET /api/admin/orders", s.requireRole(auth.RoleAdmin, s.handleAdminListOrders))
	mux.HandleFunc("GET /api/admin/orders/{id}", s.requireRole(auth.RoleAdmin, s.handleAdminGetOrder))
	mux.HandleFunc("POST /api/admin/orders/{id}/pay", s.requireRole(auth.RoleAdmin, s.handleAdminPayOrder))
	mux.HandleFunc("POST /api/admin/orders/{id}/cancel", s.requireRole(auth.RoleAdmin, s.handleCancelOrder))
	mux.HandleFunc("GET /api/admin/reports", s.requireRole(auth.RoleAdmin, s.handleAdminReports))
	mux.HandleFunc("PUT /api/admin/settings", s.requireRole(auth.RoleAdmin, s.handleAdminUpdateSettings))
	mux.HandleFunc("POST /api/admin/upload", s.requireRole(auth.RoleAdmin, s.handleAdminUpload))
	mux.HandleFunc("GET /api/admin/backup", s.requireRole(auth.RoleAdmin, s.handleAdminBackup))
	mux.HandleFunc("POST /api/admin/restore", s.requireRole(auth.RoleAdmin, s.handleAdminRestore))

	return withSecurityHeaders(mux)
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleIndexPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	st, err := s.Store.GetSettings()
	if err == nil && !st.SetupDone {
		http.Redirect(w, r, "/setup", http.StatusFound)
		return
	}
	s.serveEmbeddedHTML(w, "pages/index.html")
}

func (s *Server) handlePage(file string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		st, err := s.Store.GetSettings()
		if err == nil && !st.SetupDone && file != "pages/setup.html" {
			http.Redirect(w, r, "/setup", http.StatusFound)
			return
		}
		if err == nil && st.SetupDone && file == "pages/setup.html" {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		s.serveEmbeddedHTML(w, file)
	}
}

func (s *Server) serveEmbeddedHTML(w http.ResponseWriter, file string) {
	b, err := s.WebFS.ReadFile(file)
	if err != nil {
		http.Error(w, "page not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

func (s *Server) handleServeUpload(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(r.PathValue("name"))
	if name == "" || name == "." || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(s.Store.UploadsDir(), name)
	if _, err := os.Stat(full); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, full)
}

type roleHandler func(w http.ResponseWriter, r *http.Request, sess *auth.Session)

func (s *Server) requireRole(role string, next roleHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		st, err := s.Store.GetSettings()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای داخلی سرور"})
			return
		}
		if !st.SetupDone {
			writeJSON(w, http.StatusPreconditionRequired, map[string]any{"error": "راه‌اندازی اولیه انجام نشده است"})
			return
		}
		sess, ok := auth.ReadSessionFromRequest(r, st.SessionSecret)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "لطفاً ابتدا با رمز عبور وارد شوید"})
			return
		}
		if !auth.CanAccess(sess.Role, role) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "شما مجوز دسترسی به این بخش را ندارید"})
			return
		}
		next(w, r, sess)
	}
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func readJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	return dec.Decode(dst)
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

// DetectLANIP returns the preferred non-loopback IPv4 address for LAN access.
func DetectLANIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "127.0.0.1"
	}
	var fallback string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipNet.IP.To4()
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			if strings.HasPrefix(ip.String(), "192.168.") || strings.HasPrefix(ip.String(), "10.") {
				return ip.String()
			}
			if fallback == "" {
				fallback = ip.String()
			}
		}
	}
	if fallback != "" {
		return fallback
	}
	return "127.0.0.1"
}
