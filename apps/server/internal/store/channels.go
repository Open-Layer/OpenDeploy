package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrChannelName says that another way to notify has the name.
var ErrChannelName = errors.New("store: another way to notify has the name")

// Channel is a way to tell people about the alerts.
type Channel struct {
	ID   int64
	Name string
	// Kind is "email", "telegram" or "webhook".
	Kind    string
	Enabled bool
	// Language is the one of its messages.
	Language string
	// Kinds are the alerts that it receives. None is all of them.
	Kinds []string
	// Servers are the ones that it is about, when AllServers is false.
	AllServers bool
	Servers    []int64
	// Settings is what its kind needs, as JSON.
	Settings string
	// Secret is encrypted, or nil.
	Secret []byte
	// Problem is why the last message did not go out, and Detail what the other
	// side said.
	Problem   string
	Detail    string
	FailedAt  time.Time
	SentAt    time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
	// Waiting is how many messages did not go out yet.
	Waiting int
}

const channelColumns = `id, name, kind, enabled, language, kinds, all_servers,
	(SELECT json_group_array(server_id) FROM notification_channel_servers WHERE channel_id = notification_channels.id),
	settings, secret, problem, detail, failed_at, sent_at, created_at, updated_at,
	(SELECT COUNT(*) FROM notification_queue WHERE channel_id = notification_channels.id)`

func scanChannel(row scanner) (Channel, error) {
	var (
		c                              Channel
		kinds, servers                 string
		failed, sent, created, updated sql.NullString
	)
	err := row.Scan(&c.ID, &c.Name, &c.Kind, &c.Enabled, &c.Language, &kinds, &c.AllServers, &servers, &c.Settings, &c.Secret, &c.Problem, &c.Detail, &failed, &sent, &created, &updated, &c.Waiting)
	if errors.Is(err, sql.ErrNoRows) {
		return Channel{}, ErrNotFound
	}
	if err == nil {
		err = errors.Join(json.Unmarshal([]byte(kinds), &c.Kinds), json.Unmarshal([]byte(servers), &c.Servers))
	}
	if err == nil {
		err = moments(map[*time.Time]sql.NullString{&c.FailedAt: failed, &c.SentAt: sent, &c.CreatedAt: created, &c.UpdatedAt: updated})
	}
	if err != nil {
		return Channel{}, fmt.Errorf("store: read a way to notify: %w", err)
	}
	return c, nil
}

// Channels lists the ways to notify, by name.
func (s *Store) Channels(ctx context.Context) ([]Channel, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+channelColumns+` FROM notification_channels ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: list the ways to notify: %w", err)
	}
	return collect(rows, scanChannel)
}

// Channel returns a way to notify, or ErrNotFound.
func (s *Store) Channel(ctx context.Context, id int64) (Channel, error) {
	return scanChannel(s.db.QueryRowContext(ctx, `SELECT `+channelColumns+` FROM notification_channels WHERE id = ?`, id))
}

// CountChannelSecrets returns how many ways to notify have a secret.
func (s *Store) CountChannelSecrets(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notification_channels WHERE secret IS NOT NULL`).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count the secrets of the notifications: %w", err)
	}
	return count, nil
}

