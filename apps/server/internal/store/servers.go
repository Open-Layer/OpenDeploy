package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// LocalServer is the identifier of the server of the panel. It always exists.
const LocalServer int64 = 1

var (
	// ErrServerName says that another server has the name.
	ErrServerName = errors.New("store: another server has the name")
	// ErrServerAddress says that another server has the address and the port.
	ErrServerAddress = errors.New("store: another server has the address")
	// ErrNoServer says that something names a server that does not exist.
	ErrNoServer = errors.New("store: there is no such server")
	// ErrLocalServer says that the server of the panel cannot change like that.
	ErrLocalServer = errors.New("store: it is the server of the panel")
)

// Server is a server that the panel manages.
type Server struct {
	ID int64
	// Name is empty for the server of the panel until somebody names it.
	Name string
	// Address, Port, Username and HostKey are empty for the server of the
	// panel.
	Address  string
	Port     int
	Username string
	// HostKey is what the server showed the first time.
	HostKey string
	// Password is the one of the user, encrypted, or nil when the panel enters with
	// its key.
	Password []byte
	// Socket is where its engine listens. It is empty for the server of the
	// panel, and until the panel finds an engine.
	Socket    string
	Tags      []string
	CreatedAt time.Time
	UpdatedAt time.Time
}

const serverColumns = `id, name, address, port, username, host_key, password, socket, tags, created_at, updated_at`

func scanServer(row scanner) (Server, error) {
	var (
		s                      Server
		tags, created, updated string
	)
	err := row.Scan(&s.ID, &s.Name, &s.Address, &s.Port, &s.Username, &s.HostKey, &s.Password, &s.Socket, &tags, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Server{}, ErrNotFound
	}
	if err != nil {
		return Server{}, err
	}
	var errCreated, errUpdated error
	s.CreatedAt, errCreated = parseTime(created)
	s.UpdatedAt, errUpdated = parseTime(updated)
	if err := errors.Join(errCreated, errUpdated, json.Unmarshal([]byte(tags), &s.Tags)); err != nil {
		return Server{}, fmt.Errorf("store: the server %d cannot be read: %w", s.ID, err)
	}
	return s, nil
}

// serverConflict says which field of a server another one already has.
func serverConflict(err error) error {
	switch {
	case !isUnique(err):
		return nil
	case strings.Contains(err.Error(), "servers.address"):
		return ErrServerAddress
	default:
		return ErrServerName
	}
}

func tagsText(tags []string) (string, error) {
	if len(tags) == 0 {
		return "[]", nil
	}
	content, err := json.Marshal(tags)
	return string(content), err
}

// Servers lists the servers: the one of the panel first, and then the others by
// name.
func (s *Store) Servers(ctx context.Context) ([]Server, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+serverColumns+` FROM servers ORDER BY id <> ?, name COLLATE NOCASE`, LocalServer)
	if err != nil {
		return nil, fmt.Errorf("store: list the servers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	servers := []Server{}
	for rows.Next() {
		server, err := scanServer(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list the servers: %w", err)
		}
		servers = append(servers, server)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list the servers: %w", err)
	}
	return servers, nil
}

// Server returns a server, or ErrNotFound.
func (s *Store) Server(ctx context.Context, id int64) (Server, error) {
	server, err := scanServer(s.db.QueryRowContext(ctx, `SELECT `+serverColumns+` FROM servers WHERE id = ?`, id))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Server{}, fmt.Errorf("store: read the server %d: %w", id, err)
	}
	return server, err
}

