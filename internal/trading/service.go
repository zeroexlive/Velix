package trading

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
)

// Service orchestrates markets, matching and settlement. V33:
// the writer is sharded per symbol — each symbol has its own
// shard lock, state and epoch, so commands on different symbols
// run concurrently while same-symbol commands serialize exactly
// as before (journal seq, epoch fencing and halt were already
// per-symbol; docs/engine-persistence.md V33). Ledger settlement
// is idempotent by trade id, holds by order id, so
// crash-after-command recovery replays safely. Cross-symbol
// same-account exactness rests on the ledger (balance-row locks
// on PostgreSQL), not on an engine mutex.

// symbolShard is one symbol's writer shard. mu serializes
// commands and state access for this symbol only; pure reads
// take the read lock. halted mirrors state.Halted (and the
// startup seed) for lock-free status reads.
type symbolShard struct {
	mu     sync.RWMutex
	state  *engineState // nil until loaded / after command error
	epoch  int64
	halted atomic.Bool
}

type Service struct {
	store  Store
	ledger *ledger.Service
	actor  identity.Principal // service principal for ledger ops

	// EnabledSandbox lists symbols explicitly enabled for sandbox
	// trading by operator config. Empty = all markets disabled
	// (default). Set before use; never mutated at runtime.
	EnabledSandbox map[string]bool
	// Halted is the startup halt seed: symbols halted before first
	// load. SetHalted/LoadHalts keep it in sync with shard state.
	// Guarded by regMu after construction.
	Halted map[string]bool
	// FeeOverrides maps owner UID -> {makerBps, takerBps} (Phase 8 MM
	// programme). Snapshotted onto each order at placement.
	// Copy-on-write via feeOverrides (V33): placement reads the
	// atomic pointer, SetFeeOverride publishes a fresh map.
	FeeOverrides map[string][2]int64
	Now          func() time.Time

	feeMu        sync.Mutex
	feeOverrides atomic.Pointer[map[string][2]int64]
	// regMu guards the shard map and the Halted seed only. It is
	// never held during a command, and no path holds two shard
	// locks at once (multi-symbol operations process symbols
	// sequentially), so lock order is acyclic: regMu (brief) ->
	// shard -> store shard -> ledger row locks.
	regMu  sync.RWMutex
	shards map[string]*symbolShard
	token  string

	// extra holds runtime-created markets (V21 admin create). They are
	// DISABLED on creation and never added to EnabledSandbox; enabling
	// stays operator sandbox config. Guarded by extraMu so Markets()
	// can read without any shard lock.
	extraMu sync.RWMutex
	extra   []Market
}

// shardFor returns the symbol's shard, creating it on first use.
func (s *Service) shardFor(symbol string) *symbolShard {
	s.regMu.RLock()
	sh := s.shards[symbol]
	s.regMu.RUnlock()
	if sh != nil {
		return sh
	}
	s.regMu.Lock()
	defer s.regMu.Unlock()
	if sh = s.shards[symbol]; sh == nil {
		sh = &symbolShard{}
		if s.Halted[symbol] {
			sh.halted.Store(true)
		}
		s.shards[symbol] = sh
	}
	return sh
}

// haltSeed reports the startup halt seed for a symbol.
func (s *Service) haltSeed(symbol string) bool {
	s.regMu.RLock()
	defer s.regMu.RUnlock()
	return s.Halted[symbol]
}

func (s *Service) setHaltSeed(symbol string, halted bool) {
	s.regMu.Lock()
	defer s.regMu.Unlock()
	if s.Halted == nil {
		s.Halted = map[string]bool{}
	}
	s.Halted[symbol] = halted
}

// liveState returns the loaded hot state, or nil. Test/inspection
// helper: callers must not mutate it and must quiesce writers.
func (s *Service) liveState(symbol string) *engineState {
	sh := s.shardFor(symbol)
	sh.mu.RLock()
	defer sh.mu.RUnlock()
	return sh.state
}

// epochOf returns the claimed writer epoch for a symbol (tests).
func (s *Service) epochOf(symbol string) int64 {
	sh := s.shardFor(symbol)
	sh.mu.RLock()
	defer sh.mu.RUnlock()
	return sh.epoch
}

func NewService(store Store, led *ledger.Service, enabledSandbox []string) *Service {
	enabled := map[string]bool{}
	for _, s := range enabledSandbox {
		enabled[strings.ToUpper(strings.TrimSpace(s))] = true
	}
	var b [12]byte
	_, _ = rand.Read(b[:])
	return &Service{
		store: store, ledger: led,
		actor:          identity.Principal{ID: "svc_matching", Realm: identity.RealmService},
		EnabledSandbox: enabled, Halted: map[string]bool{},
		Now:    func() time.Time { return time.Now().UTC() },
		shards: map[string]*symbolShard{},
		token:  hex.EncodeToString(b[:]),
	}
}

// Markets returns the registry plus runtime-created markets (V21),
// with effective status. Enabling requires explicit sandbox config;
// network asset variants stay disabled and no deposit/withdrawal path
// is implied.
func (s *Service) Markets() []Market {
	return s.marketsList()
}

// marketsList is the registry plus runtime markets with status.
// V33: per-symbol status reads the shard's atomic halted mirror,
// so statuses may be as of slightly different instants across
// symbols (single-symbol status is exact as of the read).
func (s *Service) marketsList() []Market {
	out := append([]Market(nil), registry...)
	s.extraMu.RLock()
	out = append(out, s.extra...)
	s.extraMu.RUnlock()
	for i := range out {
		out[i].Status = s.marketStatus(out[i].Symbol)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Symbol < out[j].Symbol })
	return out
}

// lookupMarket finds a modelled or runtime-created market.
func (s *Service) lookupMarket(symbol string) (Market, bool) {
	if m, ok := lookupMarket(symbol); ok {
		return m, true
	}
	s.extraMu.RLock()
	defer s.extraMu.RUnlock()
	for _, m := range s.extra {
		if m.Symbol == symbol {
			return m, true
		}
	}
	return Market{}, false
}

// CreateMarket validates and registers a new market in DISABLED status
// (V21). The market is persisted in the store's markets table (or the
// memory store's market set) so LoadMarkets restores it after restart;
// it is never added to EnabledSandbox, so creation alone can never
// enable trading. ReferenceSymbol is always empty: the Ourbit reference
// feed serves modelled markets only.
func (s *Service) CreateMarket(ctx context.Context, m Market) (Market, error) {
	m.Symbol = strings.ToUpper(strings.TrimSpace(m.Symbol))
	m.BaseAsset = strings.ToUpper(strings.TrimSpace(m.BaseAsset))
	m.QuoteAsset = strings.ToUpper(strings.TrimSpace(m.QuoteAsset))
	if m.Symbol != m.BaseAsset+m.QuoteAsset {
		return Market{}, fmt.Errorf("%w: symbol must be base+quote, e.g. BNBUSDT", ErrValidation)
	}
	if m.Display == "" {
		m.Display = m.BaseAsset + "/" + m.QuoteAsset
	}
	m.ReferenceSymbol = ""
	m.Status = MarketDisabled
	// validate() assumes parseable atomics (bigOf returns nil on bad
	// input), so reject non-numeric/non-positive atomics first.
	for _, atomic := range []string{m.TickAtomic, m.LotAtomic, m.MinNotional} {
		v, ok := new(big.Int).SetString(atomic, 10)
		if !ok || v.Sign() <= 0 {
			return Market{}, fmt.Errorf("%w: tick/lot/min-notional must be positive integers", ErrValidation)
		}
	}
	if err := m.validate(); err != nil {
		return Market{}, err
	}
	if _, ok := s.lookupMarket(m.Symbol); ok {
		return Market{}, fmt.Errorf("%w: market %s already exists", ErrValidation, m.Symbol)
	}
	if err := s.store.InsertMarket(ctx, m); err != nil {
		return Market{}, err
	}
	s.extraMu.Lock()
	duplicate := false
	for _, e := range s.extra {
		if e.Symbol == m.Symbol {
			duplicate = true
		}
	}
	if !duplicate {
		s.extra = append(s.extra, m)
	}
	s.extraMu.Unlock()
	return s.Market(m.Symbol)
}

