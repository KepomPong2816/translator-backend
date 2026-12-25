package licensing

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

var (
	ErrQuotaExceeded     = errors.New("daily translation quota exceeded")
	ErrInvalidLicenseKey = errors.New("license key not found")
	ErrLicenseKeyUsed    = errors.New("license key has already been redeemed")
)

const keyAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// PlanLimits defines quotas and rate limits for a subscription tier.
type PlanLimits struct {
	MaxDevices         int
	DailyRequests      int
	DailyCharacters    int
	RateLimitPerMinute int
}

// Config configures Free and Pro tier limits.
type Config struct {
	Free PlanLimits
	Pro  PlanLimits
}

// UsageSnapshot summarizes a user's current plan and today's cache-miss usage.
type UsageSnapshot struct {
	Plan               string     `json:"plan"`
	PlanExpiresAt      *time.Time `json:"plan_expires_at"`
	Date               string     `json:"date"`
	RequestsUsed       int        `json:"requests_used"`
	RequestsLimit      int        `json:"requests_limit"`
	CharactersUsed     int        `json:"characters_used"`
	CharactersLimit    int        `json:"characters_limit"`
	MaxDevices         int        `json:"max_devices"`
	RateLimitPerMinute int        `json:"rate_limit_per_minute"`
}

// Service manages plan limits, daily cache-miss quotas, and license keys.
type Service struct {
	cfg Config
}

// NewService constructs a Service with safe defaults when zero values are supplied.
func NewService(cfg Config) *Service {
	if cfg.Free.MaxDevices <= 0 {
		cfg.Free.MaxDevices = 1
	}
	if cfg.Free.DailyRequests <= 0 {
		cfg.Free.DailyRequests = 300
	}
	if cfg.Free.DailyCharacters <= 0 {
		cfg.Free.DailyCharacters = 75000
	}
	if cfg.Free.RateLimitPerMinute <= 0 {
		cfg.Free.RateLimitPerMinute = 30
	}

	if cfg.Pro.MaxDevices <= 0 {
		cfg.Pro.MaxDevices = 3
	}
	if cfg.Pro.DailyRequests <= 0 {
		cfg.Pro.DailyRequests = 5000
	}
	if cfg.Pro.DailyCharacters <= 0 {
		cfg.Pro.DailyCharacters = 1000000
	}
	if cfg.Pro.RateLimitPerMinute <= 0 {
		cfg.Pro.RateLimitPerMinute = 120
	}

	return &Service{cfg: cfg}
}

// LimitsFor returns the user's effective plan name and its configured limits.
func (s *Service) LimitsFor(user *models.User, now time.Time) (string, PlanLimits) {
	if user != nil && user.EffectivePlan(now) == models.PlanPro {
		return models.PlanPro, s.cfg.Pro
	}
	return models.PlanFree, s.cfg.Free
}

// GetUsage returns the user's plan and today's cache-miss usage snapshot.
func (s *Service) GetUsage(ctx context.Context, user *models.User) (UsageSnapshot, error) {
	now := date.Now(ctx).UTC()
	day := now.Format("2006-01-02")
	plan, limits := s.LimitsFor(user, now)

	var planExpiresAt *time.Time
	if plan == models.PlanPro && user != nil {
		planExpiresAt = user.PlanExpiresAt
	}

	row, err := model.Query[models.DailyUsage]().
		WhereEq("user_id", user.ID).
		WhereEq("usage_date", day).
		First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return UsageSnapshot{}, err
	}

	return UsageSnapshot{
		Plan:               plan,
		PlanExpiresAt:      planExpiresAt,
		Date:               day,
		RequestsUsed:       row.RequestsUsed,
		RequestsLimit:      limits.DailyRequests,
		CharactersUsed:     row.CharactersUsed,
		CharactersLimit:    limits.DailyCharacters,
		MaxDevices:         limits.MaxDevices,
		RateLimitPerMinute: limits.RateLimitPerMinute,
	}, nil
}

// CheckQuota verifies the user has remaining daily cache-miss capacity for chars.
func (s *Service) CheckQuota(ctx context.Context, user *models.User, chars int) (UsageSnapshot, error) {
	snap, err := s.GetUsage(ctx, user)
	if err != nil {
		return UsageSnapshot{}, err
	}
	if snap.RequestsUsed+1 > snap.RequestsLimit || snap.CharactersUsed+chars > snap.CharactersLimit {
		return snap, ErrQuotaExceeded
	}
	return snap, nil
}

