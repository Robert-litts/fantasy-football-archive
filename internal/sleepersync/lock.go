package sleepersync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"
)

const advisoryLockKey int64 = 0x534c505253594e43

var ErrSyncLocked = errors.New("sleeper sync already running")

type Locker interface {
	TryLock(ctx context.Context) (unlock func(), locked bool, err error)
}

type postgresLocker struct {
	db *sql.DB
}

func NewPostgresLocker(db *sql.DB) Locker {
	return &postgresLocker{db: db}
}

func (l *postgresLocker) TryLock(ctx context.Context) (func(), bool, error) {
	if l == nil || l.db == nil {
		return nil, false, fmt.Errorf("postgres database is not configured")
	}

	conn, err := l.db.Conn(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("acquire connection for advisory lock: %w", err)
	}

	var locked bool
	if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", advisoryLockKey).Scan(&locked); err != nil {
		_ = conn.Close()
		return nil, false, fmt.Errorf("try advisory lock: %w", err)
	}
	if !locked {
		_ = conn.Close()
		return nil, false, nil
	}

	var once sync.Once
	unlock := func() {
		once.Do(func() {
			unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock($1)", advisoryLockKey)
			_ = conn.Close()
		})
	}
	return unlock, true, nil
}
