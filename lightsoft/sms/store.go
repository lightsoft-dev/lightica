package main

import (
	"context"
	"database/sql"
	"errors"
	"time"

	_ "modernc.org/sqlite"
)

// tsLayout is fixed-width UTC so stored timestamps compare correctly as text.
const tsLayout = "2006-01-02T15:04:05.000000000Z"

func ts(t time.Time) string { return t.UTC().Format(tsLayout) }

// kst is the day boundary for the daily limits.
var kst = time.FixedZone("KST", 9*60*60)

func dayStart(now time.Time) time.Time {
	n := now.In(kst)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, kst)
}

// Inbound states. Only "queued" rows hold the message text and the phone
// number; both are cleared once the message is posted to Multica.
const (
	stateQueued    = "queued"    // accepted, waiting to be posted to Multica
	statePosted    = "posted"    // posted as a comment
	stateFailed    = "failed"    // gave up posting
	stateLimited   = "limited"   // over a daily limit, ignored
	stateBlocked   = "blocked"   // sender is on the block list, ignored
	stateOptedOut  = "opted_out" // sender sent a stop keyword earlier, ignored
	stateStop      = "stop"      // this message was the stop keyword
	stateDuplicate = "duplicate" // MessageId seen before (not stored)
)

const schema = `
CREATE TABLE IF NOT EXISTS senders (
  hash                    TEXT PRIMARY KEY,
  masked                  TEXT NOT NULL,
  created_at              TEXT NOT NULL,
  issue_id                TEXT NOT NULL DEFAULT '',
  issue_identifier        TEXT NOT NULL DEFAULT '',
  intro_sent              INTEGER NOT NULL DEFAULT 0,
  opted_out_at            TEXT,
  blocked_at              TEXT,
  -- Reply state. The number is kept only while a reply is awaited.
  phone                   TEXT,
  awaiting_since          TEXT,
  last_inbound_comment_id TEXT,
  reply_cursor            TEXT
);
CREATE TABLE IF NOT EXISTS inbound (
  message_id      TEXT PRIMARY KEY,
  sender_hash     TEXT NOT NULL,
  received_at     TEXT NOT NULL,
  state           TEXT NOT NULL,
  body            TEXT NOT NULL DEFAULT '',
  phone           TEXT,
  comment_id      TEXT,
  attempts        INTEGER NOT NULL DEFAULT 0,
  next_attempt_at TEXT,
  last_error      TEXT
);
CREATE INDEX IF NOT EXISTS inbound_sender_received ON inbound (sender_hash, received_at);
CREATE INDEX IF NOT EXISTS inbound_state_received ON inbound (state, received_at);
CREATE INDEX IF NOT EXISTS inbound_comment ON inbound (comment_id);
CREATE TABLE IF NOT EXISTS outbound (
  key          TEXT PRIMARY KEY,
  sender_hash  TEXT NOT NULL,
  kind         TEXT NOT NULL,
  created_at   TEXT NOT NULL,
  chars        INTEGER NOT NULL,
  state        TEXT NOT NULL,
  provider_id  TEXT,
  error        TEXT
);
CREATE INDEX IF NOT EXISTS outbound_created ON outbound (created_at);
`

type Store struct{ db *sql.DB }

