package feature_test

import (
	"testing"

	"go.laravel.com/db"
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
					Scope("user", func(u *webtest.JSON) {
						u.Equals("id", int(user.ID)).
							Equals("name", user.Name).
							Equals("email", "player@example.com")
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
		AssertJSONPath("error.message", "Invalid credentials.")
}

func TestMeRequiresAuthAndReturnsUser(t *testing.T) {
	client := tests.New(t)
	client.GetJSON("/api/v1/auth/me").AssertUnauthorized()

	user := client.Create(factories.User)
	token, err := apitokens.Issue(client.Context(), user.ID, "desktop-client")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	client.WithToken(token).
		GetJSON("/api/v1/auth/me").
		AssertOK().
		AssertJSONPath("success", true).
		AssertJSONPath("data.user.email", user.Email)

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
