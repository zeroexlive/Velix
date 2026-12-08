// Package trading is Velix Phase 4: spot markets, deterministic matching,
// local market data and trade settlement against the Phase 2 ledger.
//
// Boundaries (MASTER-PROMPT.md §6/§7, v6 market-data boundary): markets
// are DISABLED by default and only enabled as enabled_sandbox by explicit
// sandbox configuration; the order book, trades, candles and 24h stats
// come exclusively from local fills (empty market = empty, never imported
// or simulated); Ourbit is reference price/klines only (see reference.go);
// no leverage/futures/fiat, no fake liquidity/volume/prices. Settlement
// posts one balanced ledger journal per fill; fees are taken in the
// received asset with floor rounding (published, never negative).
package trading

import (
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/zeroexlive/Velix/internal/assets"
	"github.com/zeroexlive/Velix/internal/ledger"
)

var (
	ErrValidation       = errors.New("trading: validation failed")
	ErrUnknownMarket    = errors.New("trading: unknown market")
	ErrMarketDisabled   = errors.New("trading: market disabled")
	ErrMarketHalted     = errors.New("trading: market halted")
	ErrNotFound         = errors.New("trading: not found")
	ErrForbidden        = errors.New("trading: forbidden")
	ErrIdempotencyClash = errors.New("trading: client order id reused with different payload")
	ErrOrderState       = errors.New("trading: order state does not allow this operation")
	ErrFenced           = errors.New("trading: writer fenced by a newer engine epoch")
	ErrSequenceGap      = errors.New("trading: engine command sequence gap")
	ErrReferenceOff     = errors.New("trading: Ourbit reference feed not enabled")
)

type MarketStatus string

const (
	MarketDisabled       MarketStatus = "disabled"
	MarketHalted         MarketStatus = "halted"
	MarketEnabledSandbox MarketStatus = "enabled_sandbox"
)

// Market is one spot symbol. Prices are integer ticks (TickAtomic quote
// atomic units per 1.0 base), quantities integer lots (LotAtomic base
// atomic units per lot). Notional per lot-tick must be an exact integer
// number of quote atomic units or the market definition is invalid.
type Market struct {
	Symbol          string       `json:"symbol"` // ETHUSDT
	Display         string       `json:"display"`
	BaseAsset       string       `json:"base_asset"`
	QuoteAsset      string       `json:"quote_asset"`
	TickAtomic      string       `json:"tick_atomic"` // quote atomic per 1.0 base per tick
	LotAtomic       string       `json:"lot_atomic"`  // base atomic per lot
	MinNotional     string       `json:"min_notional_atomic"`
	FeeSchedule     string       `json:"fee_schedule_version"`
	MakerFeeBps     int64        `json:"maker_fee_bps"`
	TakerFeeBps     int64        `json:"taker_fee_bps"`
	ReferenceSymbol string       `json:"reference_symbol,omitempty"` // Ourbit allowlist symbol
	Status          MarketStatus `json:"status"`
}

func (m Market) baseDecimals() int  { a, _ := assets.Lookup(m.BaseAsset); return a.Decimals }
func (m Market) quoteDecimals() int { a, _ := assets.Lookup(m.QuoteAsset); return a.Decimals }

func bigOf(s string) *big.Int {
	v, _ := new(big.Int).SetString(s, 10)
	return v
}

// notionalPerLotTick is quote atomic units for 1 lot at 1 tick (exact).
func (m Market) notionalPerLotTick() *big.Int {
	num := new(big.Int).Mul(bigOf(m.LotAtomic), bigOf(m.TickAtomic))
	den := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(m.baseDecimals())), nil)
	return num.Quo(num, den)
}

