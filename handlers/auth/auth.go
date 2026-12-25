package auth

import (
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/apitokens"
	"app/models"
	"app/services"
)

type RegisterInput struct {
	Name       string `json:"name"`
	Email      string `json:"email" transform:"lowercase"`
	Password   string `json:"password"`
	DeviceName string `json:"device_name"`
}

func (f *RegisterInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.Email, rule.Required, rule.Email, model.Unique[models.User]()),
		rule.Field(&f.Password, rule.Required, rule.Min(8), hash.Password),
		rule.Field(&f.DeviceName, rule.Max(100)),
	)
}

type LoginInput struct {
	Email      string `json:"email" transform:"lowercase"`
	Password   string `json:"password"`
	DeviceName string `json:"device_name"`
}

func (f *LoginInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Password, rule.Required),
		rule.Field(&f.DeviceName, rule.Max(100)),
	)
}

func Register(r *web.Request) *web.Response {
	form, err := r.Validate[RegisterInput]()
	if err != nil {
		return web.Fail(err)
	}

	hashed, err := hash.Make(r, form.Password)
	if err != nil {
		return web.Fail(err)
	}

	user := models.User{
		Name:     form.Name,
		Email:    form.Email,
		Password: hashed,
	}
	if err := model.Create(r, &user); err != nil {
		return web.Fail(err)
	}

	return issueAuthResponse(r, &user, form.DeviceName, http.StatusCreated)
}

func Login(r *web.Request) *web.Response {
	form, err := r.Validate[LoginInput]()
	if err != nil {
		return web.Fail(err)
	}

	user, err := model.Query[models.User]().WhereEq("email", form.Email).First(r)
	if err != nil {
		if db.IsNotFound(err) {
			return unauthorized()
		}
		return web.Fail(err)
	}

	if !hash.Check(form.Password, user.Password) {
		return unauthorized()
	}

	return issueAuthResponse(r, &user, form.DeviceName, http.StatusOK)
}

func Me(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	usage, err := services.From(r).Licensing.GetUsage(r, user)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"success": true,
		"data": map[string]any{
			"user":  userPayload(user, usage.Plan, usage.PlanExpiresAt),
			"usage": usage,
		},
	})
}

func Logout(r *web.Request) *web.Response {
	if err := apitokens.Revoke(r, r.BearerToken()); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"success": true,
		"data": map[string]any{
			"message": "Logged out successfully.",
		},
	})
}

func issueAuthResponse(r *web.Request, user *models.User, deviceName string, status int) *web.Response {
	svc := services.From(r)
	_, limits := svc.Licensing.LimitsFor(user, date.Now(r).UTC())

	token, expiresAt, err := apitokens.IssueWithOptions(r, user.ID, apitokens.IssueOptions{
		DeviceName: deviceName,
		TTL:        svc.TokenTTL,
		MaxDevices: limits.MaxDevices,
	})
	if err != nil {
		return web.Fail(err)
	}

	usage, err := svc.Licensing.GetUsage(r, user)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"success": true,
		"data": map[string]any{
			"token":      token,
			"expires_at": expiresAt,
			"user":       userPayload(user, usage.Plan, usage.PlanExpiresAt),
			"usage":      usage,
		},
	}).WithStatus(status)
}

func userPayload(user *models.User, effectivePlan string, planExpiresAt any) map[string]any {
	return map[string]any{
		"id":              user.ID,
		"name":            user.Name,
		"email":           user.Email,
		"plan":            effectivePlan,
		"plan_expires_at": planExpiresAt,
	}
}

func unauthorized() *web.Response {
	return web.JSON(map[string]any{
		"success": false,
		"error": map[string]any{
			"code":    "invalid_credentials",
			"message": "Invalid credentials.",
		},
	}).WithStatus(http.StatusUnauthorized)
}
