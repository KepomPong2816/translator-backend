package apitokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

// Hash returns the lowercase SHA-256 hex digest of a plain-text bearer token.
func Hash(plainText string) string {
	sum := sha256.Sum256([]byte(plainText))
	return hex.EncodeToString(sum[:])
}

// Issue creates a new random personal access token for userID, persists its SHA-256 hash,
// and returns the plain-text token once.
func Issue(ctx context.Context, userID int64, deviceName string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate api token: %w", err)
	}
	plainText := hex.EncodeToString(raw)
	if deviceName == "" {
		deviceName = "desktop-client"
	}

	pat := models.PersonalAccessToken{
		UserID: userID,
		Name:   deviceName,
		Token:  Hash(plainText),
	}
	if err := model.Create(ctx, &pat); err != nil {
		return "", fmt.Errorf("store api token: %w", err)
	}
	return plainText, nil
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

	user, err := model.Find[models.User](r, pat.UserID)
	if err != nil {
		return auth.Found(&user, err)
	}

	if pat.LastUsedAt == nil || time.Since(*pat.LastUsedAt) > time.Minute {
		now := time.Now().UTC()
		_ = model.Update(r, &pat, db.Values{"last_used_at": &now})
	}

	return auth.Found(&user, nil)
}
