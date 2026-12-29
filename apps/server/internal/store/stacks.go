package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrStackName says that the server has another stack with the name.
var ErrStackName = errors.New("store: another stack has the name")

// The states of the last deployment of a stack.
const (
	StackDeploying = "deploying"
	StackDeployed  = "deployed"
	StackFailed    = "failed"
	// StackInterrupted is one that the panel did not finish, because it
	// stopped or because it lost the connection with the server.
	StackInterrupted = "interrupted"
)

// Stack is a stack without its texts, which are long and can have passwords.
type Stack struct {
	ID   int64
	Name string
	// State, Problem, StartedAt and FinishedAt are of the last deployment.
	// FinishedAt is zero while it runs.
	State      string
	Problem    string
	StartedAt  time.Time
	FinishedAt time.Time
	// DeployedAt is the last time that a deployment worked, or zero.
	DeployedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// StackText is what a person writes for a stack.
type StackText struct {
	File      string
	Variables string
	// At is when it was written or deployed.
	At time.Time
}

// StackTexts are the texts that the panel keeps of a stack.
type StackTexts struct {
	// Last is what somebody wrote last.
	Last StackText
	// Deployed is the one that works now, or nil when none did.
	Deployed *StackText
	// Previous is the one that was deployed before that one, if any.
	Previous *StackText
}

const stackColumns = `id, name, state, problem, started_at, finished_at, deployed_at, created_at, updated_at`

// moments reads some columns with a date. One that is null stays as zero.
func moments(columns map[*time.Time]sql.NullString) error {
	for target, text := range columns {
		if !text.Valid {
			continue
		}
		parsed, err := parseTime(text.String)
		if err != nil {
			return err
		}
		*target = parsed
	}
	return nil
}

func scanStack(row scanner) (Stack, error) {
	var (
		s                                              Stack
		started, finished, deployed, created, modified sql.NullString
	)
	err := row.Scan(&s.ID, &s.Name, &s.State, &s.Problem, &started, &finished, &deployed, &created, &modified)
	if errors.Is(err, sql.ErrNoRows) {
		return Stack{}, ErrNotFound
	}
	if err != nil {
		return Stack{}, err
	}
	if err := moments(map[*time.Time]sql.NullString{
		&s.StartedAt: started, &s.FinishedAt: finished, &s.DeployedAt: deployed, &s.CreatedAt: created, &s.UpdatedAt: modified,
	}); err != nil {
		return Stack{}, fmt.Errorf("store: the stack %s has a date that cannot be read: %w", s.Name, err)
	}
	return s, nil
}

// Stacks lists the stacks of a server, by name.
func (s *Store) Stacks(ctx context.Context, server int64) ([]Stack, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+stackColumns+` FROM stacks WHERE server_id = ? ORDER BY name`, server)
	if err != nil {
		return nil, fmt.Errorf("store: list the stacks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	stacks := []Stack{}
	for rows.Next() {
		stack, err := scanStack(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list the stacks: %w", err)
		}
		stacks = append(stacks, stack)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list the stacks: %w", err)
	}
	return stacks, nil
}

// Stack returns a stack of a server by its name, or ErrNotFound.
func (s *Store) Stack(ctx context.Context, server int64, name string) (Stack, error) {
	stack, err := scanStack(s.db.QueryRowContext(ctx, `SELECT `+stackColumns+` FROM stacks WHERE server_id = ? AND name = ?`, server, name))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Stack{}, fmt.Errorf("store: read the stack %s: %w", name, err)
	}
	return stack, err
}

// StackTexts returns the texts of a stack, or ErrNotFound.
func (s *Store) StackTexts(ctx context.Context, server int64, name string) (StackTexts, error) {
	var (
		texts                  StackTexts
		files, variables       [2]sql.NullString
		updated                string
		deployedAt, previousAt sql.NullString
		deployed, previous     StackText
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT file, variables, updated_at, deployed_file, deployed_variables, deployed_at, previous_file, previous_variables, previous_at
		FROM stacks WHERE server_id = ? AND name = ?`, server, name).
		Scan(&texts.Last.File, &texts.Last.Variables, &updated, &files[0], &variables[0], &deployedAt, &files[1], &variables[1], &previousAt)
	if errors.Is(err, sql.ErrNoRows) {
		return StackTexts{}, ErrNotFound
	}
	if err == nil {
		err = moments(map[*time.Time]sql.NullString{
			&texts.Last.At: {String: updated, Valid: true}, &deployed.At: deployedAt, &previous.At: previousAt,
		})
	}
	if err != nil {
		return StackTexts{}, fmt.Errorf("store: read the texts of the stack %s: %w", name, err)
	}
	if deployedAt.Valid {
		deployed.File, deployed.Variables = files[0].String, variables[0].String
		texts.Deployed = &deployed
	}
	if previousAt.Valid {
		previous.File, previous.Variables = files[1].String, variables[1].String
		texts.Previous = &previous
	}
	return texts, nil
}

// CreateStack stores a new stack, whose first deployment starts now.
func (s *Store) CreateStack(ctx context.Context, server int64, name, file, variables string) (Stack, error) {
	now := formatTime(s.now())
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO stacks (server_id, name, file, variables, state, started_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		server, name, file, variables, StackDeploying, now, now, now)
	if isUnique(err) {
		return Stack{}, ErrStackName
	}
	if err != nil {
		return Stack{}, fmt.Errorf("store: create the stack %s: %w", name, err)
	}
	return s.Stack(ctx, server, name)
}

// UpdateStack stores another text for a stack, whose deployment starts now.
func (s *Store) UpdateStack(ctx context.Context, server int64, name, file, variables string) (Stack, error) {
	now := formatTime(s.now())
	result, err := s.db.ExecContext(ctx, `
		UPDATE stacks SET file = ?, variables = ?, state = ?, problem = '', started_at = ?, finished_at = NULL, updated_at = ? WHERE server_id = ? AND name = ?`,
		file, variables, StackDeploying, now, now, server, name)
	if err != nil {
		return Stack{}, fmt.Errorf("store: update the stack %s: %w", name, err)
	}
	if changed, err := result.RowsAffected(); err == nil && changed == 0 {
		return Stack{}, ErrNotFound
	}
	return s.Stack(ctx, server, name)
}

// FinishStack stores how a deployment ended. When it worked, its text is the
// deployed one, and the one of before stays as the previous. Deploying the
// same text again does not lose the previous one.
func (s *Store) FinishStack(ctx context.Context, server int64, name, state, problem string) (Stack, error) {
	now := formatTime(s.now())
	query, args := `UPDATE stacks SET state = ?, problem = ?, finished_at = ? WHERE server_id = ? AND name = ?`, []any{state, problem, now, server, name}
	if state == StackDeployed {
		// SQLite reads every column before it writes any.
		const changed = `CASE WHEN deployed_file IS NOT NULL AND (deployed_file <> file OR deployed_variables <> variables)`
		query = `UPDATE stacks SET state = ?, problem = ?, finished_at = ?,
			previous_file = ` + changed + ` THEN deployed_file ELSE previous_file END,
			previous_variables = ` + changed + ` THEN deployed_variables ELSE previous_variables END,
			previous_at = ` + changed + ` THEN deployed_at ELSE previous_at END,
			deployed_file = file, deployed_variables = variables, deployed_at = ?
			WHERE server_id = ? AND name = ?`
		args = []any{state, problem, now, now, server, name}
	}
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return Stack{}, fmt.Errorf("store: finish the deployment of the stack %s: %w", name, err)
	}
	if changed, err := result.RowsAffected(); err == nil && changed == 0 {
		return Stack{}, ErrNotFound
	}
	return s.Stack(ctx, server, name)
}

// SetStackFile stores the file of a stack that is being deployed. The one of a
// repository is only known after its code arrives.
func (s *Store) SetStackFile(ctx context.Context, server int64, name, file string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE stacks SET file = ? WHERE server_id = ? AND name = ?`, file, server, name); err != nil {
		return fmt.Errorf("store: store the file of the stack %s: %w", name, err)
	}
	return nil
}

// InterruptStacks marks the deployments of a server that were running when the
// panel stopped, and returns how many there were.
func (s *Store) InterruptStacks(ctx context.Context, server int64) (int64, error) {
	if _, err := s.db.ExecContext(ctx, `
		UPDATE stack_releases SET state = ?, finished_at = ? WHERE state = ? AND stack_id IN (SELECT id FROM stacks WHERE server_id = ?)`,
		StackInterrupted, formatTime(s.now()), StackDeploying, server); err != nil {
		return 0, fmt.Errorf("store: mark the releases that did not end: %w", err)
	}
	result, err := s.db.ExecContext(ctx, `UPDATE stacks SET state = ?, finished_at = ? WHERE server_id = ? AND state = ?`,
		StackInterrupted, formatTime(s.now()), server, StackDeploying)
	if err != nil {
		return 0, fmt.Errorf("store: mark the deployments that did not end: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store: mark the deployments that did not end: %w", err)
	}
	return count, nil
}

// DeleteStack deletes a stack and its texts.
func (s *Store) DeleteStack(ctx context.Context, server int64, name string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM stacks WHERE server_id = ? AND name = ?`, server, name)
	if err != nil {
		return fmt.Errorf("store: delete the stack %s: %w", name, err)
	}
	if deleted, err := result.RowsAffected(); err == nil && deleted == 0 {
		return ErrNotFound
	}
	return nil
}
