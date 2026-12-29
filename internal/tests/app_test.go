package tests

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"cafe-orders/internal/auth"
	"cafe-orders/internal/db"
	"cafe-orders/internal/server"
	"cafe-orders/web"
)

func newTestStore(t *testing.T) (*db.Store, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := db.Open(dir)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.CompleteSetup("کافه تست", "", "1111", "2222", "3333", "4444", 4, true); err != nil {
		t.Fatalf("setup: %v", err)
	}
	return store, dir
}

func TestPINHashingAndRateLimit(t *testing.T) {
	hash, err := auth.HashPIN("4321")
	if err != nil {
		t.Fatalf("hash pin: %v", err)
	}
	if hash == "4321" {
		t.Fatalf("PIN must not be stored in plaintext")
	}
	if !auth.VerifyPIN("4321", hash) {
		t.Fatalf("expected valid PIN to verify")
	}
	if auth.VerifyPIN("9999", hash) {
		t.Fatalf("expected invalid PIN to fail")
	}

	rl := auth.NewRateLimiter(3, 2*time.Minute)
	key := "192.168.1.5|admin"
	for i := 0; i < 2; i++ {
		if locked, _ := rl.Fail(key); locked {
			t.Fatalf("should not lock on attempt %d", i+1)
		}
	}
	if locked, rem := rl.Fail(key); !locked || rem <= 0 {
		t.Fatalf("expected lockout on 3rd failed attempt")
	}
	if allowed, _ := rl.Check(key); allowed {
		t.Fatalf("expected Check to deny while locked")
	}
	rl.Reset(key)
	if allowed, _ := rl.Check(key); !allowed {
		t.Fatalf("expected Check to allow after Reset")
	}
}

func TestOrderTotalsIdempotentRetryAndRestartPersistence(t *testing.T) {
	dir := t.TempDir()
	store, err := db.Open(dir)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := store.CompleteSetup("کافه رز", "", "1234", "5678", "9012", "4444", 5, true); err != nil {
		t.Fatalf("setup: %v", err)
	}

	items, err := store.ListMenuItems(true)
	if err != nil || len(items) < 2 {
		t.Fatalf("expected seeded menu items, got %d err=%v", len(items), err)
	}
	tables, err := store.ListTablesWithStatus(false)
	if err != nil || len(tables) != 5 {
		t.Fatalf("expected 5 tables, got %d err=%v", len(tables), err)
	}

	first := items[0]
	second := items[1]
	expectedSubtotal := first.Price*2 + second.Price*1

	// First submission
	in := db.CreateOrderInput{
		ClientOrderID: "uuid-batch-001",
		TableID:       tables[0].ID,
		Note:          "بدون شکر",
		Items: []db.OrderItemInput{
			{ItemID: first.ID, Quantity: 2, Note: "داغ"},
			{ItemID: second.ID, Quantity: 1},
		},
	}
	ord1, created1, err := store.CreateOrAppendOrder(in, 2, "سالن‌دار ۱")
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if !created1 {
		t.Fatalf("expected new batch to be created")
	}
	if ord1.Subtotal != expectedSubtotal || ord1.Total != expectedSubtotal {
		t.Fatalf("unexpected totals: got subtotal=%d total=%d want=%d", ord1.Subtotal, ord1.Total, expectedSubtotal)
	}

	// Retry with SAME ClientOrderID -> MUST NOT duplicate items or double total
	ordRetry, createdRetry, err := store.CreateOrAppendOrder(in, 2, "سالن‌دار ۱")
	if err != nil {
		t.Fatalf("retry order: %v", err)
	}
	if createdRetry {
		t.Fatalf("expected duplicate retry to NOT create a new batch")
	}
	if ordRetry.ID != ord1.ID || ordRetry.Total != expectedSubtotal || len(ordRetry.Items) != 2 {
		t.Fatalf("duplicate retry mutated order: id=%d total=%d items=%d", ordRetry.ID, ordRetry.Total, len(ordRetry.Items))
	}

	// Add more items to the SAME open table with a NEW ClientOrderID
	in2 := db.CreateOrderInput{
		ClientOrderID: "uuid-batch-002",
		TableID:       tables[0].ID,
		Items: []db.OrderItemInput{
			{ItemID: second.ID, Quantity: 3},
		},
	}
	ord2, created2, err := store.CreateOrAppendOrder(in2, 2, "سالن‌دار ۱")
	if err != nil || !created2 {
		t.Fatalf("append order failed: created=%v err=%v", created2, err)
	}
	expectedAfterAppend := expectedSubtotal + second.Price*3
	if ord2.ID != ord1.ID {
		t.Fatalf("expected append to reuse open table order id %d, got %d", ord1.ID, ord2.ID)
	}
	if ord2.Total != expectedAfterAppend || len(ord2.Items) != 3 {
		t.Fatalf("unexpected appended totals: total=%d want=%d items=%d", ord2.Total, expectedAfterAppend, len(ord2.Items))
	}

	// Apply 10% discount and mark paid by card
	paidOrd, err := store.ApplyDiscountAndPay(ord1.ID, db.DiscountPercent, 10, true, db.PayCard)
	if err != nil {
		t.Fatalf("pay order: %v", err)
	}
	wantDisc := (expectedAfterAppend * 10) / 100
	wantNet := expectedAfterAppend - wantDisc
	if paidOrd.DiscountAmount != wantDisc || paidOrd.Total != wantNet || !paidOrd.Paid {
		t.Fatalf("unexpected discount/pay result: disc=%d total=%d paid=%v (want disc=%d total=%d)",
			paidOrd.DiscountAmount, paidOrd.Total, paidOrd.Paid, wantDisc, wantNet)
	}

	// Simulate server restart: close and reopen SQLite DB
	if err := store.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	reopened, err := db.Open(dir)
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	afterRestart, err := reopened.GetOrderByID(ord1.ID)
	if err != nil {
		t.Fatalf("get order after restart: %v", err)
	}
	if afterRestart.Total != wantNet || !afterRestart.Paid || len(afterRestart.Items) != 3 {
		t.Fatalf("order lost or altered after restart: %+v", afterRestart)
	}

	// Verify sales report reflects paid order
	report, err := reopened.GetSalesReport("daily", "")
	if err != nil {
		t.Fatalf("sales report: %v", err)
	}
	if report.OrderCount != 1 || report.NetSales != wantNet || report.CardTotal != wantNet {
		t.Fatalf("unexpected sales report: %+v", report)
	}
}