func openStore(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Sender is one phone number, known by its peppered hash.
type Sender struct {
	Hash                 string
	Masked               string
	IssueID              string
	IssueIdentifier      string
	IntroSent            bool
	OptedOut             bool
	Blocked              bool
	Phone                string
	AwaitingSince        time.Time
	LastInboundCommentID string
	ReplyCursor          string
	CreatedAt            time.Time
}

const senderCols = `hash, masked, created_at, issue_id, issue_identifier, intro_sent,
  opted_out_at IS NOT NULL, blocked_at IS NOT NULL, COALESCE(phone,''), COALESCE(awaiting_since,''),
  COALESCE(last_inbound_comment_id,''), COALESCE(reply_cursor,'')`

type rowScanner interface{ Scan(...any) error }

func scanSender(r rowScanner) (Sender, error) {
	var s Sender
	var created, awaiting string
	if err := r.Scan(&s.Hash, &s.Masked, &created, &s.IssueID, &s.IssueIdentifier, &s.IntroSent,
		&s.OptedOut, &s.Blocked, &s.Phone, &awaiting, &s.LastInboundCommentID, &s.ReplyCursor); err != nil {
		return Sender{}, err
	}
	s.CreatedAt, _ = time.Parse(tsLayout, created)
	if awaiting != "" {
		s.AwaitingSince, _ = time.Parse(tsLayout, awaiting)
	}
	return s, nil
}

func (s *Store) sender(ctx context.Context, q queryer, hash string) (Sender, bool, error) {
	snd, err := scanSender(q.QueryRowContext(ctx, `SELECT `+senderCols+` FROM senders WHERE hash = ?`, hash))
	if errors.Is(err, sql.ErrNoRows) {
		return Sender{}, false, nil
	}
	return snd, err == nil, err
}

func (s *Store) Sender(ctx context.Context, hash string) (Sender, bool, error) {
	return s.sender(ctx, s.db, hash)
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func ensureSender(ctx context.Context, q queryer, hash, masked string, now time.Time) error {
	_, err := q.ExecContext(ctx, `INSERT INTO senders (hash, masked, created_at) VALUES (?, ?, ?)
		ON CONFLICT (hash) DO NOTHING`, hash, masked, ts(now))
	return err
}

// Inbound is one accepted webhook, already verified and normalized.
type Inbound struct {
	MessageID  string
	SenderHash string
	Masked     string
	Phone      string
	Body       string
	Keyword    string // "stop", "start" or ""
}

type Limits struct {
	PerSender int
	Total     int
}

// AcceptInbound records a verified message exactly once and decides what to
// do with it, in one transaction so concurrent deliveries cannot both pass a
// limit or both be treated as new.
func (s *Store) AcceptInbound(ctx context.Context, in Inbound, lim Limits, now time.Time) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM inbound WHERE message_id = ?`, in.MessageID).Scan(&exists); err != nil {
		return "", err
	}
	if exists > 0 {
		return stateDuplicate, nil
	}
	if err := ensureSender(ctx, tx, in.SenderHash, in.Masked, now); err != nil {
		return "", err
	}
	snd, _, err := s.sender(ctx, tx, in.SenderHash)
	if err != nil {
		return "", err
	}

	state := stateQueued
	switch {
	case snd.Blocked:
		state = stateBlocked
	case in.Keyword == "stop":
		state = stateStop
		if _, err := tx.ExecContext(ctx, `UPDATE senders SET opted_out_at = COALESCE(opted_out_at, ?),
			phone = NULL, awaiting_since = NULL WHERE hash = ?`, ts(now), in.SenderHash); err != nil {
			return "", err
		}
	case snd.OptedOut && in.Keyword != "start":
		state = stateOptedOut
	default:
		if in.Keyword == "start" && snd.OptedOut {
			if _, err := tx.ExecContext(ctx, `UPDATE senders SET opted_out_at = NULL WHERE hash = ?`, in.SenderHash); err != nil {
				return "", err
			}
		}
		since := ts(dayStart(now))
		var mine, all int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM inbound WHERE sender_hash = ? AND received_at >= ?
			AND state IN ('queued','posted','failed')`, in.SenderHash, since).Scan(&mine); err != nil {
			return "", err
		}
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM inbound WHERE received_at >= ?
			AND state IN ('queued','posted','failed')`, since).Scan(&all); err != nil {
			return "", err
		}
		if mine >= lim.PerSender || all >= lim.Total {
			state = stateLimited
		}
	}

	body, phone := "", any(nil)
	if state == stateQueued {
		body, phone = in.Body, in.Phone
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO inbound (message_id, sender_hash, received_at, state, body, phone, next_attempt_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, in.MessageID, in.SenderHash, ts(now), state, body, phone, ts(now)); err != nil {
		return "", err
	}
	return state, tx.Commit()
}

// QueuedInbound is a message waiting to be posted to Multica.
type QueuedInbound struct {
	MessageID  string
	SenderHash string
	Phone      string
	Body       string
	Attempts   int
	ReceivedAt time.Time
}

// NextQueued returns the oldest message that is due, if any.
func (s *Store) NextQueued(ctx context.Context, now time.Time) (QueuedInbound, bool, error) {
	var q QueuedInbound
	var recv string
	err := s.db.QueryRowContext(ctx, `SELECT message_id, sender_hash, COALESCE(phone,''), body, attempts, received_at
		FROM inbound WHERE state = 'queued' AND COALESCE(next_attempt_at,'') <= ?
		ORDER BY received_at, message_id LIMIT 1`, ts(now)).
		Scan(&q.MessageID, &q.SenderHash, &q.Phone, &q.Body, &q.Attempts, &recv)
	if errors.Is(err, sql.ErrNoRows) {
		return QueuedInbound{}, false, nil
	}
	if err != nil {
		return QueuedInbound{}, false, err
	}
	q.ReceivedAt, _ = time.Parse(tsLayout, recv)
	return q, true, nil
}

func (s *Store) SetSenderIssue(ctx context.Context, hash, issueID, identifier string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE senders SET issue_id = ?, issue_identifier = ? WHERE hash = ?`, issueID, identifier, hash)
	return err
}

