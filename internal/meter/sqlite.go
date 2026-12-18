package meter

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // the database/sql driver "sqlite"; pure Go, no CGO

	"github.com/momoElbn/vramless/internal/private"
)

// schemaVersion is stored in the database's user_version. A change to the
// tables adds a migration step in migrate.
const schemaVersion = 4

// SQLite is a Store in a SQLite file. Times are stored as Unix
// milliseconds, durations as milliseconds.
type SQLite struct {
	db *sql.DB
}

var _ Store = (*SQLite)(nil)

// OpenSQLite opens the database at path, creating the file (mode 0600, in
// a directory with mode 0700) and its tables if they are missing. The
// gateway writes it while `vramless cost` reads it: it runs in WAL mode.
func OpenSQLite(path string) (*SQLite, error) {
	if err := private.MkdirAll(filepath.Dir(path)); err != nil {
		return nil, fmt.Errorf("meter: %w", err)
	}
	// Create the file ourselves: the driver would make it readable by
	// everyone, and it holds the user's prompts' sizes and timing.
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("meter: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("meter: %w", err)
	}

	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	dsn := sqliteDSN(path, q)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("meter: open %s: %w", path, err)
	}
	// One connection: writes are serialised anyway, and the pragmas above
	// are set per connection.
	db.SetMaxOpenConns(1)
	s := &SQLite{db: db}
	if err := s.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("meter: %s: %w", path, err)
	}
	return s, nil
}

// Close closes the database.
func (s *SQLite) Close() error { return s.db.Close() }

