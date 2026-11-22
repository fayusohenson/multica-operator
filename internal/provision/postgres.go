package provision

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// required lists the columns this package reads or writes.
var required = map[string][]string{
	"user":                  {"id", "email", "name", "onboarded_at"},
	"member":                {"workspace_id", "user_id", "role"},
	"personal_access_token": {"id", "user_id", "name", "token_hash", "token_prefix", "expires_at", "revoked"},
}

// Postgres writes directly to the Multica database, mirroring the server's
// own queries.
type Postgres struct {
	URL string
}

func (p Postgres) run(ctx context.Context, fn func(pgx.Tx) error) error {
	cfg, err := pgx.ParseConfig(p.URL)
	if err != nil {
		// The parse error echoes the URL, which may hold a password.
		return errors.New("provision: DATABASE_URL is not a valid connection string")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("provision: connect: %w", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if err := checkSchema(ctx, conn); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, conn, fn)
}

func checkSchema(ctx context.Context, conn *pgx.Conn) error {
	rows, err := conn.Query(ctx, `SELECT table_name, column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = ANY($1)`, []string{"user", "member", "personal_access_token"})
	if err != nil {
		return fmt.Errorf("provision: read schema: %w", err)
	}
	have := map[string]bool{}
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			return err
		}
		have[table+"."+column] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for table, columns := range required {
		for _, c := range columns {
			if !have[table+"."+c] {
				return fmt.Errorf("%w: missing %s.%s", ErrUnsupported, table, c)
			}
		}
	}
	return nil
}

// EnsureUser implements Provisioner.
func (p Postgres) EnsureUser(ctx context.Context, email, name string) (string, error) {
	var id string
	err := p.run(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO "user" (name, email, onboarded_at) VALUES ($1, $2, now())
			ON CONFLICT (email) DO NOTHING`, name, email); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT id::text FROM "user" WHERE email = $1`, email).Scan(&id)
	})
	return id, err
}

// SetMember implements Provisioner.
func (p Postgres) SetMember(ctx context.Context, workspaceID, userID, role string) error {
	return p.run(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO member (workspace_id, user_id, role) VALUES ($1, $2, $3)
			ON CONFLICT (workspace_id, user_id) DO UPDATE SET role = EXCLUDED.role
			WHERE member.role NOT IN ('owner', EXCLUDED.role)`, workspaceID, userID, role)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return searchAccessChanged(ctx, tx, workspaceID, userID)
	})
}

// RemoveMember implements Provisioner.
func (p Postgres) RemoveMember(ctx context.Context, workspaceID, userID string) error {
	return p.run(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM member WHERE workspace_id = $1 AND user_id = $2 AND role <> 'owner'`, workspaceID, userID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return searchAccessChanged(ctx, tx, workspaceID, userID)
	})
}

// searchAccessChanged invalidates local search indexes built under the old
// access, as the server does on role changes.
func searchAccessChanged(ctx context.Context, tx pgx.Tx, workspaceID, userID string) error {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('member_search_access') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO member_search_access (workspace_id, user_id, changed_xid, changed_at)
		VALUES ($1, $2, pg_current_xact_id(), now())
		ON CONFLICT (workspace_id, user_id) DO UPDATE SET changed_xid = EXCLUDED.changed_xid, changed_at = EXCLUDED.changed_at`,
		workspaceID, userID)
	return err
}

// CreateToken implements Provisioner. The token format and hash match the
// server's.
func (p Postgres) CreateToken(ctx context.Context, userID, name string, expiresInDays int) (Token, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return Token{}, err
	}
	t := Token{Value: "mul_" + hex.EncodeToString(b)}
	if expiresInDays > 0 {
		exp := time.Now().UTC().AddDate(0, 0, expiresInDays)
		t.ExpiresAt = &exp
	}
	sum := sha256.Sum256([]byte(t.Value))
	err := p.run(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO personal_access_token (user_id, name, token_hash, token_prefix, expires_at)
			VALUES ($1, $2, $3, $4, $5) RETURNING id::text`,
			userID, name, hex.EncodeToString(sum[:]), t.Value[:12], t.ExpiresAt).Scan(&t.ID)
	})
	return t, err
}

// RevokeToken implements Provisioner. With Redis configured, the server may
// accept a revoked token for up to its 10-minute cache lifetime.
func (p Postgres) RevokeToken(ctx context.Context, tokenID string) error {
	return p.run(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE personal_access_token SET revoked = TRUE WHERE id::text = $1`, tokenID)
		return err
	})
}

// RevokeTokens implements Provisioner.
func (p Postgres) RevokeTokens(ctx context.Context, userID string) error {
	return p.run(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE personal_access_token SET revoked = TRUE WHERE user_id = $1 AND NOT revoked`, userID)
		return err
	})
}
