package orchestrator

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"capivaraflow/internal/domain"
)

// removeStore holds one service, web, and fails as told.
type removeStore struct {
	Store
	readErr, deleteErr error
	deleted            []string
}

func (s *removeStore) Service(_ context.Context, _, idOrName string) (domain.Service, error) {
	if s.readErr != nil {
		return domain.Service{}, s.readErr
	}
	if idOrName != "web" {
		return domain.Service{}, domain.ErrNotFound
	}
	return domain.Service{ID: "svc1", Name: "web"}, nil
}

func (s *removeStore) DeleteService(_ context.Context, _, id string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	s.deleted = append(s.deleted, id)
	return nil
}

func TestRemoveCov(t *testing.T) {
	ctx := context.Background()
	st := &removeStore{}
	o := New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if ok, err := o.Remove(ctx, "ws", "missing"); ok || err != nil {
		t.Fatalf("a missing service: %v %v", ok, err)
	}
	st.deleteErr = errors.New("locked")
	if ok, err := o.Remove(ctx, "ws", "web"); ok || err == nil || err.Error() != "locked" {
		t.Fatalf("delete fails: %v %v", ok, err)
	}
	st.readErr = errors.New("database is closed")
	if ok, err := o.Remove(ctx, "ws", "web"); ok || err == nil || err.Error() != "database is closed" {
		t.Fatalf("read fails: %v %v", ok, err)
	}
	st.readErr, st.deleteErr = nil, nil
	if ok, err := o.Remove(ctx, "ws", "web"); !ok || err != nil || len(st.deleted) != 1 || st.deleted[0] != "svc1" {
		t.Fatalf("remove: %v %v %v", ok, err, st.deleted)
	}
	select {
	case <-o.kick:
	default:
		t.Fatal("a removal kicks the loop")
	}
}