// LoadMarkets restores runtime-created markets persisted in the store
// (V21). Modelled registry symbols are skipped: the registry is the
// authority for those rows. Call at startup, before LoadHalts.
func (s *Service) LoadMarkets(ctx context.Context) error {
	stored, err := s.store.ListMarkets(ctx)
	if err != nil {
		return err
	}
	s.extraMu.Lock()
	defer s.extraMu.Unlock()
	for _, m := range stored {
		if _, ok := lookupMarket(m.Symbol); ok {
			continue
		}
		duplicate := false
		for _, e := range s.extra {
			if e.Symbol == m.Symbol {
				duplicate = true
			}
		}
		if !duplicate {
			m.Status = MarketDisabled
			s.extra = append(s.extra, m)
		}
	}
	return nil
}

func (s *Service) marketStatus(symbol string) MarketStatus {
	// Read-only shard lookup (status reads must not create
	// shards or take the registry write lock on the hot path).
	s.regMu.RLock()
	sh := s.shards[symbol]
	seed := s.Halted[symbol]
	s.regMu.RUnlock()
	if seed || (sh != nil && sh.halted.Load()) {
		return MarketHalted
	}
	if s.EnabledSandbox[symbol] {
		return MarketEnabledSandbox
	}
	return MarketDisabled
}

// SetHalted halts/resumes a market (Phase 7 admin control). Halting
// blocks new orders (ErrMarketHalted); resuming returns the market to
// its configured status — it never enables a market that config has
// not enabled for sandbox.
// SetHalted appends a durable halt/resume command and snapshots it, so
// replay after restart reproduces halt timing (conditional orders do
// not trigger while halted, including during replay).
func (s *Service) SetHalted(ctx context.Context, symbol string, halted bool) (Market, error) {
	m, err := s.Market(symbol)
	if err != nil {
		return Market{}, err
	}
	sh := s.shardFor(m.Symbol)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	st, err := s.ensureLoaded(ctx, sh, m)
	if err != nil {
		return Market{}, err
	}
	if st.Halted != halted {
		if err := s.runCommand(ctx, sh, func(ctx context.Context) error {
			now := s.Now()
			cmd := Command{Symbol: m.Symbol, Seq: st.Seq + 1, Kind: "halt", Halted: &halted, CreatedAt: now}
			cmd.Hash = commandHash(cmd)
			if err := s.store.AppendCommand(ctx, cmd, sh.epoch); err != nil {
				return err
			}
			st.Seq = cmd.Seq
			st.Halted = halted
			return s.store.SaveState(ctx, m.Symbol, sh.epoch, st, now)
		}); err != nil {
			return Market{}, err
		}
	}
	sh.halted.Store(halted)
	s.setHaltSeed(m.Symbol, halted)
	return s.marketStatusOf(m), nil
}

