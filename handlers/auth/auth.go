package auth

import (
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/apitokens"
	"app/models"
)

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

	token, err := apitokens.Issue(r, user.ID, form.DeviceName)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"success": true,
		"data": map[string]any{
			"token": token,
			"user": map[string]any{
				"id":    user.ID,
				"name":  user.Name,
				"email": user.Email,
			},
		},
	})
}

func Me(r *web.Request) *web.Response {
	user := models.CurrentUser(r)

	return web.JSON(map[string]any{
		"success": true,
		"data": map[string]any{
			"user": map[string]any{
				"id":    user.ID,
				"name":  user.Name,
				"email": user.Email,
			},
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

func unauthorized() *web.Response {
	return web.JSON(map[string]any{
		"success": false,
		"error": map[string]any{
			"message": "Invalid credentials.",
		},
	}).WithStatus(http.StatusUnauthorized)
}
