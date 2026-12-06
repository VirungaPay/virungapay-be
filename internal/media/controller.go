package media

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"virungapay-be/internal/auth"
	"virungapay-be/internal/middleware"
)

// Controller is the HTTP edge for image uploads.
type Controller struct {
	svc *Service
}

// NewController builds the media controller.
func NewController(svc *Service) *Controller {
	return &Controller{svc: svc}
}

// Mount registers authenticated upload routes for app and portal users.
func (h *Controller) Mount(r *gin.Engine, authenticate gin.HandlerFunc) {
	authed := r.Group("/v1")
	authed.Use(authenticate)
	authed.POST("/uploads", h.Upload)
}

// MountAdmin registers staff upload routes (replaces impact stub uploads).
func (h *Controller) MountAdmin(r *gin.Engine, authenticate gin.HandlerFunc) {
	staff := r.Group("/admin/v1")
	staff.Use(authenticate)
	staff.Use(middleware.RequireRoles(auth.RoleVAOps, auth.RoleVAFinance, auth.RoleVASuperadmin))
	staff.POST("/uploads", h.Upload)
}

// Upload godoc
//
//	@Summary		Upload an image
//	@Description	Accepts multipart file (field "file") and purpose=profile|experience. Profile max 2MB; experience max 4MB.
//	@Tags			uploads
//	@Accept			mpfd
//	@Produce		json
//	@Security		BearerAuth
//	@Param			file		formData	file	true	"Image file"
//	@Param			purpose		formData	string	false	"profile or experience"
//	@Success		201			{object}	UploadResponse
//	@Failure		400			{object}	middleware.ErrorResponse
//	@Failure		401			{object}	middleware.ErrorResponse
//	@Failure		503			{object}	middleware.ErrorResponse
//	@Router			/v1/uploads [post]
func (h *Controller) Upload(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil || file == nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "file is required"))
		return
	}
	purpose := c.PostForm("purpose")
	if purpose == "" {
		purpose = c.Query("purpose")
	}
	fh, err := file.Open()
	if err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "file could not be read"))
		return
	}
	defer fh.Close()

	ctype := file.Header.Get("Content-Type")
	out, err := h.svc.UploadFile(
		c.Request.Context(),
		middleware.UserID(c),
		middleware.Role(c),
		purpose,
		file.Filename,
		fh,
		file.Size,
		ctype,
	)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}