// MarkPosted records the comment and starts (or continues) waiting for the
// agent's reply. The phone number moves from the queue row to the sender row,
// where it stays only until the reply is delivered or times out.
func (s *Store) MarkPosted(ctx context.Context, q QueuedInbound, commentID, commentCreatedAt string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE inbound SET state = 'posted', comment_id = ?, body = '', phone = NULL,
		last_error = NULL WHERE message_id = ?`, commentID, q.MessageID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE senders SET phone = ?, last_inbound_comment_id = ?,
		reply_cursor = CASE WHEN awaiting_since IS NULL OR reply_cursor IS NULL THEN ? ELSE reply_cursor END,
		awaiting_since = COALESCE(awaiting_since, ?) WHERE hash = ?`,
		q.Phone, commentID, commentCreatedAt, ts(now), q.SenderHash); err != nil {
		return err
	}
	return tx.Commit()
}

// MarkDropped ends a queued message that must not be posted any more (the
// sender opted out or was blocked after it arrived).
func (s *Store) MarkDropped(ctx context.Context, messageID, state string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE inbound SET state = ?, body = '', phone = NULL WHERE message_id = ?`, state, messageID)
	return err
}

func (s *Store) MarkRetry(ctx context.Context, messageID string, attempts int, next time.Time, errText string, giveUp bool) error {
	if giveUp {
		_, err := s.db.ExecContext(ctx, `UPDATE inbound SET state = 'failed', attempts = ?, last_error = ?, body = '', phone = NULL
			WHERE message_id = ?`, attempts, errText, messageID)
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE inbound SET attempts = ?, next_attempt_at = ?, last_error = ? WHERE message_id = ?`,
		attempts, ts(next), errText, messageID)
	return err
}

// AwaitingSenders lists conversations with a reply still to deliver.
func (s *Store) AwaitingSenders(ctx context.Context) ([]Sender, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+senderCols+` FROM senders
		WHERE awaiting_since IS NOT NULL AND phone IS NOT NULL AND issue_id != '' ORDER BY awaiting_since`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Sender
	for rows.Next() {
		snd, err := scanSender(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, snd)
	}
	return out, rows.Err()
}

// IsInboundComment reports whether a comment is one the relay posted for this
// sender. Only agent replies to those comments are sent out as messages.
func (s *Store) IsInboundComment(ctx context.Context, senderHash, commentID string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM inbound WHERE comment_id = ? AND sender_hash = ?`, commentID, senderHash).Scan(&n)
	return n > 0, err
}

func (s *Store) OutboundExists(ctx context.Context, key string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbound WHERE key = ?`, key).Scan(&n)
	return n > 0, err
}