func (m Market) validate() error {
	if _, ok := assets.Lookup(m.BaseAsset); !ok {
		return fmt.Errorf("%w: base asset %s", ErrValidation, m.BaseAsset)
	}
	if _, ok := assets.Lookup(m.QuoteAsset); !ok {
		return fmt.Errorf("%w: quote asset %s", ErrValidation, m.QuoteAsset)
	}
	if m.BaseAsset == m.QuoteAsset {
		return fmt.Errorf("%w: base == quote", ErrValidation)
	}
	num := new(big.Int).Mul(bigOf(m.LotAtomic), bigOf(m.TickAtomic))
	den := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(m.baseDecimals())), nil)
	if bigOf(m.LotAtomic).Sign() <= 0 || bigOf(m.TickAtomic).Sign() <= 0 ||
		new(big.Int).Rem(num, den).Sign() != 0 {
		return fmt.Errorf("%w: tick/lot notional not exact for %s", ErrValidation, m.Symbol)
	}
	if m.MakerFeeBps < 0 || m.TakerFeeBps < 0 || m.MakerFeeBps >= 10000 || m.TakerFeeBps >= 10000 {
		return fmt.Errorf("%w: fee bps out of range", ErrValidation)
	}
	return nil
}

// Notional returns exact quote atomic units for qtyLots at priceTicks.
func (m Market) Notional(qtyLots, priceTicks int64) ledger.Amount {
	v := new(big.Int).Mul(big.NewInt(qtyLots), big.NewInt(priceTicks))
	v.Mul(v, m.notionalPerLotTick())
	amt, _ := ledger.FromBig(v)
	return amt
}

// BaseAmount returns exact base atomic units for qtyLots.
func (m Market) BaseAmount(qtyLots int64) ledger.Amount {
	v := new(big.Int).Mul(big.NewInt(qtyLots), bigOf(m.LotAtomic))
	amt, _ := ledger.FromBig(v)
	return amt
}

// PriceDecimal renders ticks as a quote decimal string.
func (m Market) PriceDecimal(priceTicks int64) string {
	v := new(big.Int).Mul(big.NewInt(priceTicks), bigOf(m.TickAtomic))
	return assets.FormatDecimal(v, m.quoteDecimals())
}

// QtyDecimal renders lots as a base decimal string.
func (m Market) QtyDecimal(qtyLots int64) string {
	return assets.FormatDecimal(m.BaseAmount(qtyLots).Big(), m.baseDecimals())
}

// ParsePrice converts a quote decimal string to exact ticks.
func (m Market) ParsePrice(s string) (int64, error) {
	v, err := assets.ParseDecimal(s, m.quoteDecimals())
	if err != nil {
		return 0, fmt.Errorf("%w: price %q", ErrValidation, s)
	}
	q, r := new(big.Int).QuoRem(v, bigOf(m.TickAtomic), new(big.Int))
	if r.Sign() != 0 || !q.IsInt64() || q.Sign() <= 0 || q.Int64() > 1_000_000_000_000 {
		return 0, fmt.Errorf("%w: price not an exact positive tick multiple", ErrValidation)
	}
	return q.Int64(), nil
}

// ParseQty converts a base decimal string to exact lots.
func (m Market) ParseQty(s string) (int64, error) {
	v, err := assets.ParseDecimal(s, m.baseDecimals())
	if err != nil {
		return 0, fmt.Errorf("%w: quantity %q", ErrValidation, s)
	}
	q, r := new(big.Int).QuoRem(v, bigOf(m.LotAtomic), new(big.Int))
	if r.Sign() != 0 || !q.IsInt64() || q.Sign() <= 0 || q.Int64() > 1_000_000_000_000 {
		return 0, fmt.Errorf("%w: quantity not an exact positive lot multiple", ErrValidation)
	}
	return q.Int64(), nil
}

// ParseQuoteBudget converts a quote decimal string to atomic units.
func (m Market) ParseQuoteBudget(s string) (ledger.Amount, error) {
	v, err := assets.ParseDecimal(s, m.quoteDecimals())
	if err != nil {
		return ledger.Zero(), fmt.Errorf("%w: quote budget %q", ErrValidation, s)
	}
	return ledger.FromBig(v)
}

func feeFloor(amount ledger.Amount, bps int64) ledger.Amount {
	if bps == 0 || amount.Sign() <= 0 {
		return ledger.Zero()
	}
	v := new(big.Int).Mul(amount.Big(), big.NewInt(bps))
	v.Quo(v, big.NewInt(10000))
	amt, _ := ledger.FromBig(v)
	return amt
}

