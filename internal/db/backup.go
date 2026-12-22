package db

import (
	"context"
	"database/sql"
	"fmt"
	"os"
)

// Backup writes a consistent, checked copy of the database at from into to,
// while the server keeps running. The copy appears under its final name only
// once it is whole.
func Backup(ctx context.Context, from, to string) error {
	if _, err := os.Stat(to); err == nil {
		return fmt.Errorf("%s already exists", to)
	}
	src, err := sql.Open("sqlite", "file:"+from+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	part := to + ".part"
	_ = os.Remove(part) // left by a copy that was cut short
	if _, err := src.ExecContext(ctx, "VACUUM INTO ?", part); err != nil {
		return fmt.Errorf("copy: %w", err)
	}
	if err := check(ctx, part); err != nil {
		return err
	}
	return os.Rename(part, to)
}

func check(ctx context.Context, path string) error {
	c, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	var res string
	if err := c.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&res); err != nil {
		return fmt.Errorf("check copy: %w", err)
	}
	if res != "ok" {
		return fmt.Errorf("the copy is damaged: %s", res)
	}
	return nil
}
