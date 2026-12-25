package feature_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/apitokens"
	"app/database/factories"
	"app/services"
	"app/tests"
)

func TestGenerateAndRedeemLicenseKeyUpgradesToPro(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	key, err := services.From(client.Context()).Licensing.GenerateKey(client.Context(), "pro", 30, "order-1")
	if err != nil {
		t.Fatalf("generate license key: %v", err)
	}

	// Invalid key returns 404.
	client.WithToken(token).
		PostJSON("/api/v1/license/redeem", map[string]any{"code": "PRO-XXXX-YYYY-ZZZZ"}).
		AssertNotFound().
		AssertJSONPath("success", false).
		AssertJSONPath("error.code", "invalid_license_key")

	// Valid key upgrades user to pro (case-insensitive trimmed).
	client.WithToken(token).
		PostJSON("/api/v1/license/redeem", map[string]any{"code": " " + key.Code + " "}).
		AssertOK().
		AssertJSONPath("success", true).
		AssertJSONPath("data.plan", "pro").
		AssertJSONPath("data.usage.max_devices", 3)

	client.WithToken(token).
		GetJSON("/api/v1/auth/me").
		AssertOK().
		AssertJSONPath("data.user.plan", "pro")

	// Redeeming same key again returns 409.
	client.WithToken(token).
		PostJSON("/api/v1/license/redeem", map[string]any{"code": key.Code}).
		AssertConflict().
		AssertJSONPath("success", false).
		AssertJSONPath("error.code", "license_key_used")
}

func TestRedeemSecondLicenseKeyExtendsExpiration(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	svc := services.From(client.Context()).Licensing
	k1, err := svc.GenerateKey(client.Context(), "pro", 30, "first")
	if err != nil {
		t.Fatalf("generate k1: %v", err)
	}
	k2, err := svc.GenerateKey(client.Context(), "pro", 30, "second")
	if err != nil {
		t.Fatalf("generate k2: %v", err)
	}

	type redeemResp struct {
		Data struct {
			PlanExpiresAt time.Time `json:"plan_expires_at"`
		} `json:"data"`
	}

	r1 := client.WithToken(token).
		PostJSON("/api/v1/license/redeem", map[string]any{"code": k1.Code}).
		AssertOK().
		JSON[redeemResp]()

	r2 := client.WithToken(token).
		PostJSON("/api/v1/license/redeem", map[string]any{"code": k2.Code}).
		AssertOK().
		JSON[redeemResp]()

	diff := r2.Data.PlanExpiresAt.Sub(r1.Data.PlanExpiresAt)
	if diff < 29*24*time.Hour || diff > 31*24*time.Hour {
		t.Fatalf("expected second key to extend expiry by ~30 days, got %v", diff)
	}
}

func TestTrustedProxiesIsolatesLoginThrottleByClientIP(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"TRUSTED_PROXIES": "127.0.0.1,::1",
	}))

	postLoginFrom := func(forwardedFor string) *http.Request {
		body, err := json.Marshal(map[string]any{
			"email":    "nobody@example.com",
			"password": "wrong-password",
		})
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
		req.RemoteAddr = "127.0.0.1:4000"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("X-Forwarded-For", forwardedFor)
		return req
	}

	// Exhaust 10/min login throttle for client IP 203.0.113.10.
	for i := 0; i < 10; i++ {
		client.Do(postLoginFrom("203.0.113.10")).AssertStatus(http.StatusUnauthorized)
	}

	// 11th request from same client IP must be throttled with 429.
	client.Do(postLoginFrom("203.0.113.10")).AssertStatus(http.StatusTooManyRequests)

	// A different client IP must NOT be throttled by 203.0.113.10's bucket.
	client.Do(postLoginFrom("203.0.113.11")).AssertStatus(http.StatusUnauthorized)
}