// SetChannel stores a way to notify, a new one when it has no identifier. The
// messages of one that is off do not wait.
func (s *Store) SetChannel(ctx context.Context, c Channel) (Channel, error) {
	fail := func(err error) (Channel, error) {
		switch {
		case isUnique(err):
			return Channel{}, ErrChannelName
		case isForeign(err):
			return Channel{}, ErrNoServer
		case errors.Is(err, ErrNotFound):
			return Channel{}, err
		}
		return Channel{}, fmt.Errorf("store: store a way to notify: %w", err)
	}
	kinds, err := json.Marshal(append([]string{}, c.Kinds...))
	if err != nil {
		return fail(err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = tx.Rollback() }()
	now := formatTime(s.now())
	if c.ID == 0 {
		err = tx.QueryRowContext(ctx, `
			INSERT INTO notification_channels (name, kind, enabled, language, kinds, all_servers, settings, secret, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			c.Name, c.Kind, bit(c.Enabled), c.Language, string(kinds), bit(c.AllServers), c.Settings, c.Secret, now, now).Scan(&c.ID)
	} else {
		var result sql.Result
		result, err = tx.ExecContext(ctx, `
			UPDATE notification_channels SET name = ?, enabled = ?, language = ?, kinds = ?, all_servers = ?, settings = ?, secret = ?, problem = '', detail = '', failed_at = NULL, updated_at = ? WHERE id = ?`,
			c.Name, bit(c.Enabled), c.Language, string(kinds), bit(c.AllServers), c.Settings, c.Secret, now, c.ID)
		if err == nil {
			err = found(result)
		}
	}
	if err != nil {
		return fail(err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM notification_channel_servers WHERE channel_id = ?`, c.ID); err != nil {
		return fail(err)
	}
	if !c.AllServers {
		for _, server := range c.Servers {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO notification_channel_servers (channel_id, server_id) VALUES (?, ?)`, c.ID, server); err != nil {
				return fail(err)
			}
		}
	}
	if !c.Enabled {
		if _, err := tx.ExecContext(ctx, `DELETE FROM notification_queue WHERE channel_id = ?`, c.ID); err != nil {
			return fail(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fail(err)
	}
	return s.Channel(ctx, c.ID)
}

// DeleteChannel forgets a way to notify, with the messages that it has waiting.
func (s *Store) DeleteChannel(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM notification_channels WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete a way to notify: %w", err)
	}
	return found(result)
}

// ChannelSent says how the last message went: an empty problem is that it went
// out.
func (s *Store) ChannelSent(ctx context.Context, id int64, problem, detail string) error {
	moment := `sent_at = ?, failed_at = NULL`
	if problem != "" {
		moment = `failed_at = ?`
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE notification_channels SET `+moment+`, problem = ?, detail = ? WHERE id = ?`, formatTime(s.now()), problem, detail, id); err != nil {
		return fmt.Errorf("store: store how a message went: %w", err)
	}
	return nil
}

// QueuedMessage is one that did not go out yet.
type QueuedMessage struct {
	ID       int64
	Channel  int64
	Message  string
	Attempts int
	// CreatedAt is when it was written, and DueAt when to try it.
	CreatedAt time.Time
	DueAt     time.Time
}

// maxQueued is how many messages wait for one way to notify. The oldest ones go
// first.
const maxQueued = 100

// QueueMessage stores a message, to send it as soon as possible.
func (s *Store) QueueMessage(ctx context.Context, channel int64, message string) error {
	now := formatTime(s.now())
	_, err := s.db.ExecContext(ctx, `INSERT INTO notification_queue (channel_id, message, created_at, due_at) VALUES (?, ?, ?, ?)`, channel, message, now, now)
	if isForeign(err) {
		// Somebody deleted it meanwhile.
		return nil
	}
	if err == nil {
		_, err = s.db.ExecContext(ctx, `DELETE FROM notification_queue WHERE channel_id = ? AND id NOT IN (SELECT id FROM notification_queue WHERE channel_id = ? ORDER BY id DESC LIMIT ?)`, channel, channel, maxQueued)
	}
	if err != nil {
		return fmt.Errorf("store: keep a message: %w", err)
	}
	return nil
}

// DueMessages lists the first message of each way to notify, when it is its
// time. The others wait for it, so they arrive in their order.
func (s *Store) DueMessages(ctx context.Context) ([]QueuedMessage, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, channel_id, message, attempts, created_at, due_at FROM notification_queue
		WHERE id IN (SELECT MIN(id) FROM notification_queue GROUP BY channel_id) AND due_at <= ? ORDER BY id`, formatTime(s.now()))
	if err != nil {
		return nil, fmt.Errorf("store: list the messages: %w", err)
	}
	return collect(rows, func(row scanner) (QueuedMessage, error) {
		var (
			m            QueuedMessage
			created, due string
		)
		if err := row.Scan(&m.ID, &m.Channel, &m.Message, &m.Attempts, &created, &due); err != nil {
			return m, fmt.Errorf("store: list the messages: %w", err)
		}
		return m, parseTimes([]string{created, due}, &m.CreatedAt, &m.DueAt)
	})
}

// DelayMessage says when to try a message again.
func (s *Store) DelayMessage(ctx context.Context, id int64, due time.Time) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE notification_queue SET attempts = attempts + 1, due_at = ? WHERE id = ?`, formatTime(due), id); err != nil {
		return fmt.Errorf("store: delay a message: %w", err)
	}
	return nil
}

// DropMessage forgets a message, which went out or is too old.
func (s *Store) DropMessage(ctx context.Context, id int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM notification_queue WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete a message: %w", err)
	}
	return nil
}
