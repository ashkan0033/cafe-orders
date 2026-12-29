package db

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"cafe-orders/internal/auth"
)

// Store wraps the SQLite database connection and serialized write safety.
type Store struct {
	mu      sync.Mutex
	DB      *sql.DB
	DBPath  string
	DataDir string
}

// Open opens (or creates) the SQLite database in dataDir with WAL mode and runs migrations.
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	uploadsDir := filepath.Join(dataDir, "uploads")
	if err := os.MkdirAll(uploadsDir, 0o755); err != nil {
		return nil, fmt.Errorf("create uploads dir: %w", err)
	}
	dbPath := filepath.Join(dataDir, "cafe.db")
	dsn := dbPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)"
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	sqlDB.SetMaxOpenConns(1) // Pure-Go SQLite: serialize writes cleanly
	sqlDB.SetMaxIdleConns(1)

	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	s := &Store{
		DB:      sqlDB,
		DBPath:  dbPath,
		DataDir: dataDir,
	}
	if err := s.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if err := s.ensureSessionSecret(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("session secret: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.DB.Close()
}

func (s *Store) UploadsDir() string {
	return filepath.Join(s.DataDir, "uploads")
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	name       TEXT NOT NULL,
	role       TEXT NOT NULL CHECK (role IN ('admin','waiter','kitchen','cashier')),
	pin_hash   TEXT NOT NULL,
	active     INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS cafe_tables (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	number     INTEGER NOT NULL UNIQUE,
	name       TEXT NOT NULL,
	seats      INTEGER NOT NULL DEFAULT 4,
	active     INTEGER NOT NULL DEFAULT 1,
	sort_order INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS categories (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	name       TEXT NOT NULL,
	sort_order INTEGER NOT NULL DEFAULT 0,
	active     INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS menu_items (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	category_id INTEGER NOT NULL REFERENCES categories(id) ON DELETE RESTRICT,
	name        TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	price       INTEGER NOT NULL CHECK (price >= 0),
	image_file  TEXT NOT NULL DEFAULT '',
	available   INTEGER NOT NULL DEFAULT 1,
	sort_order  INTEGER NOT NULL DEFAULT 0,
	created_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS orders (
	id              INTEGER PRIMARY KEY AUTOINCREMENT,
	client_order_id TEXT NOT NULL UNIQUE,
	order_number    INTEGER NOT NULL,
	table_id        INTEGER NOT NULL REFERENCES cafe_tables(id),
	waiter_id       INTEGER NOT NULL DEFAULT 0,
	waiter_name     TEXT NOT NULL DEFAULT '',
	status          TEXT NOT NULL DEFAULT 'new' CHECK (status IN ('new','preparing','ready','served','cancelled')),
	note            TEXT NOT NULL DEFAULT '',
	subtotal        INTEGER NOT NULL DEFAULT 0,
	discount_type   TEXT NOT NULL DEFAULT 'none' CHECK (discount_type IN ('none','percent','fixed')),
	discount_value  INTEGER NOT NULL DEFAULT 0,
	discount_amount INTEGER NOT NULL DEFAULT 0,
	total           INTEGER NOT NULL DEFAULT 0,
	paid            INTEGER NOT NULL DEFAULT 0,
	payment_method  TEXT NOT NULL DEFAULT '',
	payment_ref     TEXT NOT NULL DEFAULT '',
	paid_at         TEXT NOT NULL DEFAULT '',
	cancel_reason   TEXT NOT NULL DEFAULT '',
	created_at      TEXT NOT NULL,
	updated_at      TEXT NOT NULL,
	status_at       TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS order_batches (
	id              INTEGER PRIMARY KEY AUTOINCREMENT,
	order_id        INTEGER NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
	client_batch_id TEXT NOT NULL UNIQUE,
	created_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS order_items (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	order_id   INTEGER NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
	batch_id   INTEGER NOT NULL REFERENCES order_batches(id) ON DELETE CASCADE,
	item_id    INTEGER NOT NULL,
	name       TEXT NOT NULL,
	unit_price INTEGER NOT NULL,
	quantity   INTEGER NOT NULL CHECK (quantity > 0),
	note       TEXT NOT NULL DEFAULT '',
	line_total INTEGER NOT NULL,
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_orders_status ON orders(status);
CREATE INDEX IF NOT EXISTS idx_orders_table_paid ON orders(table_id, paid, status);
CREATE INDEX IF NOT EXISTS idx_orders_created ON orders(created_at);
CREATE INDEX IF NOT EXISTS idx_order_items_order ON order_items(order_id);
CREATE INDEX IF NOT EXISTS idx_order_items_item ON order_items(item_id);
`
	if _, err := s.DB.Exec(schema); err != nil {
		return err
	}
	// Safe forward migrations for existing DBs
	_, _ = s.DB.Exec(`ALTER TABLE orders ADD COLUMN payment_ref TEXT NOT NULL DEFAULT ''`)
	_, _ = s.DB.Exec(`ALTER TABLE orders ADD COLUMN source TEXT NOT NULL DEFAULT 'waiter'`)
	_, _ = s.DB.Exec(`ALTER TABLE orders ADD COLUMN delivered_by_id INTEGER NOT NULL DEFAULT 0`)
	_, _ = s.DB.Exec(`ALTER TABLE orders ADD COLUMN delivered_by_name TEXT NOT NULL DEFAULT ''`)
	_, _ = s.DB.Exec(`ALTER TABLE orders ADD COLUMN delivered_at TEXT NOT NULL DEFAULT ''`)
	_, _ = s.DB.Exec(`ALTER TABLE cafe_tables ADD COLUMN qr_token TEXT NOT NULL DEFAULT ''`)
	if err := s.migrateUsersRoleConstraint(); err != nil {
		return err
	}
	return s.ensureTableQRTokens()
}

func generateQRToken() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("t%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func (s *Store) ensureTableQRTokens() error {
	rows, err := s.DB.Query(`SELECT id FROM cafe_tables WHERE qr_token = '' OR qr_token IS NULL`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		_, _ = s.DB.Exec(`UPDATE cafe_tables SET qr_token=? WHERE id=?`, generateQRToken(), id)
	}
	return nil
}

func (s *Store) migrateUsersRoleConstraint() error {
	var sqlText string
	err := s.DB.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name='users'`).Scan(&sqlText)
	if err != nil || strings.Contains(sqlText, "'cashier'") {
		return nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmts := []string{
		`CREATE TABLE users_new (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			name       TEXT NOT NULL,
			role       TEXT NOT NULL CHECK (role IN ('admin','waiter','kitchen','cashier')),
			pin_hash   TEXT NOT NULL,
			active     INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL
		)`,
		`INSERT INTO users_new(id,name,role,pin_hash,active,created_at) SELECT id,name,role,pin_hash,active,created_at FROM users`,
		`DROP TABLE users`,
		`ALTER TABLE users_new RENAME TO users`,
	}
	for _, q := range stmts {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func nowISO() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func (s *Store) ensureSessionSecret() error {
	val, err := s.getSettingRaw("session_secret")
	if err == nil && len(val) >= 32 {
		return nil
	}
	secret, err := auth.GenerateSecret()
	if err != nil {
		return err
	}
	return s.setSettingRaw("session_secret", secret)
}

func (s *Store) getSettingRaw(key string) (string, error) {
	var val string
	err := s.DB.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&val)
	return val, err
}

func (s *Store) setSettingRaw(key, val string) error {
	_, err := s.DB.Exec(`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, val)
	return err
}

// GetSettings returns full settings including the internal session secret.
func (s *Store) GetSettings() (Settings, error) {
	st := Settings{
		CafeName:      "کافه",
		LateWarnMin:   10,
		LateCritMin:   15,
		ReceiptFooter: "از حضور گرم شما سپاسگزاریم",
		CurrencyLabel: "تومان",
	}
	rows, err := s.DB.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return st, err
		}
		switch k {
		case "cafe_name":
			st.CafeName = v
		case "logo_file":
			st.LogoFile = v
		case "setup_done":
			st.SetupDone = (v == "1" || v == "true")
		case "late_warn_min":
			var n int
			if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
				st.LateWarnMin = n
			}
		case "late_crit_min":
			var n int
			if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
				st.LateCritMin = n
			}
		case "receipt_footer":
			st.ReceiptFooter = v
		case "currency_label":
			st.CurrencyLabel = v
		case "session_secret":
			st.SessionSecret = v
		}
	}
	return st, rows.Err()
}

// UpdateSettings updates mutable cafe branding/operational settings.
func (s *Store) UpdateSettings(name, logoFile, receiptFooter string, lateWarn, lateCrit int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(name) != "" {
		if err := s.setSettingRaw("cafe_name", strings.TrimSpace(name)); err != nil {
			return err
		}
	}
	if logoFile != "__keep__" {
		if err := s.setSettingRaw("logo_file", logoFile); err != nil {
			return err
		}
	}
	if receiptFooter != "__keep__" {
		if err := s.setSettingRaw("receipt_footer", strings.TrimSpace(receiptFooter)); err != nil {
			return err
		}
	}
	if lateWarn > 0 {
		if err := s.setSettingRaw("late_warn_min", fmt.Sprintf("%d", lateWarn)); err != nil {
			return err
		}
	}
	if lateCrit > 0 {
		if err := s.setSettingRaw("late_crit_min", fmt.Sprintf("%d", lateCrit)); err != nil {
			return err
		}
	}
	return nil
}

// CompleteSetup initializes the cafe in a single transaction on first run.
func (s *Store) CompleteSetup(cafeName, logoFile, adminPIN, waiterPIN, kitchenPIN, cashierPIN string, tableCount int, seedMenu bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.GetSettings()
	if err != nil {
		return err
	}
	if st.SetupDone {
		return errors.New("setup already completed")
	}
	if strings.TrimSpace(cafeName) == "" {
		return errors.New("cafe name is required")
	}
	if tableCount < 1 || tableCount > 100 {
		return errors.New("table count must be between 1 and 100")
	}

	adminHash, err := auth.HashPIN(adminPIN)
	if err != nil {
		return fmt.Errorf("admin PIN: %w", err)
	}
	waiterHash, err := auth.HashPIN(waiterPIN)
	if err != nil {
		return fmt.Errorf("waiter PIN: %w", err)
	}
	kitchenHash, err := auth.HashPIN(kitchenPIN)
	if err != nil {
		return fmt.Errorf("kitchen PIN: %w", err)
	}
	var cashierHash string
	if strings.TrimSpace(cashierPIN) != "" {
		cashierHash, err = auth.HashPIN(cashierPIN)
		if err != nil {
			return fmt.Errorf("cashier PIN: %w", err)
		}
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	now := nowISO()
	for k, v := range map[string]string{
		"cafe_name":      strings.TrimSpace(cafeName),
		"logo_file":      logoFile,
		"setup_done":     "1",
		"late_warn_min":  "10",
		"late_crit_min":  "15",
		"receipt_footer": "از حضور گرم شما سپاسگزاریم",
		"currency_label": "تومان",
	} {
		if _, err := tx.Exec(`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v); err != nil {
			return err
		}
	}

	users := []struct {
		name, role, hash string
	}{
		{"مدیر", auth.RoleAdmin, adminHash},
		{"سالن‌دار ۱", auth.RoleWaiter, waiterHash},
		{"آشپزخانه", auth.RoleKitchen, kitchenHash},
	}
	if cashierHash != "" {
		users = append(users, struct {
			name, role, hash string
		}{"صندوق‌دار ۱", auth.RoleCashier, cashierHash})
	}
	for _, u := range users {
		if _, err := tx.Exec(`INSERT INTO users(name, role, pin_hash, active, created_at) VALUES(?,?,?,1,?)`, u.name, u.role, u.hash, now); err != nil {
			return err
		}
	}

	for i := 1; i <= tableCount; i++ {
		name := fmt.Sprintf("میز %d", i)
		if _, err := tx.Exec(`INSERT INTO cafe_tables(number, name, seats, active, sort_order, qr_token) VALUES(?,?,4,1,?,?)`, i, name, i, generateQRToken()); err != nil {
			return err
		}
	}

	if seedMenu {
		if err := seedStarterMenuTx(tx, now); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// FindUserByPIN checks all active users for the given role (or any role if role=="").
func (s *Store) FindUserByPIN(role, pin string) (*User, error) {
	query := `SELECT id, name, role, pin_hash, active, created_at FROM users WHERE active = 1`
	var args []any
	if role != "" {
		query += ` AND role = ?`
		args = append(args, role)
	}
	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var u User
		var active int
		if err := rows.Scan(&u.ID, &u.Name, &u.Role, &u.PINHash, &active, &u.CreatedAt); err != nil {
			return nil, err
		}
		u.Active = active == 1
		if auth.VerifyPIN(pin, u.PINHash) {
			return &u, nil
		}
	}
	return nil, rows.Err()
}

// ListUsers returns all staff users (without PIN hashes).
func (s *Store) ListUsers() ([]User, error) {
	rows, err := s.DB.Query(`SELECT id, name, role, active, created_at FROM users ORDER BY role, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []User
	for rows.Next() {
		var u User
		var active int
		if err := rows.Scan(&u.ID, &u.Name, &u.Role, &active, &u.CreatedAt); err != nil {
			return nil, err
		}
		u.Active = active == 1
		list = append(list, u)
	}
	return list, rows.Err()
}

func (s *Store) CreateUser(name, role, pin string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var u User
	name = strings.TrimSpace(name)
	if name == "" {
		return u, errors.New("name is required")
	}
	if role != auth.RoleAdmin && role != auth.RoleWaiter && role != auth.RoleKitchen && role != auth.RoleCashier {
		return u, errors.New("invalid role")
	}
	hash, err := auth.HashPIN(pin)
	if err != nil {
		return u, err
	}
	now := nowISO()
	res, err := s.DB.Exec(`INSERT INTO users(name, role, pin_hash, active, created_at) VALUES(?,?,?,1,?)`, name, role, hash, now)
	if err != nil {
		return u, err
	}
	id, _ := res.LastInsertId()
	return User{ID: id, Name: name, Role: role, Active: true, CreatedAt: now}, nil
}

func (s *Store) UpdateUser(id int64, name, role, newPIN string, active bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("name is required")
	}
	if role != auth.RoleAdmin && role != auth.RoleWaiter && role != auth.RoleKitchen && role != auth.RoleCashier {
		return errors.New("invalid role")
	}
	act := 0
	if active {
		act = 1
	}
	if strings.TrimSpace(newPIN) != "" {
		hash, err := auth.HashPIN(newPIN)
		if err != nil {
			return err
		}
		_, err = s.DB.Exec(`UPDATE users SET name=?, role=?, pin_hash=?, active=? WHERE id=?`, name, role, hash, act, id)
		return err
	}
	_, err := s.DB.Exec(`UPDATE users SET name=?, role=?, active=? WHERE id=?`, name, role, act, id)
	return err
}

// UpdateUserPIN changes only a user's PIN hash.
func (s *Store) UpdateUserPIN(id int64, newPIN string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	hash, err := auth.HashPIN(newPIN)
	if err != nil {
		return err
	}
	res, err := s.DB.Exec(`UPDATE users SET pin_hash=? WHERE id=?`, hash, id)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return errors.New("user not found")
	}
	return nil
}

// ListActiveWaiters returns active waiter accounts for kitchen handover selection.
func (s *Store) ListActiveWaiters() ([]User, error) {
	rows, err := s.DB.Query(`SELECT id, name, role, active, created_at FROM users WHERE active = 1 AND role IN ('waiter','admin') ORDER BY role DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]User, 0)
	for rows.Next() {
		var u User
		var active int
		if err := rows.Scan(&u.ID, &u.Name, &u.Role, &active, &u.CreatedAt); err != nil {
			return nil, err
		}
		u.Active = active == 1
		list = append(list, u)
	}
	return list, rows.Err()
}

// ListTablesWithStatus returns active tables (or all if includeInactive) enriched with open order info.
func (s *Store) ListTablesWithStatus(includeInactive bool) ([]CafeTable, error) {
	where := `WHERE t.active = 1`
	if includeInactive {
		where = ``
	}
	query := fmt.Sprintf(`
SELECT t.id, t.number, t.name, t.seats, t.active, t.sort_order, t.qr_token,
       o.id, COALESCE(o.total, 0), COALESCE(o.status, ''), COALESCE(o.created_at, ''),
       COALESCE((SELECT SUM(oi.quantity) FROM order_items oi WHERE oi.order_id = o.id), 0)
FROM cafe_tables t
LEFT JOIN orders o ON o.table_id = t.id AND o.paid = 0 AND o.status != 'cancelled'
%s
ORDER BY t.sort_order, t.number
`, where)
	rows, err := s.DB.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]CafeTable, 0)
	for rows.Next() {
		var tb CafeTable
		var active int
		var openID sql.NullInt64
		if err := rows.Scan(&tb.ID, &tb.Number, &tb.Name, &tb.Seats, &active, &tb.SortOrder, &tb.QRToken, &openID, &tb.OpenTotal, &tb.OpenStatus, &tb.OpenStartedAt, &tb.OpenItemCount); err != nil {
			return nil, err
		}
		tb.Active = active == 1
		if openID.Valid {
			v := openID.Int64
			tb.OpenOrderID = &v
		}
		list = append(list, tb)
	}
	return list, rows.Err()
}

// GetTableByQRToken fetches an active table and its open order info by QR token.
func (s *Store) GetTableByQRToken(token string) (*CafeTable, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("table token is required")
	}
	var tb CafeTable
	var active int
	var openID sql.NullInt64
	err := s.DB.QueryRow(`
SELECT t.id, t.number, t.name, t.seats, t.active, t.sort_order, t.qr_token,
       o.id, COALESCE(o.total, 0), COALESCE(o.status, ''), COALESCE(o.created_at, ''),
       COALESCE((SELECT SUM(oi.quantity) FROM order_items oi WHERE oi.order_id = o.id), 0)
FROM cafe_tables t
LEFT JOIN orders o ON o.table_id = t.id AND o.paid = 0 AND o.status != 'cancelled'
WHERE t.qr_token = ? AND t.active = 1
LIMIT 1
`, token).Scan(&tb.ID, &tb.Number, &tb.Name, &tb.Seats, &active, &tb.SortOrder, &tb.QRToken, &openID, &tb.OpenTotal, &tb.OpenStatus, &tb.OpenStartedAt, &tb.OpenItemCount)
	if err != nil {
		return nil, err
	}
	tb.Active = active == 1
	if openID.Valid {
		v := openID.Int64
		tb.OpenOrderID = &v
	}
	return &tb, nil
}

func (s *Store) CreateTable(number int, name string, seats int) (CafeTable, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if number <= 0 {
		return CafeTable{}, errors.New("table number must be positive")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("میز %d", number)
	}
	if seats <= 0 {
		seats = 4
	}
	tok := generateQRToken()
	res, err := s.DB.Exec(`INSERT INTO cafe_tables(number, name, seats, active, sort_order, qr_token) VALUES(?,?,?,1,?,?)`, number, name, seats, number, tok)
	if err != nil {
		return CafeTable{}, err
	}
	id, _ := res.LastInsertId()
	return CafeTable{ID: id, Number: number, Name: name, Seats: seats, Active: true, SortOrder: number, QRToken: tok}, nil
}

func (s *Store) UpdateTable(id int64, number int, name string, seats int, active bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if number <= 0 {
		return errors.New("table number must be positive")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("میز %d", number)
	}
	if seats <= 0 {
		seats = 4
	}
	act := 0
	if active {
		act = 1
	}
	_, err := s.DB.Exec(`UPDATE cafe_tables SET number=?, name=?, seats=?, active=?, sort_order=? WHERE id=?`, number, name, seats, act, number, id)
	return err
}

func (s *Store) ListCategories(includeInactive bool) ([]Category, error) {
	where := `WHERE active = 1`
	if includeInactive {
		where = ``
	}
	rows, err := s.DB.Query(`SELECT id, name, sort_order, active FROM categories ` + where + ` ORDER BY sort_order, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]Category, 0)
	for rows.Next() {
		var c Category
		var active int
		if err := rows.Scan(&c.ID, &c.Name, &c.SortOrder, &active); err != nil {
			return nil, err
		}
		c.Active = active == 1
		list = append(list, c)
	}
	return list, rows.Err()
}

func (s *Store) CreateCategory(name string, sortOrder int) (Category, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name = strings.TrimSpace(name)
	if name == "" {
		return Category{}, errors.New("category name is required")
	}
	res, err := s.DB.Exec(`INSERT INTO categories(name, sort_order, active) VALUES(?,?,1)`, name, sortOrder)
	if err != nil {
		return Category{}, err
	}
	id, _ := res.LastInsertId()
	return Category{ID: id, Name: name, SortOrder: sortOrder, Active: true}, nil
}

func (s *Store) UpdateCategory(id int64, name string, sortOrder int, active bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("category name is required")
	}
	act := 0
	if active {
		act = 1
	}
	_, err := s.DB.Exec(`UPDATE categories SET name=?, sort_order=?, active=? WHERE id=?`, name, sortOrder, act, id)
	return err
}

func (s *Store) ListMenuItems(onlyAvailable bool) ([]MenuItem, error) {
	where := ``
	if onlyAvailable {
		where = `WHERE m.available = 1 AND c.active = 1`
	}
	query := fmt.Sprintf(`
SELECT m.id, m.category_id, c.name, m.name, m.description, m.price, m.image_file, m.available, m.sort_order, m.created_at
FROM menu_items m
JOIN categories c ON c.id = m.category_id
%s
ORDER BY c.sort_order, m.sort_order, m.id
`, where)
	rows, err := s.DB.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]MenuItem, 0)
	for rows.Next() {
		var it MenuItem
		var avail int
		if err := rows.Scan(&it.ID, &it.CategoryID, &it.CategoryName, &it.Name, &it.Description, &it.Price, &it.ImageFile, &avail, &it.SortOrder, &it.CreatedAt); err != nil {
			return nil, err
		}
		it.Available = avail == 1
		list = append(list, it)
	}
	return list, rows.Err()
}

func (s *Store) CreateMenuItem(it MenuItem) (MenuItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it.Name = strings.TrimSpace(it.Name)
	if it.Name == "" {
		return MenuItem{}, errors.New("item name is required")
	}
	if it.Price < 0 {
		return MenuItem{}, errors.New("price must be non-negative")
	}
	if it.CategoryID <= 0 {
		return MenuItem{}, errors.New("category is required")
	}
	now := nowISO()
	avail := 0
	if it.Available {
		avail = 1
	}
	res, err := s.DB.Exec(
		`INSERT INTO menu_items(category_id, name, description, price, image_file, available, sort_order, created_at) VALUES(?,?,?,?,?,?,?,?)`,
		it.CategoryID, it.Name, strings.TrimSpace(it.Description), it.Price, it.ImageFile, avail, it.SortOrder, now,
	)
	if err != nil {
		return MenuItem{}, err
	}
	it.ID, _ = res.LastInsertId()
	it.CreatedAt = now
	return it, nil
}

func (s *Store) UpdateMenuItem(it MenuItem, keepImage bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	it.Name = strings.TrimSpace(it.Name)
	if it.Name == "" {
		return errors.New("item name is required")
	}
	if it.Price < 0 {
		return errors.New("price must be non-negative")
	}
	avail := 0
	if it.Available {
		avail = 1
	}
	if keepImage {
		_, err := s.DB.Exec(
			`UPDATE menu_items SET category_id=?, name=?, description=?, price=?, available=?, sort_order=? WHERE id=?`,
			it.CategoryID, it.Name, strings.TrimSpace(it.Description), it.Price, avail, it.SortOrder, it.ID,
		)
		return err
	}
	_, err := s.DB.Exec(
		`UPDATE menu_items SET category_id=?, name=?, description=?, price=?, image_file=?, available=?, sort_order=? WHERE id=?`,
		it.CategoryID, it.Name, strings.TrimSpace(it.Description), it.Price, it.ImageFile, avail, it.SortOrder, it.ID,
	)
	return err
}

func (s *Store) SetMenuItemAvailability(id int64, available bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	avail := 0
	if available {
		avail = 1
	}
	_, err := s.DB.Exec(`UPDATE menu_items SET available=? WHERE id=?`, avail, id)
	return err
}

func (s *Store) DeleteMenuItem(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.DB.Exec(`DELETE FROM menu_items WHERE id=?`, id)
	return err
}

// CreateOrderInput represents a new order or an append-to-open-table submission.
type OrderItemInput struct {
	ItemID   int64  `json:"item_id"`
	Quantity int    `json:"quantity"`
	Note     string `json:"note"`
}

type CreateOrderInput struct {
	ClientOrderID string           `json:"client_order_id"`
	TableID       int64            `json:"table_id"`
	Note          string           `json:"note"`
	Items         []OrderItemInput `json:"items"`
}

// CreateOrAppendOrder creates a new order for a table, OR appends items to an existing open order
// for that table. Strictly idempotent by ClientOrderID (batch id).
// Returns (order, createdNewBatch, error).
func (s *Store) CreateOrAppendOrder(in CreateOrderInput, waiterID int64, waiterName string, source ...string) (*Order, bool, error) {
	src := "waiter"
	if len(source) > 0 && strings.TrimSpace(source[0]) != "" {
		src = strings.TrimSpace(source[0])
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	in.ClientOrderID = strings.TrimSpace(in.ClientOrderID)
	if in.ClientOrderID == "" {
		return nil, false, errors.New("client_order_id is required")
	}
	if in.TableID <= 0 {
		return nil, false, errors.New("table_id is required")
	}
	if len(in.Items) == 0 {
		return nil, false, errors.New("order must contain at least one item")
	}

	// Idempotency check: if batch already processed, return the order without duplicating.
	var existingOrderID int64
	err := s.DB.QueryRow(`SELECT order_id FROM order_batches WHERE client_batch_id = ?`, in.ClientOrderID).Scan(&existingOrderID)
	if err == nil {
		ord, gErr := s.getOrderByIDLocked(existingOrderID)
		return ord, false, gErr
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()

	// Verify table exists
	var tableActive int
	err = tx.QueryRow(`SELECT active FROM cafe_tables WHERE id = ?`, in.TableID).Scan(&tableActive)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, errors.New("table not found")
		}
		return nil, false, err
	}
	if tableActive != 1 {
		return nil, false, errors.New("table is inactive")
	}

	// Validate menu items & compute authoritative unit prices server-side
	type resolvedItem struct {
		id    int64
		name  string
		price int64
		qty   int
		note  string
	}
	resolved := make([]resolvedItem, 0, len(in.Items))
	for _, it := range in.Items {
		if it.Quantity <= 0 || it.Quantity > 99 {
			return nil, false, errors.New("invalid item quantity")
		}
		var name string
		var price int64
		var avail int
		err := tx.QueryRow(`SELECT name, price, available FROM menu_items WHERE id = ?`, it.ItemID).Scan(&name, &price, &avail)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, false, fmt.Errorf("menu item %d not found", it.ItemID)
			}
			return nil, false, err
		}
		if avail != 1 {
			return nil, false, fmt.Errorf("item %q is currently unavailable", name)
		}
		resolved = append(resolved, resolvedItem{
			id:    it.ItemID,
			name:  name,
			price: price,
			qty:   it.Quantity,
			note:  strings.TrimSpace(it.Note),
		})
	}

	now := nowISO()
	var orderID int64
	err = tx.QueryRow(`SELECT id FROM orders WHERE table_id = ? AND paid = 0 AND status != 'cancelled' ORDER BY id DESC LIMIT 1`, in.TableID).Scan(&orderID)
	if errors.Is(err, sql.ErrNoRows) {
		// Next daily order number
		todayPrefix := time.Now().Format("2006-01-02")
		var maxNum int
		_ = tx.QueryRow(`SELECT COALESCE(MAX(order_number), 0) FROM orders WHERE substr(created_at, 1, 10) = ?`, todayPrefix).Scan(&maxNum)
		orderNum := maxNum + 1

		res, err := tx.Exec(`
INSERT INTO orders(client_order_id, order_number, table_id, waiter_id, waiter_name, source, status, note, created_at, updated_at, status_at)
VALUES(?,?,?,?,?,?,'new',?,?,?,?)
`, in.ClientOrderID, orderNum, in.TableID, waiterID, waiterName, src, strings.TrimSpace(in.Note), now, now, now)
		if err != nil {
			return nil, false, err
		}
		orderID, _ = res.LastInsertId()
	} else if err != nil {
		return nil, false, err
	} else {
		// Appending to an open table: move status back to 'new' so kitchen sees fresh items, keep existing note + append if provided
		if strings.TrimSpace(in.Note) != "" {
			_, err = tx.Exec(`UPDATE orders SET status='new', note=CASE WHEN note='' THEN ? ELSE note || ' | ' || ? END, updated_at=?, status_at=? WHERE id=?`,
				strings.TrimSpace(in.Note), strings.TrimSpace(in.Note), now, now, orderID)
		} else {
			_, err = tx.Exec(`UPDATE orders SET status='new', updated_at=?, status_at=? WHERE id=?`, now, now, orderID)
		}
		if err != nil {
			return nil, false, err
		}
	}

	batchRes, err := tx.Exec(`INSERT INTO order_batches(order_id, client_batch_id, created_at) VALUES(?,?,?)`, orderID, in.ClientOrderID, now)
	if err != nil {
		return nil, false, err
	}
	batchID, _ := batchRes.LastInsertId()

	for _, r := range resolved {
		lineTotal := r.price * int64(r.qty)
		if _, err := tx.Exec(`
INSERT INTO order_items(order_id, batch_id, item_id, name, unit_price, quantity, note, line_total, created_at)
VALUES(?,?,?,?,?,?,?,?,?)
`, orderID, batchID, r.id, r.name, r.price, r.qty, r.note, lineTotal, now); err != nil {
			return nil, false, err
		}
	}

	if err := recalculateOrderTotalsTx(tx, orderID); err != nil {
		return nil, false, err
	}

	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	ord, err := s.getOrderByIDLocked(orderID)
	return ord, true, err
}

func recalculateOrderTotalsTx(tx *sql.Tx, orderID int64) error {
	var subtotal int64
	if err := tx.QueryRow(`SELECT COALESCE(SUM(line_total), 0) FROM order_items WHERE order_id = ?`, orderID).Scan(&subtotal); err != nil {
		return err
	}
	var discType string
	var discVal int64
	if err := tx.QueryRow(`SELECT discount_type, discount_value FROM orders WHERE id = ?`, orderID).Scan(&discType, &discVal); err != nil {
		return err
	}
	discAmt := ComputeDiscount(subtotal, discType, discVal)
	total := subtotal - discAmt
	_, err := tx.Exec(`UPDATE orders SET subtotal=?, discount_amount=?, total=?, updated_at=? WHERE id=?`, subtotal, discAmt, total, nowISO(), orderID)
	return err
}

// GetOrderByID fetches an order with its items.
func (s *Store) GetOrderByID(id int64) (*Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getOrderByIDLocked(id)
}

func (s *Store) getOrderByIDLocked(id int64) (*Order, error) {
	var o Order
	var paid int
	err := s.DB.QueryRow(`
SELECT o.id, o.client_order_id, o.order_number, o.table_id, t.name, t.number,
       o.waiter_id, o.waiter_name, o.source, o.delivered_by_id, o.delivered_by_name, o.delivered_at,
       o.status, o.note,
       o.subtotal, o.discount_type, o.discount_value, o.discount_amount, o.total,
       o.paid, o.payment_method, o.payment_ref, o.paid_at, o.cancel_reason,
       o.created_at, o.updated_at, o.status_at
FROM orders o
JOIN cafe_tables t ON t.id = o.table_id
WHERE o.id = ?
`, id).Scan(
		&o.ID, &o.ClientOrderID, &o.OrderNumber, &o.TableID, &o.TableName, &o.TableNumber,
		&o.WaiterID, &o.WaiterName, &o.Source, &o.DeliveredByID, &o.DeliveredByName, &o.DeliveredAt,
		&o.Status, &o.Note,
		&o.Subtotal, &o.DiscountType, &o.DiscountValue, &o.DiscountAmount, &o.Total,
		&paid, &o.PaymentMethod, &o.PaymentRef, &o.PaidAt, &o.CancelReason,
		&o.CreatedAt, &o.UpdatedAt, &o.StatusAt,
	)
	if err != nil {
		return nil, err
	}
	o.Paid = paid == 1
	items, err := s.getOrderItemsLocked(o.ID)
	if err != nil {
		return nil, err
	}
	o.Items = items
	return &o, nil
}

func (s *Store) getOrderItemsLocked(orderID int64) ([]OrderItem, error) {
	rows, err := s.DB.Query(`
SELECT id, order_id, batch_id, item_id, name, unit_price, quantity, note, line_total, created_at
FROM order_items WHERE order_id = ? ORDER BY id
`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]OrderItem, 0)
	for rows.Next() {
		var it OrderItem
		if err := rows.Scan(&it.ID, &it.OrderID, &it.BatchID, &it.ItemID, &it.Name, &it.UnitPrice, &it.Quantity, &it.Note, &it.LineTotal, &it.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// ListOrders returns orders matching optional filter.
// filter: "kitchen" (new/preparing/ready), "open" (unpaid & not cancelled), "all" (recent 150).
func (s *Store) ListOrders(filter string) ([]Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var where string
	var orderBy = `o.created_at DESC`
	limit := 150
	switch filter {
	case "kitchen":
		where = `WHERE o.status IN ('new','preparing','ready') AND o.paid = 0`
		orderBy = `o.created_at ASC`
		limit = 100
	case "open":
		where = `WHERE o.paid = 0 AND o.status != 'cancelled'`
		orderBy = `o.updated_at DESC`
		limit = 100
	default:
		where = ``
	}
	query := fmt.Sprintf(`
SELECT o.id, o.client_order_id, o.order_number, o.table_id, t.name, t.number,
       o.waiter_id, o.waiter_name, o.source, o.delivered_by_id, o.delivered_by_name, o.delivered_at,
       o.status, o.note,
       o.subtotal, o.discount_type, o.discount_value, o.discount_amount, o.total,
       o.paid, o.payment_method, o.payment_ref, o.paid_at, o.cancel_reason,
       o.created_at, o.updated_at, o.status_at
FROM orders o
JOIN cafe_tables t ON t.id = o.table_id
%s
ORDER BY %s
LIMIT %d
`, where, orderBy, limit)
	rows, err := s.DB.Query(query)
	if err != nil {
		return nil, err
	}
	orders := make([]Order, 0)
	for rows.Next() {
		var o Order
		var paid int
		if err := rows.Scan(
			&o.ID, &o.ClientOrderID, &o.OrderNumber, &o.TableID, &o.TableName, &o.TableNumber,
			&o.WaiterID, &o.WaiterName, &o.Source, &o.DeliveredByID, &o.DeliveredByName, &o.DeliveredAt,
			&o.Status, &o.Note,
			&o.Subtotal, &o.DiscountType, &o.DiscountValue, &o.DiscountAmount, &o.Total,
			&paid, &o.PaymentMethod, &o.PaymentRef, &o.PaidAt, &o.CancelReason,
			&o.CreatedAt, &o.UpdatedAt, &o.StatusAt,
		); err != nil {
			rows.Close()
			return nil, err
		}
		o.Paid = paid == 1
		orders = append(orders, o)
	}
	rows.Close()

	for i := range orders {
		items, err := s.getOrderItemsLocked(orders[i].ID)
		if err != nil {
			return nil, err
		}
		orders[i].Items = items
	}
	return orders, nil
}

// UpdateOrderStatus transitions an order status and optionally records which waiter took delivery.
func (s *Store) UpdateOrderStatus(id int64, status string, deliveredByID int64, deliveredByName string) (*Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch status {
	case StatusNew, StatusPreparing, StatusReady, StatusServed:
	default:
		return nil, errors.New("invalid status")
	}
	now := nowISO()
	var res sql.Result
	var err error
	if status == StatusServed && (deliveredByID > 0 || strings.TrimSpace(deliveredByName) != "") {
		res, err = s.DB.Exec(
			`UPDATE orders SET status=?, delivered_by_id=?, delivered_by_name=?, delivered_at=?, updated_at=?, status_at=? WHERE id=? AND status != 'cancelled'`,
			status, deliveredByID, strings.TrimSpace(deliveredByName), now, now, now, id,
		)
	} else {
		res, err = s.DB.Exec(
			`UPDATE orders SET status=?, updated_at=?, status_at=? WHERE id=? AND status != 'cancelled'`,
			status, now, now, id,
		)
	}
	if err != nil {
		return nil, err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return nil, errors.New("order not found or cancelled")
	}
	return s.getOrderByIDLocked(id)
}

// CancelOrder cancels an unpaid order with an optional reason.
func (s *Store) CancelOrder(id int64, reason string) (*Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var paid int
	var status string
	if err := s.DB.QueryRow(`SELECT paid, status FROM orders WHERE id=?`, id).Scan(&paid, &status); err != nil {
		return nil, err
	}
	if paid == 1 {
		return nil, errors.New("cannot cancel a paid order")
	}
	if status == StatusCancelled {
		return s.getOrderByIDLocked(id)
	}
	now := nowISO()
	_, err := s.DB.Exec(`UPDATE orders SET status='cancelled', cancel_reason=?, updated_at=?, status_at=? WHERE id=?`, strings.TrimSpace(reason), now, now, id)
	if err != nil {
		return nil, err
	}
	return s.getOrderByIDLocked(id)
}

// ApplyDiscountAndPay applies an optional discount and optionally marks an order as paid.
func (s *Store) ApplyDiscountAndPay(id int64, discountType string, discountValue int64, markPaid bool, paymentMethod string, paymentRef ...string) (*Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if discountType == "" {
		discountType = DiscountNone
	}
	if discountType != DiscountNone && discountType != DiscountPercent && discountType != DiscountFixed {
		return nil, errors.New("invalid discount type")
	}
	if discountValue < 0 {
		return nil, errors.New("discount value must be non-negative")
	}
	if markPaid && paymentMethod != PayCash && paymentMethod != PayPos && paymentMethod != PayTransfer && paymentMethod != PayCard && paymentMethod != PayMixed {
		return nil, errors.New("invalid payment method")
	}
	ref := ""
	if len(paymentRef) > 0 {
		ref = strings.TrimSpace(paymentRef[0])
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var status string
	if err := tx.QueryRow(`SELECT status FROM orders WHERE id=?`, id).Scan(&status); err != nil {
		return nil, err
	}
	if status == StatusCancelled {
		return nil, errors.New("cannot pay a cancelled order")
	}

	if _, err := tx.Exec(`UPDATE orders SET discount_type=?, discount_value=? WHERE id=?`, discountType, discountValue, id); err != nil {
		return nil, err
	}
	if err := recalculateOrderTotalsTx(tx, id); err != nil {
		return nil, err
	}

	if markPaid {
		now := nowISO()
		if _, err := tx.Exec(`UPDATE orders SET paid=1, payment_method=?, payment_ref=?, paid_at=?, status=CASE WHEN status='new' OR status='preparing' OR status='ready' THEN 'served' ELSE status END, updated_at=? WHERE id=?`, paymentMethod, ref, now, now, id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.getOrderByIDLocked(id)
}

// GetSalesReport computes daily or monthly sales summary and best sellers from paid orders.
// period: "daily" (YYYY-MM-DD) or "monthly" (YYYY-MM).
func (s *Store) GetSalesReport(period string, ref string) (SalesSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if ref == "" {
		if period == "monthly" {
			ref = now.Format("2006-01")
		} else {
			period = "daily"
			ref = now.Format("2006-01-02")
		}
	}
	prefix := ref
	subLen := 10
	if period == "monthly" {
		subLen = 7
	}
	summary := SalesSummary{
		Period:      ref,
		BestSellers: make([]BestSellerStat, 0),
		DailySeries: make([]DailyPoint, 0),
	}

	err := s.DB.QueryRow(fmt.Sprintf(`
SELECT COUNT(*),
       COALESCE(SUM(subtotal), 0),
       COALESCE(SUM(discount_amount), 0),
       COALESCE(SUM(total), 0),
       COALESCE(SUM(CASE WHEN payment_method='cash' THEN total ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN payment_method IN ('card','pos') THEN total ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN payment_method='pos' OR payment_method='card' THEN total ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN payment_method='transfer' THEN total ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN payment_method='mixed' THEN total ELSE 0 END), 0)
FROM orders
WHERE paid = 1 AND status != 'cancelled' AND substr(paid_at, 1, %d) = ?
`, subLen), prefix).Scan(
		&summary.OrderCount, &summary.GrossSales, &summary.DiscountTotal, &summary.NetSales,
		&summary.CashTotal, &summary.CardTotal, &summary.PosTotal, &summary.TransferTotal, &summary.MixedTotal,
	)
	if err != nil {
		return summary, err
	}

	rows, err := s.DB.Query(fmt.Sprintf(`
SELECT oi.item_id, oi.name, SUM(oi.quantity) AS qty, SUM(oi.line_total) AS rev
FROM order_items oi
JOIN orders o ON o.id = oi.order_id
WHERE o.paid = 1 AND o.status != 'cancelled' AND substr(o.paid_at, 1, %d) = ?
GROUP BY oi.item_id, oi.name
ORDER BY qty DESC, rev DESC
LIMIT 12
`, subLen), prefix)
	if err != nil {
		return summary, err
	}
	defer rows.Close()
	for rows.Next() {
		var bs BestSellerStat
		if err := rows.Scan(&bs.ItemID, &bs.Name, &bs.Quantity, &bs.Revenue); err != nil {
			return summary, err
		}
		summary.BestSellers = append(summary.BestSellers, bs)
	}
	if err := rows.Err(); err != nil {
		return summary, err
	}

	if period == "monthly" {
		drows, err := s.DB.Query(`
SELECT substr(paid_at, 1, 10) AS d, COUNT(*), COALESCE(SUM(total), 0)
FROM orders
WHERE paid = 1 AND status != 'cancelled' AND substr(paid_at, 1, 7) = ?
GROUP BY d
ORDER BY d ASC
`, prefix)
		if err != nil {
			return summary, err
		}
		defer drows.Close()
		for drows.Next() {
			var dp DailyPoint
			if err := drows.Scan(&dp.Date, &dp.OrderCount, &dp.NetSales); err != nil {
				return summary, err
			}
			summary.DailySeries = append(summary.DailySeries, dp)
		}
	}
	return summary, nil
}

// BackupToFile writes a clean SQLite backup snapshot using VACUUM INTO.
func (s *Store) BackupToFile(dstPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = os.Remove(dstPath)
	escaped := strings.ReplaceAll(dstPath, "'", "''")
	_, err := s.DB.Exec(fmt.Sprintf(`VACUUM INTO '%s'`, escaped))
	return err
}

// RestoreFromFile replaces the live database with a verified backup SQLite file.
func (s *Store) RestoreFromFile(srcPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Validate the uploaded file is a readable SQLite database containing orders & settings tables.
	testDB, err := sql.Open("sqlite", srcPath+"?_pragma=busy_timeout(3000)")
	if err != nil {
		return fmt.Errorf("invalid sqlite file: %w", err)
	}
	var cnt int
	if err := testDB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('settings','orders','menu_items')`).Scan(&cnt); err != nil {
		_ = testDB.Close()
		return fmt.Errorf("corrupt or incompatible backup: %w", err)
	}
	_ = testDB.Close()
	if cnt < 3 {
		return errors.New("backup file is missing required cafe tables")
	}

	if err := s.DB.Close(); err != nil {
		return err
	}
	_ = os.Remove(s.DBPath + "-wal")
	_ = os.Remove(s.DBPath + "-shm")

	data, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}
	if err := os.WriteFile(s.DBPath, data, 0o644); err != nil {
		return err
	}

	dsn := s.DBPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)"
	newDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	newDB.SetMaxOpenConns(1)
	newDB.SetMaxIdleConns(1)
	s.DB = newDB
	return s.migrate()
}