// CreateServer stores a server and returns it with its identifier. Nobody but
// the administrators sees it, until they give somebody a role there.
func (s *Store) CreateServer(ctx context.Context, server Server) (Server, error) {
	tags, err := tagsText(server.Tags)
	if err != nil {
		return Server{}, fmt.Errorf("store: create the server: %w", err)
	}
	now := formatTime(s.now())
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO servers (name, address, port, username, host_key, password, socket, tags, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		server.Name, server.Address, server.Port, server.Username, server.HostKey, server.Password, server.Socket, tags, now, now)
	if conflict := serverConflict(err); conflict != nil {
		return Server{}, conflict
	}
	if err != nil {
		return Server{}, fmt.Errorf("store: create the server: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Server{}, fmt.Errorf("store: create the server: %w", err)
	}
	return s.Server(ctx, id)
}

// SetServerSocket stores where the engine of a server listens, when nobody knew
// it. It says whether it did.
func (s *Store) SetServerSocket(ctx context.Context, id int64, socket string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE servers SET socket = ? WHERE id = ? AND id <> ? AND socket = ''`, socket, id, LocalServer)
	if err != nil {
		return false, fmt.Errorf("store: store the engine of the server %d: %w", id, err)
	}
	changed, err := result.RowsAffected()
	return changed > 0, err
}

// UpdateServer stores all the fields of a server that exists. An empty socket
// does not take the place of one that it has.
func (s *Store) UpdateServer(ctx context.Context, server Server) (Server, error) {
	tags, err := tagsText(server.Tags)
	if err != nil {
		return Server{}, fmt.Errorf("store: update the server %d: %w", server.ID, err)
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE servers SET name = ?, address = ?, port = ?, username = ?, host_key = ?, password = ?, socket = COALESCE(NULLIF(?, ''), socket), tags = ?, updated_at = ? WHERE id = ?`,
		server.Name, server.Address, server.Port, server.Username, server.HostKey, server.Password, server.Socket, tags, formatTime(s.now()), server.ID)
	if conflict := serverConflict(err); conflict != nil {
		return Server{}, conflict
	}
	if err != nil {
		return Server{}, fmt.Errorf("store: update the server %d: %w", server.ID, err)
	}
	if changed, err := result.RowsAffected(); err == nil && changed == 0 {
		return Server{}, ErrNotFound
	}
	return s.Server(ctx, server.ID)
}

// CountServerSecrets counts the servers that the panel enters with a password.
func (s *Store) CountServerSecrets(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM servers WHERE password IS NOT NULL`).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count the servers: %w", err)
	}
	return count, nil
}

// DeleteServer deletes a server, with its stacks, the roles that people have
// there and the registries that are only for it.
func (s *Store) DeleteServer(ctx context.Context, id int64) error {
	if id == LocalServer {
		return ErrLocalServer
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM servers WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete the server %d: %w", id, err)
	}
	if deleted, err := result.RowsAffected(); err == nil && deleted == 0 {
		return ErrNotFound
	}
	return nil
}

// ServerKey is the key that the panel enters the other servers with.
type ServerKey struct {
	// Public is the line for the servers.
	Public string
	// Secret is the private half, encrypted.
	Secret    []byte
	CreatedAt time.Time
}

// ServerKey returns the key of the panel for the servers, or ErrNotFound.
func (s *Store) ServerKey(ctx context.Context) (ServerKey, error) {
	var (
		key     ServerKey
		created string
	)
	err := s.db.QueryRowContext(ctx, `SELECT public, secret, created_at FROM server_key`).Scan(&key.Public, &key.Secret, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return ServerKey{}, ErrNotFound
	}
	if err == nil {
		key.CreatedAt, err = parseTime(created)
	}
	if err != nil {
		return ServerKey{}, fmt.Errorf("store: read the key of the servers: %w", err)
	}
	return key, nil
}

// SetServerKey stores the key of the panel for the servers, in the place of the
// one of before.
func (s *Store) SetServerKey(ctx context.Context, public string, secret []byte) (ServerKey, error) {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO server_key (id, public, secret, created_at) VALUES (1, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET public = excluded.public, secret = excluded.secret, created_at = excluded.created_at`,
		public, secret, formatTime(s.now()))
	if err != nil {
		return ServerKey{}, fmt.Errorf("store: store the key of the servers: %w", err)
	}
	return s.ServerKey(ctx)
}