func (s *Store) SentSince(ctx context.Context, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbound WHERE created_at >= ? AND state = 'sent'`, ts(since)).Scan(&n)
	return n, err
}

type Outbound struct {
	Key, SenderHash, Kind, State, ProviderID, Error string
	Chars                                           int
}

func (s *Store) RecordOutbound(ctx context.Context, o Outbound, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO outbound (key, sender_hash, kind, created_at, chars, state, provider_id, error)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (key) DO NOTHING`,
		o.Key, o.SenderHash, o.Kind, ts(now), o.Chars, o.State, o.ProviderID, o.Error)
	return err
}

// AdvanceReply moves the comment cursor. When done is true the conversation
// is fully answered: waiting ends and the phone number is forgotten, but only
// if answeredID is still the newest message; a message posted meanwhile keeps
// the conversation waiting (with a fresh timer) instead. When a reply went out
// but a newer message is still unanswered, restartTimer gives that message a
// full reply timeout of its own.
func (s *Store) AdvanceReply(ctx context.Context, hash, cursor string, introSent, restartTimer, done bool, answeredID string, now time.Time) error {
	intro := 0
	if introSent {
		intro = 1
	}
	if done {
		res, err := s.db.ExecContext(ctx, `UPDATE senders SET reply_cursor = ?, intro_sent = MAX(intro_sent, ?),
			awaiting_since = NULL, phone = NULL WHERE hash = ? AND last_inbound_comment_id = ?`, cursor, intro, hash, answeredID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 1 {
			return err
		}
		restartTimer = true
	}
	if restartTimer {
		_, err := s.db.ExecContext(ctx, `UPDATE senders SET reply_cursor = ?, intro_sent = MAX(intro_sent, ?),
			awaiting_since = CASE WHEN awaiting_since IS NULL THEN NULL ELSE ? END WHERE hash = ?`, cursor, intro, ts(now), hash)
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE senders SET reply_cursor = ?, intro_sent = MAX(intro_sent, ?) WHERE hash = ?`,
		cursor, intro, hash)
	return err
}

// ClearIssue forgets a conversation issue that no longer exists, so the next
// message starts a new one.
func (s *Store) ClearIssue(ctx context.Context, hash string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE senders SET issue_id = '', issue_identifier = '', awaiting_since = NULL,
		phone = NULL, reply_cursor = NULL, last_inbound_comment_id = NULL WHERE hash = ?`, hash)
	return err
}

func (s *Store) SetBlocked(ctx context.Context, hash, masked string, blocked bool, now time.Time) error {
	if err := ensureSender(ctx, s.db, hash, masked, now); err != nil {
		return err
	}
	if blocked {
		_, err := s.db.ExecContext(ctx, `UPDATE senders SET blocked_at = COALESCE(blocked_at, ?), phone = NULL,
			awaiting_since = NULL WHERE hash = ?`, ts(now), hash)
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE senders SET blocked_at = NULL WHERE hash = ?`, hash)
	return err
}

func (s *Store) AllSenders(ctx context.Context) ([]Sender, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+senderCols+` FROM senders ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Sender
	for rows.Next() {
		snd, err := scanSender(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, snd)
	}
	return out, rows.Err()
}

// InboundCounts returns today's inbound messages by state, and per sender for
// the forwarded ones.
func (s *Store) InboundCounts(ctx context.Context, since time.Time) (map[string]int, map[string]int, error) {
	byState := map[string]int{}
	bySender := map[string]int{}
	rows, err := s.db.QueryContext(ctx, `SELECT sender_hash, state FROM inbound WHERE received_at >= ?`, ts(since))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h, st string
		if err := rows.Scan(&h, &st); err != nil {
			return nil, nil, err
		}
		byState[st]++
		if st == stateQueued || st == statePosted || st == stateFailed {
			bySender[h]++
		}
	}
	return byState, bySender, rows.Err()
}

// Prune drops dedup rows past the replay window and old send records. Rows
// still queued are kept.
func (s *Store) Prune(ctx context.Context, inboundKeep, outboundKeep time.Duration, now time.Time) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM inbound WHERE received_at < ? AND state != 'queued'`, ts(now.Add(-inboundKeep))); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM outbound WHERE created_at < ?`, ts(now.Add(-outboundKeep)))
	return err
}
