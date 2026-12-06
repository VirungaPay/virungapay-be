package kyc

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"virungapay-be/internal/middleware"
	"virungapay-be/internal/sumsub"
)

// Controller is the HTTP edge for Sumsub KYC.
type Controller struct {
	svc *Service
	cfg sumsub.Config
}

// NewController builds the KYC controller.
func NewController(svc *Service, cfg sumsub.Config) *Controller {
	return &Controller{svc: svc, cfg: cfg}
}

// Mount registers authenticated KYC routes and the public Sumsub webhook.
func (h *Controller) Mount(r *gin.Engine, auth gin.HandlerFunc) {
	v1 := r.Group("/v1")
	authed := v1.Group("")
	authed.Use(auth)
	authed.POST("/kyc/access-token", h.AccessToken)
	authed.POST("/kyc/sync", h.Sync)

	v1.POST("/webhooks/sumsub", h.Webhook)
}

// AccessToken godoc
//
//	@Summary		Sumsub SDK access token
//	@Description	Mints a short-lived Sumsub MobileSDK token for the signed-in tourist or guide.
//	@Tags			kyc
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	AccessTokenResponse
//	@Failure		401	{object}	middleware.ErrorResponse
//	@Failure		403	{object}	middleware.ErrorResponse
//	@Failure		503	{object}	middleware.ErrorResponse
//	@Router			/v1/kyc/access-token [post]
func (h *Controller) AccessToken(c *gin.Context) {
	out, err := h.svc.AccessToken(c.Request.Context(), middleware.UserID(c))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

// Sync godoc
//
//	@Summary		Refresh KYC status
//	@Description	Pulls the applicant review from Sumsub and updates users.kyc_status.
//	@Tags			kyc
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	SyncResponse
//	@Failure		401	{object}	middleware.ErrorResponse
//	@Failure		503	{object}	middleware.ErrorResponse
//	@Router			/v1/kyc/sync [post]
func (h *Controller) Sync(c *gin.Context) {
	out, err := h.svc.Sync(c.Request.Context(), middleware.UserID(c))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

type webhookPayload struct {
	ExternalUserID string `json:"externalUserId"`
	ApplicantID    string `json:"applicantId"`
	Type           string `json:"type"`
	ReviewStatus   string `json:"reviewStatus"`
	ReviewResult   struct {
		ReviewAnswer string `json:"reviewAnswer"`
	} `json:"reviewResult"`
}

// Webhook receives Sumsub applicant status callbacks.
func (h *Controller) Webhook(c *gin.Context) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	digest := c.GetHeader("X-Payload-Digest")
	if digest == "" {
		digest = c.GetHeader("x-payload-digest")
	}
	if !sumsub.VerifyWebhookDigest(h.cfg.WebhookSecret, body, digest) {
		middleware.WriteError(c, middleware.Unauthorized("invalid_signature", "webhook signature is invalid"))
		return
	}
	var payload webhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	if err := h.svc.ApplyWebhook(c.Request.Context(), payload.ExternalUserID, payload.ReviewResult.ReviewAnswer, payload.ReviewStatus); err != nil {
		middleware.WriteError(c, middleware.Internal("internal_error", "internal server error"))
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
