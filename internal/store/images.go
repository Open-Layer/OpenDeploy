package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ImageCheck is what the registry of an image said about its name.
type ImageCheck struct {
	// Image is the name, with its registry and its tag.
	Image string
	// Digests are the ones of the image that has the name now. They are the ones
	// of before when the last question failed.
	Digests []string
	// Problem is why the last question failed, or empty.
	Problem   string
	CheckedAt time.Time
}

// ImageChecks returns what the panel knows about the images of a server, by
// their name.
func (s *Store) ImageChecks(ctx context.Context, server int64) (map[string]ImageCheck, error) {
	fail := func(err error) (map[string]ImageCheck, error) {
		return nil, fmt.Errorf("store: list the checks of the images: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT image, digests, problem, checked_at FROM image_checks WHERE server_id = ?`, server)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]ImageCheck{}
	for rows.Next() {
		var (
			c                ImageCheck
			digests, checked string
		)
		if err := rows.Scan(&c.Image, &digests, &c.Problem, &checked); err != nil {
			return fail(err)
		}
		c.Digests = strings.Fields(digests)
		if err := parseTimes([]string{checked}, &c.CheckedAt); err != nil {
			return fail(err)
		}
		out[c.Image] = c
	}
	if err := rows.Err(); err != nil {
		return fail(err)
	}
	return out, nil
}

// SetImageCheck stores what a registry said. One with a problem keeps the
// digests of before. It does nothing when the server is gone.
func (s *Store) SetImageCheck(ctx context.Context, server int64, c ImageCheck) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO image_checks (server_id, image, digests, problem, checked_at)
		SELECT id, ?, ?, ?, ? FROM servers WHERE id = ?
		ON CONFLICT (server_id, image) DO UPDATE SET
			digests = CASE excluded.problem WHEN '' THEN excluded.digests ELSE digests END,
			problem = excluded.problem, checked_at = excluded.checked_at`,
		c.Image, strings.Join(c.Digests, " "), c.Problem, formatTime(c.CheckedAt), server)
	if err != nil {
		return fmt.Errorf("store: write the check of an image: %w", err)
	}
	return nil
}

// KeepImageChecks forgets the images of a server that are not in a list.
func (s *Store) KeepImageChecks(ctx context.Context, server int64, images []string) error {
	kept, err := json.Marshal(append([]string{}, images...))
	if err == nil {
		_, err = s.db.ExecContext(ctx, `DELETE FROM image_checks WHERE server_id = ? AND image NOT IN (SELECT value FROM json_each(?))`, server, string(kept))
	}
	if err != nil {
		return fmt.Errorf("store: forget the checks of the images: %w", err)
	}
	return nil
}
