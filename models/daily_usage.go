package models

import "time"

type DailyUsage struct {
	ID             int64     `json:"id"`
	UserID         int64     `json:"user_id"`
	UsageDate      string    `json:"usage_date"`
	RequestsUsed   int       `json:"requests_used" db:",default"`
	CharactersUsed int       `json:"characters_used" db:",default"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}
