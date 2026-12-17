package trading

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore is the PostgreSQL Store (migration 0005). Compile-reviewed
// locally; exercised in CI against a real PostgreSQL service.
//
// V25/V27 incremental saves: SaveState is a checkpoint; read-model
// rows are upserted only for orders mutated since the last save
// (dirty tracking) plus appended trades/events, and compaction
// writes a delta snapshot segment (changed records only), not a
// full snapshot. The per-symbol snapshotCache is primed by
// LoadSnapshot; an unprimed save (state not loaded through this
// store) falls back to the V25 payload-hash diff over all rows and
// a full base snapshot, once. See docs/engine-persistence.md.
type PostgresStore struct {
	Pool *pgxpool.Pool

	mu          sync.Mutex
	orderHashes map[string]map[string]string // unprimed fallback diff only
	tradeHashes map[string]map[string]string // unprimed fallback diff only
	caches      map[string]snapshotCache
	epochs      map[string]int64 // last claimed epoch per symbol
	// journalRetention is the retained command-journal window
	// behind the snapshot tip (V28; tests shrink it). The floor
	// itself is durable in engine_writers.journal_floor.
	journalRetention int64
	// Hot-state archival windows (V29; tests shrink them).
	hotOrderWindow int64
	hotTradeWindow int64
	hotEventWindow int64
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{
		Pool:             pool,
		orderHashes:      map[string]map[string]string{},
		tradeHashes:      map[string]map[string]string{},
		caches:           map[string]snapshotCache{},
		epochs:           map[string]int64{},
		journalRetention: defaultJournalRetention,
		hotOrderWindow:   defaultHotOrderWindow,
		hotTradeWindow:   defaultHotTradeWindow,
		hotEventWindow:   defaultHotEventWindow,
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
	if err == nil {
		s.mu.Lock()
		s.epochs[symbol] = epoch
		s.mu.Unlock()
	}
	return epoch, err
}

// checkEpoch locks the writer row (serialising appends/saves per
// symbol), verifies the fencing epoch, and returns the durable
// journal floor (highest pruned command seq, V28).
func (s *PostgresStore) checkEpoch(ctx context.Context, tx pgx.Tx, symbol string, epoch int64) (int64, error) {
	var current, floor int64
	err := tx.QueryRow(ctx, `SELECT epoch, journal_floor FROM engine_writers WHERE symbol=$1 FOR UPDATE`, symbol).Scan(&current, &floor)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && current != epoch) {
		return 0, ErrFenced
	}
	return floor, err
}

func (s *PostgresStore) AppendCommand(ctx context.Context, cmd Command, epoch int64) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	floor, err := s.checkEpoch(ctx, tx, cmd.Symbol, epoch)
	if err != nil {
		return err
	}
	var last int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(seq),0) FROM engine_commands WHERE symbol=$1`,
		cmd.Symbol).Scan(&last); err != nil {
		return err
	}
	if floor > last {
		last = floor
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

func upsertOrderTx(ctx context.Context, tx pgx.Tx, o *Order) error {
	payload, _ := json.Marshal(o)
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
	return nil
}

func upsertTradeTx(ctx context.Context, tx pgx.Tx, tr Trade, ordinal int64) error {
	payload, _ := json.Marshal(tr)
	var journalID any
	if tr.JournalID != "" {
		journalID = tr.JournalID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO trades
		(id, symbol, seq, price_ticks, qty_lots, base_amount, quote_amount,
		 maker_order_id, taker_order_id, buyer_uid, seller_uid,
		 buyer_fee_base, seller_fee_quote, journal_id, payload, created_at, ordinal)
		VALUES ($1,$2,$3,$4,$5,$6::numeric,$7::numeric,$8,$9,$10,$11,$12::numeric,$13::numeric,$14,$15::jsonb,$16,$17)
		ON CONFLICT (id) DO UPDATE SET journal_id=EXCLUDED.journal_id, payload=EXCLUDED.payload,
			ordinal=COALESCE(EXCLUDED.ordinal, trades.ordinal)`,
		tr.ID, tr.Symbol, tr.Seq, tr.PriceTicks, tr.QtyLots, tr.BaseAmount.String(),
		tr.QuoteAmount.String(), tr.MakerOrderID, tr.TakerOrderID, tr.BuyerUID, tr.SellerUID,
		tr.BuyerFeeBase.String(), tr.SellerFeeQuote.String(), journalID, string(payload),
		tr.CreatedAt, ordinal); err != nil {
		return err
	}
	return nil
}

