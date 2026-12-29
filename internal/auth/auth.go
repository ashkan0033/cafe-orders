package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	CookieName       = "cafe_session"
	pbkdf2Iterations = 100000
	pbkdf2KeyLen     = 32
	saltLen          = 16
	MaxPinAttempts   = 5
	LockoutDuration  = 5 * time.Minute
	SessionDuration  = 14 * 24 * time.Hour
)

const (
	RoleAdmin   = "admin"
	RoleWaiter  = "waiter"
	RoleKitchen = "kitchen"
	RoleCashier = "cashier"
)

// Session represents an authenticated user session encoded in an HMAC-signed cookie.
type Session struct {
	UserID   int64  `json:"uid"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	IssuedAt int64  `json:"iat"`
	ExpireAt int64  `json:"exp"`
}

// HashPIN hashes a PIN string using PBKDF2-HMAC-SHA256 with a random salt.
// Format: pbkdf2$sha256$<iterations>$<salt_hex>$<hash_hex>
func HashPIN(pin string) (string, error) {
	pin = strings.TrimSpace(pin)
	if len(pin) < 4 {
		return "", errors.New("PIN must be at least 4 characters")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	dk := pbkdf2SHA256([]byte(pin), salt, pbkdf2Iterations, pbkdf2KeyLen)
	return fmt.Sprintf("pbkdf2$sha256$%d$%s$%s", pbkdf2Iterations, hex.EncodeToString(salt), hex.EncodeToString(dk)), nil
}

// VerifyPIN verifies a plaintext PIN against an encoded PBKDF2-HMAC-SHA256 hash.
func VerifyPIN(pin, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 5 || parts[0] != "pbkdf2" || parts[1] != "sha256" {
		return false
	}
	iters, err := strconv.Atoi(parts[2])
	if err != nil || iters < 1000 || iters > 1000000 {
		return false
	}
	salt, err := hex.DecodeString(parts[3])
	if err != nil || len(salt) == 0 {
		return false
	}
	expected, err := hex.DecodeString(parts[4])
	if err != nil || len(expected) == 0 {
		return false
	}
	actual := pbkdf2SHA256([]byte(strings.TrimSpace(pin)), salt, iters, len(expected))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// pbkdf2SHA256 implements RFC 2898 PBKDF2 using HMAC-SHA256 from Go stdlib.
func pbkdf2SHA256(password, salt []byte, iter, keyLen int) []byte {
	hashLen := sha256.Size
	numBlocks := (keyLen + hashLen - 1) / hashLen
	var buf [4]byte
	dk := make([]byte, 0, numBlocks*hashLen)
	U := make([]byte, hashLen)
	T := make([]byte, hashLen)

	for block := 1; block <= numBlocks; block++ {
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		binary.BigEndian.PutUint32(buf[:], uint32(block))
		mac.Write(buf[:])
		sum := mac.Sum(nil)
		copy(U, sum)
		copy(T, sum)

		for n := 2; n <= iter; n++ {
			mac.Reset()
			mac.Write(U)
			U = mac.Sum(U[:0])
			for i := range T {
				T[i] ^= U[i]
			}
		}
		dk = append(dk, T...)
	}
	return dk[:keyLen]
}

// GenerateSecret returns a cryptographically random 32-byte secret encoded as hex.
func GenerateSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// SignSession creates a signed session token.
func SignSession(secret string, s Session) (string, error) {
	now := time.Now().Unix()
	if s.IssuedAt == 0 {
		s.IssuedAt = now
	}
	if s.ExpireAt == 0 {
		s.ExpireAt = now + int64(SessionDuration.Seconds())
	}
	payload, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	encPayload := base64.RawURLEncoding.EncodeToString(payload)
	sig := computeMAC(secret, encPayload)
	return encPayload + "." + sig, nil
}

// ParseSession validates a signed session token and returns the session if valid.
func ParseSession(secret, token string) (*Session, bool) {
	if secret == "" || token == "" {
		return nil, false
	}
	dot := strings.IndexByte(token, '.')
	if dot <= 0 || dot >= len(token)-1 {
		return nil, false
	}
	encPayload := token[:dot]
	sig := token[dot+1:]
	expected := computeMAC(secret, encPayload)
	if subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) != 1 {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(encPayload)
	if err != nil {
		return nil, false
	}
	var s Session
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, false
	}
	if s.ExpireAt < time.Now().Unix() || s.Role == "" {
		return nil, false
	}
	return &s, true
}

func computeMAC(secret, data string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(data))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// SetSessionCookie writes an HttpOnly SameSite=Lax session cookie.
func SetSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(SessionDuration.Seconds()),
	})
}

// ClearSessionCookie clears the session cookie.
func ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// ReadSessionFromRequest reads and verifies the session cookie from an HTTP request.
func ReadSessionFromRequest(r *http.Request, secret string) (*Session, bool) {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return nil, false
	}
	return ParseSession(secret, c.Value)
}

// CanAccess checks whether session role satisfies the required role.
// Admin can access waiter, kitchen, and admin routes.
func CanAccess(sessionRole, requiredRole string) bool {
	if sessionRole == RoleAdmin {
		return true
	}
	return sessionRole == requiredRole
}

type attemptRecord struct {
	fails     int
	lockedEnd time.Time
	lastSeen  time.Time
}

// RateLimiter tracks failed PIN login attempts per key (e.g., IP + role).
type RateLimiter struct {
	mu      sync.Mutex
	records map[string]*attemptRecord
	max     int
	lockFor time.Duration
	nowFn   func() time.Time
}

// NewRateLimiter creates a new PIN attempt rate limiter.
func NewRateLimiter(maxAttempts int, lockFor time.Duration) *RateLimiter {
	if maxAttempts <= 0 {
		maxAttempts = MaxPinAttempts
	}
	if lockFor <= 0 {
		lockFor = LockoutDuration
	}
	return &RateLimiter{
		records: make(map[string]*attemptRecord),
		max:     maxAttempts,
		lockFor: lockFor,
		nowFn:   time.Now,
	}
}

// Check returns whether a login attempt is allowed and remaining lockout seconds if blocked.
func (rl *RateLimiter) Check(key string) (allowed bool, retryAfterSec int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := rl.nowFn()
	rec, ok := rl.records[key]
	if !ok {
		return true, 0
	}
	if now.Before(rec.lockedEnd) {
		rem := int(rec.lockedEnd.Sub(now).Seconds()) + 1
		return false, rem
	}
	if !rec.lockedEnd.IsZero() && now.After(rec.lockedEnd) {
		delete(rl.records, key)
	}
	return true, 0
}

// Fail records a failed attempt and returns whether the key is now locked and remaining seconds.
func (rl *RateLimiter) Fail(key string) (locked bool, retryAfterSec int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := rl.nowFn()
	rec, ok := rl.records[key]
	if !ok {
		rec = &attemptRecord{}
		rl.records[key] = rec
	}
	rec.lastSeen = now
	if now.Before(rec.lockedEnd) {
		rem := int(rec.lockedEnd.Sub(now).Seconds()) + 1
		return true, rem
	}
	rec.fails++
	if rec.fails >= rl.max {
		rec.lockedEnd = now.Add(rl.lockFor)
		rec.fails = 0
		return true, int(rl.lockFor.Seconds())
	}
	return false, 0
}

// Reset clears failed attempts for a key after a successful login.
func (rl *RateLimiter) Reset(key string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	delete(rl.records, key)
}

// RemainingAttempts returns how many tries remain before lockout.
func (rl *RateLimiter) RemainingAttempts(key string) int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	rec, ok := rl.records[key]
	if !ok {
		return rl.max
	}
	if rl.nowFn().Before(rec.lockedEnd) {
		return 0
	}
	rem := rl.max - rec.fails
	if rem < 0 {
		return 0
	}
	return rem
}