// RecordUsage atomically increments today's cache-miss request and character counts.
func (s *Service) RecordUsage(ctx context.Context, user *models.User, chars int) error {
	day := date.Now(ctx).UTC().Format("2006-01-02")

	return db.Transaction(ctx, func(tx context.Context) error {
		row, err := model.Query[models.DailyUsage]().
			WhereEq("user_id", user.ID).
			WhereEq("usage_date", day).
			First(tx)
		if err != nil {
			if !db.IsNotFound(err) {
				return err
			}
			newRow := models.DailyUsage{
				UserID:         user.ID,
				UsageDate:      day,
				RequestsUsed:   1,
				CharactersUsed: chars,
			}
			return model.Create(tx, &newRow)
		}

		return model.Update(tx, &row, db.Values{
			"requests_used":   row.RequestsUsed + 1,
			"characters_used": row.CharactersUsed + chars,
		})
	})
}

// GenerateKey creates and persists a new license key code (e.g. PRO-XXXX-XXXX-XXXX).
func (s *Service) GenerateKey(ctx context.Context, plan string, durationDays int, note string) (models.LicenseKey, error) {
	plan = strings.ToLower(strings.TrimSpace(plan))
	if plan == "" {
		plan = models.PlanPro
	}
	if plan != models.PlanPro && plan != models.PlanFree {
		return models.LicenseKey{}, fmt.Errorf("unsupported license plan %q", plan)
	}
	if durationDays < 0 {
		return models.LicenseKey{}, errors.New("duration_days cannot be negative")
	}

	prefix := strings.ToUpper(plan)
	code, err := randomLicenseCode(prefix)
	if err != nil {
		return models.LicenseKey{}, err
	}

	var notePtr *string
	if trimmed := strings.TrimSpace(note); trimmed != "" {
		notePtr = &trimmed
	}

	key := models.LicenseKey{
		Code:         code,
		Plan:         plan,
		DurationDays: durationDays,
		Note:         notePtr,
	}
	if err := model.Create(ctx, &key); err != nil {
		return models.LicenseKey{}, fmt.Errorf("store license key: %w", err)
	}
	return key, nil
}

// RedeemKey validates and consumes rawCode, upgrades user.Plan, and extends plan_expires_at.
func (s *Service) RedeemKey(ctx context.Context, user *models.User, rawCode string) (UsageSnapshot, error) {
	code := strings.ToUpper(strings.TrimSpace(rawCode))
	if code == "" {
		return UsageSnapshot{}, ErrInvalidLicenseKey
	}

	now := date.Now(ctx).UTC()
	var updatedUser models.User

	err := db.Transaction(ctx, func(tx context.Context) error {
		key, err := model.Query[models.LicenseKey]().
			WhereEq("code", code).
			First(tx)
		if err != nil {
			if db.IsNotFound(err) {
				return ErrInvalidLicenseKey
			}
			return err
		}
		if key.RedeemedAt != nil {
			return ErrLicenseKeyUsed
		}

		freshUser, err := model.Find[models.User](tx, user.ID)
		if err != nil {
			return err
		}

		var newExpiresAt *time.Time
		if key.DurationDays > 0 {
			base := now
			if freshUser.Plan == models.PlanPro && freshUser.PlanExpiresAt != nil && freshUser.PlanExpiresAt.After(now) {
				base = *freshUser.PlanExpiresAt
			}
			exp := base.Add(time.Duration(key.DurationDays) * 24 * time.Hour)
			newExpiresAt = &exp
		}

		res, err := db.Exec(tx,
			"UPDATE license_keys SET redeemed_by_user_id = ?, redeemed_at = ?, updated_at = ? WHERE id = ? AND redeemed_at IS NULL",
			freshUser.ID, now, now, key.ID,
		)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return ErrLicenseKeyUsed
		}

		if err := model.Update(tx, &freshUser, db.Values{
			"plan":            key.Plan,
			"plan_expires_at": newExpiresAt,
		}); err != nil {
			return err
		}

		updatedUser = freshUser
		return nil
	})
	if err != nil {
		return UsageSnapshot{}, err
	}

	user.Plan = updatedUser.Plan
	user.PlanExpiresAt = updatedUser.PlanExpiresAt
	return s.GetUsage(ctx, &updatedUser)
}

func randomLicenseCode(prefix string) (string, error) {
	parts := make([]string, 3)
	maxIdx := big.NewInt(int64(len(keyAlphabet)))
	for p := range parts {
		buf := make([]byte, 4)
		for i := range buf {
			n, err := rand.Int(rand.Reader, maxIdx)
			if err != nil {
				return "", fmt.Errorf("generate license code: %w", err)
			}
			buf[i] = keyAlphabet[n.Int64()]
		}
		parts[p] = string(buf)
	}
	return fmt.Sprintf("%s-%s-%s-%s", prefix, parts[0], parts[1], parts[2]), nil
}
