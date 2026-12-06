package tips_test

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"virungapay-be/internal/auth"
	"virungapay-be/internal/company"
	"virungapay-be/internal/middleware"
	"virungapay-be/internal/tips"
)

func tipsTestRouter(authCtrl *auth.Controller, companyCtrl *company.Controller, tipsCtrl *tips.Controller) http.Handler {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.RequestID())
	r.Use(middleware.Recovery())
	authCtrl.Mount(r)
	companyCtrl.Mount(r, middleware.RequireAuth(authCtrl))
	companyCtrl.MountAdmin(r, middleware.RequireAuth(authCtrl))
	tipsCtrl.Mount(r, middleware.RequireAuth(authCtrl))
	tipsCtrl.MountAdmin(r, middleware.RequireAuth(authCtrl))
	return r
}