func TestPermissionsAndHTTPAPI(t *testing.T) {
	store, _ := newTestStore(t)
	srv := server.New(store, web.Assets, 0)

	// 1. Unauthenticated request to waiter/kitchen/admin must return 401
	for _, ep := range []string{"/api/waiter/tables", "/api/kitchen/orders", "/api/admin/overview"} {
		req := httptest.NewRequest(http.MethodGet, ep, nil)
		rr := httptest.NewRecorder()
		srv.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for unauth %s, got %d", ep, rr.Code)
		}
	}

	// 2. Login as waiter
	loginBody, _ := json.Marshal(map[string]string{"role": "waiter", "pin": "2222"})
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(loginBody))
	rr := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("waiter login failed: %d %s", rr.Code, rr.Body.String())
	}
	waiterCookies := rr.Result().Cookies()

	// Waiter CAN access /api/waiter/tables
	req = httptest.NewRequest(http.MethodGet, "/api/waiter/tables", nil)
	for _, c := range waiterCookies {
		req.AddCookie(c)
	}
	rr = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("waiter should access tables, got %d", rr.Code)
	}

	// Waiter MUST NOT access /api/admin/overview (403)
	req = httptest.NewRequest(http.MethodGet, "/api/admin/overview", nil)
	for _, c := range waiterCookies {
		req.AddCookie(c)
	}
	rr = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("waiter must get 403 on admin endpoint, got %d", rr.Code)
	}

	// Waiter MUST NOT access /api/kitchen/orders (403)
	req = httptest.NewRequest(http.MethodGet, "/api/kitchen/orders", nil)
	for _, c := range waiterCookies {
		req.AddCookie(c)
	}
	rr = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("waiter must get 403 on kitchen endpoint, got %d", rr.Code)
	}

	// 3. Waiter PIN must be rejected on admin login
	badAdmin, _ := json.Marshal(map[string]string{"role": "admin", "pin": "2222"})
	req = httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(badAdmin))
	rr = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("waiter PIN must be rejected for admin login, got %d", rr.Code)
	}

	// 4. Admin login succeeds and can access all roles
	adminBody, _ := json.Marshal(map[string]string{"role": "admin", "pin": "1111"})
	req = httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(adminBody))
	rr = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("admin login failed: %d", rr.Code)
	}
	adminCookies := rr.Result().Cookies()
	for _, ep := range []string{"/api/admin/overview", "/api/waiter/tables", "/api/kitchen/orders"} {
		req = httptest.NewRequest(http.MethodGet, ep, nil)
		for _, c := range adminCookies {
			req.AddCookie(c)
		}
		rr = httptest.NewRecorder()
		srv.Handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("admin should access %s, got %d", ep, rr.Code)
		}
	}
}

