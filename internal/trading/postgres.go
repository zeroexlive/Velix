package trading

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore is the PostgreSQL Store (migration 0005). Compile-reviewed
// locally; exercised in CI against a real PostgreSQL service.
//
// V25 incremental saves: the diff caches below remember which
// read-model rows this process has already persisted (payload hash
// per order/trade, append index for events, last snapshot seq), so
// SaveState upserts only changed rows and writes a full snapshot
// only at compaction points. Caches are empty after a restart, so
// the first save re-upserts all rows once (correct; bounded once per
// restart). See docs/engine-persistence.md.
type PostgresStore struct {
	Pool *pgxpool.Pool

	mu            sync.Mutex
	orderHashes   map[string]map[string]string // symbol -> order id -> payload hash
	tradeHashes   map[string]map[string]string // symbol -> trade id -> payload hash
	eventCounts   map[string]int               // symbol -> events persisted
	snapshotSeqs  map[string]int64             // symbol -> last snapshot seq known
	snapshotKnown map[string]bool              // symbol -> snapshotSeqs is authoritative
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{
		Pool:          pool,
		orderHashes:   map[string]map[string]string{},
		tradeHashes:   map[string]map[string]string{},
		eventCounts:   map[string]int{},
		snapshotSeqs:  map[string]int64{},
		snapshotKnown: map[string]bool{},
	}
}

func (s *PostgresStore) Ping(ctx context.Context) error { return s.Pool.Ping(ctx) }

func (s *PostgresStore) ClaimWriter(ctx context.Context, symbol, token string) (int64, error) {
	var epoch int64
	err := s.Pool.QueryRow(ctx, `INSERT INTO engine_writers (symbol, epoch, token)
		VALUES ($1, 1, $2)
		ON CONFLICT (symbol) DO UPDATE
			SET epoch = engine_writers.epoch + 1, token = EXCLUDED.token, updated_at = now()
		RETURNING epoch`, symbol, token).Scan(&epoch)
	return epoch, err
}

func (s *PostgresStore) checkEpoch(ctx context.Context, tx pgx.Tx, symbol string, epoch int64) error {
	var current int64
	err := tx.QueryRow(ctx, `SELECT epoch FROM engine_writers WHERE symbol=$1 FOR UPDATE`, symbol).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && current != epoch) {
		return ErrFenced
	}
	return err
}

func (s *PostgresStore) AppendCommand(ctx context.Context, cmd Command, epoch int64) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := s.checkEpoch(ctx, tx, cmd.Symbol, epoch); err != nil {
		return err
	}
	var last int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(seq),0) FROM engine_commands WHERE symbol=$1`,
		cmd.Symbol).Scan(&last); err != nil {
		return err
	}
	if cmd.Seq != last+1 {
		return fmt.Errorf("%w: want seq %d got %d", ErrSequenceGap, last+1, cmd.Seq)
	}
	payload, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO engine_commands (symbol, seq, kind, payload, hash, created_at)
		VALUES ($1,$2,$3,$4::jsonb,$5,$6)`,
		cmd.Symbol, cmd.Seq, cmd.Kind, string(payload), cmd.Hash, cmd.CreatedAt); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) CommandsAfter(ctx context.Context, symbol string, afterSeq int64) ([]Command, error) {
	rows, err := s.Pool.Query(ctx, `SELECT payload FROM engine_commands
		WHERE symbol=$1 AND seq>$2 ORDER BY seq`, symbol, afterSeq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Command
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		var cmd Command
		if err := json.Unmarshal(payload, &cmd); err != nil {
			return nil, err
		}
		out = append(out, cmd)
	}
	return out, rows.Err()
}

