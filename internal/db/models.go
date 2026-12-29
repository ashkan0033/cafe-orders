package db

// All monetary values are integer Toman (int64).

type Settings struct {
	CafeName       string `json:"cafe_name"`
	LogoFile       string `json:"logo_file"`
	SetupDone      bool   `json:"setup_done"`
	LateWarnMin    int    `json:"late_warn_min"`
	LateCritMin    int    `json:"late_crit_min"`
	ReceiptFooter  string `json:"receipt_footer"`
	CurrencyLabel  string `json:"currency_label"`
	SessionSecret  string `json:"-"`
}

type User struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Role      string `json:"role"` // admin, waiter, kitchen
	PINHash   string `json:"-"`
	Active    bool   `json:"active"`
	CreatedAt string `json:"created_at"`
}

type CafeTable struct {
	ID            int64  `json:"id"`
	Number        int    `json:"number"`
	Name          string `json:"name"`
	Seats         int    `json:"seats"`
	Active        bool   `json:"active"`
	SortOrder     int    `json:"sort_order"`
	QRToken       string `json:"qr_token"`
	OpenOrderID   *int64 `json:"open_order_id,omitempty"`
	OpenTotal     int64  `json:"open_total"`
	OpenStatus    string `json:"open_status,omitempty"`
	OpenStartedAt string `json:"open_started_at,omitempty"`
	OpenItemCount int    `json:"open_item_count"`
}

type Category struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
	Active    bool   `json:"active"`
}

type MenuItem struct {
	ID           int64  `json:"id"`
	CategoryID   int64  `json:"category_id"`
	CategoryName string `json:"category_name,omitempty"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	Price        int64  `json:"price"` // Toman integer
	ImageFile    string `json:"image_file"`
	Available    bool   `json:"available"`
	SortOrder    int    `json:"sort_order"`
	CreatedAt    string `json:"created_at"`
}

type OrderItem struct {
	ID        int64  `json:"id"`
	OrderID   int64  `json:"order_id"`
	BatchID   int64  `json:"batch_id"`
	ItemID    int64  `json:"item_id"`
	Name      string `json:"name"`
	UnitPrice int64  `json:"unit_price"` // Snapshot price in Toman
	Quantity  int    `json:"quantity"`
	Note      string `json:"note"`
	LineTotal int64  `json:"line_total"`
	CreatedAt string `json:"created_at"`
}

type Order struct {
	ID             int64       `json:"id"`
	ClientOrderID  string      `json:"client_order_id"`
	OrderNumber    int         `json:"order_number"`
	TableID        int64       `json:"table_id"`
	TableName      string      `json:"table_name"`
	TableNumber    int         `json:"table_number"`
	WaiterID        int64       `json:"waiter_id"`
	WaiterName      string      `json:"waiter_name"`
	Source          string      `json:"source"` // waiter, qr
	DeliveredByID   int64       `json:"delivered_by_id,omitempty"`
	DeliveredByName string      `json:"delivered_by_name,omitempty"`
	DeliveredAt     string      `json:"delivered_at,omitempty"`
	Status          string      `json:"status"` // new, preparing, ready, served, cancelled
	Note           string      `json:"note"`
	Subtotal       int64       `json:"subtotal"`       // Toman integer
	DiscountType   string      `json:"discount_type"`  // none, percent, fixed
	DiscountValue  int64       `json:"discount_value"` // percent (0-100) or Toman
	DiscountAmount int64       `json:"discount_amount"`
	Total          int64       `json:"total"`          // Toman integer
	Paid           bool        `json:"paid"`
	PaymentMethod  string      `json:"payment_method"` // "", cash, pos, transfer, card, mixed
	PaymentRef     string      `json:"payment_ref,omitempty"`
	PaidAt         string      `json:"paid_at,omitempty"`
	CancelReason   string      `json:"cancel_reason,omitempty"`
	CreatedAt      string      `json:"created_at"`
	UpdatedAt      string      `json:"updated_at"`
	StatusAt       string      `json:"status_at"`
	Items          []OrderItem `json:"items"`
}

type SalesSummary struct {
	Period        string           `json:"period"`
	OrderCount    int              `json:"order_count"`
	GrossSales    int64            `json:"gross_sales"`
	DiscountTotal int64            `json:"discount_total"`
	NetSales      int64            `json:"net_sales"`
	CashTotal     int64            `json:"cash_total"`
	CardTotal     int64            `json:"card_total"`     // legacy card + pos
	PosTotal      int64            `json:"pos_total"`
	TransferTotal int64            `json:"transfer_total"`
	MixedTotal    int64            `json:"mixed_total"`
	BestSellers   []BestSellerStat `json:"best_sellers"`
	DailySeries   []DailyPoint     `json:"daily_series,omitempty"`
}

type BestSellerStat struct {
	ItemID   int64  `json:"item_id"`
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
	Revenue  int64  `json:"revenue"`
}

type DailyPoint struct {
	Date       string `json:"date"`
	OrderCount int    `json:"order_count"`
	NetSales   int64  `json:"net_sales"`
}

// Order statuses
const (
	StatusNew       = "new"
	StatusPreparing = "preparing"
	StatusReady     = "ready"
	StatusServed    = "served"
	StatusCancelled = "cancelled"
)

// Payment methods
const (
	PayCash     = "cash"
	PayPos      = "pos"
	PayTransfer = "transfer"
	PayCard     = "card" // legacy alias for POS
	PayMixed    = "mixed"
)

// Discount types
const (
	DiscountNone    = "none"
	DiscountPercent = "percent"
	DiscountFixed   = "fixed"
)

// ComputeDiscount calculates a clamped integer Toman discount amount.
func ComputeDiscount(subtotal int64, discountType string, discountValue int64) int64 {
	if subtotal <= 0 || discountValue <= 0 {
		return 0
	}
	var amount int64
	switch discountType {
	case DiscountPercent:
		if discountValue > 100 {
			discountValue = 100
		}
		amount = (subtotal * discountValue) / 100
	case DiscountFixed:
		amount = discountValue
	default:
		return 0
	}
	if amount > subtotal {
		amount = subtotal
	}
	if amount < 0 {
		amount = 0
	}
	return amount
}