// DefaultFeeSchedule is the fee schedule every market starts on,
// including markets created at runtime (V21): v1, 10 bps maker / 20 bps
// taker, matching the modelled registry markets.
const (
	DefaultFeeSchedule = "v1"
	DefaultMakerFeeBps = int64(10)
	DefaultTakerFeeBps = int64(20)
)

// registry is the modeled market set: DISABLED by default, no BTC.
var registry = []Market{
	{
		Symbol: "ETHUSDT", Display: "ETH/USDT", BaseAsset: "ETH", QuoteAsset: "USDT",
		TickAtomic:  "10000000000000000",    // 0.01 USDT per ETH per tick
		LotAtomic:   "1000000000000000",     // 0.001 ETH per lot
		MinNotional: "10000000000000000000", // 10 USDT
		FeeSchedule: "v1", MakerFeeBps: 10, TakerFeeBps: 20,
		ReferenceSymbol: "ETHUSDT", Status: MarketDisabled,
	},
	{
		Symbol: "SOLUSDT", Display: "SOL/USDT", BaseAsset: "SOL", QuoteAsset: "USDT",
		TickAtomic:  "10000000000000000",    // 0.01 USDT per SOL per tick
		LotAtomic:   "10000000",             // 0.01 SOL per lot
		MinNotional: "10000000000000000000", // 10 USDT
		FeeSchedule: "v1", MakerFeeBps: 10, TakerFeeBps: 20,
		ReferenceSymbol: "SOLUSDT", Status: MarketDisabled,
	},
}

func lookupMarket(symbol string) (Market, bool) {
	for _, m := range registry {
		if m.Symbol == symbol {
			return m, true
		}
	}
	return Market{}, false
}

type Side string

const (
	Buy  Side = "buy"
	Sell Side = "sell"
)

type OrderType string

const (
	Limit   OrderType = "limit"
	Market_ OrderType = "market"
)

type TimeInForce string

const (
	GTC      TimeInForce = "GTC"
	IOC      TimeInForce = "IOC"
	FOK      TimeInForce = "FOK"
	PostOnly TimeInForce = "POST_ONLY"
)

type OrderStatus string

const (
	OrderPendingTrigger  OrderStatus = "pending_trigger"
	OrderOpen            OrderStatus = "open"
	OrderPartiallyFilled OrderStatus = "partially_filled"
	OrderFilled          OrderStatus = "filled"
	OrderCanceled        OrderStatus = "canceled"
	OrderRejected        OrderStatus = "rejected"
	OrderExpired         OrderStatus = "expired"
)

func (s OrderStatus) Terminal() bool {
	return s == OrderFilled || s == OrderCanceled || s == OrderRejected || s == OrderExpired
}
func (s OrderStatus) Resting() bool { return s == OrderOpen || s == OrderPartiallyFilled }

