package provision_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fayusohenson/multica-operator/internal/provision"
	"github.com/jackc/pgx/v5"
)

// newDatabase returns a Postgres provisioner on a fresh schema built from
// testdata/schema.sql. MULTICA_TEST_DATABASE_URL selects the server.
func newDatabase(t *testing.T) (provision.Postgres, *pgx.Conn) {
	t.Helper()
	base := os.Getenv("MULTICA_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("MULTICA_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("provision_test_%d", time.Now().UnixNano())
	ddl, err := os.ReadFile("testdata/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+schema+"; SET search_path TO "+schema+"; "+string(ddl)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		_ = conn.Close(context.Background())
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return provision.Postgres{URL: u.String()}, conn
}

func TestPostgresAccounts(t *testing.T) {
	ctx := context.Background()
	p, db := newDatabase(t)
	var ws, owner string
	if err := db.QueryRow(ctx, `INSERT INTO workspace DEFAULT VALUES RETURNING id::text`).Scan(&ws); err != nil {
		t.Fatal(err)
	}

	id, err := p.EnsureUser(ctx, "runner@multica-operator.invalid", "runner")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := p.EnsureUser(ctx, "runner@multica-operator.invalid", "renamed"); err != nil || again != id {
		t.Fatalf("EnsureUser is not idempotent: %q %v", again, err)
	}
	var name string
	var onboarded bool
	if err := db.QueryRow(ctx, `SELECT name, onboarded_at IS NOT NULL FROM "user" WHERE id = $1`, id).Scan(&name, &onboarded); err != nil || name != "runner" || !onboarded {
		t.Fatalf("user row: %q %v %v", name, onboarded, err)
	}

	role := func(user string) string {
		var r string
		_ = db.QueryRow(ctx, `SELECT role FROM member WHERE workspace_id = $1 AND user_id = $2`, ws, user).Scan(&r)
		return r
	}
	for _, want := range []string{"member", "admin"} {
		if err := p.SetMember(ctx, ws, id, want); err != nil || role(id) != want {
			t.Fatalf("SetMember %s: got %q, %v", want, role(id), err)
		}
	}
	var recorded bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM member_search_access WHERE workspace_id = $1 AND user_id = $2)`, ws, id).Scan(&recorded); err != nil || !recorded {
		t.Fatalf("role change not recorded in member_search_access: %v", err)
	}

	owner, err = p.EnsureUser(ctx, "owner@example.com", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO member (workspace_id, user_id, role) VALUES ($1, $2, 'owner')`, ws, owner); err != nil {
		t.Fatal(err)
	}
	if err := p.SetMember(ctx, ws, owner, "member"); err != nil || role(owner) != "owner" {
		t.Fatalf("an owner was demoted: %q %v", role(owner), err)
	}
	if err := p.RemoveMember(ctx, ws, owner); err != nil || role(owner) != "owner" {
		t.Fatalf("an owner was removed: %v", err)
	}
	if err := p.RemoveMember(ctx, ws, id); err != nil || role(id) != "" {
		t.Fatalf("RemoveMember: %q %v", role(id), err)
	}
}

func TestPostgresTokens(t *testing.T) {
	ctx := context.Background()
	p, db := newDatabase(t)
	id, err := p.EnsureUser(ctx, "runner@multica-operator.invalid", "runner")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := p.CreateToken(ctx, id, "ci", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^mul_[0-9a-f]{40}$`).MatchString(tok.Value) || tok.ExpiresAt != nil {
		t.Fatalf("token %+v", tok)
	}
	// The server's lookup, from pkg/db/queries/personal_access_token.sql.
	lookup := `SELECT user_id::text FROM personal_access_token
		WHERE token_hash = $1 AND revoked = FALSE AND (expires_at IS NULL OR expires_at > now())`
	sum := sha256.Sum256([]byte(tok.Value))
	var owner string
	if err := db.QueryRow(ctx, lookup, hex.EncodeToString(sum[:])).Scan(&owner); err != nil || owner != id {
		t.Fatalf("the server would not accept the token: %q %v", owner, err)
	}
	var prefix string
	if err := db.QueryRow(ctx, `SELECT token_prefix FROM personal_access_token WHERE id = $1`, tok.ID).Scan(&prefix); err != nil || prefix != tok.Value[:12] {
		t.Fatalf("prefix %q %v", prefix, err)
	}

	expiring, err := p.CreateToken(ctx, id, "short", 30)
	if err != nil || expiring.ExpiresAt == nil {
		t.Fatalf("expiring token: %+v %v", expiring, err)
	}
	if err := p.RevokeToken(ctx, tok.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, lookup, hex.EncodeToString(sum[:])).Scan(&owner); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("revoked token still accepted: %v", err)
	}
	if err := p.RevokeToken(ctx, "not-a-uuid"); err != nil {
		t.Fatalf("revoking an unknown token must succeed: %v", err)
	}
	if err := p.RevokeTokens(ctx, id); err != nil {
		t.Fatal(err)
	}
	var live int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM personal_access_token WHERE user_id = $1 AND NOT revoked`, id).Scan(&live); err != nil || live != 0 {
		t.Fatalf("%d tokens still live: %v", live, err)
	}
}

func TestPostgresRejectsUnknownSchema(t *testing.T) {
	ctx := context.Background()
	p, db := newDatabase(t)
	if _, err := db.Exec(ctx, `ALTER TABLE "user" DROP COLUMN onboarded_at`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.EnsureUser(ctx, "runner@multica-operator.invalid", "runner"); !errors.Is(err, provision.ErrUnsupported) {
		t.Fatalf("want ErrUnsupported, got %v", err)
	}
}

func TestInvalidURLIsNotEchoed(t *testing.T) {
	_, err := provision.Postgres{URL: "host=db password=hunter2 sslmode=bogus"}.EnsureUser(t.Context(), "a@b.invalid", "a")
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("err = %v", err)
	}
}
