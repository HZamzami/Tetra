package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBackup(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	live, copied := filepath.Join(dir, "live.db"), filepath.Join(dir, "copy.db")
	d, err := Open(ctx, live)
	if err != nil {
		t.Fatal(err)
	}
	add := func(d *DB, name string) {
		if _, err := d.W.Exec(`INSERT INTO users (username, display_name, password_hash, created_at) VALUES (?, ?, 'x', '2026-05-01 00:00:00')`, name, name); err != nil {
			t.Fatal(err)
		}
	}
	add(d, "before") // still in the write-ahead log, not yet in the main file
	if err := Backup(ctx, live, copied); err != nil {
		t.Fatal(err)
	}
	add(d, "after")
	if err := Backup(ctx, live, copied); err == nil {
		t.Error("overwrote an earlier copy")
	}
	b, err := Open(ctx, copied) // as after a restore: it opens and takes new calls
	if err != nil {
		t.Fatal(err)
	}
	var names string
	if err := b.R.QueryRow(`SELECT group_concat(username) FROM users`).Scan(&names); err != nil || names != "before" {
		t.Errorf("copy holds %q, %v", names, err)
	}
	add(b, "restored")
	if err := Backup(ctx, filepath.Join(dir, "missing.db"), filepath.Join(dir, "x.db")); err == nil {
		t.Error("no error for a missing database")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.part")); len(left) > 0 {
		t.Errorf("left behind %v", left)
	}
	if _, err := os.Stat(filepath.Join(dir, "x.db")); err == nil {
		t.Error("made a copy of nothing")
	}
}