// Order is one spot order. PriceTicks is the limit price, or the slippage
// collar for market orders. QtyLots is 0 for market buys (QuoteBudget set).
type Order struct {
	ID            string        `json:"id"`
	ClientOrderID string        `json:"client_order_id"`
	OwnerUID      string        `json:"owner_uid"`
	Symbol        string        `json:"symbol"`
	Side          Side          `json:"side"`
	Type          OrderType     `json:"type"`
	TIF           TimeInForce   `json:"time_in_force"`
	PriceTicks    int64         `json:"price_ticks"`
	QtyLots       int64         `json:"qty_lots"`
	QuoteBudget   ledger.Amount `json:"quote_budget_atomic"`
	FilledLots    int64         `json:"filled_lots"`
	FilledQuote   ledger.Amount `json:"filled_quote_atomic"`
	Status        OrderStatus   `json:"status"`
	RejectReason  string        `json:"reject_reason,omitempty"`
	HoldID        string        `json:"hold_id,omitempty"`
	HoldAsset     string        `json:"hold_asset,omitempty"`
	HoldAmount    ledger.Amount `json:"hold_amount_atomic"`
	HoldRemaining ledger.Amount `json:"hold_remaining_atomic"`
	Seq           int64         `json:"seq"`
	// Phase 8 advanced orders. TriggerTicks/TrailingBps make the order
	// conditional on the LOCAL last trade only (never Ourbit reference).
	// DisplayLots is iceberg displayed quantity (post-only); depth shows
	// DisplayRemaining only. OCOGroup links a pair: a fill/trigger of one
	// cancels the sibling. Maker/TakerFeeBps snapshot the fee schedule
	// (incl. MM programme override) at placement for replay determinism.
	TriggerTicks     int64      `json:"trigger_ticks,omitempty"`
	TrailingBps      int64      `json:"trailing_bps,omitempty"`
	PeakTicks        int64      `json:"peak_ticks,omitempty"`
	OCOGroup         string     `json:"oco_group,omitempty"`
	DisplayLots      int64      `json:"display_lots,omitempty"`
	DisplayRemaining int64      `json:"display_remaining,omitempty"`
	PrioritySeq      int64      `json:"priority_seq,omitempty"`
	MakerFeeBps      int64      `json:"maker_fee_bps,omitempty"`
	TakerFeeBps      int64      `json:"taker_fee_bps,omitempty"`
	FeeSnapshot      bool       `json:"fee_snapshot,omitempty"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`
	TriggeredAt      *time.Time `json:"triggered_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

func (o *Order) RemainingLots() int64 {
	if o.QtyLots == 0 {
		return 0
	}
	return o.QtyLots - o.FilledLots
}

// Trade is one fill between a maker and taker order at the maker price.
type Trade struct {
	ID             string        `json:"id"`
	Symbol         string        `json:"symbol"`
	Seq            int64         `json:"seq"`
	PriceTicks     int64         `json:"price_ticks"`
	QtyLots        int64         `json:"qty_lots"`
	BaseAmount     ledger.Amount `json:"base_amount_atomic"`
	QuoteAmount    ledger.Amount `json:"quote_amount_atomic"`
	MakerOrderID   string        `json:"maker_order_id"`
	TakerOrderID   string        `json:"taker_order_id"`
	BuyerUID       string        `json:"buyer_uid"`
	SellerUID      string        `json:"seller_uid"`
	BuyerFeeBase   ledger.Amount `json:"buyer_fee_base_atomic"`
	SellerFeeQuote ledger.Amount `json:"seller_fee_quote_atomic"`
	JournalID      string        `json:"journal_id,omitempty"`
	CreatedAt      time.Time     `json:"created_at"`
}

// Event is a market-data event with per-symbol sequence for gap recovery.
type Event struct {
	Symbol    string    `json:"symbol"`
	Seq       int64     `json:"seq"`
	Type      string    `json:"type"` // trade | depth | order
	Payload   string    `json:"payload"`
	CreatedAt time.Time `json:"created_at"`
}

// Command is one durable engine command (place/cancel). Replay of the
// command log deterministically rebuilds book/orders/trades.
type Command struct {
	Symbol    string    `json:"symbol"`
	Seq       int64     `json:"seq"`
	Kind      string    `json:"kind"` // place | cancel | cancel_all | halt
	Order     *Order    `json:"order,omitempty"`
	OrderID   string    `json:"order_id,omitempty"`
	OwnerUID  string    `json:"owner_uid,omitempty"`
	Halted    *bool     `json:"halted,omitempty"`
	Hash      string    `json:"hash"`
	CreatedAt time.Time `json:"created_at"`
}

// Snapshot is the persisted engine state at a sequence, with checksum.
type Snapshot struct {
	Symbol    string    `json:"symbol"`
	Seq       int64     `json:"seq"`
	State     string    `json:"state"` // JSON engineState
	Checksum  string    `json:"checksum"`
	UpdatedAt time.Time `json:"updated_at"`
}

func formatBig(v *big.Int, decimals int) string {
	return assets.FormatDecimal(v, decimals)
}
