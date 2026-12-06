package tips

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"virungapay-be/internal/auth"
	"virungapay-be/internal/middleware"
)

// Controller is the HTTP edge for fair-price tips.
type Controller struct {
	svc *Service
}

// NewController builds the tips controller.
func NewController(svc *Service) *Controller {
	return &Controller{svc: svc}
}

// Mount registers tourist tip routes and the payout webhook.
func (h *Controller) Mount(r *gin.Engine, authenticate gin.HandlerFunc) {
	v1 := r.Group("/v1")
	v1.GET("/guide", h.Guide)
	v1.GET("/payees/resolve", h.ResolvePayee)
	v1.POST("/webhooks/payout", h.PayoutWebhook)

	authed := v1.Group("")
	authed.Use(authenticate)
	authed.POST("/tips", h.CreateTip)
	authed.POST("/tips/split", h.SplitTips)
	authed.GET("/tips", h.ListTips)
}

// MountAdmin registers staff payee/guide/tip ops routes.
func (h *Controller) MountAdmin(r *gin.Engine, authenticate gin.HandlerFunc) {
	staff := r.Group("/admin/v1")
	staff.Use(authenticate)
	staff.Use(middleware.RequireRoles(auth.RoleVAOps, auth.RoleVAFinance, auth.RoleVASuperadmin))
	staff.GET("/payees", h.ListPayees)
	staff.POST("/payees", h.CreatePayee)
	staff.PUT("/payees/:id", h.UpdatePayee)
	staff.POST("/payees/:id/verify", h.VerifyPayee)
	staff.POST("/payees/:id/suspend", h.SuspendPayee)
	staff.POST("/payees/import", h.ImportPayees)
	staff.POST("/guide", h.WriteGuide)
	staff.PUT("/guide", h.WriteGuide)
	staff.GET("/tips/failed", h.FailedPayouts)
	staff.POST("/tips/:id/retry", h.RetryPayout)
	staff.GET("/tips/limits", h.GetLimits)
	staff.PUT("/tips/limits", h.PutLimits)
}

func (h *Controller) Guide(c *gin.Context) {
	entries, etag, err := h.svc.Guide(c.Request.Context(), c.Query("region"), c.Query("kind"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.Header("ETag", etag)
	if match := strings.TrimSpace(c.GetHeader("If-None-Match")); match != "" && match == etag {
		c.Status(http.StatusNotModified)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": entries})
}

func (h *Controller) ResolvePayee(c *gin.Context) {
	out, err := h.svc.ResolvePayee(c.Request.Context(), c.Query("token"), c.ClientIP())
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) CreateTip(c *gin.Context) {
	var req CreateTipRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	tip, err := h.svc.CreateTip(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.GetHeader("Idempotency-Key"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, tip)
}

func (h *Controller) SplitTips(c *gin.Context) {
	var req SplitTipRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	tips, err := h.svc.SplitTips(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.GetHeader("Idempotency-Key"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"items": tips})
}

func (h *Controller) ListTips(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	page, err := h.svc.ListTips(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Query("cursor"), limit)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

func (h *Controller) PayoutWebhook(c *gin.Context) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	var payload PayoutWebhook
	if err := json.Unmarshal(body, &payload); err != nil || strings.TrimSpace(payload.Ref) == "" || strings.TrimSpace(payload.Status) == "" {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	sig := c.GetHeader("X-Payout-Signature")
	if sig == "" {
		sig = c.GetHeader("X-Signature")
	}
	if err := h.svc.HandlePayoutWebhook(c.Request.Context(), sig, body, payload); err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (h *Controller) ListPayees(c *gin.Context) {
	list, err := h.svc.ListPayees(c.Request.Context(), middleware.Role(c))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": list})
}

func (h *Controller) CreatePayee(c *gin.Context) {
	var req CreatePayeeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	payee, err := h.svc.CreatePayee(c.Request.Context(), middleware.UserID(c), middleware.Role(c), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, payee)
}

func (h *Controller) UpdatePayee(c *gin.Context) {
	var req UpdatePayeeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	payee, err := h.svc.UpdatePayee(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, payee)
}

func (h *Controller) VerifyPayee(c *gin.Context) {
	payee, err := h.svc.VerifyPayee(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, payee)
}

func (h *Controller) SuspendPayee(c *gin.Context) {
	payee, err := h.svc.SuspendPayee(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, payee)
}

func (h *Controller) ImportPayees(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "upload a CSV file"))
		return
	}
	f, err := file.Open()
	if err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "upload a CSV file"))
		return
	}
	defer f.Close()
	report, err := h.svc.ImportPayeesCSV(c.Request.Context(), middleware.UserID(c), middleware.Role(c), f)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, report)
}

func (h *Controller) WriteGuide(c *gin.Context) {
	var req GuideWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	entry, err := h.svc.WriteGuide(c.Request.Context(), middleware.UserID(c), middleware.Role(c), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, entry)
}

func (h *Controller) FailedPayouts(c *gin.Context) {
	list, err := h.svc.FailedPayouts(c.Request.Context(), middleware.Role(c))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": list})
}

func (h *Controller) RetryPayout(c *gin.Context) {
	tip, err := h.svc.RetryPayout(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, tip)
}

func (h *Controller) GetLimits(c *gin.Context) {
	limits, err := h.svc.GetLimits(c.Request.Context(), middleware.Role(c))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, limits)
}

func (h *Controller) PutLimits(c *gin.Context) {
	var limits Limits
	if err := c.ShouldBindJSON(&limits); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.PutLimits(c.Request.Context(), middleware.UserID(c), middleware.Role(c), limits)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

// SignPayoutBody is a helper for tests.
func SignPayoutBody(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}
