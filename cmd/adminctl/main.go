// Command adminctl manages back-office admin accounts from a trusted shell
// (server or developer machine). It is the only way to create the first
// admin, because the API never exposes admin creation.
//
//	adminctl create --email admin@bioverse.id --name "Super Admin" --role super_admin
//	adminctl unlock --email admin@bioverse.id
//	adminctl reset-mfa --email admin@bioverse.id
//
// The password is read from the terminal without echo, or from stdin when
// piped (for scripts). It connects to DATABASE_URL like the API does.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/term"

	"github.com/Drewron0/bioverse-backend/internal/platform/config"
	"github.com/Drewron0/bioverse-backend/internal/platform/crypto"
	"github.com/Drewron0/bioverse-backend/internal/platform/database"
)

var validRoles = map[string]bool{
	"super_admin": true, "operations": true, "finance": true, "content": true, "support": true,
}

const minPasswordLength = 12

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	cmd, args := os.Args[1], os.Args[2:]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	email := fs.String("email", "", "admin email")
	name := fs.String("name", "", "full name (create only)")
	role := fs.String("role", "", "super_admin | operations | finance | content | support (create only)")
	_ = fs.Parse(args)

	if strings.TrimSpace(*email) == "" {
		fail("--email is required")
	}

	cfg, err := config.Load()
	if err != nil {
		fail(fmt.Sprintf("load config: %v", err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := database.NewPool(ctx, cfg.Database)
	if err != nil {
		fail(fmt.Sprintf("connect database: %v", err))
	}
	defer pool.Close()

	normalized := strings.ToLower(strings.TrimSpace(*email))
	switch cmd {
	case "create":
		err = create(ctx, pool, normalized, strings.TrimSpace(*name), strings.TrimSpace(*role))
	case "unlock":
		err = exec(ctx, pool, normalized,
			`UPDATE platform_admins SET failed_login_count = 0, locked_until = NULL WHERE email = $1`,
			"unlocked")
	case "reset-mfa":
		err = exec(ctx, pool, normalized,
			`UPDATE platform_admins SET mfa_enabled = false, mfa_secret_encrypted = NULL, mfa_verified_at = NULL WHERE email = $1`,
			"MFA reset; the admin must set it up again at next login")
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fail(err.Error())
	}
}

func create(ctx context.Context, pool *pgxpool.Pool, email, name, role string) error {
	if name == "" {
		return errors.New("--name is required")
	}
	if !validRoles[role] {
		return fmt.Errorf("--role must be one of super_admin, operations, finance, content, support (got %q)", role)
	}
	if !strings.Contains(email, "@") {
		return fmt.Errorf("invalid email %q", email)
	}

	password, err := readPassword()
	if err != nil {
		return err
	}
	hash, err := crypto.HashPassword(password)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	tag, err := pool.Exec(ctx,
		`INSERT INTO platform_admins (id, full_name, email, password_hash, role)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (email) DO NOTHING`,
		id, name, email, hash, role)
	if err != nil {
		return fmt.Errorf("insert admin: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("an admin with email %s already exists", email)
	}
	fmt.Printf("created %s admin %s (%s). Log in to the admin web and set up MFA.\n", role, email, id)
	return nil
}

func exec(ctx context.Context, pool *pgxpool.Pool, email, query, done string) error {
	tag, err := pool.Exec(ctx, query, email)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("no admin with email %s", email)
	}
	fmt.Printf("%s: %s\n", email, done)
	return nil
}

// readPassword prompts twice without echo on a terminal, or reads one line
// from stdin when piped.
func readPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", errors.New("no password on stdin")
		}
		return validatePassword(strings.TrimRight(line, "\r\n"))
	}

	fmt.Print("Password: ")
	first, err := term.ReadPassword(fd)
	fmt.Println()
	if err != nil {
		return "", err
	}
	fmt.Print("Repeat password: ")
	second, err := term.ReadPassword(fd)
	fmt.Println()
	if err != nil {
		return "", err
	}
	if string(first) != string(second) {
		return "", errors.New("passwords do not match")
	}
	return validatePassword(string(first))
}

func validatePassword(p string) (string, error) {
	if len(p) < minPasswordLength {
		return "", fmt.Errorf("password must be at least %d characters", minPasswordLength)
	}
	return p, nil
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  adminctl create    --email EMAIL --name "FULL NAME" --role ROLE
  adminctl unlock    --email EMAIL
  adminctl reset-mfa --email EMAIL

ROLE: super_admin | operations | finance | content | support`)
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "adminctl:", msg)
	os.Exit(1)
}
