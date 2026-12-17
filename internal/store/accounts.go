package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// User is an operator account.
type User struct {
	ID           int64
	Username     string
	PasswordHash string
	CreatedAt    string
}

// Session is an authenticated dashboard session.
type Session struct {
	UserID    int64
	Username  string
	CSRFToken string
	ExpiresAt time.Time
}

// APIToken is a scoped bearer credential. Only its hash is stored.
type APIToken struct {
	ID         int64
	UserID     int64
	Name       string
	Scopes     []string
	CreatedAt  string
	LastUsedAt string
	RevokedAt  string
}

// CountUsers returns the number of operator accounts.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// CreateUser inserts an operator account.
func (s *Store) CreateUser(ctx context.Context, username, passwordHash string) (User, error) {
	created := now()
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO users (username, password_hash, created_at) VALUES (?, ?, ?)`,
		username, passwordHash, created)
	if isUnique(err) {
		return User{}, ErrConflict
	}
	if err != nil {
		return User{}, err
	}
	id, _ := res.LastInsertId()
	return User{ID: id, Username: username, PasswordHash: passwordHash, CreatedAt: created}, nil
}

// UserByUsername fetches an account by its (case-insensitive) name.
func (s *Store) UserByUsername(ctx context.Context, username string) (User, error) {
	var u User
	err := s.DB.QueryRowContext(ctx,
		`SELECT id, username, password_hash, created_at FROM users WHERE username = ?`,
		username).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.CreatedAt)
	return u, mapNotFound(err)
}

// UserByID fetches an account by ID.
func (s *Store) UserByID(ctx context.Context, id int64) (User, error) {
	var u User
	err := s.DB.QueryRowContext(ctx,
		`SELECT id, username, password_hash, created_at FROM users WHERE id = ?`,
		id).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.CreatedAt)
	return u, mapNotFound(err)
}

// CreateSession stores a session verifier.
func (s *Store) CreateSession(ctx context.Context, tokenHash string, userID int64, csrf string, expires time.Time) error {
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO sessions (user_id, token_hash, csrf_token, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
		userID, tokenHash, csrf, now(), expires.UTC().Format(TimeFormat))
	return err
}

// SessionByTokenHash returns a live (unexpired) session.
func (s *Store) SessionByTokenHash(ctx context.Context, tokenHash string) (Session, error) {
	var sess Session
	var expires string
	err := s.DB.QueryRowContext(ctx,
		`SELECT s.user_id, u.username, s.csrf_token, s.expires_at
		 FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = ?`, tokenHash).Scan(&sess.UserID, &sess.Username, &sess.CSRFToken, &expires)
	if err != nil {
		return sess, mapNotFound(err)
	}
	exp, err := time.Parse(TimeFormat, expires)
	if err != nil || !time.Now().UTC().Before(exp) {
		return Session{}, ErrNotFound
	}
	sess.ExpiresAt = exp
	return sess, nil
}

// DeleteSession removes a session by its verifier.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// CreateAPIToken stores a token verifier with its scopes.
func (s *Store) CreateAPIToken(ctx context.Context, userID int64, name, tokenHash string, scopes []string) (APIToken, error) {
	created := now()
	scopeStr := strings.Join(scopes, ",")
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO api_tokens (user_id, name, token_hash, scopes, created_at) VALUES (?, ?, ?, ?, ?)`,
		userID, name, tokenHash, scopeStr, created)
	if err != nil {
		return APIToken{}, err
	}
	id, _ := res.LastInsertId()
	return APIToken{ID: id, UserID: userID, Name: name, Scopes: scopes, CreatedAt: created}, nil
}

// APITokenByHash returns an unrevoked token and its owner's ID.
func (s *Store) APITokenByHash(ctx context.Context, tokenHash string) (APIToken, error) {
	var t APIToken
	var scopes string
	var lastUsed, revoked sql.NullString
	err := s.DB.QueryRowContext(ctx,
		`SELECT id, user_id, name, scopes, created_at, last_used_at, revoked_at
		 FROM api_tokens WHERE token_hash = ?`, tokenHash).
		Scan(&t.ID, &t.UserID, &t.Name, &scopes, &t.CreatedAt, &lastUsed, &revoked)
	if err != nil {
		return t, mapNotFound(err)
	}
	if revoked.Valid {
		return APIToken{}, ErrNotFound
	}
	t.Scopes = strings.Split(scopes, ",")
	t.LastUsedAt = lastUsed.String
	return t, nil
}

// TouchAPIToken records use of a token, at most once per minute to avoid a
// write on every request.
func (s *Store) TouchAPIToken(ctx context.Context, id int64) error {
	cutoff := time.Now().UTC().Add(-time.Minute).Format(TimeFormat)
	_, err := s.DB.ExecContext(ctx,
		`UPDATE api_tokens SET last_used_at = ? WHERE id = ? AND (last_used_at IS NULL OR last_used_at < ?)`,
		now(), id, cutoff)
	return err
}

// ListAPITokens returns a user's tokens, including revoked ones for audit.
func (s *Store) ListAPITokens(ctx context.Context, userID int64) ([]APIToken, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, user_id, name, scopes, created_at, last_used_at, revoked_at
		 FROM api_tokens WHERE user_id = ? ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIToken
	for rows.Next() {
		var t APIToken
		var scopes string
		var lastUsed, revoked sql.NullString
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &scopes, &t.CreatedAt, &lastUsed, &revoked); err != nil {
			return nil, err
		}
		t.Scopes = strings.Split(scopes, ",")
		t.LastUsedAt = lastUsed.String
		t.RevokedAt = revoked.String
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeAPIToken marks a token revoked. It is idempotent per token owner.
func (s *Store) RevokeAPIToken(ctx context.Context, userID, id int64) error {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE api_tokens SET revoked_at = ? WHERE id = ? AND user_id = ? AND revoked_at IS NULL`,
		now(), id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func mapNotFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