func (s *SQLite) migrate(ctx context.Context) error {
	var v int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	switch {
	case v > schemaVersion:
		return fmt.Errorf("the usage database is from a newer vramless (schema %d, this one reads %d)", v, schemaVersion)
	case v == schemaVersion:
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // after Commit it does nothing
	for _, step := range migrations[v:] {
		for _, stmt := range step {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

// migrations[v] takes the tables from schema v to v+1.
var migrations = [schemaVersion][]string{
	// 0 to 1: a new database.
	{
		`CREATE TABLE IF NOT EXISTS requests (
			ts                INTEGER NOT NULL,
			stack             TEXT    NOT NULL,
			model             TEXT    NOT NULL,
			backend           TEXT    NOT NULL,
			prompt_tokens     INTEGER NOT NULL,
			completion_tokens INTEGER NOT NULL,
			ttft_ms           INTEGER,
			duration_ms       INTEGER NOT NULL,
			status            INTEGER NOT NULL,
			session_id        TEXT    NOT NULL,
			cold_wait_ms      INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS requests_ts ON requests (ts)`,
		`CREATE TABLE IF NOT EXISTS uptime (
			stack       TEXT    NOT NULL,
			instance_id TEXT    NOT NULL,
			type        TEXT    NOT NULL,
			az          TEXT    NOT NULL,
			start       INTEGER NOT NULL,
			"end"       INTEGER,
			spot_price  REAL
		)`,
		`CREATE INDEX IF NOT EXISTS uptime_start ON uptime (start)`,
	},
	// 1 to 2: Bedrock's prompt cache, and why Bedrock answered (Phase 10).
	{
		`ALTER TABLE requests ADD COLUMN cache_read_tokens INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE requests ADD COLUMN cache_write_tokens INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE requests ADD COLUMN fallback_reason TEXT NOT NULL DEFAULT ''`,
	},
	// 2 to 3: why the frontier model refused a request (Phase 10A).
	{
		`ALTER TABLE requests ADD COLUMN fallback_refused TEXT NOT NULL DEFAULT ''`,
	},
	// 3 to 4: the backup model that answered, for a pool (Phase 10A).
	{
		`ALTER TABLE requests ADD COLUMN frontier_model TEXT NOT NULL DEFAULT ''`,
	},
}

// Record implements Store.
func (s *SQLite) Record(ctx context.Context, r Request) error {
	var ttft sql.NullInt64
	if r.TTFT > 0 {
		ttft = sql.NullInt64{Int64: r.TTFT.Milliseconds(), Valid: true}
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO requests (ts, stack, model, backend, prompt_tokens, completion_tokens,
			ttft_ms, duration_ms, status, session_id, cold_wait_ms, cache_read_tokens, cache_write_tokens, fallback_reason, fallback_refused, frontier_model)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.TS.UnixMilli(), r.Stack, r.Model, r.Backend, r.PromptTokens, r.CompletionTokens,
		ttft, r.Duration.Milliseconds(), r.Status, r.SessionID, r.ColdWait.Milliseconds(),
		r.CacheReadTokens, r.CacheWriteTokens, r.FallbackReason, r.FallbackRefused, r.FrontierModel)
	if err != nil {
		return fmt.Errorf("meter: record request: %w", err)
	}
	return nil
}

// Requests implements Store.
func (s *SQLite) Requests(ctx context.Context, f Filter) ([]Request, error) {
	where, args := f.requestWhere()
	//nolint:gosec // G202: where is built from fixed conditions with ? placeholders, never from input
	rows, err := s.db.QueryContext(ctx,
		`SELECT ts, stack, model, backend, prompt_tokens, completion_tokens,
			ttft_ms, duration_ms, status, session_id, cold_wait_ms, cache_read_tokens, cache_write_tokens, fallback_reason, fallback_refused, frontier_model
		 FROM requests`+where+` ORDER BY ts, rowid`, args...)
	if err != nil {
		return nil, fmt.Errorf("meter: query requests: %w", err)
	}
	defer rows.Close()
	var out []Request
	for rows.Next() {
		var (
			r             Request
			ts, dur, cold int64
			ttft          sql.NullInt64
		)
		if err := rows.Scan(&ts, &r.Stack, &r.Model, &r.Backend, &r.PromptTokens, &r.CompletionTokens,
			&ttft, &dur, &r.Status, &r.SessionID, &cold, &r.CacheReadTokens, &r.CacheWriteTokens, &r.FallbackReason, &r.FallbackRefused, &r.FrontierModel); err != nil {
			return nil, fmt.Errorf("meter: read request: %w", err)
		}
		r.TS = time.UnixMilli(ts).UTC()
		r.TTFT = time.Duration(ttft.Int64) * time.Millisecond // zero when NULL
		r.Duration = time.Duration(dur) * time.Millisecond
		r.ColdWait = time.Duration(cold) * time.Millisecond
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("meter: read requests: %w", err)
	}
	return out, nil
}

func (f Filter) requestWhere() (string, []any) {
	var conds []string
	var args []any
	if f.Stack != "" {
		conds = append(conds, "stack = ?")
		args = append(args, f.Stack)
	}
	if !f.Since.IsZero() {
		conds = append(conds, "ts >= ?")
		args = append(args, f.Since.UnixMilli())
	}
	if !f.Until.IsZero() {
		conds = append(conds, "ts < ?")
		args = append(args, f.Until.UnixMilli())
	}
	return joinWhere(conds), args
}

func joinWhere(conds []string) string {
	if len(conds) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(conds, " AND ")
}

// AddUptime implements Store.
func (s *SQLite) AddUptime(ctx context.Context, u Uptime) error {
	if u.InstanceID == "" || u.Start.IsZero() {
		return errors.New("meter: an uptime row needs an instance ID and a start time")
	}
	var end sql.NullInt64
	if !u.End.IsZero() {
		end = sql.NullInt64{Int64: u.End.UnixMilli(), Valid: true}
	}
	var price sql.NullFloat64
	if u.SpotPrice > 0 {
		price = sql.NullFloat64{Float64: u.SpotPrice, Valid: true}
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO uptime (stack, instance_id, type, az, start, "end", spot_price) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		u.Stack, u.InstanceID, u.Type, u.AZ, u.Start.UnixMilli(), end, price)
	if err != nil {
		return fmt.Errorf("meter: add uptime: %w", err)
	}
	return nil
}

// EndUptime implements Store.
func (s *SQLite) EndUptime(ctx context.Context, stack, instanceID string, end time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE uptime SET "end" = MAX(start, ?) WHERE stack = ? AND instance_id = ? AND "end" IS NULL`,
		end.UnixMilli(), stack, instanceID)
	if err != nil {
		return fmt.Errorf("meter: end uptime: %w", err)
	}
	return nil
}

// Uptimes implements Store.
func (s *SQLite) Uptimes(ctx context.Context, f Filter) ([]Uptime, error) {
	var conds []string
	var args []any
	if f.Stack != "" {
		conds = append(conds, "stack = ?")
		args = append(args, f.Stack)
	}
	if !f.Since.IsZero() { // still running, or ended after Since
		conds = append(conds, `("end" IS NULL OR "end" > ?)`)
		args = append(args, f.Since.UnixMilli())
	}
	if !f.Until.IsZero() {
		conds = append(conds, "start < ?")
		args = append(args, f.Until.UnixMilli())
	}
	//nolint:gosec // G202: conds are fixed conditions with ? placeholders, never from input
	rows, err := s.db.QueryContext(ctx,
		`SELECT stack, instance_id, type, az, start, "end", spot_price FROM uptime`+joinWhere(conds)+` ORDER BY start, rowid`, args...)
	if err != nil {
		return nil, fmt.Errorf("meter: query uptime: %w", err)
	}
	defer rows.Close()
	var out []Uptime
	for rows.Next() {
		var (
			u     Uptime
			start int64
			end   sql.NullInt64
			price sql.NullFloat64
		)
		if err := rows.Scan(&u.Stack, &u.InstanceID, &u.Type, &u.AZ, &start, &end, &price); err != nil {
			return nil, fmt.Errorf("meter: read uptime: %w", err)
		}
		u.Start = time.UnixMilli(start).UTC()
		if end.Valid {
			u.End = time.UnixMilli(end.Int64).UTC()
		}
		u.SpotPrice = price.Float64
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("meter: read uptime: %w", err)
	}
	return out, nil
}

// sqliteDSN is the file: URI for a database path. A Windows path has a drive
// letter and backslashes, which a URI spells file:///C:/Users/me/usage.db: written
// without the empty authority, SQLite reads "C:" as a host name and refuses it.
func sqliteDSN(path string, q url.Values) string {
	p := filepath.ToSlash(path)
	if len(p) > 1 && p[1] == ':' { // C:\... or C:/...
		// A backslash is an ordinary character on Unix, which ToSlash leaves alone,
		// but after a drive letter it separates.
		p = "/" + strings.ReplaceAll(p, "\\", "/")
	}
	return (&url.URL{Scheme: "file", Path: p, RawQuery: q.Encode()}).String()
}