// SaveState is a checkpoint (V25): epoch fencing runs on every call;
// read-model rows are upserted only when their payload changed since
// the last save in this process, and the full snapshot row is written
// only at compaction points (no snapshot yet, or >= snapshotEvery
// seqs past the last one). The command journal, appended before
// apply, is what recovery replays between compactions.
func (s *PostgresStore) SaveState(ctx context.Context, symbol string, epoch int64, st *engineState, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := s.checkEpoch(ctx, tx, symbol, epoch); err != nil {
		return err
	}
	// Diff against rows this process already persisted; collect cache
	// updates and apply them only after a successful commit.
	pendingOrders := map[string]string{}
	pendingTrades := map[string]string{}
	knownOrders := s.orderHashes[symbol]
	for _, id := range st.OrderIDs {
		o := st.Orders[id]
		payload, _ := json.Marshal(o)
		hash := checksum(string(payload))
		if knownOrders[id] == hash {
			continue
		}
		pendingOrders[id] = hash
		if _, err := tx.Exec(ctx, `INSERT INTO orders
			(id, client_order_id, owner_uid, symbol, side, type, time_in_force,
			 price_ticks, qty_lots, quote_budget, filled_lots, filled_quote,
			 status, reject_reason, hold_id, seq, payload, created_at, updated_at,
			 trigger_ticks, trailing_bps, peak_ticks, oco_group, display_lots,
			 display_remaining, priority_seq, maker_fee_bps, taker_fee_bps,
			 expires_at, triggered_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::numeric,$11,$12::numeric,$13,$14,$15,$16,$17::jsonb,$18,$19,
			 $20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30)
			ON CONFLICT (id) DO UPDATE SET filled_lots=EXCLUDED.filled_lots,
				filled_quote=EXCLUDED.filled_quote, status=EXCLUDED.status,
				reject_reason=EXCLUDED.reject_reason, hold_id=EXCLUDED.hold_id,
				payload=EXCLUDED.payload, updated_at=EXCLUDED.updated_at,
				peak_ticks=EXCLUDED.peak_ticks,
				display_remaining=EXCLUDED.display_remaining,
				priority_seq=EXCLUDED.priority_seq,
				triggered_at=EXCLUDED.triggered_at`,
			o.ID, o.ClientOrderID, o.OwnerUID, o.Symbol, string(o.Side), string(o.Type),
			string(o.TIF), o.PriceTicks, o.QtyLots, o.QuoteBudget.String(), o.FilledLots,
			o.FilledQuote.String(), string(o.Status), o.RejectReason, o.HoldID, o.Seq,
			string(payload), o.CreatedAt, o.UpdatedAt,
			o.TriggerTicks, o.TrailingBps, o.PeakTicks, o.OCOGroup, o.DisplayLots,
			o.DisplayRemaining, o.PrioritySeq, o.MakerFeeBps, o.TakerFeeBps,
			o.ExpiresAt, o.TriggeredAt); err != nil {
			return err
		}
	}
	knownTrades := s.tradeHashes[symbol]
	for _, tr := range st.Trades {
		payload, _ := json.Marshal(tr)
		hash := checksum(string(payload))
		if knownTrades[tr.ID] == hash {
			continue
		}
		pendingTrades[tr.ID] = hash
		var journalID any
		if tr.JournalID != "" {
			journalID = tr.JournalID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO trades
			(id, symbol, seq, price_ticks, qty_lots, base_amount, quote_amount,
			 maker_order_id, taker_order_id, buyer_uid, seller_uid,
			 buyer_fee_base, seller_fee_quote, journal_id, payload, created_at)
			VALUES ($1,$2,$3,$4,$5,$6::numeric,$7::numeric,$8,$9,$10,$11,$12::numeric,$13::numeric,$14,$15::jsonb,$16)
			ON CONFLICT (id) DO UPDATE SET journal_id=EXCLUDED.journal_id, payload=EXCLUDED.payload`,
			tr.ID, tr.Symbol, tr.Seq, tr.PriceTicks, tr.QtyLots, tr.BaseAmount.String(),
			tr.QuoteAmount.String(), tr.MakerOrderID, tr.TakerOrderID, tr.BuyerUID, tr.SellerUID,
			tr.BuyerFeeBase.String(), tr.SellerFeeQuote.String(), journalID, string(payload),
			tr.CreatedAt); err != nil {
			return err
		}
	}
	// Events are append-only; insert only the tail this process has
	// not persisted. A shorter slice than cached cannot happen for a
	// single writer; if it does, re-insert from zero (ON CONFLICT
	// DO NOTHING keeps it idempotent).
	eventFrom := s.eventCounts[symbol]
	if eventFrom > len(st.Events) {
		eventFrom = 0
	}
	for _, e := range st.Events[eventFrom:] {
		payload := e.Payload
		if payload == "" {
			payload = "{}"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO market_data_events (symbol, seq, type, payload, created_at)
			VALUES ($1,$2,$3,$4::jsonb,$5) ON CONFLICT DO NOTHING`,
			e.Symbol, e.Seq, e.Type, payload, e.CreatedAt); err != nil {
			return err
		}
	}
	// Compaction decision: snapshot seq from cache, else read it once
	// inside this transaction.
	snapSeq, snapKnown := s.snapshotSeqs[symbol], s.snapshotKnown[symbol]
	if !snapKnown {
		err := tx.QueryRow(ctx, `SELECT seq FROM engine_snapshots WHERE symbol=$1`, symbol).Scan(&snapSeq)
		if errors.Is(err, pgx.ErrNoRows) {
			snapSeq, snapKnown = -1, true
		} else if err != nil {
			return err
		} else {
			snapKnown = true
		}
	}
	compact := snapSeq < 0 || st.Seq-snapSeq >= snapshotEvery
	if compact {
		raw, err := st.marshal()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO engine_snapshots (symbol, seq, state, checksum, updated_at)
			VALUES ($1,$2,$3::jsonb,$4,$5)
			ON CONFLICT (symbol) DO UPDATE SET seq=EXCLUDED.seq, state=EXCLUDED.state,
				checksum=EXCLUDED.checksum, updated_at=EXCLUDED.updated_at
			WHERE engine_snapshots.seq <= EXCLUDED.seq`,
			symbol, st.Seq, raw, checksum(raw), now); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if s.orderHashes[symbol] == nil {
		s.orderHashes[symbol] = map[string]string{}
	}
	for id, hash := range pendingOrders {
		s.orderHashes[symbol][id] = hash
	}
	if s.tradeHashes[symbol] == nil {
		s.tradeHashes[symbol] = map[string]string{}
	}
	for id, hash := range pendingTrades {
		s.tradeHashes[symbol][id] = hash
	}
	s.eventCounts[symbol] = len(st.Events)
	if compact {
		s.snapshotSeqs[symbol] = st.Seq
	} else {
		s.snapshotSeqs[symbol] = snapSeq
	}
	s.snapshotKnown[symbol] = snapKnown
	return nil
}

func (s *PostgresStore) LoadSnapshot(ctx context.Context, symbol string) (Snapshot, bool, error) {
	var snap Snapshot
	var state []byte
	err := s.Pool.QueryRow(ctx, `SELECT symbol, seq, state, checksum, updated_at
		FROM engine_snapshots WHERE symbol=$1`, symbol).
		Scan(&snap.Symbol, &snap.Seq, &state, &snap.Checksum, &snap.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, false, nil
	}
	if err != nil {
		return Snapshot{}, false, err
	}
	snap.State = string(state)
	// JSONB normalizes whitespace/key order, so the stored checksum is over
	// the canonical re-marshal of the parsed state.
	st, err := unmarshalState(symbol, snap.State)
	if err != nil {
		return Snapshot{}, false, err
	}
	canonical, err := st.marshal()
	if err != nil {
		return Snapshot{}, false, err
	}
	if checksum(canonical) != snap.Checksum && checksum(snap.State) != snap.Checksum {
		return Snapshot{}, false, fmt.Errorf("%w: snapshot checksum mismatch", ErrValidation)
	}
	snap.State = canonical
	return snap, true, nil
}

// InsertMarket persists a runtime-created market row (V21) in the
// markets table (migration 0005). The row starts DISABLED; enabling
// stays operator sandbox config. A duplicate symbol (modelled registry
// seed or an earlier runtime row) is refused.
func (s *PostgresStore) InsertMarket(ctx context.Context, m Market) error {
	tag, err := s.Pool.Exec(ctx, `INSERT INTO markets
		(symbol, display, base_asset, quote_asset, tick_atomic, lot_atomic,
		 min_notional, fee_schedule, maker_fee_bps, taker_fee_bps,
		 reference_symbol, status)
		VALUES ($1,$2,$3,$4,$5::numeric,$6::numeric,$7::numeric,$8,$9,$10,$11,'disabled')
		ON CONFLICT (symbol) DO NOTHING`,
		m.Symbol, m.Display, m.BaseAsset, m.QuoteAsset, m.TickAtomic,
		m.LotAtomic, m.MinNotional, m.FeeSchedule, m.MakerFeeBps,
		m.TakerFeeBps, m.ReferenceSymbol)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: market %s already exists", ErrValidation, m.Symbol)
	}
	return nil
}

// ListMarkets returns every stored market row, sorted by symbol. The
// modelled registry seeds are rows too; callers skip symbols the
// registry already defines.
func (s *PostgresStore) ListMarkets(ctx context.Context) ([]Market, error) {
	rows, err := s.Pool.Query(ctx, `SELECT symbol, display, base_asset, quote_asset,
		tick_atomic::text, lot_atomic::text, min_notional::text, fee_schedule,
		maker_fee_bps, taker_fee_bps, reference_symbol, status
		FROM markets ORDER BY symbol`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Market
	for rows.Next() {
		var m Market
		if err := rows.Scan(&m.Symbol, &m.Display, &m.BaseAsset, &m.QuoteAsset,
			&m.TickAtomic, &m.LotAtomic, &m.MinNotional, &m.FeeSchedule,
			&m.MakerFeeBps, &m.TakerFeeBps, &m.ReferenceSymbol, &m.Status); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
