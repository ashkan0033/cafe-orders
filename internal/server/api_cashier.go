package server

import (
	"net/http"

	"cafe-orders/internal/auth"
)

func (s *Server) handleCashierTables(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	tables, err := s.Store.ListTablesWithStatus(false)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای دریافت میزها"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tables": tables})
}

func (s *Server) handleCashierOrders(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	filter := r.URL.Query().Get("filter")
	if filter != "open" && filter != "all" {
		filter = "open"
	}
	orders, err := s.Store.ListOrders(filter)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای دریافت سفارش‌ها"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": orders})
}

func (s *Server) handleCashierPayOrder(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := pathID(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "شناسه نامعتبر است"})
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
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر است"})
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

func (s *Server) handleCashierSummary(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	today, err := s.Store.GetSalesReport("daily", "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای دریافت گزارش صندوق"})
		return
	}
	openOrders, _ := s.Store.ListOrders("open")
	writeJSON(w, http.StatusOK, map[string]any{
		"today":      today,
		"open_count": len(openOrders),
	})
}
