package server

import (
	"net/http"
	"strings"

	qrcode "github.com/skip2/go-qrcode"

	"cafe-orders/internal/db"
)

func (s *Server) handleGuestTablePage(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	if _, err := s.Store.GetTableByQRToken(token); err != nil {
		http.Error(w, "میز مورد نظر یافت نشد یا غیرفعال است.", http.StatusNotFound)
		return
	}
	s.serveEmbeddedHTML(w, "pages/table_order.html")
}

func (s *Server) handleTableQRImage(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSuffix(strings.TrimSpace(r.PathValue("token")), ".png")
	if _, err := s.Store.GetTableByQRToken(token); err != nil {
		http.NotFound(w, r)
		return
	}
	url := s.LanURL + "/t/" + token
	png, err := qrcode.Encode(url, qrcode.Medium, 360)
	if err != nil {
		http.Error(w, "qr generation failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(png)
}

func (s *Server) handlePublicTableInfo(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	tb, err := s.Store.GetTableByQRToken(token)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "بارکد میز نامعتبر است"})
		return
	}
	st, _ := s.Store.GetSettings()
	cats, _ := s.Store.ListCategories(false)
	items, _ := s.Store.ListMenuItems(true)
	var activeOrder *db.Order
	if tb.OpenOrderID != nil {
		activeOrder, _ = s.Store.GetOrderByID(*tb.OpenOrderID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cafe_name":    st.CafeName,
		"logo_url":     uploadURL(st.LogoFile),
		"table":        tb,
		"categories":   cats,
		"items":        items,
		"active_order": activeOrder,
	})
}

func (s *Server) handlePublicTableCreateOrder(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	tb, err := s.Store.GetTableByQRToken(token)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "بارکد میز نامعتبر است"})
		return
	}
	var body struct {
		ClientOrderID string              `json:"client_order_id"`
		Note          string              `json:"note"`
		Items         []db.OrderItemInput `json:"items"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "فرمت سفارش نامعتبر است"})
		return
	}
	ord, created, err := s.Store.CreateOrAppendOrder(db.CreateOrderInput{
		ClientOrderID: body.ClientOrderID,
		TableID:       tb.ID,
		Note:          body.Note,
		Items:         body.Items,
	}, 0, "سفارش از بارکد میز", "qr")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if created {
		s.Hub.Broadcast("order.created", map[string]any{
			"order_id":     ord.ID,
			"table_id":     ord.TableID,
			"order_number": ord.OrderNumber,
			"source":       "qr",
		})
		s.Hub.Broadcast("table.updated", map[string]any{"table_id": ord.TableID})
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{"order": ord, "duplicate": !created})
}