// SaveState is a checkpoint (V25/V27): epoch fencing runs on every
// call, in the same transaction as any writes. Read-model rows are
// upserted only for dirty orders plus appended trades/events when
// the snapshot cache is primed for this writer (the normal path,
// primed by LoadSnapshot); otherwise a one-time payload-hash diff
// over all rows runs. Compaction (no base yet, or >= snapshotEvery
// seqs past the snapshot tip) writes a delta segment of changed
// records; a full base snapshot is written only for the first
// snapshot, after maxDeltaChain deltas (rebase: base replace + delta
// delete in this transaction), or when the cache cannot be trusted.
// The command journal, appended before apply, is what recovery
// replays between compactions.
func (s *PostgresStore) SaveState(ctx context.Context, symbol string, epoch int64, st *engineState, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := s.checkEpoch(ctx, tx, symbol, epoch); err != nil {
		return err
	}
	cache := s.caches[symbol]
	primed := cache.primed && cache.epoch == epoch && !cache.countsRegressed(st) &&
		st.tradeTotal() >= cache.savedTradeCount && st.eventTotal() >= cache.savedEventCount &&
		cache.savedTradeCount >= st.TradeBase && cache.savedEventCount >= st.EventBase

	// Read-model upserts. Cache updates apply only after commit.
	pendingOrders := map[string]string{}
	pendingTrades := map[string]string{}
	if primed {
		dirty := make([]*Order, 0, len(st.dirtySave))
		for id := range st.dirtySave {
			if o := st.Orders[id]; o != nil {
				dirty = append(dirty, o)
			}
		}
		sortOrdersBySeq(dirty)
		for _, o := range dirty {
			if err := upsertOrderTx(ctx, tx, o); err != nil {
				return err
			}
		}
		for i, tr := range st.Trades[cache.savedTradeCount-st.TradeBase:] {
			if err := upsertTradeTx(ctx, tx, tr, cache.savedTradeCount+int64(i)); err != nil {
				return err
			}
		}
	} else {
		// Unprimed fallback (V25): hash-diff every row once.
		knownOrders := s.orderHashes[symbol]
		for _, id := range st.OrderIDs {
			o := st.Orders[id]
			payload, _ := json.Marshal(o)
			hash := checksum(string(payload))
			if knownOrders[id] == hash {
				continue
			}
			pendingOrders[id] = hash
			if err := upsertOrderTx(ctx, tx, o); err != nil {
				return err
			}
		}
		knownTrades := s.tradeHashes[symbol]
		for i, tr := range st.Trades {
			payload, _ := json.Marshal(tr)
			hash := checksum(string(payload))
			if knownTrades[tr.ID] == hash {
				continue
			}
			pendingTrades[tr.ID] = hash
			if err := upsertTradeTx(ctx, tx, tr, st.TradeBase+int64(i)); err != nil {
				return err
			}
		}
	}
	// Events are append-only; insert only the unpersisted tail.
	eventFrom := int64(0)
	if primed {
		eventFrom = cache.savedEventCount - st.EventBase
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

	// Snapshot tip: cache when primed, else read base + chain tip.
	hasBase := primed
	tip := cache.seq
	chain := cache.chain
	if !primed {
		var baseSeq int64
		err := tx.QueryRow(ctx, `SELECT seq FROM engine_snapshots WHERE symbol=$1`, symbol).Scan(&baseSeq)
		if errors.Is(err, pgx.ErrNoRows) {
			hasBase, tip, chain = false, -1, 0
		} else if err != nil {
			return err
		} else {
			hasBase, tip = true, baseSeq
			var deltaTip *int64
			var deltaCount int
			if err := tx.QueryRow(ctx, `SELECT MAX(seq), COUNT(*) FROM engine_snapshot_deltas WHERE symbol=$1`,
				symbol).Scan(&deltaTip, &deltaCount); err != nil {
				return err
			}
			chain = deltaCount
			if deltaTip != nil {
				tip = *deltaTip
			}
		}
	}
	if hasBase && tip > st.Seq {
		return fmt.Errorf("%w: snapshot seq regresses", ErrSequenceGap)
	}
	compact := !hasBase || st.Seq-tip >= snapshotEvery
	rebased := false
	var ev *eviction
	if compact {
		// Hot-state archival (V29): read-model upserts above cover
		// every hot record in this transaction, so eviction can
		// archive the full window excess. Archive writes, snapshot
		// write and journal prune commit together or not at all;
		// on error the eviction is undone so live hot state never
		// diverges from the durable snapshot+archive.
		ev = evictHistory(st, s.hotOrderWindow, s.hotTradeWindow, s.hotEventWindow,
			st.tradeTotal(), st.eventTotal())
		if err := s.archiveEvictionTx(ctx, tx, symbol, ev); err != nil {
			ev.undo(st)
			return err
		}
		if primed && hasBase && chain < maxDeltaChain && cache.seq == tip {
			raw, err := buildDelta(symbol, cache, st, ev).marshal()
			if err != nil {
				ev.undo(st)
				return err
			}
			tag, err := tx.Exec(ctx, `INSERT INTO engine_snapshot_deltas
				(symbol, seq, prev_seq, payload, checksum, updated_at)
				VALUES ($1,$2,$3,$4::jsonb,$5,$6)
				ON CONFLICT (symbol, seq) DO NOTHING`,
				symbol, st.Seq, tip, raw, checksum(raw), now)
			if err != nil {
				ev.undo(st)
				return err
			}
			if tag.RowsAffected() == 0 {
				// A previous compaction at this seq committed but its
				// outcome was unknown to the writer: accept only an
				// identical segment, never silently overwrite.
				var existing string
				if err := tx.QueryRow(ctx, `SELECT checksum FROM engine_snapshot_deltas
					WHERE symbol=$1 AND seq=$2`, symbol, st.Seq).Scan(&existing); err != nil {
					ev.undo(st)
					return err
				}
				if existing != checksum(raw) {
					ev.undo(st)
					return fmt.Errorf("%w: snapshot delta conflict at seq %d", ErrValidation, st.Seq)
				}
			}
			chain++
		} else {
			raw, err := st.marshal()
			if err != nil {
				ev.undo(st)
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO engine_snapshots (symbol, seq, state, checksum, updated_at)
				VALUES ($1,$2,$3::jsonb,$4,$5)
				ON CONFLICT (symbol) DO UPDATE SET seq=EXCLUDED.seq, state=EXCLUDED.state,
					checksum=EXCLUDED.checksum, updated_at=EXCLUDED.updated_at
				WHERE engine_snapshots.seq <= EXCLUDED.seq`,
				symbol, st.Seq, raw, checksum(raw), now); err != nil {
				ev.undo(st)
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM engine_snapshot_deltas WHERE symbol=$1`, symbol); err != nil {
				ev.undo(st)
				return err
			}
			rebased = true
			chain = 0
		}
		// Journal pruning (V28): this transaction just durably
		// covered everything up to st.Seq, so entries at/below
		// tip-retention can go in the same transaction — a crash
		// either commits snapshot+prune+floor together or none of
		// them. Recovery replays only commands after the tip.
		if through := st.Seq - s.journalRetention; through > 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM engine_commands
				WHERE symbol=$1 AND seq<=$2`, symbol, through); err != nil {
				ev.undo(st)
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE engine_writers
				SET journal_floor=GREATEST(journal_floor,$2) WHERE symbol=$1`,
				symbol, through); err != nil {
				ev.undo(st)
				return err
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		if ev != nil {
			// Unknown outcome: if the commit landed, the next
			// compaction rebases (cache tip stale) and archive
			// writes are idempotent; if it did not, undo keeps
			// live state exact. Either way queries stay correct.
			ev.undo(st)
		}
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
	// Refresh the cache to the persisted state. When no compaction
	// ran the snapshot tip/counts stay; read-model counts advance.
	if compact {
		baseSeq := cache.baseSeq
		if rebased {
			baseSeq = st.Seq
		}
		s.caches[symbol] = primeCache(epoch, baseSeq, chain, st)
		st.dirtyDelta, st.dirtySave = nil, nil
	} else {
		if primed {
			cache.savedTradeCount = st.tradeTotal()
			cache.savedEventCount = st.eventTotal()
			s.caches[symbol] = cache
		}
		st.dirtySave = nil
	}
	return nil
}

func sortOrdersBySeq(orders []*Order) {
	sort.Slice(orders, func(i, j int) bool {
		if orders[i].Seq != orders[j].Seq {
			return orders[i].Seq < orders[j].Seq
		}
		return orders[i].ID < orders[j].ID
	})
}

// loadState reconstructs the snapshot tip as engine state: base
// (checksum verified over the canonical re-marshal, since jsonb
// normalizes whitespace/key order) plus every delta segment in
// chain order (each checksum and prev_seq verified). A V26 base
// with no deltas loads unchanged. Primes the snapshot cache for
// this writer. Caller holds s.mu.
func (s *PostgresStore) loadState(ctx context.Context, symbol string) (*engineState, time.Time, bool, error) {
	var snap Snapshot
	var state []byte
	err := s.Pool.QueryRow(ctx, `SELECT symbol, seq, state, checksum, updated_at
		FROM engine_snapshots WHERE symbol=$1`, symbol).
		Scan(&snap.Symbol, &snap.Seq, &state, &snap.Checksum, &snap.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		var n int
		if err := s.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM engine_snapshot_deltas WHERE symbol=$1`,
			symbol).Scan(&n); err != nil {
			return nil, time.Time{}, false, err
		}
		if n > 0 {
			return nil, time.Time{}, false, fmt.Errorf("%w: snapshot deltas without base", ErrValidation)
		}
		return nil, time.Time{}, false, nil
	}
	if err != nil {
		return nil, time.Time{}, false, err
	}
	snap.State = string(state)
	st, err := unmarshalState(symbol, snap.State)
	if err != nil {
		return nil, time.Time{}, false, err
	}
	canonical, err := st.marshal()
	if err != nil {
		return nil, time.Time{}, false, err
	}
	if checksum(canonical) != snap.Checksum && checksum(snap.State) != snap.Checksum {
		return nil, time.Time{}, false, fmt.Errorf("%w: snapshot checksum mismatch", ErrValidation)
	}
	if st.Seq != snap.Seq {
		return nil, time.Time{}, false, fmt.Errorf("%w: snapshot base seq mismatch", ErrValidation)
	}
	rows, err := s.Pool.Query(ctx, `SELECT seq, prev_seq, payload, checksum, updated_at
		FROM engine_snapshot_deltas WHERE symbol=$1 ORDER BY seq`, symbol)
	if err != nil {
		return nil, time.Time{}, false, err
	}
	defer rows.Close()
	var deltas []storedDelta
	for rows.Next() {
		var sd storedDelta
		var payload []byte
		if err := rows.Scan(&sd.Seq, &sd.PrevSeq, &payload, &sd.Checksum, &sd.UpdatedAt); err != nil {
			return nil, time.Time{}, false, err
		}
		sd.Payload = string(payload)
		deltas = append(deltas, sd)
	}
	if err := rows.Err(); err != nil {
		return nil, time.Time{}, false, err
	}
	for _, sd := range deltas {
		d, err := parseDelta(symbol, st.Seq, sd)
		if err != nil {
			return nil, time.Time{}, false, err
		}
		if err := applyDelta(st, d); err != nil {
			return nil, time.Time{}, false, err
		}
	}
	s.caches[symbol] = primeCache(s.epochs[symbol], snap.Seq, len(deltas), st)
	updated := snap.UpdatedAt
	if len(deltas) > 0 {
		updated = deltas[len(deltas)-1].UpdatedAt
	}
	return st, updated, true, nil
}

// LoadState is the recovery fast path (V28): the reconstructed
// snapshot tip without LoadSnapshot's canonical-JSON round trip.
func (s *PostgresStore) LoadState(ctx context.Context, symbol string) (*engineState, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, _, ok, err := s.loadState(ctx, symbol)
	return st, ok, err
}

// LoadSnapshot reconstructs the snapshot tip and returns it as
// canonical full-state JSON (see loadState for verification).
func (s *PostgresStore) LoadSnapshot(ctx context.Context, symbol string) (Snapshot, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, updated, ok, err := s.loadState(ctx, symbol)
	if err != nil || !ok {
		return Snapshot{}, ok, err
	}
	raw, err := st.marshal()
	if err != nil {
		return Snapshot{}, false, err
	}
	return Snapshot{Symbol: symbol, Seq: st.Seq, State: raw,
		Checksum: checksum(raw), UpdatedAt: updated}, true, nil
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

// archiveEvictionTx writes one eviction set to the archive inside
// the compaction transaction (V29): evicted orders upserted with
// their client payload hash, evicted trades upserted with absolute
// ordinal, evicted events inserted by ordinal with exact payload
// text (market_data_events cannot represent same-seq same-type
// events). All idempotent under retry.
func (s *PostgresStore) archiveEvictionTx(ctx context.Context, tx pgx.Tx, symbol string, ev *eviction) error {
	for _, o := range ev.orders {
		if err := upsertOrderTx(ctx, tx, o); err != nil {
			return err
		}
		key := o.OwnerUID + "|" + o.ClientOrderID
		if _, err := tx.Exec(ctx, `UPDATE orders SET client_hash=$2 WHERE id=$1`,
			o.ID, ev.clientHashes[key]); err != nil {
			return err
		}
	}
	for i, tr := range ev.trades {
		if err := upsertTradeTx(ctx, tx, tr, ev.tradeBase+int64(i)); err != nil {
			return err
		}
	}
	for i, e := range ev.events {
		if _, err := tx.Exec(ctx, `INSERT INTO engine_archived_events
			(symbol, ordinal, seq, type, payload, created_at)
			VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (symbol, ordinal) DO NOTHING`,
			symbol, ev.eventBase+int64(i), e.Seq, e.Type, e.Payload, e.CreatedAt); err != nil {
			return err
		}
	}
	return nil
}

// Archive queries (V29) over the read models. Orders/trades are a
// superset including hot rows (service merge dedups, hot wins);
// limit-bearing trade queries filter below the cached archive base
// when primed so the limit applies to the evicted set exactly.

// archiveEmpty reports whether the primed cache proves nothing has
// been evicted yet, so archive queries can skip the database
// (PlaceOrder idempotency checks this on every order).
func (s *PostgresStore) archiveEmpty(symbol string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cache := s.caches[symbol]
	return cache.primed && cache.orderIDBase == 0 && cache.tradeBase == 0 && cache.eventBase == 0
}

func (s *PostgresStore) ArchivedOrders(ctx context.Context, symbol, ownerUID string) ([]*Order, error) {
	if s.archiveEmpty(symbol) {
		return nil, nil
	}
	query := `SELECT payload FROM orders WHERE symbol=$1`
	args := []any{symbol}
	if ownerUID != "" {
		query += ` AND owner_uid=$2`
		args = append(args, ownerUID)
	}
	query += ` ORDER BY seq`
	rows, err := s.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Order
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		var o Order
		if err := json.Unmarshal(payload, &o); err != nil {
			return nil, err
		}
		out = append(out, &o)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ArchivedOrder(ctx context.Context, symbol, orderID string) (*Order, bool, error) {
	if s.archiveEmpty(symbol) {
		return nil, false, nil
	}
	var payload []byte
	err := s.Pool.QueryRow(ctx, `SELECT payload FROM orders WHERE symbol=$1 AND id=$2`,
		symbol, orderID).Scan(&payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var o Order
	if err := json.Unmarshal(payload, &o); err != nil {
		return nil, false, err
	}
	return &o, true, nil
}

func (s *PostgresStore) ArchivedClientOrder(ctx context.Context, symbol, ownerUID, clientOrderID string) (*Order, string, bool, error) {
	if s.archiveEmpty(symbol) {
		return nil, "", false, nil
	}
	var payload []byte
	var hash string
	err := s.Pool.QueryRow(ctx, `SELECT payload, client_hash FROM orders
		WHERE symbol=$1 AND owner_uid=$2 AND client_order_id=$3`,
		symbol, ownerUID, clientOrderID).Scan(&payload, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", false, nil
	}
	if err != nil {
		return nil, "", false, err
	}
	var o Order
	if err := json.Unmarshal(payload, &o); err != nil {
		return nil, "", false, err
	}
	return &o, hash, true, nil
}

func (s *PostgresStore) archivedTradesQuery(ctx context.Context, query string, args ...any) ([]Trade, error) {
	rows, err := s.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Trade
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		var tr Trade
		if err := json.Unmarshal(payload, &tr); err != nil {
			return nil, err
		}
		out = append(out, tr)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sortTradesChronological(out)
	return out, nil
}

func (s *PostgresStore) ArchivedTrades(ctx context.Context, symbol string) ([]Trade, error) {
	if s.archiveEmpty(symbol) {
		return nil, nil
	}
	return s.archivedTradesQuery(ctx,
		`SELECT payload FROM trades WHERE symbol=$1 ORDER BY seq`, symbol)
}

func (s *PostgresStore) ArchivedTradesSince(ctx context.Context, symbol string, since time.Time) ([]Trade, error) {
	if s.archiveEmpty(symbol) {
		return nil, nil
	}
	return s.archivedTradesQuery(ctx,
		`SELECT payload FROM trades WHERE symbol=$1 AND created_at>=$2 ORDER BY seq`,
		symbol, since)
}

// archivedTradesLimited serves newest-first limit queries. When the
// snapshot cache is primed the ordinal filter restricts to the
// evicted set so LIMIT is exact; unprimed it fetches all matches
// and the caller limits after merging (correct, just larger).
func (s *PostgresStore) archivedTradesLimited(ctx context.Context, symbol, filter string, filterArgs []any, limit int) ([]Trade, error) {
	s.mu.Lock()
	cache := s.caches[symbol]
	s.mu.Unlock()
	args := []any{symbol}
	args = append(args, filterArgs...)
	query := `SELECT payload FROM trades WHERE symbol=$1` + filter
	if cache.primed {
		args = append(args, cache.tradeBase)
		query += fmt.Sprintf(` AND ordinal IS NOT NULL AND ordinal<$%d`, len(args))
		query += ` ORDER BY seq DESC`
		if limit > 0 {
			args = append(args, limit)
			query += fmt.Sprintf(` LIMIT $%d`, len(args))
		}
	} else {
		query += ` ORDER BY seq`
	}
	trades, err := s.archivedTradesQuery(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return newestTrades(trades, limit), nil
}

func (s *PostgresStore) ArchivedOwnTrades(ctx context.Context, symbol, ownerUID string, limit int) ([]Trade, error) {
	return s.archivedTradesLimited(ctx, symbol,
		` AND (buyer_uid=$2 OR seller_uid=$2)`, []any{ownerUID}, limit)
}

func (s *PostgresStore) ArchivedRecentTrades(ctx context.Context, symbol string, limit int) ([]Trade, error) {
	return s.archivedTradesLimited(ctx, symbol, ``, nil, limit)
}

func (s *PostgresStore) ArchivedEventsAfter(ctx context.Context, symbol string, afterSeq int64) ([]Event, error) {
	if s.archiveEmpty(symbol) {
		return nil, nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT seq, type, payload, created_at
		FROM engine_archived_events WHERE symbol=$1 AND seq>$2 ORDER BY ordinal`,
		symbol, afterSeq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		e := Event{Symbol: symbol}
		if err := rows.Scan(&e.Seq, &e.Type, &e.Payload, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
