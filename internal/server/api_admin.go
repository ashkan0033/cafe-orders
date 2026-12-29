package server

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cafe-orders/internal/auth"
	"cafe-orders/internal/db"
)

func (s *Server) handleAdminOverview(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	today, _ := s.Store.GetSalesReport("daily", "")
	month, _ := s.Store.GetSalesReport("monthly", "")
	openOrders, _ := s.Store.ListOrders("open")
	tables, _ := s.Store.ListTablesWithStatus(false)
	busyCount := 0
	for _, t := range tables {
		if t.OpenOrderID != nil {
			busyCount++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"today":       today,
		"month":       month,
		"open_count":  len(openOrders),
		"total_table": len(tables),
		"busy_table":  busyCount,
	})
}

func (s *Server) handleAdminListCategories(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	cats, err := s.Store.ListCategories(true)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"categories": cats})
}

func (s *Server) handleAdminCreateCategory(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	var body struct {
		Name      string `json:"name"`
		SortOrder int    `json:"sort_order"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر"})
		return
	}
	cat, err := s.Store.CreateCategory(body.Name, body.SortOrder)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.Hub.Broadcast("menu.updated", nil)
	writeJSON(w, http.StatusCreated, map[string]any{"category": cat})
}

func (s *Server) handleAdminUpdateCategory(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := pathID(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "شناسه نامعتبر"})
		return
	}
	var body struct {
		Name      string `json:"name"`
		SortOrder int    `json:"sort_order"`
		Active    bool   `json:"active"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر"})
		return
	}
	if err := s.Store.UpdateCategory(id, body.Name, body.SortOrder, body.Active); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.Hub.Broadcast("menu.updated", nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminListMenu(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	items, err := s.Store.ListMenuItems(false)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleAdminCreateMenuItem(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	var body struct {
		CategoryID  int64  `json:"category_id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Price       int64  `json:"price"`
		ImageFile   string `json:"image_file"`
		Available   bool   `json:"available"`
		SortOrder   int    `json:"sort_order"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر"})
		return
	}
	it, err := s.Store.CreateMenuItem(db.MenuItem{
		CategoryID:  body.CategoryID,
		Name:        body.Name,
		Description: body.Description,
		Price:       body.Price,
		ImageFile:   filepath.Base(strings.TrimSpace(body.ImageFile)),
		Available:   body.Available,
		SortOrder:   body.SortOrder,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.Hub.Broadcast("menu.updated", nil)
	writeJSON(w, http.StatusCreated, map[string]any{"item": it})
}

func (s *Server) handleAdminUpdateMenuItem(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := pathID(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "شناسه نامعتبر"})
		return
	}
	var body struct {
		CategoryID  int64  `json:"category_id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Price       int64  `json:"price"`
		ImageFile   *string `json:"image_file"`
		Available   bool   `json:"available"`
		SortOrder   int    `json:"sort_order"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر"})
		return
	}
	keepImage := body.ImageFile == nil
	img := ""
	if !keepImage && strings.TrimSpace(*body.ImageFile) != "" {
		img = filepath.Base(strings.TrimSpace(*body.ImageFile))
	}
	err := s.Store.UpdateMenuItem(db.MenuItem{
		ID:          id,
		CategoryID:  body.CategoryID,
		Name:        body.Name,
		Description: body.Description,
		Price:       body.Price,
		ImageFile:   img,
		Available:   body.Available,
		SortOrder:   body.SortOrder,
	}, keepImage)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.Hub.Broadcast("menu.updated", nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminToggleAvailability(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := pathID(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "شناسه نامعتبر"})
		return
	}
	var body struct {
		Available bool `json:"available"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر"})
		return
	}
	if err := s.Store.SetMenuItemAvailability(id, body.Available); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.Hub.Broadcast("menu.updated", nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminDeleteMenuItem(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := pathID(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "شناسه نامعتبر"})
		return
	}
	if err := s.Store.DeleteMenuItem(id); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.Hub.Broadcast("menu.updated", nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminListTables(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	tables, err := s.Store.ListTablesWithStatus(true)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tables": tables})
}

func (s *Server) handleAdminCreateTable(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	var body struct {
		Number int    `json:"number"`
		Name   string `json:"name"`
		Seats  int    `json:"seats"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر"})
		return
	}
	tb, err := s.Store.CreateTable(body.Number, body.Name, body.Seats)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.Hub.Broadcast("table.updated", nil)
	writeJSON(w, http.StatusCreated, map[string]any{"table": tb})
}

func (s *Server) handleAdminUpdateTable(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := pathID(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "شناسه نامعتبر"})
		return
	}
	var body struct {
		Number int    `json:"number"`
		Name   string `json:"name"`
		Seats  int    `json:"seats"`
		Active bool   `json:"active"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر"})
		return
	}
	if err := s.Store.UpdateTable(id, body.Number, body.Name, body.Seats, body.Active); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.Hub.Broadcast("table.updated", nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminListStaff(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	users, err := s.Store.ListUsers()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"staff": users})
}

func (s *Server) handleAdminCreateStaff(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	var body struct {
		Name string `json:"name"`
		Role string `json:"role"`
		PIN  string `json:"pin"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر"})
		return
	}
	u, err := s.Store.CreateUser(body.Name, body.Role, body.PIN)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": u})
}

func (s *Server) handleAdminUpdateStaff(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := pathID(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "شناسه نامعتبر"})
		return
	}
	var body struct {
		Name   string `json:"name"`
		Role   string `json:"role"`
		PIN    string `json:"pin"`
		Active bool   `json:"active"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر"})
		return
	}
	if err := s.Store.UpdateUser(id, body.Name, body.Role, body.PIN, body.Active); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminChangeStaffPIN(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := pathID(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "شناسه نامعتبر"})
		return
	}
	var body struct {
		PIN string `json:"pin"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر"})
		return
	}
	if err := s.Store.UpdateUserPIN(id, body.PIN); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminChangeOwnPIN(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	var body struct {
		PIN string `json:"pin"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر"})
		return
	}
	if err := s.Store.UpdateUserPIN(sess.UserID, body.PIN); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminListOrders(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	filter := r.URL.Query().Get("filter")
	if filter == "" {
		filter = "all"
	}
	orders, err := s.Store.ListOrders(filter)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": orders})
}

func (s *Server) handleAdminGetOrder(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := pathID(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "شناسه نامعتبر"})
		return
	}
	ord, err := s.Store.GetOrderByID(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "سفارش یافت نشد"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"order": ord})
}

func (s *Server) handleAdminPayOrder(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := pathID(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "شناسه نامعتبر"})
		return
	}
	var body struct {
		DiscountType  string `json:"discount_type"`
		DiscountValue int64  `json:"discount_value"`
		MarkPaid      bool   `json:"mark_paid"`
		PaymentMethod string `json:"payment_method"`
		PaymentRef    string `json:"payment_ref"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر"})
		return
	}
	ord, err := s.Store.ApplyDiscountAndPay(id, body.DiscountType, body.DiscountValue, body.MarkPaid, body.PaymentMethod, body.PaymentRef)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.Hub.Broadcast("order.updated", map[string]any{"order_id": ord.ID, "status": ord.Status, "paid": ord.Paid, "table_id": ord.TableID})
	s.Hub.Broadcast("table.updated", map[string]any{"table_id": ord.TableID})
	writeJSON(w, http.StatusOK, map[string]any{"order": ord})
}

