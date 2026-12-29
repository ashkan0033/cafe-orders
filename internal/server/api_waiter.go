package server

import (
	"net/http"

	"cafe-orders/internal/auth"
	"cafe-orders/internal/db"
)

func (s *Server) handleWaiterTables(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	tables, err := s.Store.ListTablesWithStatus(false)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای دریافت میزها"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tables": tables})
}

func (s *Server) handleWaiterMenu(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	cats, err := s.Store.ListCategories(false)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای دریافت دسته‌بندی‌ها"})
		return
	}
	items, err := s.Store.ListMenuItems(true)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای دریافت منو"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"categories": cats, "items": items})
}

func (s *Server) handleWaiterOrders(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	orders, err := s.Store.ListOrders("open")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "خطای دریافت سفارش‌ها"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": orders})
}

func (s *Server) handleCreateOrder(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	var in db.CreateOrderInput
	if err := readJSON(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "فرمت سفارش نامعتبر است"})
		return
	}
	ord, created, err := s.Store.CreateOrAppendOrder(in, sess.UserID, sess.Name)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if created {
		s.Hub.Broadcast("order.created", map[string]any{"order_id": ord.ID, "table_id": ord.TableID, "order_number": ord.OrderNumber})
		s.Hub.Broadcast("table.updated", map[string]any{"table_id": ord.TableID})
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{"order": ord, "duplicate": !created})
}

func (s *Server) handleCancelOrder(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := pathID(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "شناسه نامعتبر است"})
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	_ = readJSON(r, &body)
	ord, err := s.Store.CancelOrder(id, body.Reason)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.Hub.Broadcast("order.updated", map[string]any{"order_id": ord.ID, "status": ord.Status, "table_id": ord.TableID})
	s.Hub.Broadcast("table.updated", map[string]any{"table_id": ord.TableID})
	writeJSON(w, http.StatusOK, map[string]any{"order": ord})
}
