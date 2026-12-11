//go:build postgres

package store

import (
	"context"
	_ "embed"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zxlcoding14/upgradeserver/internal/upgrade"
)

//go:embed schema.sql
var schemaSQL string

// Postgres is the production Store backed by a pgx connection pool.
type Postgres struct {
	pool *pgxpool.Pool
}

// OpenPostgres connects, pings, and applies the idempotent schema.
func OpenPostgres(ctx context.Context, databaseURL string) (Store, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	cfg.MaxConns = 20
	if cfg.MinConns == 0 {
		cfg.MinConns = 1
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	p := &Postgres{pool: pool}
	if err := p.migrate(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return p, nil
}

// migrate replays the embedded schema. Statements are split on semicolons;
// full-line comments are dropped. pgx uses the extended protocol, so each Exec
// must carry exactly one statement.
func (p *Postgres) migrate(ctx context.Context) error {
	for _, stmt := range splitStatements(schemaSQL) {
		if _, err := p.pool.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("exec %q: %w", firstLine(stmt), err)
		}
	}
	return nil
}

func (p *Postgres) Ping(ctx context.Context) error {
	return p.pool.Ping(ctx)
}

func (p *Postgres) Releases(ctx context.Context, product, channel, arch string) ([]upgrade.Release, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, product, channel, arch, version, strategy, url, sha256, size,
		       min_version, changelog_cn, changelog_en, notes_url, rollout, active, created_at
		FROM releases
		WHERE active AND product = $1 AND channel IN ($2, '*') AND arch IN ($3, '*')`,
		product, channel, arch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []upgrade.Release
	for rows.Next() {
		var r upgrade.Release
		var strategy string
		if err := rows.Scan(&r.ID, &r.Product, &r.Channel, &r.Arch, &r.Version, &strategy,
			&r.URL, &r.SHA256, &r.Size, &r.MinVersion, &r.ChangelogCN, &r.ChangelogEN,
			&r.NotesURL, &r.Rollout, &r.Active, &r.CreatedAt); err != nil {
			return nil, err
		}
		r.Strategy = upgrade.Strategy(strategy)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) UpsertDevice(ctx context.Context, d upgrade.Device) error {
	if d.DeviceID == "" {
		return nil
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO devices(device_id, product, channel, arch, last_version, ip, user_agent, first_seen, last_seen)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now(), now())
		ON CONFLICT (device_id) DO UPDATE SET
			product      = EXCLUDED.product,
			channel      = EXCLUDED.channel,
			arch         = EXCLUDED.arch,
			last_version = EXCLUDED.last_version,
			ip           = EXCLUDED.ip,
			user_agent   = EXCLUDED.user_agent,
			last_seen    = now()`,
		d.DeviceID, d.Product, d.Channel, d.Arch, d.LastVersion, d.IP, d.UserAgent)
	return err
}

func (p *Postgres) InsertEvent(ctx context.Context, e upgrade.Event) (bool, error) {
	ct, err := p.pool.Exec(ctx, `
		INSERT INTO events(device_id, product, channel, arch, kind, current_version, target_version, ip, user_agent, ts)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now())
		ON CONFLICT (device_id, target_version) WHERE kind = 'installed' DO NOTHING`,
		e.DeviceID, e.Product, e.Channel, e.Arch, string(e.Kind),
		e.CurrentVersion, e.TargetVersion, e.IP, e.UserAgent)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() > 0, nil
}

func (p *Postgres) Summary(ctx context.Context) (upgrade.Summary, error) {
	s := upgrade.Summary{InstallsByVersion: map[string]int64{}}
	err := p.pool.QueryRow(ctx, `
		SELECT
			count(*) FILTER (WHERE kind = 'check')          AS checks,
			count(*) FILTER (WHERE kind = 'update_served')  AS updates_served,
			count(*) FILTER (WHERE kind = 'download')       AS downloads,
			count(DISTINCT device_id) FILTER (WHERE kind = 'installed') AS installs
		FROM events`).
		Scan(&s.Checks, &s.UpdatesServed, &s.Downloads, &s.Installs)
	if err != nil {
		return s, err
	}

	rows, err := p.pool.Query(ctx, `
		SELECT target_version, count(DISTINCT device_id)
		FROM events WHERE kind = 'installed'
		GROUP BY target_version`)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		var n int64
		if err := rows.Scan(&v, &n); err != nil {
			return s, err
		}
		s.InstallsByVersion[v] = n
	}
	return s, rows.Err()
}

func (p *Postgres) RecentInstalls(ctx context.Context, limit int) ([]upgrade.InstallRecord, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := p.pool.Query(ctx, `
		SELECT e.device_id, e.product, e.channel, e.arch, e.target_version, e.ts,
		       COALESCE(EXTRACT(EPOCH FROM d.first_seen)::bigint, 0),
		       COALESCE(EXTRACT(EPOCH FROM d.last_seen)::bigint, 0)
		FROM events e
		LEFT JOIN devices d ON d.device_id = e.device_id
		WHERE e.kind = 'installed'
		ORDER BY e.ts DESC
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []upgrade.InstallRecord
	for rows.Next() {
		var r upgrade.InstallRecord
		if err := rows.Scan(&r.DeviceID, &r.Product, &r.Channel, &r.Arch, &r.NewVersion, &r.TS,
			&r.FirstSeen, &r.LastSeen); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) Close() { p.pool.Close() }

// splitStatements splits a SQL script on semicolons and drops full-line
// comments, yielding one Exec-able statement per element.
func splitStatements(s string) []string {
	var script strings.Builder
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue // drop full-line comment
		}
		script.WriteString(line)
		script.WriteString("\n")
	}
	var out []string
	for _, stmt := range strings.Split(script.String(), ";") {
		if t := strings.TrimSpace(stmt); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

var _ Store = (*Postgres)(nil)

// Ensure pgx is referenced even if a future no-store build excludes postgres.go.
var _ = pgx.ErrNoRows