func (s *Server) handleAdminReports(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	period := r.URL.Query().Get("period")
	if period != "monthly" {
		period = "daily"
	}
	ref := r.URL.Query().Get("ref")
	summary, err := s.Store.GetSalesReport(period, ref)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleAdminUpdateSettings(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	var body struct {
		CafeName      string  `json:"cafe_name"`
		LogoFile      *string `json:"logo_file"`
		ReceiptFooter *string `json:"receipt_footer"`
		LateWarnMin   int     `json:"late_warn_min"`
		LateCritMin   int     `json:"late_crit_min"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر"})
		return
	}
	logo := "__keep__"
	if body.LogoFile != nil {
		logo = filepath.Base(strings.TrimSpace(*body.LogoFile))
		if *body.LogoFile == "" {
			logo = ""
		}
	}
	footer := "__keep__"
	if body.ReceiptFooter != nil {
		footer = *body.ReceiptFooter
	}
	if err := s.Store.UpdateSettings(body.CafeName, logo, footer, body.LateWarnMin, body.LateCritMin); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.Hub.Broadcast("settings.updated", nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminUpload(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "خطای دریافت فایل"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "فایلی ارسال نشد"})
		return
	}
	defer file.Close()
	name, err := s.saveUploadedImage(file, header.Filename)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"file": name, "url": "/uploads/" + name})
}

func (s *Server) handleAdminBackup(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("cafe-backup-%d.db", time.Now().UnixNano()))
	defer os.Remove(tmp)
	if err := s.Store.BackupToFile(tmp); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای ساخت پشتیبان: " + err.Error()})
		return
	}
	filename := fmt.Sprintf("cafe-orders-backup-%s.db", time.Now().Format("2006-01-02"))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	http.ServeFile(w, r, tmp)
}

func (s *Server) handleAdminRestore(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "خطای دریافت فایل پشتیبان"})
		return
	}
	file, _, err := r.FormFile("backup")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "فایل پشتیبان انتخاب نشده است"})
		return
	}
	defer file.Close()
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("cafe-restore-%d.db", time.Now().UnixNano()))
	defer os.Remove(tmp)
	dst, err := os.Create(tmp)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if _, err := io.Copy(dst, io.LimitReader(file, 64<<20)); err != nil {
		_ = dst.Close()
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	_ = dst.Close()

	if err := s.Store.RestoreFromFile(tmp); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "بازیابی ناموفق بود: " + err.Error()})
		return
	}
	s.Hub.Broadcast("settings.updated", nil)
	s.Hub.Broadcast("menu.updated", nil)
	s.Hub.Broadcast("table.updated", nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