func TestAdminBackupRestoreAndCancelRules(t *testing.T) {
	store, _ := newTestStore(t)
	tables, _ := store.ListTablesWithStatus(false)
	items, _ := store.ListMenuItems(true)

	// Create order and cancel before payment -> allowed
	ord, _, err := store.CreateOrAppendOrder(db.CreateOrderInput{
		ClientOrderID: "cancel-test-1",
		TableID:       tables[0].ID,
		Items:         []db.OrderItemInput{{ItemID: items[0].ID, Quantity: 1}},
	}, 2, "سالن‌دار ۱")
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	cancelled, err := store.CancelOrder(ord.ID, "مشتری منصرف شد")
	if err != nil || cancelled.Status != db.StatusCancelled {
		t.Fatalf("cancel order failed: err=%v status=%v", err, cancelled)
	}

	// Create second order, apply fixed discount, pay -> cancelling paid order must fail
	ord2, _, err := store.CreateOrAppendOrder(db.CreateOrderInput{
		ClientOrderID: "fixed-disc-1",
		TableID:       tables[1].ID,
		Items:         []db.OrderItemInput{{ItemID: items[0].ID, Quantity: 2}},
	}, 2, "سالن‌دار ۱")
	if err != nil {
		t.Fatalf("create ord2: %v", err)
	}
	paid, err := store.ApplyDiscountAndPay(ord2.ID, db.DiscountFixed, 20000, true, db.PayCash)
	if err != nil {
		t.Fatalf("pay ord2: %v", err)
	}
	if paid.DiscountAmount != 20000 || paid.Total != (items[0].Price*2-20000) {
		t.Fatalf("fixed discount mismatch: %+v", paid)
	}
	if _, err := store.CancelOrder(ord2.ID, "test"); err == nil {
		t.Fatalf("expected error cancelling already-paid order")
	}

	// Backup and restore round-trip
	backupPath := t.TempDir() + "/backup.db"
	if err := store.BackupToFile(backupPath); err != nil {
		t.Fatalf("backup: %v", err)
	}
	if err := store.RestoreFromFile(backupPath); err != nil {
		t.Fatalf("restore: %v", err)
	}
	// Restore lost paid order check
	after, err := store.GetOrderByID(ord2.ID)
	if err != nil || !after.Paid || after.Total != paid.Total {
		t.Fatalf("restore lost paid order: err=%v ord=%+v", err, after)
	}
}

func TestCashierPaymentMethodsAndPermissions(t *testing.T) {
	store, _ := newTestStore(t)
	srv := server.New(store, web.Assets, 0)
	tables, _ := store.ListTablesWithStatus(false)
	items, _ := store.ListMenuItems(true)

	// Create orders for POS and Card-to-Card transfer
	ordPos, _, err := store.CreateOrAppendOrder(db.CreateOrderInput{
		ClientOrderID: "cashier-pos-1",
		TableID:       tables[0].ID,
		Items:         []db.OrderItemInput{{ItemID: items[0].ID, Quantity: 1}},
	}, 2, "سالن‌دار ۱")
	if err != nil {
		t.Fatalf("create pos order: %v", err)
	}
	ordTr, _, err := store.CreateOrAppendOrder(db.CreateOrderInput{
		ClientOrderID: "cashier-tr-1",
		TableID:       tables[1].ID,
		Items:         []db.OrderItemInput{{ItemID: items[1].ID, Quantity: 2}},
	}, 2, "سالن‌دار ۱")
	if err != nil {
		t.Fatalf("create transfer order: %v", err)
	}

	// Cashier login
	loginBody, _ := json.Marshal(map[string]string{"role": "cashier", "pin": "4444"})
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(loginBody))
	rr := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("cashier login failed: %d %s", rr.Code, rr.Body.String())
	}
	cookies := rr.Result().Cookies()

	// Cashier MUST be denied from admin endpoint
	req = httptest.NewRequest(http.MethodGet, "/api/admin/overview", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rr = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("cashier must get 403 on admin endpoint, got %d", rr.Code)
	}

	// Cashier settles POS order
	payPos, _ := json.Marshal(map[string]any{"discount_type": "none", "discount_value": 0, "mark_paid": true, "payment_method": "pos", "payment_ref": "POS-7788"})
	req = httptest.NewRequest(http.MethodPost, "/api/cashier/orders/"+jsonNumber(ordPos.ID)+"/pay", bytes.NewReader(payPos))
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rr = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("cashier pos settle failed: %d %s", rr.Code, rr.Body.String())
	}

	// Cashier settles transfer order with reference
	payTr, _ := json.Marshal(map[string]any{"discount_type": "none", "discount_value": 0, "mark_paid": true, "payment_method": "transfer", "payment_ref": "6037-9911"})
	req = httptest.NewRequest(http.MethodPost, "/api/cashier/orders/"+jsonNumber(ordTr.ID)+"/pay", bytes.NewReader(payTr))
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rr = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("cashier transfer settle failed: %d %s", rr.Code, rr.Body.String())
	}

	// Verify daily breakdown
	rep, err := store.GetSalesReport("daily", "")
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if rep.PosTotal != items[0].Price || rep.TransferTotal != items[1].Price*2 {
		t.Fatalf("unexpected breakdown: pos=%d (want %d) transfer=%d (want %d)", rep.PosTotal, items[0].Price, rep.TransferTotal, items[1].Price*2)
	}
}