// LoadHalts loads persisted halt state for every market (startup/read).
// Symbols load sequentially, one shard lock at a time (V33).
func (s *Service) LoadHalts(ctx context.Context) error {
	for _, m := range s.marketsList() {
		sh := s.shardFor(m.Symbol)
		sh.mu.Lock()
		st, err := s.ensureLoaded(ctx, sh, m)
		if err == nil {
			sh.halted.Store(st.Halted)
			s.setHaltSeed(m.Symbol, st.Halted)
		}
		sh.mu.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

// AllTrades returns recent local fills across markets (admin/CS
// surveillance read; local fills only, empty = empty).
func (s *Service) AllTrades(ctx context.Context, limit int) ([]Trade, error) {
	var out []Trade
	for _, m := range s.Markets() {
		trades, _, err := s.RecentTrades(ctx, m.Symbol, limit)
		if err != nil {
			return nil, err
		}
		out = append(out, trades...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Service) Market(symbol string) (Market, error) {
	m, ok := s.lookupMarket(strings.ToUpper(symbol))
	if !ok {
		return Market{}, ErrUnknownMarket
	}
	return s.marketStatusOf(m), nil
}

// marketStatusOf fills in the effective status of a market.
func (s *Service) marketStatusOf(m Market) Market {
	m.Status = s.marketStatus(m.Symbol)
	return m
}

// ensureLoaded claims the writer epoch and rebuilds state from snapshot +
// command replay. Replay settles fills/releases idempotently, which is
// also the crash-after-commit-before-apply recovery path. Caller
// holds the shard write lock; other symbols load concurrently.
func (s *Service) ensureLoaded(ctx context.Context, sh *symbolShard, m Market) (*engineState, error) {
	if sh.state != nil {
		return sh.state, nil
	}
	epoch, err := s.store.ClaimWriter(ctx, m.Symbol, s.token)
	if err != nil {
		return nil, err
	}
	sh.epoch = epoch
	st := newEngineState(m.Symbol)
	if loaded, ok, err := s.store.LoadState(ctx, m.Symbol); err != nil {
		return nil, err
	} else if ok {
		st = loaded
	}
	cmds, err := s.store.CommandsAfter(ctx, m.Symbol, st.Seq)
	if err != nil {
		return nil, err
	}
	sh.state = st
	for _, cmd := range cmds {
		if cmd.Seq != st.Seq+1 {
			sh.state = nil
			return nil, fmt.Errorf("%w: replay seq %d after %d", ErrSequenceGap, cmd.Seq, st.Seq)
		}
		if err := s.replayCommand(ctx, sh, m, st, cmd); err != nil {
			sh.state = nil
			return nil, err
		}
		st.Seq = cmd.Seq
	}
	if len(cmds) > 0 {
		if err := s.store.SaveState(ctx, m.Symbol, epoch, st, s.Now()); err != nil {
			sh.state = nil
			return nil, err
		}
	}
	st.Halted = st.Halted || s.haltSeed(m.Symbol)
	sh.halted.Store(st.Halted)
	s.setHaltSeed(m.Symbol, st.Halted)
	return st, nil
}

// lockStateRead locks the symbol's shard for a pure read of
// engine state (V32; per-symbol since V33). Already-loaded state
// is read under the shared read lock, so concurrent queries do
// not serialize against each other or against other symbols'
// writers; this symbol's writer still excludes readers. First
// load takes the write lock (ensureLoaded claims the epoch and
// replays). Callers must not mutate st.
func (s *Service) lockStateRead(ctx context.Context, m Market) (*engineState, func(), error) {
	sh := s.shardFor(m.Symbol)
	sh.mu.RLock()
	if sh.state != nil {
		return sh.state, sh.mu.RUnlock, nil
	}
	sh.mu.RUnlock()
	sh.mu.Lock()
	st, err := s.ensureLoaded(ctx, sh, m)
	if err != nil {
		sh.mu.Unlock()
		return nil, nil, err
	}
	return st, sh.mu.Unlock, nil
}

// unitOfWorkStore is implemented by stores that can run a command
// in one ambient transaction (PostgreSQL, V30). The memory store
// does not: its records are process-lifetime and each store
// operation is already atomic under its lock.
type unitOfWorkStore interface {
	UnitOfWork(ctx context.Context, fn func(ctx context.Context) error) error
}

// runCommand executes one durable command (place/cancel/cancel-all/
// halt) in a single unit of work when the store supports it: journal
// append, ledger holds/settlements and the checkpoint/read-model
// save commit exactly once, atomically, instead of 3-7 separate
// commits. On any error the shard's cached engine state is
// dropped: it may have mutated ahead of a rolled-back
// transaction, and the next command must reload from snapshot +
// journal tail (replay is idempotent) rather than continue on
// diverged state. Caller holds the shard write lock and has
// already ensureLoaded (writer-epoch claims commit independently,
// outside the unit of work).
func (s *Service) runCommand(ctx context.Context, sh *symbolShard, fn func(ctx context.Context) error) error {
	var err error
	if u, ok := s.store.(unitOfWorkStore); ok {
		err = u.UnitOfWork(ctx, fn)
	} else {
		err = fn(ctx)
	}
	if err != nil {
		sh.state = nil
	}
	return err
}

func (s *Service) replayCommand(ctx context.Context, sh *symbolShard, m Market, st *engineState, cmd Command) error {
	st.Seq = cmd.Seq
	if err := s.processExpiries(ctx, st, cmd.CreatedAt); err != nil {
		return err
	}
	switch cmd.Kind {
	case "place":
		order := *cmd.Order
		if order.Status != OrderRejected && order.HoldAmount.Sign() > 0 {
			hold, _, err := s.ledger.PlaceHold(ctx, s.actor, order.OwnerUID,
				order.HoldAsset, order.HoldAmount, "order:"+order.ID, holdKey(order.ID))
			if err != nil {
				return err
			}
			order.HoldID = hold.ID
		}
		if order.Status == OrderRejected {
			st.addOrder(&order)
			st.ClientIndex[order.OwnerUID+"|"+order.ClientOrderID] = order.ID
			st.ClientHash[order.OwnerUID+"|"+order.ClientOrderID] = cmd.Hash
			return nil
		}
		order.FilledLots = 0
		order.FilledQuote = ledger.Zero()
		order.HoldRemaining = order.HoldAmount
		order.DisplayRemaining = order.DisplayLots
		order.PrioritySeq = order.Seq
		order.TriggeredAt = nil
		st.ClientHash[order.OwnerUID+"|"+order.ClientOrderID] = cmd.Hash
		if isConditional(&order) {
			last, ok := lastTradeTicks(st)
			if !ok || !triggerMet(&order, last) {
				order.Status = OrderPendingTrigger
				st.addOrder(&order)
				st.ClientIndex[order.OwnerUID+"|"+order.ClientOrderID] = order.ID
				return nil
			}
			triggered := cmd.CreatedAt
			order.TriggeredAt = &triggered
			if err := s.cancelSibling(ctx, st, &order, cmd.Seq, cmd.CreatedAt); err != nil {
				return err
			}
		}
		order.Status = OrderOpen
		fills := applyPlace(m, st, &order, cmd.CreatedAt)
		if err := s.settleFills(ctx, m, st, fills, &order); err != nil {
			return err
		}
		if err := s.afterFills(ctx, st, fills, cmd.Seq, cmd.CreatedAt); err != nil {
			return err
		}
		return s.processTriggers(ctx, sh, m, st, cmd.CreatedAt)
	case "cancel":
		order, ok := applyCancelAny(st, cmd.OrderID, cmd.Seq, cmd.CreatedAt)
		if ok && order.HoldRemaining.Sign() > 0 {
			if _, _, err := s.ledger.ReleaseHold(ctx, s.actor, order.HoldID,
				order.HoldRemaining, releaseKey(order.ID, cmd.Seq)); err != nil {
				return err
			}
			order.HoldRemaining = ledger.Zero()
		}
		return nil
	case "cancel_all":
		return s.applyCancelAll(ctx, st, cmd.OwnerUID, cmd.Seq, cmd.CreatedAt)
	case "halt":
		if cmd.Halted == nil {
			return fmt.Errorf("%w: halt command missing state", ErrValidation)
		}
		st.Halted = *cmd.Halted
		if !st.Halted {
			// Resume: triggers that became due while halted fire now,
			// deterministically at the resume command time.
			return s.processTriggers(ctx, sh, m, st, cmd.CreatedAt)
		}
		return nil
	default:
		return fmt.Errorf("%w: unknown command kind %q", ErrValidation, cmd.Kind)
	}
}

func holdKey(orderID string) string { return "order-hold:" + orderID }
func releaseKey(orderID string, seq int64) string {
	return fmt.Sprintf("order-release:%s:%d", orderID, seq)
}

func (s *Service) settleFills(ctx context.Context, m Market, st *engineState, fills []fill, taker *Order) error {
	for _, f := range fills {
		journal, _, err := s.ledger.SettleTrade(ctx, s.actor, ledger.TradeSettlement{
			Symbol:   m.Symbol,
			BuyerUID: f.trade.BuyerUID, SellerUID: f.trade.SellerUID,
			BaseAsset: m.BaseAsset, QuoteAsset: m.QuoteAsset,
			BaseAmount: f.trade.BaseAmount, QuoteAmount: f.trade.QuoteAmount,
			BuyerHoldID: f.buyerOrder.HoldID, SellerHoldID: f.sellerOrder.HoldID,
			BuyerHoldDebit: f.buyerHoldDebit, SellerHoldDebit: f.trade.BaseAmount,
			BaseFee: f.trade.BuyerFeeBase, QuoteFee: f.trade.SellerFeeQuote,
		}, "trade-settle:"+f.trade.ID)
		if err != nil {
			return err
		}
		if f.tradeIndex >= 0 && f.tradeIndex < len(st.Trades) &&
			st.Trades[f.tradeIndex].ID == f.trade.ID {
			st.Trades[f.tradeIndex].JournalID = journal.ID
		} else {
			for i := range st.Trades {
				if st.Trades[i].ID == f.trade.ID {
					st.Trades[i].JournalID = journal.ID
				}
			}
		}
	}
	// Terminal taker: release any residual hold (IOC/market/STP remainder,
	// unspent market-buy budget). Resting orders keep their hold.
	if taker.Status.Terminal() && taker.HoldRemaining.Sign() > 0 && taker.HoldID != "" {
		if _, _, err := s.ledger.ReleaseHold(ctx, s.actor, taker.HoldID,
			taker.HoldRemaining, releaseKey(taker.ID, taker.Seq)); err != nil {
			return err
		}
		taker.HoldRemaining = ledger.Zero()
	}
	return nil
}

// PlaceRequest is a validated order intent in ticks/lots (HTTP layer
// converts decimal strings exactly via Market.Parse*).
type PlaceRequest struct {
	Symbol        string
	Side          Side
	Type          OrderType
	TIF           TimeInForce
	PriceTicks    int64 // limit price or market collar
	QtyLots       int64 // 0 for market buy
	QuoteBudget   ledger.Amount
	ClientOrderID string
	// Phase 8 advanced orders (zero = ordinary order).
	TriggerTicks int64 // stop trigger on LOCAL last trade
	TrailingBps  int64 // trailing stop distance from local extreme
	OCOGroup     string
	DisplayLots  int64 // iceberg displayed lots (post-only limit)
	ExpiresAt    *time.Time
}

func (r PlaceRequest) hash(owner string) string {
	raw, _ := json.Marshal(struct {
		Owner string
		Req   PlaceRequest
	}{owner, r})
	return checksum(string(raw))
}

func orderIDFor(owner, client string) string {
	h := sha256.Sum256([]byte(owner + "|" + client))
	return "ord_" + hex.EncodeToString(h[:16])
}

func (s *Service) validatePlace(m Market, req PlaceRequest) error {
	if len(req.ClientOrderID) < 1 || len(req.ClientOrderID) > 64 {
		return fmt.Errorf("%w: client_order_id required (1-64 chars)", ErrValidation)
	}
	if req.Side != Buy && req.Side != Sell {
		return fmt.Errorf("%w: side buy|sell", ErrValidation)
	}
	if req.PriceTicks <= 0 {
		return fmt.Errorf("%w: price/collar ticks must be positive", ErrValidation)
	}
	switch req.Type {
	case Limit:
		if req.QtyLots <= 0 {
			return fmt.Errorf("%w: limit quantity required", ErrValidation)
		}
		if req.TIF != GTC && req.TIF != IOC && req.TIF != FOK && req.TIF != PostOnly {
			return fmt.Errorf("%w: time_in_force GTC|IOC|FOK|POST_ONLY", ErrValidation)
		}
		if m.Notional(req.QtyLots, req.PriceTicks).Cmp(ledgerAmount(m.MinNotional)) < 0 {
			return fmt.Errorf("%w: below min notional", ErrValidation)
		}
	case Market_:
		if req.TIF == GTC || req.TIF == PostOnly {
			return fmt.Errorf("%w: market orders are IOC/FOK only (never rest)", ErrValidation)
		}
		if req.TIF == "" {
			req.TIF = IOC
		}
		if req.Side == Buy {
			if req.QuoteBudget.Sign() <= 0 {
				return fmt.Errorf("%w: market buy quote budget required", ErrValidation)
			}
			if req.QuoteBudget.Cmp(ledgerAmount(m.MinNotional)) < 0 {
				return fmt.Errorf("%w: below min notional", ErrValidation)
			}
		} else if req.QtyLots <= 0 {
			return fmt.Errorf("%w: market sell quantity required", ErrValidation)
		}
	default:
		return fmt.Errorf("%w: type limit|market", ErrValidation)
	}
	if req.TriggerTicks < 0 || req.TrailingBps < 0 || req.DisplayLots < 0 {
		return fmt.Errorf("%w: advanced fields must be nonnegative", ErrValidation)
	}
	if req.TriggerTicks > 0 && req.TrailingBps > 0 {
		return fmt.Errorf("%w: trigger_ticks and trailing_bps are mutually exclusive", ErrValidation)
	}
	if req.TrailingBps > 5000 {
		return fmt.Errorf("%w: trailing_bps max 5000", ErrValidation)
	}
	if (req.TriggerTicks > 0 || req.TrailingBps > 0) && req.Type == Limit && req.TIF != GTC {
		return fmt.Errorf("%w: stop-limit orders are GTC", ErrValidation)
	}
	if req.DisplayLots > 0 {
		if req.Type != Limit || req.TIF != PostOnly || req.DisplayLots >= req.QtyLots {
			return fmt.Errorf("%w: iceberg requires post-only limit with 0 < display < quantity", ErrValidation)
		}
		if req.TriggerTicks > 0 || req.TrailingBps > 0 {
			return fmt.Errorf("%w: iceberg cannot be conditional", ErrValidation)
		}
	}
	if len(req.OCOGroup) > 64 {
		return fmt.Errorf("%w: oco_group max 64 chars", ErrValidation)
	}
	return nil
}

func ledgerAmount(s string) ledger.Amount {
	amt, _ := ledger.ParseAtomic(s)
	return amt
}

// holdFor computes the reservation: buy = quote (limit notional or market
// budget; fee is in base received, so no extra quote), sell = base qty.
func holdFor(m Market, req PlaceRequest) (asset string, amount ledger.Amount) {
	if req.Side == Buy {
		if req.Type == Market_ {
			return m.QuoteAsset, req.QuoteBudget
		}
		return m.QuoteAsset, m.Notional(req.QtyLots, req.PriceTicks)
	}
	return m.BaseAsset, m.BaseAmount(req.QtyLots)
}

// cloneOrder detaches an order from live engine state (V32).
// Returned orders are read by handlers after the shard lock is released;
// without a clone they race concurrent fills/cancels mutating the
// live order. Amounts are immutable values, so a struct copy plus
// fresh time pointers is a full snapshot.
func cloneOrder(o *Order) *Order {
	if o == nil {
		return nil
	}
	c := *o
	if o.ExpiresAt != nil {
		t := *o.ExpiresAt
		c.ExpiresAt = &t
	}
	if o.TriggeredAt != nil {
		t := *o.TriggeredAt
		c.TriggeredAt = &t
	}
	return &c
}

func cloneOrders(in []*Order) []*Order {
	if in == nil {
		return nil
	}
	out := make([]*Order, len(in))
	for i, o := range in {
		out[i] = cloneOrder(o)
	}
	return out
}

// PlaceOrder validates, reserves the hold, appends the durable command,
// matches, settles fills atomically per fill, and persists state.
// Duplicate client order id + same payload replays the original order.
func (s *Service) PlaceOrder(ctx context.Context, principal identity.Principal, req PlaceRequest) (*Order, bool, error) {
	if !rbac.Authorize(principal, rbac.PermCustomerTradeOwn) {
		return nil, false, ErrForbidden
	}
	m, err := s.Market(req.Symbol)
	if err != nil {
		return nil, false, err
	}
	if err := m.validate(); err != nil {
		return nil, false, err
	}
	if req.Type == Market_ && req.TIF == "" {
		req.TIF = IOC
	}
	if err := s.validatePlace(m, req); err != nil {
		return nil, false, err
	}
	sh := s.shardFor(m.Symbol)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	st, err := s.ensureLoaded(ctx, sh, m)
	if err != nil {
		return nil, false, err
	}
	var order *Order
	var replayed bool
	err = s.runCommand(ctx, sh, func(ctx context.Context) error {
		var err error
		order, replayed, err = s.placeOrder(ctx, sh, principal, m, st, req)
		return err
	})
	return cloneOrder(order), replayed, err
}

// placeOrder is PlaceOrder's body inside the command unit of work
// (shard write lock held, state loaded).
func (s *Service) placeOrder(ctx context.Context, sh *symbolShard, principal identity.Principal, m Market, st *engineState, req PlaceRequest) (*Order, bool, error) {
	now := s.Now()
	if err := s.processExpiries(ctx, st, now); err != nil {
		return nil, false, err
	}
	hash := req.hash(principal.ID)
	clientKey := principal.ID + "|" + req.ClientOrderID
	if existingID, ok := st.ClientIndex[clientKey]; ok {
		if st.ClientHash[clientKey] != hash {
			return nil, false, ErrIdempotencyClash
		}
		return st.Orders[existingID], true, nil
	}
	// V29: the client index evicts with its order; idempotency
	// semantics are preserved exactly via the archive (hash was
	// archived with the order). An archived order with no recorded
	// hash fails closed as a clash, never a silent replay.
	if archived, archivedHash, ok, err := s.store.ArchivedClientOrder(ctx, m.Symbol, principal.ID, req.ClientOrderID); err != nil {
		return nil, false, err
	} else if ok {
		if archivedHash == "" || archivedHash != hash {
			return nil, false, ErrIdempotencyClash
		}
		return archived, true, nil
	}
	if st.Halted || sh.halted.Load() {
		return nil, false, ErrMarketHalted
	}
	if !s.EnabledSandbox[m.Symbol] {
		return nil, false, ErrMarketDisabled
	}
	if req.ExpiresAt != nil && !req.ExpiresAt.After(now) {
		return nil, false, fmt.Errorf("%w: expires_at must be in the future", ErrValidation)
	}
	if req.OCOGroup != "" {
		siblings := 0
		for _, o := range st.activeOrders() {
			if o.OwnerUID == principal.ID && o.OCOGroup == req.OCOGroup {
				siblings++
			}
		}
		if siblings >= 1 {
			// One existing leg + this order = the pair; a third is refused.
			// (A pair is exactly two legs.)
			if siblings >= 2 {
				return nil, false, fmt.Errorf("%w: oco_group already has two active legs", ErrValidation)
			}
		}
	}
	lastTicks, hasLast := lastTradeTicks(st)
	if req.TrailingBps > 0 && !hasLast {
		return nil, false, fmt.Errorf("%w: trailing stop requires a local last trade", ErrValidation)
	}
	makerBps, takerBps := m.MakerFeeBps, m.TakerFeeBps
	if overrides := s.feeOverrides.Load(); overrides != nil {
		if override, ok := (*overrides)[principal.ID]; ok {
			makerBps, takerBps = override[0], override[1]
		}
	}
	order := &Order{
		ID: orderIDFor(principal.ID, req.ClientOrderID), ClientOrderID: req.ClientOrderID,
		OwnerUID: principal.ID, Symbol: m.Symbol, Side: req.Side, Type: req.Type,
		TIF: req.TIF, PriceTicks: req.PriceTicks, QtyLots: req.QtyLots,
		QuoteBudget: req.QuoteBudget, FilledQuote: ledger.Zero(),
		Status: OrderOpen, Seq: st.Seq + 1, CreatedAt: now, UpdatedAt: now,
		HoldAmount: ledger.Zero(), HoldRemaining: ledger.Zero(),
		TriggerTicks: req.TriggerTicks, TrailingBps: req.TrailingBps,
		OCOGroup: req.OCOGroup, DisplayLots: req.DisplayLots,
		DisplayRemaining: req.DisplayLots, PrioritySeq: st.Seq + 1,
		MakerFeeBps: makerBps, TakerFeeBps: takerBps, FeeSnapshot: true,
		ExpiresAt: req.ExpiresAt,
	}
	if req.TrailingBps > 0 {
		order.PeakTicks = lastTicks
	}
	pending := isConditional(order) && (!hasLast || !triggerMet(order, lastTicks))
	if isConditional(order) && !pending {
		triggered := now
		order.TriggeredAt = &triggered
	}
	// Prechecks that reject without reserving funds (immediate orders
	// only; conditional orders re-check at trigger time).
	reject := ""
	if !pending && req.TIF == PostOnly {
		opposite := Sell
		if req.Side == Sell {
			opposite = Buy
		}
		if best := st.bestResting(opposite); best != nil && crosses(order, best.PriceTicks) {
			reject = "post_only_would_cross"
		}
	}
	if reject == "" && !pending && req.TIF == FOK {
		lots, spend := simulateEligible(m, st, order)
		if req.Type == Market_ && req.Side == Buy {
			remaining := req.QuoteBudget.Sub(spend)
			if lots == 0 || remaining.Cmp(m.Notional(1, req.PriceTicks)) >= 0 {
				reject = "fok_not_fillable"
			}
		} else if lots < req.QtyLots {
			reject = "fok_not_fillable"
		}
	}
	if reject != "" {
		order.Status = OrderRejected
		order.RejectReason = reject
		cmd := Command{Symbol: m.Symbol, Seq: order.Seq, Kind: "place", Order: order, CreatedAt: now}
		cmd.Hash = hash
		if err := s.store.AppendCommand(ctx, cmd, sh.epoch); err != nil {
			return nil, false, err
		}
		st.Seq = order.Seq
		st.addOrder(order)
		st.ClientIndex[clientKey] = order.ID
		st.ClientHash[clientKey] = hash
		if err := s.store.SaveState(ctx, m.Symbol, sh.epoch, st, now); err != nil {
			return nil, false, err
		}
		return order, false, nil
	}
	holdAsset, holdAmount := holdFor(m, req)
	hold, _, err := s.ledger.PlaceHold(ctx, s.actor, principal.ID, holdAsset,
		holdAmount, "order:"+order.ID, holdKey(order.ID))
	if err != nil {
		return nil, false, err
	}
	order.HoldID = hold.ID
	order.HoldAsset = holdAsset
	order.HoldAmount = holdAmount
	order.HoldRemaining = holdAmount
	cmdOrder := *order
	cmd := Command{Symbol: m.Symbol, Seq: order.Seq, Kind: "place", Order: &cmdOrder, CreatedAt: now}
	cmd.Hash = hash
	if err := s.store.AppendCommand(ctx, cmd, sh.epoch); err != nil {
		// Fenced/sequence failure: release the reservation, record nothing.
		_, _, _ = s.ledger.ReleaseHold(ctx, s.actor, hold.ID, holdAmount,
			releaseKey(order.ID, order.Seq))
		return nil, false, err
	}
	st.Seq = order.Seq
	st.ClientHash[clientKey] = hash
	if pending {
		order.Status = OrderPendingTrigger
		st.addOrder(order)
		st.ClientIndex[clientKey] = order.ID
		if err := s.store.SaveState(ctx, m.Symbol, sh.epoch, st, now); err != nil {
			return nil, false, err
		}
		return order, false, nil
	}
	if isConditional(order) {
		if err := s.cancelSibling(ctx, st, order, order.Seq, now); err != nil {
			return nil, false, err
		}
	}
	fills := applyPlace(m, st, order, now)
	if err := s.settleFills(ctx, m, st, fills, order); err != nil {
		return nil, false, err
	}
	if err := s.afterFills(ctx, st, fills, order.Seq, now); err != nil {
		return nil, false, err
	}
	if err := s.processTriggers(ctx, sh, m, st, now); err != nil {
		return nil, false, err
	}
	if err := s.store.SaveState(ctx, m.Symbol, sh.epoch, st, now); err != nil {
		return nil, false, err
	}
	return order, false, nil
}

// CancelOrder cancels a resting own order and releases its residual hold.
func (s *Service) CancelOrder(ctx context.Context, principal identity.Principal, symbol, orderID string) (*Order, error) {
	if !rbac.Authorize(principal, rbac.PermCustomerTradeOwn) {
		return nil, ErrForbidden
	}
	m, err := s.Market(symbol)
	if err != nil {
		return nil, err
	}
	sh := s.shardFor(m.Symbol)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	st, err := s.ensureLoaded(ctx, sh, m)
	if err != nil {
		return nil, err
	}
	var canceled *Order
	err = s.runCommand(ctx, sh, func(ctx context.Context) error {
		var err error
		canceled, err = s.cancelOrder(ctx, sh, principal, m, st, orderID)
		return err
	})
	return cloneOrder(canceled), err
}

// cancelOrder is CancelOrder's body inside the command unit of
// work (shard write lock held, state loaded).
func (s *Service) cancelOrder(ctx context.Context, sh *symbolShard, principal identity.Principal, m Market, st *engineState, orderID string) (*Order, error) {
	now := s.Now()
	if err := s.processExpiries(ctx, st, now); err != nil {
		return nil, err
	}
	order, ok := st.Orders[orderID]
	if !ok {
		// V29: archived orders are terminal; same response as a
		// hot terminal order (owner mismatch stays not-found).
		archived, found, err := s.store.ArchivedOrder(ctx, m.Symbol, orderID)
		if err != nil {
			return nil, err
		}
		if found && archived.OwnerUID == principal.ID {
			return nil, ErrOrderState
		}
		return nil, ErrNotFound
	}
	if order.OwnerUID != principal.ID {
		return nil, ErrNotFound
	}
	if !order.Status.Resting() && order.Status != OrderPendingTrigger {
		return nil, ErrOrderState
	}
	cmd := Command{Symbol: m.Symbol, Seq: st.Seq + 1, Kind: "cancel",
		OrderID: orderID, OwnerUID: principal.ID, CreatedAt: now}
	cmd.Hash = commandHash(cmd)
	if err := s.store.AppendCommand(ctx, cmd, sh.epoch); err != nil {
		return nil, err
	}
	st.Seq = cmd.Seq
	canceled, _ := applyCancelAny(st, orderID, cmd.Seq, now)
	if canceled.HoldRemaining.Sign() > 0 {
		if _, _, err := s.ledger.ReleaseHold(ctx, s.actor, canceled.HoldID,
			canceled.HoldRemaining, releaseKey(canceled.ID, cmd.Seq)); err != nil {
			return nil, err
		}
		canceled.HoldRemaining = ledger.Zero()
	}
	if err := s.store.SaveState(ctx, m.Symbol, sh.epoch, st, now); err != nil {
		return nil, err
	}
	return canceled, nil
}

// ReplaceOrder is cancel + new order (priority resets). The new order is
// validated first; if placement then fails, the old order stays canceled.
func (s *Service) ReplaceOrder(ctx context.Context, principal identity.Principal, symbol, orderID string, req PlaceRequest) (*Order, error) {
	m, err := s.Market(symbol)
	if err != nil {
		return nil, err
	}
	req.Symbol = m.Symbol
	if err := s.validatePlace(m, req); err != nil {
		return nil, err
	}
	if _, err := s.CancelOrder(ctx, principal, symbol, orderID); err != nil {
		return nil, err
	}
	order, _, err := s.PlaceOrder(ctx, principal, req)
	return order, err
}

// Orders returns full order history for a symbol (optionally one
// owner), placement order: archived (V29) merged with hot, hot
// winning on overlap. Identical to the pre-archival response.
// Hot orders are snapshotted under the read lock and the archive
// query runs unlocked (V32): holding the lock across archive I/O
// serialized every writer behind history reads under parallel
// load. The merge dedupes by id (hot wins), so an order evicted
// between snapshot and archive read appears once, as of snapshot.
func (s *Service) Orders(ctx context.Context, symbol, ownerUID string) ([]*Order, error) {
	m, err := s.Market(symbol)
	if err != nil {
		return nil, err
	}
	st, unlock, err := s.lockStateRead(ctx, m)
	if err != nil {
		return nil, err
	}
	hot := make(map[string]bool, len(st.Orders))
	var out []*Order
	for _, o := range st.Orders {
		hot[o.ID] = true
		if ownerUID == "" || o.OwnerUID == ownerUID {
			out = append(out, cloneOrder(o))
		}
	}
	unlock()
	archived, err := s.store.ArchivedOrders(ctx, m.Symbol, ownerUID)
	if err != nil {
		return nil, err
	}
	for _, o := range archived {
		if !hot[o.ID] {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out, nil
}

func (s *Service) OrderByID(ctx context.Context, symbol, ownerUID, orderID string) (*Order, error) {
	m, err := s.Market(symbol)
	if err != nil {
		return nil, err
	}
	st, unlock, err := s.lockStateRead(ctx, m)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if o, ok := st.Orders[orderID]; ok {
		if ownerUID == "" || o.OwnerUID == ownerUID {
			return cloneOrder(o), nil
		}
		return nil, ErrNotFound
	}
	archived, found, err := s.store.ArchivedOrder(ctx, m.Symbol, orderID)
	if err != nil {
		return nil, err
	}
	if found && (ownerUID == "" || archived.OwnerUID == ownerUID) {
		return archived, nil
	}
	return nil, ErrNotFound
}

// OwnTrades returns fills where the user was buyer or seller.
func (s *Service) OwnTrades(ctx context.Context, symbol, ownerUID string, limit int) ([]Trade, error) {
	m, err := s.Market(symbol)
	if err != nil {
		return nil, err
	}
	st, unlock, err := s.lockStateRead(ctx, m)
	if err != nil {
		return nil, err
	}
	defer unlock()
	var hot []Trade
	for _, tr := range st.Trades {
		if tr.BuyerUID == ownerUID || tr.SellerUID == ownerUID {
			hot = append(hot, tr)
		}
	}
	// Hot own trades are the newest own trades; only consult the
	// archive when the limit reaches past them (V29).
	if limit > 0 && len(hot) >= limit {
		return newestTrades(hot, limit), nil
	}
	archived, err := s.store.ArchivedOwnTrades(ctx, m.Symbol, ownerUID, limit)
	if err != nil {
		return nil, err
	}
	return newestTrades(mergeTrades(archived, hot), limit), nil
}

// --- Local market data (fills only; empty market = empty) ---

type DepthLevel struct {
	PriceTicks int64  `json:"price_ticks"`
	Price      string `json:"price"`
	QtyLots    int64  `json:"qty_lots"`
	Quantity   string `json:"quantity"`
	Orders     int    `json:"orders"`
}

type Depth struct {
	Symbol string       `json:"symbol"`
	Seq    int64        `json:"seq"`
	Source string       `json:"source"` // internal_execution
	Bids   []DepthLevel `json:"bids"`
	Asks   []DepthLevel `json:"asks"`
}

func (s *Service) Depth(ctx context.Context, symbol string, limit int) (Depth, error) {
	m, err := s.Market(symbol)
	if err != nil {
		return Depth{}, err
	}
	st, unlock, err := s.lockStateRead(ctx, m)
	if err != nil {
		return Depth{}, err
	}
	defer unlock()
	aggregate := func(side Side) []DepthLevel {
		// V32: stop at the limit-th level and format quantities
		// once per level. The previous form aggregated the whole
		// book and ran a big-int decimal conversion per order,
		// so depth cost grew with book size under parallel load.
		levels := []DepthLevel{}
		for _, o := range st.bookView(side) {
			if n := len(levels); n > 0 && levels[n-1].PriceTicks == o.PriceTicks {
				levels[n-1].QtyLots += displayLots(o)
				levels[n-1].Orders++
				continue
			}
			if limit > 0 && len(levels) >= limit {
				break
			}
			levels = append(levels, DepthLevel{PriceTicks: o.PriceTicks,
				Price: m.PriceDecimal(o.PriceTicks), QtyLots: displayLots(o), Orders: 1})
		}
		for i := range levels {
			levels[i].Quantity = m.QtyDecimal(levels[i].QtyLots)
		}
		return levels
	}
	return Depth{Symbol: m.Symbol, Seq: st.Seq, Source: "internal_execution",
		Bids: aggregate(Buy), Asks: aggregate(Sell)}, nil
}

// FillsForOrder returns every recorded fill involving the order, across
// all markets, newest first. Fills are derived from the trade store (the
// order's own fills); there is no separate fills table. An order with no
// fills returns an empty list, not an error — the caller checks the
// order exists first.
func (s *Service) FillsForOrder(ctx context.Context, orderID string) ([]Trade, error) {
	out := []Trade{}
	// V33: per-symbol snapshots taken sequentially (one shard
	// read lock at a time), not one global-lock snapshot across
	// markets. A fill landing on a later symbol during the read
	// may or may not appear; see docs/engine-persistence.md V33.
	for _, m := range s.marketsList() {
		st, unlock, err := s.lockStateRead(ctx, m)
		if err != nil {
			return nil, err
		}
		// Preserve the historical bound exactly: fills are
		// searched within each market's newest 10,000 trades
		// (V31 indexed query instead of scanning them).
		minOrdinal := st.tradeTotal() - 10000
		if minOrdinal < 0 {
			minOrdinal = 0
		}
		var hot []Trade
		for i, tr := range st.Trades {
			if st.TradeBase+int64(i) >= minOrdinal &&
				(tr.MakerOrderID == orderID || tr.TakerOrderID == orderID) {
				hot = append(hot, tr)
			}
		}
		unlock()
		archived, err := s.store.ArchivedFills(ctx, m.Symbol, orderID, minOrdinal)
		if err != nil {
			return nil, err
		}
		merged := mergeTrades(archived, hot)
		out = append(out, newestTrades(merged, 0)...)
	}
	return out, nil
}

func (s *Service) RecentTrades(ctx context.Context, symbol string, limit int) ([]Trade, int64, error) {
	m, err := s.Market(symbol)
	if err != nil {
		return nil, 0, err
	}
	st, unlock, err := s.lockStateRead(ctx, m)
	if err != nil {
		return nil, 0, err
	}
	defer unlock()
	if limit > 0 && len(st.Trades) >= limit {
		return newestTrades(st.Trades, limit), st.Seq, nil
	}
	archived, err := s.store.ArchivedRecentTrades(ctx, m.Symbol, limit)
	if err != nil {
		return nil, 0, err
	}
	return newestTrades(mergeTrades(archived, st.Trades), limit), st.Seq, nil
}

type Ticker struct {
	Symbol         string       `json:"symbol"`
	Seq            int64        `json:"seq"`
	Source         string       `json:"source"`
	Status         MarketStatus `json:"status"`
	BestBid        string       `json:"best_bid,omitempty"`
	BestAsk        string       `json:"best_ask,omitempty"`
	LastTrade      string       `json:"last_trade,omitempty"`
	High24h        string       `json:"high_24h,omitempty"`
	Low24h         string       `json:"low_24h,omitempty"`
	Change24hBps   *int64       `json:"change_24h_bps,omitempty"`
	VolumeBase24h  string       `json:"volume_base_24h"`
	VolumeQuote24h string       `json:"volume_quote_24h"`
	Trades24h      int          `json:"trades_24h"`
}

func (s *Service) Ticker(ctx context.Context, symbol string) (Ticker, error) {
	m, err := s.Market(symbol)
	if err != nil {
		return Ticker{}, err
	}
	st, unlock, err := s.lockStateRead(ctx, m)
	if err != nil {
		return Ticker{}, err
	}
	defer unlock()
	t := Ticker{Symbol: m.Symbol, Seq: st.Seq, Source: "internal_execution", Status: m.Status,
		VolumeBase24h: "0", VolumeQuote24h: "0"}
	if best := st.bestResting(Buy); best != nil {
		t.BestBid = m.PriceDecimal(best.PriceTicks)
	}
	if best := st.bestResting(Sell); best != nil {
		t.BestAsk = m.PriceDecimal(best.PriceTicks)
	}
	if len(st.Trades) > 0 {
		t.LastTrade = m.PriceDecimal(st.Trades[len(st.Trades)-1].PriceTicks)
	}
	cutoff := s.Now().Add(-24 * time.Hour)
	// V31: 24h stats aggregate the evicted set in the store
	// (SQL / archive scan) and merge the bounded hot window,
	// instead of materialising every trade in the window.
	stats, ok, err := s.store.ArchivedTickerStats(ctx, m.Symbol, cutoff)
	mergedAlready := false
	if err != nil {
		return Ticker{}, err
	}
	if !ok {
		// Unprimed store: fall back to the V29 merge path.
		archived, err := s.store.ArchivedTradesSince(ctx, m.Symbol, cutoff)
		if err != nil {
			return Ticker{}, err
		}
		trades := mergeTrades(archived, st.Trades)
		stats = TickerStats{VolumeBase: ledger.Zero(), VolumeQuote: ledger.Zero()}
		for _, tr := range trades {
			stats.LastOverall = tr.PriceTicks
			if tr.CreatedAt.Before(cutoff) {
				continue
			}
			if stats.Trades == 0 {
				stats.First, stats.High, stats.Low = tr.PriceTicks, tr.PriceTicks, tr.PriceTicks
			}
			if tr.PriceTicks > stats.High {
				stats.High = tr.PriceTicks
			}
			if tr.PriceTicks < stats.Low {
				stats.Low = tr.PriceTicks
			}
			stats.Last = tr.PriceTicks
			stats.VolumeBase = stats.VolumeBase.Add(tr.BaseAmount)
			stats.VolumeQuote = stats.VolumeQuote.Add(tr.QuoteAmount)
			stats.Trades++
		}
		// Hot trades are already in stats via the merge; do not
		// add them again below.
		mergedAlready = true
	}
	if t.LastTrade == "" && stats.LastOverall > 0 {
		t.LastTrade = m.PriceDecimal(stats.LastOverall)
	}
	first, high, low, last := stats.First, stats.High, stats.Low, stats.Last
	volBase, volQuote := stats.VolumeBase, stats.VolumeQuote
	t.Trades24h = stats.Trades
	hotTrades := st.Trades
	if mergedAlready {
		hotTrades = nil
	}
	for _, tr := range hotTrades {
		if tr.CreatedAt.Before(cutoff) {
			continue
		}
		if t.Trades24h == 0 {
			first, high, low = tr.PriceTicks, tr.PriceTicks, tr.PriceTicks
		}
		if tr.PriceTicks > high {
			high = tr.PriceTicks
		}
		if tr.PriceTicks < low {
			low = tr.PriceTicks
		}
		last = tr.PriceTicks
		volBase = volBase.Add(tr.BaseAmount)
		volQuote = volQuote.Add(tr.QuoteAmount)
		t.Trades24h++
	}
	if t.Trades24h > 0 {
		t.High24h = m.PriceDecimal(high)
		t.Low24h = m.PriceDecimal(low)
		change := (last - first) * 10000 / first
		t.Change24hBps = &change
		t.VolumeBase24h = formatAtomic(volBase, m.baseDecimals())
		t.VolumeQuote24h = formatAtomic(volQuote, m.quoteDecimals())
	}
	return t, nil
}

func formatAtomic(amt ledger.Amount, decimals int) string {
	// assets.FormatDecimal via big value.
	return formatBig(amt.Big(), decimals)
}

type Candle struct {
	OpenTime   time.Time `json:"open_time"`
	Open       string    `json:"open"`
	High       string    `json:"high"`
	Low        string    `json:"low"`
	Close      string    `json:"close"`
	VolumeBase string    `json:"volume_base"`
	Trades     int       `json:"trades"`
}

var candleIntervals = map[string]time.Duration{
	"1m": time.Minute, "5m": 5 * time.Minute, "15m": 15 * time.Minute,
	"1h": time.Hour, "1d": 24 * time.Hour,
}

// Candles derives UTC buckets solely from local fills.
func (s *Service) Candles(ctx context.Context, symbol, interval string, limit int) ([]Candle, int64, error) {
	m, err := s.Market(symbol)
	if err != nil {
		return nil, 0, err
	}
	dur, ok := candleIntervals[interval]
	if !ok {
		return nil, 0, fmt.Errorf("%w: interval 1m|5m|15m|1h|1d", ErrValidation)
	}
	st, unlock, err := s.lockStateRead(ctx, m)
	if err != nil {
		return nil, 0, err
	}
	defer unlock()
	// V31: archived buckets aggregate in the store (SQL /
	// maintained aggregates); only the bounded hot window is
	// bucketed here. Archived trades are the chronological
	// prefix, so a bucket present on both sides takes its open
	// from the archive and its close from hot.
	buckets := map[int64]*CandleBucket{}
	var keys []int64
	add := func(key int64, b *CandleBucket) {
		buckets[key] = b
		keys = append(keys, key)
	}
	hotKeys := map[int64]bool{}
	for _, tr := range st.Trades {
		hotKeys[tr.CreatedAt.UTC().Truncate(dur).Unix()] = true
	}
	fetchLimit := 0
	if limit > 0 {
		// Any archived bucket older than the newest
		// limit+len(hotKeys) cannot reach the final page:
		// at least limit distinct newer buckets exist.
		fetchLimit = limit + len(hotKeys)
	}
	archived, ok, err := s.store.ArchivedCandleBuckets(ctx, m.Symbol, int64(dur/time.Second), fetchLimit)
	if err != nil {
		return nil, 0, err
	}
	if !ok {
		// Unprimed store: fall back to the V29 merge path.
		all, err := s.store.ArchivedTrades(ctx, m.Symbol)
		if err != nil {
			return nil, 0, err
		}
		for _, tr := range mergeTrades(all, st.Trades) {
			key := tr.CreatedAt.UTC().Truncate(dur).Unix()
			b := buckets[key]
			if b == nil {
				b = &CandleBucket{OpenUnix: key, Open: tr.PriceTicks,
					High: tr.PriceTicks, Low: tr.PriceTicks, VolumeBase: ledger.Zero()}
				add(key, b)
			}
			if tr.PriceTicks > b.High {
				b.High = tr.PriceTicks
			}
			if tr.PriceTicks < b.Low {
				b.Low = tr.PriceTicks
			}
			b.Close = tr.PriceTicks
			b.VolumeBase = b.VolumeBase.Add(tr.BaseAmount)
			b.Trades++
		}
	} else {
		for i := range archived {
			b := archived[i]
			add(b.OpenUnix, &b)
		}
		for _, tr := range st.Trades {
			key := tr.CreatedAt.UTC().Truncate(dur).Unix()
			b := buckets[key]
			if b == nil {
				b = &CandleBucket{OpenUnix: key, Open: tr.PriceTicks,
					High: tr.PriceTicks, Low: tr.PriceTicks, VolumeBase: ledger.Zero()}
				add(key, b)
			}
			if tr.PriceTicks > b.High {
				b.High = tr.PriceTicks
			}
			if tr.PriceTicks < b.Low {
				b.Low = tr.PriceTicks
			}
			b.Close = tr.PriceTicks
			b.VolumeBase = b.VolumeBase.Add(tr.BaseAmount)
			b.Trades++
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	out := []Candle{}
	for _, key := range keys {
		b := buckets[key]
		out = append(out, Candle{
			OpenTime: time.Unix(key, 0).UTC(),
			Open:     m.PriceDecimal(b.Open), High: m.PriceDecimal(b.High),
			Low: m.PriceDecimal(b.Low), Close: m.PriceDecimal(b.Close),
			VolumeBase: formatAtomic(b.VolumeBase, m.baseDecimals()), Trades: b.Trades,
		})
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, st.Seq, nil
}

// EventsAfter supports SSE/polling gap recovery by sequence.
func (s *Service) EventsAfter(ctx context.Context, symbol string, afterSeq int64) ([]Event, int64, error) {
	m, err := s.Market(symbol)
	if err != nil {
		return nil, 0, err
	}
	st, unlock, err := s.lockStateRead(ctx, m)
	if err != nil {
		return nil, 0, err
	}
	defer unlock()
	archived, err := s.store.ArchivedEventsAfter(ctx, m.Symbol, afterSeq)
	if err != nil {
		return nil, 0, err
	}
	out := archived
	if out == nil {
		out = []Event{}
	}
	for _, e := range st.Events {
		if e.Seq > afterSeq {
			out = append(out, e)
		}
	}
	return out, st.Seq, nil
}

// Commands exports the retained durable log tail (replay/audit;
// staff or tests). Entries at/below snapshot tip minus the journal
// retention window are pruned at compaction (V28), so this is a
// bounded recent window, not genesis-to-now history; order/trade
// read models and ledger journals retain the full record.
func (s *Service) Commands(ctx context.Context, symbol string) ([]Command, error) {
	m, err := s.Market(symbol)
	if err != nil {
		return nil, err
	}
	return s.store.CommandsAfter(ctx, m.Symbol, 0)
}

func svcNow() time.Time { return time.Now().UTC() }

// OrdersPage returns one page of order history, newest first
// (created_at desc, id desc tiebreak), with status/date filters.
// PostgreSQL pushes filter+pagination into SQL over the read
// model (V31) and hot payloads overlay the page; the memory store
// pages the merged archive+hot set. hasMore reports whether a
// further page exists. This replaces loading the full history to
// slice one page in the handler. Hot orders are snapshotted under
// the read lock; store queries run unlocked (V32, see Orders).
func (s *Service) OrdersPage(ctx context.Context, symbol, ownerUID, status string, from, to time.Time, limit, offset int) ([]*Order, bool, error) {
	m, err := s.Market(symbol)
	if err != nil {
		return nil, false, err
	}
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	page, hasMore, supported, err := s.store.OrdersPage(ctx, m.Symbol, ownerUID, status, from, to, limit, offset)
	if err != nil {
		return nil, false, err
	}
	if supported {
		st, unlock, err := s.lockStateRead(ctx, m)
		if err != nil {
			return nil, false, err
		}
		for i, o := range page {
			if h, ok := st.Orders[o.ID]; ok {
				page[i] = cloneOrder(h)
			}
		}
		unlock()
		return page, hasMore, nil
	}
	st, unlock, err := s.lockStateRead(ctx, m)
	if err != nil {
		return nil, false, err
	}
	hotIDs := make(map[string]bool, len(st.Orders))
	var hot []*Order
	for _, o := range st.Orders {
		hotIDs[o.ID] = true
		if ownerUID == "" || o.OwnerUID == ownerUID {
			hot = append(hot, cloneOrder(o))
		}
	}
	unlock()
	archived, err := s.store.ArchivedOrders(ctx, m.Symbol, ownerUID)
	if err != nil {
		return nil, false, err
	}
	all := hot
	for _, o := range archived {
		if !hotIDs[o.ID] {
			all = append(all, o)
		}
	}
	var filtered []*Order
	for _, o := range all {
		if status != "" && string(o.Status) != status {
			continue
		}
		if !from.IsZero() && o.CreatedAt.Before(from) {
			continue
		}
		if !to.IsZero() && o.CreatedAt.After(to) {
			continue
		}
		filtered = append(filtered, o)
	}
	sort.Slice(filtered, func(i, j int) bool {
		if !filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
			return filtered[i].CreatedAt.After(filtered[j].CreatedAt)
		}
		return filtered[i].ID > filtered[j].ID
	})
	if offset > len(filtered) {
		offset = len(filtered)
	}
	end := offset + limit
	hasMore = end < len(filtered)
	if end > len(filtered) {
		end = len(filtered)
	}
	return filtered[offset:end], hasMore, nil
}
