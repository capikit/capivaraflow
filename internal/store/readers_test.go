package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

func fileStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

// A read is answered while a write is still open: with one connection for
// everything it would wait until the write ended.
func TestReadsDoNotWaitBehindAWrite(t *testing.T) {
	st := fileStore(t)
	ctx := context.Background()
	if st.rd == st.db {
		t.Fatal("a database in a file has no readers of its own")
	}
	if err := st.CreateUser(ctx, &domain.User{Name: "Ana", Email: "ana@example.com"}); err != nil {
		t.Fatal(err)
	}
	inWrite, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- st.Tx(ctx, func(ctx context.Context, tx bun.Tx) error {
			if err := st.createUser(ctx, tx, &domain.User{Name: "Bia", Email: "bia@example.com"}); err != nil {
				return err
			}
			close(inWrite)
			<-release
			return nil
		})
	}()
	<-inWrite
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	n, err := st.CountUsers(rctx)
	if err != nil {
		t.Fatalf("a read during a write: %v", err)
	}
	if n != 1 {
		t.Fatalf("the read saw %d users, want 1 (the write is not committed yet)", n)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// Once committed, the next read sees it.
	if n, _ := st.CountUsers(ctx); n != 2 {
		t.Fatalf("after the commit: %d users, want 2", n)
	}
}

// Readers cannot write, and a database in memory keeps one connection.
func TestReadersAreReadOnly(t *testing.T) {
	st := fileStore(t)
	if _, err := st.rd.ExecContext(context.Background(), "DELETE FROM users"); err == nil {
		t.Fatal("a reader connection accepted a write")
	}
	mem, err := Open("sqlite", "file::memory:?cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer mem.Close()
	if mem.rd != mem.db {
		t.Fatal("a database in memory got readers of its own")
	}
}