func jsonNumber(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestGuestQRHandoverAndPINChange(t *testing.T) {
	store, _ := newTestStore(t)
	srv := server.New(store, web.Assets, 0)
	tables, _ := store.ListTablesWithStatus(false)
	items, _ := store.ListMenuItems(true)
	tok := tables[0].QRToken
	if tok == "" {
		t.Fatalf("expected table to have generated QR token")
	}

	// 1. Invalid QR token returns 404
	req := httptest.NewRequest(http.MethodGet, "/api/public/table/nonexistent", nil)
	rr := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for invalid table QR, got %d", rr.Code)
	}

	// 2. Guest orders via valid table QR token (no login required)
	guestBody, _ := json.Marshal(map[string]any{
		"client_order_id": "qr-guest-1",
		"note":            "روی میز",
		"items":           []map[string]any{{"item_id": items[0].ID, "quantity": 2}},
	})
	req = httptest.NewRequest(http.MethodPost, "/api/public/table/"+tok+"/orders", bytes.NewReader(guestBody))
	rr = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("guest QR order failed: %d %s", rr.Code, rr.Body.String())
	}
	var qrResp struct {
		Order db.Order `json:"order"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &qrResp)
	if qrResp.Order.Source != "qr" || qrResp.Order.TableID != tables[0].ID {
		t.Fatalf("unexpected guest order metadata: %+v", qrResp.Order)
	}

	// 3. Kitchen marks order served with specific waiter handover
	ord, err := store.UpdateOrderStatus(qrResp.Order.ID, db.StatusServed, 2, "سالن‌دار ۱")
	if err != nil {
		t.Fatalf("handover status update failed: %v", err)
	}
	if ord.DeliveredByID != 2 || ord.DeliveredByName != "سالن‌دار ۱" {
		t.Fatalf("expected handover waiter recorded, got id=%d name=%q", ord.DeliveredByID, ord.DeliveredByName)
	}

	// 4. Admin login, change own PIN, verify old fails and new succeeds
	adminLogin, _ := json.Marshal(map[string]string{"role": "admin", "pin": "1111"})
	req = httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(adminLogin))
	rr = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("admin login failed: %d", rr.Code)
	}
	cookies := rr.Result().Cookies()

	chgBody, _ := json.Marshal(map[string]string{"pin": "9876"})
	req = httptest.NewRequest(http.MethodPost, "/api/admin/change-pin", bytes.NewReader(chgBody))
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rr = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("change admin pin failed: %d %s", rr.Code, rr.Body.String())
	}

	// Old PIN must fail
	oldLogin, _ := json.Marshal(map[string]string{"role": "admin", "pin": "1111"})
	req = httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(oldLogin))
	rr = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected old admin PIN to be rejected, got %d", rr.Code)
	}

	// New PIN must succeed
	newLogin, _ := json.Marshal(map[string]string{"role": "admin", "pin": "9876"})
	req = httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(newLogin))
	rr = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected new admin PIN to succeed, got %d", rr.Code)
	}
}
