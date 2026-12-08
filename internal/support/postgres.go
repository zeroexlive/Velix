package support

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore is the PostgreSQL Store (migration 0008). Compile-reviewed
// locally; exercised in CI against a real PostgreSQL service.
type PostgresStore struct{ Pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{Pool: pool} }

func (s *PostgresStore) Ping(ctx context.Context) error { return s.Pool.Ping(ctx) }

const ticketCols = `id, owner_uid, subject, category, status, priority,
	assignee_uid, escalated_to, linked_kind, linked_id, created_by,
	created_at, updated_at, first_reply_at, resolved_at, closed_at, last_message_at`

func scanTicket(row pgx.Row) (Ticket, error) {
	var t Ticket
	err := row.Scan(&t.ID, &t.OwnerUID, &t.Subject, &t.Category, &t.Status,
		&t.Priority, &t.AssigneeUID, &t.EscalatedTo, &t.LinkedKind, &t.LinkedID,
		&t.CreatedBy, &t.CreatedAt, &t.UpdatedAt, &t.FirstReplyAt, &t.ResolvedAt,
		&t.ClosedAt, &t.LastMessageAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

func (s *PostgresStore) CreateTicket(ctx context.Context, t Ticket) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO support_tickets
		(id, owner_uid, subject, category, status, priority, assignee_uid,
		 escalated_to, linked_kind, linked_id, created_by, created_at,
		 updated_at, last_message_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		t.ID, t.OwnerUID, t.Subject, t.Category, t.Status, t.Priority,
		t.AssigneeUID, t.EscalatedTo, t.LinkedKind, t.LinkedID, t.CreatedBy,
		t.CreatedAt, t.UpdatedAt, t.LastMessageAt)
	return err
}

func (s *PostgresStore) UpdateTicket(ctx context.Context, t Ticket) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE support_tickets SET
		status=$2, priority=$3, assignee_uid=$4, escalated_to=$5,
		updated_at=$6, first_reply_at=$7, resolved_at=$8, closed_at=$9,
		last_message_at=$10, linked_kind=$11, linked_id=$12 WHERE id=$1`,
		t.ID, t.Status, t.Priority, t.AssigneeUID, t.EscalatedTo, t.UpdatedAt,
		t.FirstReplyAt, t.ResolvedAt, t.ClosedAt, t.LastMessageAt,
		t.LinkedKind, t.LinkedID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *PostgresStore) TicketByID(ctx context.Context, id string) (Ticket, error) {
	return scanTicket(s.Pool.QueryRow(ctx,
		`SELECT `+ticketCols+` FROM support_tickets WHERE id=$1`, id))
}

func (s *PostgresStore) listTickets(ctx context.Context, where string, args []any, limit int) ([]Ticket, error) {
	args = append(args, limit)
	rows, err := s.Pool.Query(ctx, `SELECT `+ticketCols+` FROM support_tickets
		WHERE `+where+` ORDER BY last_message_at DESC, id DESC LIMIT $`+itoa(len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Ticket
	for rows.Next() {
		t, err := scanTicket(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}

func (s *PostgresStore) ListTicketsByOwner(ctx context.Context, uid string, limit int) ([]Ticket, error) {
	return s.listTickets(ctx, `owner_uid=$1`, []any{uid}, limit)
}

func (s *PostgresStore) ListTickets(ctx context.Context, status, assignee, escalatedTo string, limit int) ([]Ticket, error) {
	return s.listTickets(ctx,
		`($1='' OR status=$1) AND ($2='' OR assignee_uid=$2) AND ($3='' OR escalated_to=$3)`,
		[]any{status, assignee, escalatedTo}, limit)
}

func (s *PostgresStore) AddMessage(ctx context.Context, m Message) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO support_messages
		(id, ticket_id, author_uid, author_role, visibility, body, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		m.ID, m.TicketID, m.AuthorUID, m.AuthorRole, m.Visibility, m.Body, m.CreatedAt)
	return err
}

func (s *PostgresStore) ListMessages(ctx context.Context, ticketID string, includeInternal bool) ([]Message, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id, ticket_id, author_uid, author_role,
		visibility, body, created_at FROM support_messages
		WHERE ticket_id=$1 AND ($2 OR visibility='customer')
		ORDER BY created_at ASC, id ASC`, ticketID, includeInternal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.TicketID, &m.AuthorUID, &m.AuthorRole,
			&m.Visibility, &m.Body, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *PostgresStore) CreateMacro(ctx context.Context, m Macro) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO support_macros
		(id, title, body, locale, created_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		m.ID, m.Title, m.Body, m.Locale, m.CreatedBy, m.CreatedAt, m.UpdatedAt)
	return err
}

func (s *PostgresStore) ListMacros(ctx context.Context) ([]Macro, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id, title, body, locale, created_by,
		created_at, updated_at FROM support_macros ORDER BY title ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Macro
	for rows.Next() {
		var m Macro
		if err := rows.Scan(&m.ID, &m.Title, &m.Body, &m.Locale, &m.CreatedBy,
			&m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *PostgresStore) DeleteMacro(ctx context.Context, id string) error {
	tag, err := s.Pool.Exec(ctx, `DELETE FROM support_macros WHERE id=$1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

const announcementCols = `id, slug, status, category, titles, bodies, created_by,
	published_by, created_at, updated_at, published_at`

func scanAnnouncement(row pgx.Row) (Announcement, error) {
	var a Announcement
	var titles, bodies []byte
	err := row.Scan(&a.ID, &a.Slug, &a.Status, &a.Category, &titles, &bodies, &a.CreatedBy,
		&a.PublishedBy, &a.CreatedAt, &a.UpdatedAt, &a.PublishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, ErrNotFound
	}
	if err != nil {
		return a, err
	}
	if err := json.Unmarshal(titles, &a.Titles); err != nil {
		return a, err
	}
	if err := json.Unmarshal(bodies, &a.Bodies); err != nil {
		return a, err
	}
	return a, nil
}

func (s *PostgresStore) CreateAnnouncement(ctx context.Context, a Announcement) error {
	titles, _ := json.Marshal(a.Titles)
	bodies, _ := json.Marshal(a.Bodies)
	_, err := s.Pool.Exec(ctx, `INSERT INTO announcements
		(id, slug, status, category, titles, bodies, created_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		a.ID, a.Slug, a.Status, a.Category, titles, bodies, a.CreatedBy, a.CreatedAt, a.UpdatedAt)
	return err
}

func (s *PostgresStore) UpdateAnnouncement(ctx context.Context, a Announcement) error {
	titles, _ := json.Marshal(a.Titles)
	bodies, _ := json.Marshal(a.Bodies)
	tag, err := s.Pool.Exec(ctx, `UPDATE announcements SET status=$2, category=$3, titles=$4,
		bodies=$5, published_by=$6, updated_at=$7, published_at=$8 WHERE id=$1`,
		a.ID, a.Status, a.Category, titles, bodies, a.PublishedBy, a.UpdatedAt, a.PublishedAt)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *PostgresStore) AnnouncementByID(ctx context.Context, id string) (Announcement, error) {
	return scanAnnouncement(s.Pool.QueryRow(ctx,
		`SELECT `+announcementCols+` FROM announcements WHERE id=$1`, id))
}

func (s *PostgresStore) ListAnnouncements(ctx context.Context, status string, limit int) ([]Announcement, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+announcementCols+` FROM announcements
		WHERE ($1='' OR status=$1) ORDER BY created_at DESC LIMIT $2`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Announcement
	for rows.Next() {
		a, err := scanAnnouncement(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
