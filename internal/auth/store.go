package auth

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"
)

// SQLStore implements scs.Store for both SQLite and Postgres.
type SQLStore struct {
	db         *sql.DB
	isPostgres bool
	stopChan   chan struct{}
	doneChan   chan struct{}
	stopOnce   sync.Once
}

// NewSQLStore creates a new SQLStore and starts a background cleanup worker.
func NewSQLStore(db *sql.DB, isPostgres bool) *SQLStore {
	s := &SQLStore{
		db:         db,
		isPostgres: isPostgres,
		stopChan:   make(chan struct{}),
		doneChan:   make(chan struct{}),
	}
	go s.startCleanup(5 * time.Minute)
	return s
}

// Find retrieves the session data for the given token from the sessions table.
func (s *SQLStore) Find(token string) ([]byte, bool, error) {
	var data []byte
	var query string
	if s.isPostgres {
		query = "SELECT data FROM sessions WHERE token = $1 AND expiry > CURRENT_TIMESTAMP"
	} else {
		query = "SELECT data FROM sessions WHERE token = ? AND expiry > unixepoch()"
	}

	err := s.db.QueryRowContext(context.Background(), query, token).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// Commit inserts or updates session data and expiry.
func (s *SQLStore) Commit(token string, b []byte, expiry time.Time) error {
	var query string
	if s.isPostgres {
		query = `INSERT INTO sessions (token, data, expiry)
			VALUES ($1, $2, $3)
			ON CONFLICT (token) DO UPDATE SET data = EXCLUDED.data, expiry = EXCLUDED.expiry`
		_, err := s.db.ExecContext(context.Background(), query, token, b, expiry)
		return err
	}

	// SQLite
	query = `INSERT INTO sessions (token, data, expiry)
		VALUES (?, ?, ?)
		ON CONFLICT (token) DO UPDATE SET data = excluded.data, expiry = excluded.expiry`
	_, err := s.db.ExecContext(context.Background(), query, token, b, float64(expiry.Unix()))
	return err
}

// Delete removes session token from the database.
func (s *SQLStore) Delete(token string) error {
	var query string
	if s.isPostgres {
		query = "DELETE FROM sessions WHERE token = $1"
	} else {
		query = "DELETE FROM sessions WHERE token = ?"
	}
	_, err := s.db.ExecContext(context.Background(), query, token)
	return err
}

// DeleteAllExcept removes every stored session except keepToken (e.g. after a password change).
func (s *SQLStore) DeleteAllExcept(keepToken string) error {
	var query string
	if s.isPostgres {
		query = "DELETE FROM sessions WHERE token <> $1"
	} else {
		query = "DELETE FROM sessions WHERE token <> ?"
	}
	_, err := s.db.ExecContext(context.Background(), query, keepToken)
	return err
}

// startCleanup periodically removes expired sessions.
func (s *SQLStore) startCleanup(interval time.Duration) {
	defer close(s.doneChan)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			_ = s.deleteExpired()
		case <-s.stopChan:
			return
		}
	}
}

func (s *SQLStore) deleteExpired() error {
	var query string
	if s.isPostgres {
		query = "DELETE FROM sessions WHERE expiry < CURRENT_TIMESTAMP"
	} else {
		query = "DELETE FROM sessions WHERE expiry < unixepoch()"
	}
	_, err := s.db.ExecContext(context.Background(), query)
	return err
}

// Close stops the cleanup worker idempotently and waits for it to exit.
func (s *SQLStore) Close() {
	s.stopOnce.Do(func() {
		close(s.stopChan)
	})
	<-s.doneChan
}
