package identity_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Drewron0/bioverse-backend/internal/identity"
	"github.com/Drewron0/bioverse-backend/internal/platform/config"
	"github.com/Drewron0/bioverse-backend/internal/platform/crypto"
	"github.com/Drewron0/bioverse-backend/internal/platform/database"
	"github.com/Drewron0/bioverse-backend/internal/platform/store"
)

// A locked admin gets ErrAccountLocked together with when the lock ends.
func TestAdminLoginLockedReportsUnlockTime(t *testing.T) {
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := database.NewPool(ctx, cfg.Database)
	if err != nil {
		t.Fatalf("connect db: %v", err)
	}
	defer pool.Close()

	const password = "locked-admin-test-pw"
	hash, err := crypto.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := uuid.NewV7()
	email := fmt.Sprintf("locked_%d@bioverse.test", time.Now().UnixNano())
	until := time.Now().UTC().Add(10 * time.Minute).Truncate(time.Microsecond)
	if _, err := pool.Exec(ctx,
		`INSERT INTO platform_admins (id, full_name, email, password_hash, role, locked_until) VALUES ($1, 'Locked Tester', $2, $3, 'support', $4)`,
		id, email, hash, until); err != nil {
		t.Fatalf("insert admin: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM platform_admins WHERE id = $1`, id) })

	svc := identity.NewService(pool, store.New(pool), cfg, nil, nil)
	_, err = svc.AdminLogin(ctx, email, password, "")
	if !errors.Is(err, identity.ErrAccountLocked) {
		t.Fatalf("want ErrAccountLocked, got %v", err)
	}
	var locked *identity.AccountLockedError
	if !errors.As(err, &locked) || !locked.Until.Equal(until) {
		t.Fatalf("want lock until %v, got %+v", until, locked)
	}
}
