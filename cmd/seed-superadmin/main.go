// Command seed-superadmin inserts a fully-formed identity directly into the
// probod database, bypassing the normal /auth/register flow. Intended for
// bootstrapping a deployment where signup is disabled (AUTH_DISABLE_SIGNUP=true).
//
// Required env:
//
//	PG_DSN                 - postgres connection string, e.g.
//	                         postgres://probod:probod@127.0.0.1:5432/probod
//	AUTH_PASSWORD_PEPPER   - same value as the running probod
//	SEED_EMAIL             - email of the new identity
//	SEED_PASSWORD          - plaintext password (will be hashed)
//	SEED_FULL_NAME         - display name
//
// Optional env:
//
//	AUTH_PASSWORD_ITERATIONS - PBKDF2 iterations (default 1000000, must match probod)
//
// The user is inserted with email_address_verified=true so they can sign in
// immediately. Probo has no global super-admin role; this account becomes an
// org Owner the first time it creates an organization in the UI.
package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"go.probo.inc/probo/pkg/coredata"
	"go.probo.inc/probo/pkg/crypto/passwdhash"
	"go.probo.inc/probo/pkg/gid"
)

// resolvePepper mirrors probodconfig.AuthConfig.GetPepperBytes: prefer
// base64-decoded bytes, fall back to raw string bytes if the value is not
// valid base64. We can't import probodconfig directly without dragging in the
// rest of probod, so the logic is duplicated here and must stay in sync.
func resolvePepper(s string) ([]byte, error) {
	if s == "" {
		return nil, errors.New("AUTH_PASSWORD_PEPPER is empty")
	}
	if decoded, err := base64.StdEncoding.DecodeString(s); err == nil {
		if len(decoded) < 32 {
			return nil, fmt.Errorf("decoded pepper must be at least 32 bytes (got %d)", len(decoded))
		}
		return decoded, nil
	}
	if len(s) < 32 {
		return nil, fmt.Errorf("pepper must be at least 32 bytes (got %d)", len(s))
	}
	return []byte(s), nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "seed-superadmin: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	dsn := mustEnv("PG_DSN")
	pepper, err := resolvePepper(mustEnv("AUTH_PASSWORD_PEPPER"))
	if err != nil {
		return fmt.Errorf("resolve pepper: %w", err)
	}
	email := mustEnv("SEED_EMAIL")
	password := mustEnv("SEED_PASSWORD")
	fullName := mustEnv("SEED_FULL_NAME")

	iterations := uint32(1000000)
	if v := os.Getenv("AUTH_PASSWORD_ITERATIONS"); v != "" {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return fmt.Errorf("AUTH_PASSWORD_ITERATIONS: %w", err)
		}
		iterations = uint32(n)
	}

	hp, err := passwdhash.NewProfile(pepper, iterations)
	if err != nil {
		return fmt.Errorf("password profile: %w", err)
	}

	hashed, err := hp.HashPassword([]byte(password))
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	id := gid.New(gid.NilTenant, coredata.IdentityEntityType)
	now := time.Now().UTC()

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect postgres: %w", err)
	}
	defer conn.Close(ctx)

	var existingID string
	err = conn.QueryRow(ctx,
		`SELECT id FROM identities WHERE email_address = $1`, email).Scan(&existingID)
	if err == nil {
		return fmt.Errorf("identity with email %q already exists (id=%s) — delete it first if you want to re-seed", email, existingID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("check existing identity: %w", err)
	}

	_, err = conn.Exec(ctx, `
		INSERT INTO identities (
			id, created_at, updated_at, email_address, hashed_password,
			email_address_verified, full_name
		) VALUES ($1, $2, $2, $3, $4, true, $5)
	`, id, now, email, hashed, fullName)
	if err != nil {
		return fmt.Errorf("insert identity: %w", err)
	}

	fmt.Printf("seeded identity: id=%s email=%s\n", id, email)
	fmt.Println("sign in at /auth/password-login, then create your organization to become its Owner.")
	return nil
}

func mustEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		fmt.Fprintf(os.Stderr, "missing required env: %s\n", key)
		os.Exit(2)
	}
	return v
}
