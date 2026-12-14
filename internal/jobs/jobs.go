package jobs

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Job struct {
	Name     string
	Interval func(context.Context) time.Duration
	Run      func(context.Context) error
}

const checkEvery = 30 * time.Second

func Loop(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger, job Job) error {
	ticker := time.NewTicker(checkEvery)
	defer ticker.Stop()
	for {
		if err := RunIfDue(ctx, pool, logger, job); err != nil && ctx.Err() == nil {
			logger.Error("job check failed", "job", job.Name, "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func RunSoon(ctx context.Context, pool *pgxpool.Pool, name string) error {
	_, err := pool.Exec(ctx, "UPDATE job_runs SET last_started_at = 'epoch' WHERE name = $1", name)
	return err
}

func RunIfDue(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger, job Job) error {
	if ok, err := due(ctx, pool, job); err != nil || !ok {
		return err
	}
	// The lock is held through Run on its own connection, outside the pool: on pooled
	// ones, jobs running together could take the whole pool and wait for it forever.
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig.Copy())
	if err != nil {
		return err
	}
	defer conn.Close(context.Background()) // also releases the lock

	var locked bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtextextended($1, 0))", "job:"+job.Name).Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return nil
	}
	if ok, err := due(ctx, conn, job); err != nil || !ok {
		return err
	}
	if _, err := conn.Exec(ctx, `
		INSERT INTO job_runs (name, last_started_at) VALUES ($1, now())
		ON CONFLICT (name) DO UPDATE SET last_started_at = now()`, job.Name); err != nil {
		return err
	}

	start := time.Now()
	runErr := job.Run(ctx)
	errText := ""
	if runErr != nil {
		errText = runErr.Error()
		logger.Error("job failed", "job", job.Name, "err", runErr, "duration", time.Since(start))
	} else {
		logger.Info("job finished", "job", job.Name, "duration", time.Since(start))
	}
	_, err = conn.Exec(context.Background(),
		"UPDATE job_runs SET last_finished_at = now(), last_error = $2 WHERE name = $1", job.Name, errText)
	return err
}

func due(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, job Job) (bool, error) {
	var last time.Time
	err := db.QueryRow(ctx, "SELECT last_started_at FROM job_runs WHERE name = $1", job.Name).Scan(&last)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return time.Since(last) >= job.Interval(ctx), nil
}
