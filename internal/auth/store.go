package auth

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/HZamzami/tetra/internal/db"
	"github.com/HZamzami/tetra/internal/db/gen"
)

// Store is a pure-Go scs session store on the app's SQLite database
// (the upstream sqlite3store needs cgo).
type Store struct{ db *db.DB }

func NewStore(ctx context.Context, d *db.DB, log *slog.Logger) *Store {
	s := &Store{db: d}
	go func() {
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if _, err := d.Q.DeleteExpiredSessions(ctx, time.Now().Unix()); err != nil && ctx.Err() == nil {
					log.Warn("session cleanup", "err", err)
				}
			}
		}
	}()
	return s
}

func (s *Store) FindCtx(ctx context.Context, token string) ([]byte, bool, error) {
	b, err := s.db.RQ.FindSession(ctx, gen.FindSessionParams{Token: token, Expiry: time.Now().Unix()})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	return b, err == nil, err
}

func (s *Store) CommitCtx(ctx context.Context, token string, b []byte, expiry time.Time) error {
	return s.db.Q.UpsertSession(ctx, gen.UpsertSessionParams{Token: token, Data: b, Expiry: expiry.Unix()})
}

func (s *Store) DeleteCtx(ctx context.Context, token string) error {
	return s.db.Q.DeleteSession(ctx, token)
}

func (s *Store) Find(token string) ([]byte, bool, error) {
	return s.FindCtx(context.Background(), token)
}
func (s *Store) Commit(token string, b []byte, expiry time.Time) error {
	return s.CommitCtx(context.Background(), token, b, expiry)
}
func (s *Store) Delete(token string) error { return s.DeleteCtx(context.Background(), token) }
