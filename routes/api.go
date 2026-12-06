package routes

import (
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/apitokens"
	authhandlers "app/handlers/auth"
	"app/handlers/translate"
)

func API(route *routing.Router, _ *config.Config) {
	v1 := route.Prefix("/v1")

	v1.Get("/health", func(r *web.Request) *web.Response {
		return web.JSON(map[string]any{
			"success": true,
			"data": map[string]any{
				"status": "ok",
			},
		})
	})

	v1.Post("/auth/login", authhandlers.Login).
		Middleware(middleware.ThrottlePerMinute(10).WithBucket("login"))

	authed := v1.Middleware(auth.Via(apitokens.User))

	authed.Get("/auth/me", authhandlers.Me).
		Middleware(middleware.ThrottlePerMinute(120).WithBucket("api"))
	authed.Post("/auth/logout", authhandlers.Logout).
		Middleware(middleware.ThrottlePerMinute(120).WithBucket("api"))

	authed.Post("/translate", translate.Store).
		Middleware(translate.Throttle{})
}
