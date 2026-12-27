package auth_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/auth"
	"github.com/DamiaPoquet/armarito/internal/domain/events"
)

func TestArgon2SessionsAndAPIKeys(t *testing.T) {
	ctx := context.Background()
	store, err := db.OpenTest(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer store.Close()

	svc := auth.NewService(store, events.NewHub(), time.Hour)

	// Argon2id PHC hashing & verification
	hash, err := auth.HashPassword("super-secret-kitchen")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("unexpected argon2id PHC format: %s", hash)
	}
	ok, err := auth.VerifyPassword("super-secret-kitchen", hash)
	if err != nil || !ok {
		t.Fatalf("expected valid password verify, got ok=%v err=%v", ok, err)
	}
	ok, err = auth.VerifyPassword("wrong-password", hash)
	if err != nil || ok {
		t.Fatalf("expected invalid password verify to fail, got ok=%v err=%v", ok, err)
	}

	// User creation & login
	u, err := svc.CreateUser(ctx, auth.CreateUserInput{
		Username:    "chef",
		DisplayName: "Head Chef",
		Password:    "correct-horse-battery",
		Role:        domain.RoleAdmin,
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	if _, err := svc.Authenticate(ctx, "chef", "wrong"); err == nil {
		t.Fatal("expected auth failure on bad password")
	}
	authed, err := svc.Authenticate(ctx, "CHEF", "correct-horse-battery")
	if err != nil || authed.ID != u.ID {
		t.Fatalf("expected case-insensitive login, got %+v err=%v", authed, err)
	}

	// Session lifecycle
	tok, _, err := svc.CreateSession(ctx, u.ID)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	su, err := svc.ValidateSession(ctx, tok)
	if err != nil || su.ID != u.ID {
		t.Fatalf("validate session: %+v err=%v", su, err)
	}
	if err := svc.DeleteSession(ctx, tok); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	if _, err := svc.ValidateSession(ctx, tok); err == nil {
		t.Fatal("expected deleted session to fail validation")
	}

	// Scoped API keys
	created, err := svc.CreateAPIKey(ctx, auth.CreateAPIKeyInput{
		UserID: u.ID,
		Name:   "MCP Agent",
		Scopes: []string{"mcp"},
	})
	if err != nil {
		t.Fatalf("create api key: %v", err)
	}
	if !strings.HasPrefix(created.Secret, "arm_") {
		t.Fatalf("expected arm_ prefix, got %s", created.Secret)
	}
	if _, _, err := svc.ValidateAPIKey(ctx, created.Secret, "mcp"); err != nil {
		t.Fatalf("expected mcp scope valid: %v", err)
	}
	if _, _, err := svc.ValidateAPIKey(ctx, created.Secret, "api"); err == nil {
		t.Fatal("expected missing api scope to be forbidden")
	}
}
