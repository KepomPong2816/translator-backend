package apitokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

const DefaultTTL = 30 * 24 * time.Hour

// IssueOptions configures token expiration and active device limits.
type IssueOptions struct {
	DeviceName string
	TTL        time.Duration
	MaxDevices int
}

// Hash returns the lowercase SHA-256 hex digest of a plain-text bearer token.
func Hash(plainText string) string {
	sum := sha256.Sum256([]byte(plainText))
	return hex.EncodeToString(sum[:])
}

// Issue creates a new random personal access token with the default 30-day TTL and no device cap.
func Issue(ctx context.Context, userID int64, deviceName string) (string, error) {
	token, _, err := IssueWithOptions(ctx, userID, IssueOptions{
		DeviceName: deviceName,
		TTL:        DefaultTTL,
	})
	return token, err
}

// IssueWithOptions cleans up expired tokens, enforces opts.MaxDevices by revoking oldest active tokens (FIFO),
// persists the SHA-256 hash of a newly generated token, and returns the plain-text token once.
func IssueWithOptions(ctx context.Context, userID int64, opts IssueOptions) (string, *time.Time, error) {
	now := date.Now(ctx).UTC()
	var expiresAt *time.Time
	if opts.TTL > 0 {
		exp := now.Add(opts.TTL)
		expiresAt = &exp
	}

	deviceName := opts.DeviceName
	if deviceName == "" {
		deviceName = "desktop-client"
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("generate api token: %w", err)
	}
	plainText := hex.EncodeToString(raw)

	err := db.Transaction(ctx, func(tx context.Context) error {
		if _, err := model.Query[models.PersonalAccessToken]().
			WhereEq("user_id", userID).
			WhereNotNull("expires_at").
			WhereLe("expires_at", now).
			Delete(tx); err != nil {
			return fmt.Errorf("prune expired tokens: %w", err)
		}

		if opts.MaxDevices > 0 {
			active, err := model.Query[models.PersonalAccessToken]().
				WhereEq("user_id", userID).
				OrderBy("created_at").
				OrderBy("id").
				Get(tx)
			if err != nil {
				return fmt.Errorf("list active tokens: %w", err)
			}

			excess := len(active) - (opts.MaxDevices - 1)
			for i := 0; i < excess; i++ {
				if _, err := model.Query[models.PersonalAccessToken]().
					WhereEq("id", active[i].ID).
					Delete(tx); err != nil {
					return fmt.Errorf("revoke oldest token: %w", err)
				}
			}
		}

		pat := models.PersonalAccessToken{
			UserID:    userID,
			Name:      deviceName,
			Token:     Hash(plainText),
			ExpiresAt: expiresAt,
		}
		if err := model.Create(tx, &pat); err != nil {
			return fmt.Errorf("store api token: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", nil, err
	}

	return plainText, expiresAt, nil
}

// Revoke deletes the stored personal access token matching plainText.
func Revoke(ctx context.Context, plainText string) error {
	if plainText == "" {
		return nil
	}
	_, err := model.Query[models.PersonalAccessToken]().
		WhereEq("token", Hash(plainText)).
		Delete(ctx)
	return err
}

// User is a stateless Laravel Go request guard for auth.Via that authenticates
// incoming Authorization: Bearer tokens against personal_access_tokens.
func User(r *web.Request) (*models.User, error) {
	token := r.BearerToken()
	if token == "" {
		return nil, nil
	}

	pat, err := model.Query[models.PersonalAccessToken]().
		WhereEq("token", Hash(token)).
		First(r)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}

	now := date.Now(r).UTC()
	if pat.ExpiresAt != nil && !pat.ExpiresAt.After(now) {
		_, _ = model.Query[models.PersonalAccessToken]().
			WhereEq("id", pat.ID).
			Delete(r)
		return nil, nil
	}

	user, err := model.Find[models.User](r, pat.UserID)
	if err != nil {
		return auth.Found(&user, err)
	}

	if pat.LastUsedAt == nil || now.Sub(*pat.LastUsedAt) > time.Minute {
		_ = model.Update(r, &pat, db.Values{"last_used_at": &now})
	}

	return auth.Found(&user, nil)
}
