package feature_test

import (
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/apitokens"
	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestLoginReturnsBearerToken(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User, func(u *models.User) {
		u.Email = "player@example.com"
	})

	res := client.PostJSON("/api/v1/auth/login", map[string]any{
		"email":       user.Email,
		"password":    "password",
		"device_name": "windows-overlay",
	}).AssertOK()

	res.AssertJSONMatches(func(j *webtest.JSON) {
		j.Equals("success", true).
			Scope("data", func(d *webtest.JSON) {
				d.Where("token", func(tok string) bool { return tok != "" }).
					Has("expires_at").
					Scope("user", func(u *webtest.JSON) {
						u.Equals("id", int(user.ID)).
							Equals("name", user.Name).
							Equals("email", "player@example.com").
							Equals("plan", "free").
							Etc()
					}).
					Scope("usage", func(us *webtest.JSON) {
						us.Equals("plan", "free").
							Equals("requests_used", 0).
							Equals("max_devices", 1).
							Etc()
					})
			})
	})

	client.AssertDatabaseCount("personal_access_tokens", 1)
}

func TestLoginFailsWithInvalidCredentials(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.PostJSON("/api/v1/auth/login", map[string]any{
		"email":    user.Email,
		"password": "wrong-password",
	}).AssertUnauthorized().
		AssertJSONPath("success", false).
		AssertJSONPath("error.code", "invalid_credentials").
		AssertJSONPath("error.message", "Invalid credentials.")
}

func TestRegisterCreatesFreeUserAndIssuesToken(t *testing.T) {
	client := tests.New(t)

	res := client.PostJSON("/api/v1/auth/register", map[string]any{
		"name":        "New Player",
		"email":       "NewPlayer@Example.com",
		"password":    "secret123",
		"device_name": "laptop",
	}).AssertCreated()

	res.AssertJSONPath("success", true).
		AssertJSONPath("data.user.email", "newplayer@example.com").
		AssertJSONPath("data.user.plan", "free").
		AssertJSONPath("data.usage.requests_used", 0)

	// Duplicate email returns 422 with unified error structure.
	client.PostJSON("/api/v1/auth/register", map[string]any{
		"name":     "Duplicate",
		"email":    "newplayer@example.com",
		"password": "secret123",
	}).AssertUnprocessable().
		AssertInvalid("email").
		AssertJSONPath("success", false).
		AssertJSONPath("error.code", "validation_error")
}

func TestMeRequiresAuthAndReturnsUser(t *testing.T) {
	client := tests.New(t)
	client.GetJSON("/api/v1/auth/me").
		AssertUnauthorized().
		AssertJSONPath("success", false).
		AssertJSONPath("error.code", "unauthenticated")

	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	client.WithToken(token).
		GetJSON("/api/v1/auth/me").
		AssertOK().
		AssertJSONPath("success", true).
		AssertJSONPath("data.user.email", user.Email).
		AssertJSONPath("data.usage.plan", "free")

	stored, err := model.Query[models.PersonalAccessToken]().
		WhereEq("token", apitokens.Hash(token)).
		First(client.Context())
	if err != nil {
		t.Fatalf("load token row: %v", err)
	}
	if stored.LastUsedAt == nil {
		t.Fatal("expected last_used_at to be updated after authentication")
	}
}

func TestExpiredTokenIsRejected(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"TOKEN_TTL_DAYS": "30",
	}))
	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	client.WithToken(token).GetJSON("/api/v1/auth/me").AssertOK()

	client.Travel(31 * 24 * time.Hour)

	client.WithToken(token).
		GetJSON("/api/v1/auth/me").
		AssertUnauthorized().
		AssertJSONPath("success", false).
		AssertJSONPath("error.code", "unauthenticated")
}

func TestDeviceLimitRevokesOldestTokenFIFO(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"FREE_MAX_DEVICES": "1",
		"PRO_MAX_DEVICES":  "3",
	}))

	freeUser := client.Create(factories.User)
	t1 := client.PostJSON("/api/v1/auth/login", map[string]any{
		"email": freeUser.Email, "password": "password", "device_name": "pc-1",
	}).AssertOK().JSON[struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}]().Data.Token

	t2 := client.PostJSON("/api/v1/auth/login", map[string]any{
		"email": freeUser.Email, "password": "password", "device_name": "pc-2",
	}).AssertOK().JSON[struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}]().Data.Token

	client.WithToken(t1).GetJSON("/api/v1/auth/me").AssertUnauthorized()
	client.WithToken(t2).GetJSON("/api/v1/auth/me").AssertOK()

	proUser := client.Create(factories.User, func(u *models.User) {
		u.Plan = models.PlanPro
	})
	var proTokens []string
	for _, dev := range []string{"pc-1", "pc-2", "pc-3", "pc-4"} {
		tok := client.PostJSON("/api/v1/auth/login", map[string]any{
			"email": proUser.Email, "password": "password", "device_name": dev,
		}).AssertOK().JSON[struct {
			Data struct {
				Token string `json:"token"`
			} `json:"data"`
		}]().Data.Token
		proTokens = append(proTokens, tok)
	}

	client.WithToken(proTokens[0]).GetJSON("/api/v1/auth/me").AssertUnauthorized()
	for _, tok := range proTokens[1:] {
		client.WithToken(tok).GetJSON("/api/v1/auth/me").AssertOK()
	}
}

func TestLogoutRevokesCurrentToken(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	client.WithToken(token).
		PostJSON("/api/v1/auth/logout", nil).
		AssertOK().
		AssertJSONPath("success", true)

	client.AssertDatabaseCount("personal_access_tokens", 0)
	client.WithToken(token).GetJSON("/api/v1/auth/me").AssertUnauthorized()
}

func TestDatabaseSeederCreatesDemoUserThatCanLogin(t *testing.T) {
	client := tests.New(t)

	client.Seed("users")
	client.Seed("users")
	client.AssertDatabaseCount("users", 1)
	client.AssertDatabaseHas("users", db.Values{"email": "demo@example.com"})

	client.PostJSON("/api/v1/auth/login", map[string]any{
		"email":       "demo@example.com",
		"password":    "password",
		"device_name": "desktop-client",
	}).AssertOK().
		AssertJSONPath("success", true).
		AssertJSONPath("data.user.email", "demo@example.com")
}
