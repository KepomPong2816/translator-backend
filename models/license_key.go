package models

import "time"

type LicenseKey struct {
	ID               int64      `json:"id"`
	Code             string     `json:"code"`
	Plan             string     `json:"plan" db:",default"`
	DurationDays     int        `json:"duration_days" db:",default"`
	RedeemedByUserID *int64     `json:"redeemed_by_user_id"`
	RedeemedAt       *time.Time `json:"redeemed_at"`
	Note             *string    `json:"note"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}
