//go:build postgres

package store

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zxlcoding14/upgradeserver/internal/feedback"
	"github.com/zxlcoding14/upgradeserver/internal/telemetry"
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

// ---- telemetry -----------------------------------------------------------

func (p *Postgres) InsertTrackEvents(ctx context.Context, evs []telemetry.Event) error {
	if len(evs) == 0 {
		return nil
	}
	for _, e := range evs {
		props, err := json.Marshal(e.Props)
		if err != nil {
			props = []byte("{}")
		}
		if _, err := p.pool.Exec(ctx, `
			INSERT INTO track_events(client, app_version, name, event_ts_ms, props, ip, user_agent, ts)
			VALUES ($1, $2, $3, $4, $5, $6, $7, now())`,
			e.Client, e.AppVersion, e.Name, e.TS, string(props), e.IP, e.UserAgent); err != nil {
			return err
		}
	}
	return nil
}

func (p *Postgres) TrackSummary(ctx context.Context) (telemetry.Summary, error) {
	s := telemetry.Summary{ByName: map[string]int64{}, ByClient: map[string]int64{}}
	if err := p.pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE ts > now() - interval '24 hours')
		FROM track_events`).
		Scan(&s.Total, &s.Last24h); err != nil {
		return s, err
	}

	rows, err := p.pool.Query(ctx, `SELECT name, count(*) FROM track_events GROUP BY name`)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		var c int64
		if err := rows.Scan(&n, &c); err != nil {
			return s, err
		}
		s.ByName[n] = c
	}
	if err := rows.Err(); err != nil {
		return s, err
	}

	rows2, err := p.pool.Query(ctx, `SELECT client, count(*) FROM track_events GROUP BY client`)
	if err != nil {
		return s, err
	}
	defer rows2.Close()
	for rows2.Next() {
		var c string
		var n int64
		if err := rows2.Scan(&c, &n); err != nil {
			return s, err
		}
		s.ByClient[c] = n
	}
	return s, rows2.Err()
}

func (p *Postgres) RecentTrackEvents(ctx context.Context, limit int) ([]telemetry.Record, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := p.pool.Query(ctx, `
		SELECT client, app_version, name, event_ts_ms, props, ip, ts
		FROM track_events ORDER BY ts DESC, id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []telemetry.Record
	for rows.Next() {
		var r telemetry.Record
		var props string
		if err := rows.Scan(&r.Client, &r.AppVersion, &r.Name, &r.TS, &props, &r.IP, &r.Time); err != nil {
			return nil, err
		}
		r.Props = map[string]string{}
		_ = json.Unmarshal([]byte(props), &r.Props)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---- feedback ------------------------------------------------------------

const feedbackCols = `id, device_id, product, channel, arch, app_version, content,
	contact_phone, contact_qq, contact_wechat, status, ip, user_agent, created_at`

func (p *Postgres) InsertFeedback(ctx context.Context, f feedback.Feedback) (int64, error) {
	var id int64
	err := p.pool.QueryRow(ctx, `
		INSERT INTO feedback(device_id, product, channel, arch, app_version, content,
			contact_phone, contact_qq, contact_wechat, status, ip, user_agent, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, now())
		RETURNING id`,
		f.DeviceID, f.Product, f.Channel, f.Arch, f.AppVersion, f.Content,
		f.ContactPhone, f.ContactQQ, f.ContactWechat, string(f.Status), f.IP, f.UserAgent).
		Scan(&id)
	return id, err
}

func (p *Postgres) AddFeedbackAttachment(ctx context.Context, a feedback.Attachment) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO feedback_attachments(feedback_id, kind, filename, mime, size, storage_key, sha256, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now())`,
		a.FeedbackID, string(a.Kind), a.Filename, a.Mime, a.Size, a.StorageKey, a.SHA256)
	return err
}

func (p *Postgres) ListFeedback(ctx context.Context, q feedback.ListQuery) (feedback.ListResult, error) {
	res := feedback.ListResult{}
	if q.Limit <= 0 {
		q.Limit = 50
	}
	limit := q.Limit + 1 // fetch one extra to detect HasMore

	args := []any{limit}
	where := ""
	if q.Product != "" {
		where += " AND product = $2"
		args = append(args, q.Product)
	}
	if q.Status != "" {
		where += fmt.Sprintf(" AND status = $%d", len(args)+1)
		args = append(args, string(q.Status))
	}
	if q.Before > 0 {
		where += fmt.Sprintf(" AND id < $%d", len(args)+1)
		args = append(args, q.Before)
	}

	rows, err := p.pool.Query(ctx, `
		SELECT `+feedbackCols+` FROM feedback
		WHERE 1=1`+where+`
		ORDER BY id DESC LIMIT $1`, args...)
	if err != nil {
		return res, err
	}
	defer rows.Close()

	for rows.Next() {
		var f feedback.Feedback
		if err := scanFeedback(rows, &f); err != nil {
			return res, err
		}
		res.Items = append(res.Items, f)
	}
	if err := rows.Err(); err != nil {
		return res, err
	}

	if len(res.Items) > q.Limit {
		res.HasMore = true
		res.Items = res.Items[:q.Limit]
	}
	if len(res.Items) > 0 {
		res.NextBefore = res.Items[len(res.Items)-1].ID
	}
	return res, nil
}

func (p *Postgres) GetFeedback(ctx context.Context, id int64) (feedback.Feedback, error) {
	var f feedback.Feedback
	row := p.pool.QueryRow(ctx, `SELECT `+feedbackCols+` FROM feedback WHERE id = $1`, id)
	if err := scanFeedback(row, &f); err != nil {
		return feedback.Feedback{}, err
	}

	rows, err := p.pool.Query(ctx, `
		SELECT id, feedback_id, kind, filename, mime, size, storage_key, sha256, created_at
		FROM feedback_attachments WHERE feedback_id = $1 ORDER BY id`, id)
	if err != nil {
		return f, err
	}
	defer rows.Close()
	for rows.Next() {
		var a feedback.Attachment
		var kind string
		if err := rows.Scan(&a.ID, &a.FeedbackID, &kind, &a.Filename, &a.Mime, &a.Size, &a.StorageKey, &a.SHA256, &a.CreatedAt); err != nil {
			return f, err
		}
		a.Kind = feedback.AttachmentKind(kind)
		f.Attachments = append(f.Attachments, a)
	}
	return f, rows.Err()
}

func (p *Postgres) UpdateFeedbackStatus(ctx context.Context, id int64, status feedback.Status) error {
	ct, err := p.pool.Exec(ctx, `UPDATE feedback SET status = $1 WHERE id = $2`, string(status), id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

type feedbackScanner interface{ Scan(dest ...any) error }

func scanFeedback(s feedbackScanner, f *feedback.Feedback) error {
	var status string
	if err := s.Scan(&f.ID, &f.DeviceID, &f.Product, &f.Channel, &f.Arch, &f.AppVersion,
		&f.Content, &f.ContactPhone, &f.ContactQQ, &f.ContactWechat, &status, &f.IP, &f.UserAgent, &f.CreatedAt); err != nil {
		return err
	}
	f.Status = feedback.Status(status)
	return nil
}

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
