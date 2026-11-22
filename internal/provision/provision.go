// Package provision creates Multica accounts, memberships, and tokens that the
// Multica API cannot create yet: the first account of an installation
// (multica-ai/multica#1751) and service accounts (multica-ai/multica#10418).
// Once the API supports them, an API-backed Provisioner replaces Postgres.
package provision

import (
	"context"
	"errors"
	"time"
)

// ErrUnsupported reports a database schema this package does not recognize.
var ErrUnsupported = errors.New("provision: unsupported Multica database schema")

// Token is a created personal access token.
type Token struct {
	ID        string
	Value     string
	ExpiresAt *time.Time
}

// Provisioner writes accounts and tokens.
type Provisioner interface {
	// EnsureUser returns the ID of the user with email, creating it with name.
	EnsureUser(ctx context.Context, email, name string) (string, error)
	// SetMember adds a user to a workspace or changes its role. Owners are
	// left unchanged.
	SetMember(ctx context.Context, workspaceID, userID, role string) error
	// RemoveMember removes a user from a workspace. Owners are left unchanged.
	RemoveMember(ctx context.Context, workspaceID, userID string) error
	// CreateToken creates a token for a user. expiresInDays 0 never expires.
	CreateToken(ctx context.Context, userID, name string, expiresInDays int) (Token, error)
	// RevokeToken revokes a token. Unknown IDs succeed.
	RevokeToken(ctx context.Context, tokenID string) error
	// RevokeTokens revokes every token of a user.
	RevokeTokens(ctx context.Context, userID string) error
}
