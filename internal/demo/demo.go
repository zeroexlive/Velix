// Package demo is isolated demo trading: a SEPARATE demo ledger and a
// SEPARATE matching-engine instance (own book/command log/snapshots)
// from real spot. Demo balances are synthetic, clearly labelled, and
// never withdrawable, transferable or convertible to real balances;
// demo fills never enter real volume/stats, referral commission or
// copy-trading statistics (those read only the real ledger/engine).
// Demo orders match only demo orders because the demo engine's book
// contains only demo orders. Ourbit reference, when shown, is
// reference-only and never an execution input.
package demo

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/zeroexlive/Velix/internal/assets"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/trading"
)

var (
	ErrNotFound   = errors.New("demo: not found")
	ErrValidation = errors.New("demo: validation failed")
	ErrForbidden  = errors.New("demo: forbidden")
)

// VirtualBalance is the configured synthetic starting balance per demo
// account generation. It is demo-only money with no real value.
var VirtualBalance = []struct {
	Asset  string `json:"asset_id"`
	Amount string `json:"amount"` // decimal
}{
	{"USDT", "100000"},
	{"ETH", "10"},
	{"SOL", "100"},
}

// Account is one demo account. OwnerUID is set for customer-scoped
// accounts; guest accounts carry only a hashed guest token. Generation
// increments on reset: each generation is a fresh ledger owner, so a
// reset can never resurrect or mix prior demo balances.
type Account struct {
	ID             string    `json:"id"`
	OwnerUID       string    `json:"owner_uid,omitempty"`
	GuestTokenHash string    `json:"-"`
	Generation     int64     `json:"generation"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// LedgerOwner is the demo-ledger owner UID for the current generation.
// The vx_ prefix satisfies ledger UID validation; the demo_ infix makes
// demo ownership unmistakable in any audit read.
func (a Account) LedgerOwner() string {
	return fmt.Sprintf("vx_demo_%s_g%d", a.ID, a.Generation)
}

func (a Account) Principal() identity.Principal {
	return identity.Principal{ID: a.LedgerOwner(), Realm: identity.RealmCustomer,
		Roles: []string{rbac.RoleCustomer}}
}

type Store interface {
	Ping(ctx context.Context) error
	Put(ctx context.Context, a Account) error
	Get(ctx context.Context, id string) (Account, error)
	ByOwner(ctx context.Context, ownerUID string) (Account, error)
	ByGuestTokenHash(ctx context.Context, hash string) (Account, error)
}

type MemoryStore struct {
	mu sync.Mutex
	m  map[string]Account
}

func NewMemoryStore() *MemoryStore                { return &MemoryStore{m: map[string]Account{}} }
func (s *MemoryStore) Ping(context.Context) error { return nil }
func (s *MemoryStore) Put(_ context.Context, a Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[a.ID] = a
	return nil
}
func (s *MemoryStore) Get(_ context.Context, id string) (Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.m[id]
	if !ok {
		return Account{}, ErrNotFound
	}
	return a, nil
}
func (s *MemoryStore) ByOwner(_ context.Context, ownerUID string) (Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.m {
		if a.OwnerUID == ownerUID && ownerUID != "" {
			return a, nil
		}
	}
	return Account{}, ErrNotFound
}
func (s *MemoryStore) ByGuestTokenHash(_ context.Context, hash string) (Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.m {
		if a.GuestTokenHash == hash && hash != "" {
			return a, nil
		}
	}
	return Account{}, ErrNotFound
}

// Service owns the isolated demo ledger + demo matching engine. It has
// no reference to the real ledger/engine, deposits, withdrawals,
// referral or strategy services, so demo activity cannot leak into
// real balances, volume, commission or copy stats by construction.
type Service struct {
	store   Store
	ledger  *ledger.Service
	trading *trading.Service
	Now     func() time.Time
	mu      sync.Mutex
}

func NewService(store Store, demoLedger *ledger.Service, demoTrading *trading.Service) *Service {
	return &Service{store: store, ledger: demoLedger, trading: demoTrading,
		Now: func() time.Time { return time.Now().UTC() }}
}

// NewMemoryService builds a fully in-memory isolated demo service
// (sandbox dev/tests). Demo markets are enabled inside the demo
// namespace only; real markets keep their own disabled-by-default
// configuration.
func NewMemoryService() *Service {
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	trd := trading.NewService(trading.NewMemoryStore(), led, []string{"ETHUSDT", "SOLUSDT"})
	return NewService(NewMemoryStore(), led, trd)
}

func (s *Service) Trading() *trading.Service { return s.trading }
func (s *Service) Ledger() *ledger.Service   { return s.ledger }

func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func hashToken(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

var svcActor = identity.Principal{ID: "svc_demo", Realm: identity.RealmService}

// creditVirtual posts the synthetic starting balance for one account
// generation into the DEMO ledger only (idempotent per generation).
func (s *Service) creditVirtual(ctx context.Context, a Account) error {
	for _, vb := range VirtualBalance {
		asset, ok := assets.Lookup(vb.Asset)
		if !ok {
			return fmt.Errorf("%w: asset %s", ErrValidation, vb.Asset)
		}
		atomic, err := assets.ParseDecimal(vb.Amount, asset.Decimals)
		if err != nil {
			return err
		}
		amt, err := ledger.FromBig(atomic)
		if err != nil {
			return err
		}
		key := fmt.Sprintf("demo-virtual:%s:g%d:%s", a.ID, a.Generation, vb.Asset)
		if _, _, err := s.ledger.SandboxCreditJournal(ctx, svcActor,
			a.LedgerOwner(), vb.Asset, amt, key); err != nil {
			return err
		}
	}
	return nil
}

// EnsureCustomerAccount returns (creating if needed) the demo account
// scoped to a real customer UID. The demo account is separate from the
// customer's real balances.
func (s *Service) EnsureCustomerAccount(ctx context.Context, ownerUID string) (Account, error) {
	if ownerUID == "" {
		return Account{}, ErrValidation
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if a, err := s.store.ByOwner(ctx, ownerUID); err == nil {
		return a, s.creditVirtual(ctx, a)
	} else if !errors.Is(err, ErrNotFound) {
		return Account{}, err
	}
	now := s.Now()
	a := Account{ID: newID(), OwnerUID: ownerUID, Generation: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.store.Put(ctx, a); err != nil {
		return Account{}, err
	}
	return a, s.creditVirtual(ctx, a)
}

// CreateGuestAccount creates a guest demo account and returns the raw
// guest token once (only its hash is stored).
func (s *Service) CreateGuestAccount(ctx context.Context) (Account, string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Account{}, "", err
	}
	token := hex.EncodeToString(b[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	a := Account{ID: newID(), GuestTokenHash: hashToken(token), Generation: 1,
		CreatedAt: now, UpdatedAt: now}
	if err := s.store.Put(ctx, a); err != nil {
		return Account{}, "", err
	}
	if err := s.creditVirtual(ctx, a); err != nil {
		return Account{}, "", err
	}
	return a, token, nil
}

func (s *Service) GuestAccount(ctx context.Context, token string) (Account, error) {
	if token == "" {
		return Account{}, ErrNotFound
	}
	return s.store.ByGuestTokenHash(ctx, hashToken(token))
}

// Reset cancels the account's open demo orders, advances the
// generation (fresh demo-ledger owner) and restores the configured
// virtual balance. Real balances/orders are untouched.
func (s *Service) Reset(ctx context.Context, a Account) (Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.store.Get(ctx, a.ID)
	if err != nil {
		return Account{}, err
	}
	for _, m := range s.trading.Markets() {
		if _, err := s.trading.CancelAllForOwner(ctx, m.Symbol, current.LedgerOwner()); err != nil {
			return Account{}, err
		}
	}
	current.Generation++
	current.UpdatedAt = s.Now()
	if err := s.store.Put(ctx, current); err != nil {
		return Account{}, err
	}
	if err := s.creditVirtual(ctx, current); err != nil {
		return Account{}, err
	}
	return current, nil
}

type Balance struct {
	AssetID   string `json:"asset_id"`
	Available string `json:"available"`
	Hold      string `json:"hold"`
	Decimals  int    `json:"decimals"`
	Demo      bool   `json:"demo"`
}

func (s *Service) Balances(ctx context.Context, a Account) ([]Balance, error) {
	rows, err := s.ledger.UserBalances(ctx, a.LedgerOwner())
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []Balance{}
	for _, r := range rows {
		seen[r.AssetID] = true
		out = append(out, Balance{AssetID: r.AssetID,
			Available: assets.FormatDecimal(r.Available.Big(), r.Decimals),
			Hold:      assets.FormatDecimal(r.Hold.Big(), r.Decimals),
			Decimals:  r.Decimals, Demo: true})
	}
	for _, vb := range VirtualBalance {
		if !seen[vb.Asset] {
			asset, _ := assets.Lookup(vb.Asset)
			out = append(out, Balance{AssetID: vb.Asset, Available: "0", Hold: "0",
				Decimals: asset.Decimals, Demo: true})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AssetID < out[j].AssetID })
	return out, nil
}

// PlaceOrder places an order on the DEMO book only. Advanced/conditional
// fields are refused in demo (plain limit/market practice orders).
func (s *Service) PlaceOrder(ctx context.Context, a Account, req trading.PlaceRequest) (*trading.Order, bool, error) {
	if req.TriggerTicks != 0 || req.TrailingBps != 0 || req.OCOGroup != "" || req.DisplayLots != 0 {
		return nil, false, fmt.Errorf("%w: advanced orders are not available in demo", ErrValidation)
	}
	return s.trading.PlaceOrder(ctx, a.Principal(), req)
}

func (s *Service) CancelOrder(ctx context.Context, a Account, symbol, orderID string) (*trading.Order, error) {
	return s.trading.CancelOrder(ctx, a.Principal(), symbol, orderID)
}

func (s *Service) Orders(ctx context.Context, a Account, symbol string) ([]*trading.Order, error) {
	return s.trading.Orders(ctx, symbol, a.LedgerOwner())
}

func (s *Service) OwnTrades(ctx context.Context, a Account, symbol string, limit int) ([]trading.Trade, error) {
	return s.trading.OwnTrades(ctx, symbol, a.LedgerOwner(), limit)
}

// ParseAmount is a small helper for tests/handlers (exact decimal).
func ParseAmount(assetID, decimal string) (ledger.Amount, error) {
	asset, ok := assets.Lookup(assetID)
	if !ok {
		return ledger.Zero(), ErrValidation
	}
	v, err := assets.ParseDecimal(decimal, asset.Decimals)
	if err != nil {
		return ledger.Zero(), err
	}
	return ledger.FromBig(v)
}
