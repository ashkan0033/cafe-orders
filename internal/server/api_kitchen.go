package server

import (
	"net/http"

	"cafe-orders/internal/auth"
)

func (s *Server) handleKitchenOrders(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	orders, err := s.Store.ListOrders("kitchen")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای دریافت سفارش‌های آشپزخانه"})
		return
	}
	st, _ := s.Store.GetSettings()
	writeJSON(w, http.StatusOK, map[string]any{
		"orders":        orders,
		"late_warn_min": st.LateWarnMin,
		"late_crit_min": st.LateCritMin,
	})
}

func (s *Server) handleKitchenWaiters(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	waiters, err := s.Store.ListActiveWaiters()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای دریافت لیست سالن‌دارها"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"waiters": waiters})
}

func (s *Server) handleUpdateOrderStatus(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := pathID(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "شناسه نامعتبر است"})
		return
	}
	var body struct {
		Status          string `json:"status"`
		DeliveredByID   int64  `json:"delivered_by_id"`
		DeliveredByName string `json:"delivered_by_name"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "درخواست نامعتبر است"})
		return
	}
	ord, err := s.Store.UpdateOrderStatus(id, body.Status, body.DeliveredByID, body.DeliveredByName)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.Hub.Broadcast("order.updated", map[string]any{
		"order_id":          ord.ID,
		"status":            ord.Status,
		"table_id":          ord.TableID,
		"delivered_by_name": ord.DeliveredByName,
	})
	s.Hub.Broadcast("table.updated", map[string]any{"table_id": ord.TableID})
	writeJSON(w, http.StatusOK, map[string]any{"order": ord})
}
