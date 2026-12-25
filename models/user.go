package models

import (
	"context"
	"strconv"
	"time"

	"go.laravel.com/auth"
)

const (
	PlanFree = "free"
	PlanPro  = "pro"
)

var _ auth.Authenticatable = User{}

type User struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	Password        string     `json:"-"`
	RememberToken   *string    `json:"-"`
	Plan            string     `json:"plan" db:",default"`
	PlanExpiresAt   *time.Time `json:"plan_expires_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func (u User) AuthIdentifier() string {
	return strconv.FormatInt(u.ID, 10)
}

func (u User) AuthPassword() string {
	return u.Password
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}

	return *u.RememberToken
}

// EffectivePlan returns "pro" only when Plan is "pro" and PlanExpiresAt is nil or still in the future.
func (u User) EffectivePlan(now time.Time) string {
	if u.Plan == PlanPro && (u.PlanExpiresAt == nil || u.PlanExpiresAt.After(now)) {
		return PlanPro
	}
	return PlanFree
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}
