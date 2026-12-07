package experiences

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"virungapay-be/internal/auth"
	"virungapay-be/internal/middleware"
)

// Controller is the HTTP edge for curated experiences.
type Controller struct {
	svc *Service
}

// NewController builds the experiences controller.
func NewController(svc *Service) *Controller {
	return &Controller{svc: svc}
}

// Mount registers tourist catalogue and booking routes, plus guide owner routes.
func (h *Controller) Mount(r *gin.Engine, authenticate gin.HandlerFunc) {
	v1 := r.Group("/v1")
	v1.GET("/experiences", h.ListExperiences)
	v1.GET("/experiences/:slug", h.GetExperience)

	authed := v1.Group("")
	authed.Use(authenticate)
	authed.POST("/bookings", h.CreateBooking)
	authed.GET("/bookings", h.ListBookings)
	authed.GET("/bookings/:id", h.GetBooking)
	authed.GET("/bookings/:id/cancel-preview", h.CancelPreview)
	authed.POST("/bookings/:id/cancel", h.CancelBooking)

	guide := v1.Group("/guide")
	guide.Use(authenticate)
	guide.Use(middleware.RequireRoles(auth.RoleGuide))
	guide.GET("/experiences", h.GuideListExperiences)
	guide.POST("/experiences", h.GuideCreateExperience)
	guide.GET("/experiences/:id", h.GuideGetExperience)
	guide.PUT("/experiences/:id", h.GuideUpdateExperience)
	guide.POST("/experiences/:id/submit", h.GuideSubmitExperience)
	guide.GET("/experiences/:id/slots", h.GuideListSlots)
	guide.POST("/experiences/:id/slots", h.GuideCreateSlot)
	guide.POST("/experiences/:id/slots/bulk", h.GuideBulkSlots)
	guide.DELETE("/slots/:id", h.GuideDeleteSlot)
	guide.GET("/bookings", h.GuideListBookings)

	op := v1.Group("/operator")
	op.Use(authenticate)
	op.Use(middleware.RequireRoles(auth.RoleOperatorOwner, auth.RoleOperatorStaff))
	op.GET("/experiences", h.OperatorListExperiences)
	op.POST("/experiences", h.OperatorCreateExperience)
	op.GET("/experiences/:id", h.OperatorGetExperience)
	op.PUT("/experiences/:id", h.OperatorUpdateExperience)
	op.POST("/experiences/:id/submit", h.OperatorSubmitExperience)
	op.GET("/experiences/:id/slots", h.OperatorListSlots)
	op.POST("/experiences/:id/slots", h.OperatorCreateSlot)
	op.POST("/experiences/:id/slots/bulk", h.OperatorBulkSlots)
}

// MountAdmin registers staff supplier/experience/slot/fulfil/payables routes.
// Prompt paths say /v1/admin/...; this codebase mounts staff under /admin/v1 (Prompt 0).
func (h *Controller) MountAdmin(r *gin.Engine, authenticate gin.HandlerFunc) {
	staff := r.Group("/admin/v1")
	staff.Use(authenticate)
	staff.Use(middleware.RequireRoles(auth.RoleVAOps, auth.RoleVAFinance, auth.RoleVASuperadmin))

	staff.GET("/suppliers", h.AdminListSuppliers)
	staff.POST("/suppliers", h.CreateSupplier)
	staff.GET("/suppliers/:id", h.GetSupplier)
	staff.PUT("/suppliers/:id", h.UpdateSupplier)

	staff.GET("/experiences", h.AdminListExperiences)
	staff.POST("/experiences", h.CreateExperience)
	staff.GET("/experiences/:id", h.GetExperienceAdmin)
	staff.PUT("/experiences/:id", h.UpdateExperience)
	staff.POST("/experiences/:id/submit", h.SubmitExperience)
	staff.POST("/experiences/:id/publish", h.PublishExperience)
	staff.POST("/experiences/:id/reject", h.RejectExperience)
	staff.POST("/experiences/:id/archive", h.ArchiveExperience)

	staff.POST("/experiences/:id/slots", h.CreateSlot)
	staff.POST("/experiences/:id/slots/bulk", h.BulkCreateSlots)
	staff.GET("/experiences/:id/slots", h.ListSlotsAdmin)
	staff.DELETE("/slots/:id", h.DeleteSlot)

	staff.GET("/bookings", h.AdminListBookings)
	staff.POST("/bookings/:id/fulfil", h.FulfilBooking)
	staff.GET("/bookings/:id/cancel-preview", h.AdminCancelPreview)
	staff.POST("/bookings/:id/cancel", h.AdminCancelBooking)
	staff.GET("/payables", h.ListPayables)
}

func (h *Controller) ListExperiences(c *gin.Context) {
	f := parseListFilter(c)
	out, err := h.svc.ListPublished(c.Request.Context(), f)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) GetExperience(c *gin.Context) {
	out, err := h.svc.GetBySlug(c.Request.Context(), c.Param("slug"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) CreateBooking(c *gin.Context) {
	var req CreateBookingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.CreateBooking(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.GetHeader("Idempotency-Key"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Controller) ListBookings(c *gin.Context) {
	out, err := h.svc.ListBookings(c.Request.Context(), middleware.UserID(c), middleware.Role(c))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) GetBooking(c *gin.Context) {
	out, err := h.svc.GetBooking(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) CancelPreview(c *gin.Context) {
	out, err := h.svc.CancelPreview(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) CancelBooking(c *gin.Context) {
	out, err := h.svc.CancelBooking(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) AdminListSuppliers(c *gin.Context) {
	out, err := h.svc.AdminListSuppliers(c.Request.Context(), middleware.Role(c), c.Query("status"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Controller) CreateSupplier(c *gin.Context) {
	var req SupplierRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.CreateSupplier(c.Request.Context(), middleware.UserID(c), middleware.Role(c), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Controller) GetSupplier(c *gin.Context) {
	out, err := h.svc.GetSupplier(c.Request.Context(), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) UpdateSupplier(c *gin.Context) {
	var req SupplierRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.UpdateSupplier(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) AdminListExperiences(c *gin.Context) {
	f := parseListFilter(c)
	out, err := h.svc.AdminListExperiences(c.Request.Context(), middleware.Role(c), f)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) CreateExperience(c *gin.Context) {
	var req ExperienceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.CreateExperience(c.Request.Context(), middleware.UserID(c), middleware.Role(c), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Controller) GetExperienceAdmin(c *gin.Context) {
	out, err := h.svc.GetExperienceAdmin(c.Request.Context(), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) UpdateExperience(c *gin.Context) {
	var req ExperienceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.UpdateExperience(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) SubmitExperience(c *gin.Context) {
	out, err := h.svc.SubmitExperience(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) PublishExperience(c *gin.Context) {
	out, err := h.svc.PublishExperience(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) ArchiveExperience(c *gin.Context) {
	out, err := h.svc.ArchiveExperience(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) RejectExperience(c *gin.Context) {
	var req RejectExperienceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.RejectExperience(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req.Note)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) ListSlotsAdmin(c *gin.Context) {
	out, err := h.svc.GetExperienceAdmin(c.Request.Context(), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out.NextSlots})
}

func (h *Controller) AdminListBookings(c *gin.Context) {
	out, err := h.svc.AdminListBookings(c.Request.Context(), middleware.Role(c), c.Query("status"), c.Query("experience_id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Controller) AdminCancelPreview(c *gin.Context) {
	out, err := h.svc.CancelPreview(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) AdminCancelBooking(c *gin.Context) {
	out, err := h.svc.CancelBooking(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) CreateSlot(c *gin.Context) {
	var req SlotRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.CreateSlot(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Controller) BulkCreateSlots(c *gin.Context) {
	var req BulkSlotsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.BulkCreateSlots(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"items": out})
}

func (h *Controller) DeleteSlot(c *gin.Context) {
	if err := h.svc.DeleteSlot(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id")); err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Controller) FulfilBooking(c *gin.Context) {
	out, err := h.svc.FulfilBooking(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) ListPayables(c *gin.Context) {
	items, err := h.svc.ListPayables(c.Request.Context(), middleware.Role(c), c.Query("supplier_id"), c.Query("status"), c.Query("from"), c.Query("to"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	if strings.EqualFold(c.Query("format"), "csv") || strings.Contains(c.GetHeader("Accept"), "text/csv") {
		c.Header("Content-Type", "text/csv; charset=utf-8")
		c.Header("Content-Disposition", `attachment; filename="payables.csv"`)
		w := csv.NewWriter(c.Writer)
		_ = w.Write([]string{"id", "booking_id", "reference", "supplier_id", "payee_user_id", "amount_minor", "currency", "status", "created_at"})
		for _, p := range items {
			_ = w.Write([]string{
				p.ID, p.BookingID, p.Reference, p.SupplierID, p.PayeeUserID,
				strconv.FormatInt(p.AmountMinor, 10), p.Currency, p.Status,
				p.CreatedAt.UTC().Format(time.RFC3339),
			})
		}
		w.Flush()
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func parseListFilter(c *gin.Context) ListFilter {
	f := ListFilter{
		Region:   strings.TrimSpace(c.Query("region")),
		Category: strings.TrimSpace(c.Query("category")),
		Kind:     strings.ToLower(strings.TrimSpace(c.Query("kind"))),
		Status:   strings.TrimSpace(c.Query("status")),
	}
	if v := strings.TrimSpace(c.Query("min_price")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			f.MinPrice = n
		}
	}
	if v := strings.TrimSpace(c.Query("max_price")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			f.MaxPrice = n
		}
	}
	if v := strings.TrimSpace(c.Query("party_size")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			f.PartySize = n
		}
	}
	if v := strings.TrimSpace(c.Query("page")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			f.Page = n
		}
	}
	if v := strings.TrimSpace(c.Query("page_size")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			f.PageSize = n
		}
	}
	if v := strings.TrimSpace(c.Query("date")); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			f.Date = &t
		} else if t, err := time.Parse(time.RFC3339, v); err == nil {
			f.Date = &t
		} else {
			_ = fmt.Errorf("ignored date")
		}
	}
	return f
}

func (h *Controller) GuideListExperiences(c *gin.Context) {
	out, err := h.svc.ListGuideExperiences(c.Request.Context(), middleware.UserID(c), middleware.Role(c))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Controller) GuideCreateExperience(c *gin.Context) {
	var req GuideExperienceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.CreateGuideExperience(c.Request.Context(), middleware.UserID(c), middleware.Role(c), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Controller) GuideGetExperience(c *gin.Context) {
	out, err := h.svc.GetGuideExperience(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) GuideUpdateExperience(c *gin.Context) {
	var req GuideExperienceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.UpdateGuideExperience(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) GuideSubmitExperience(c *gin.Context) {
	out, err := h.svc.SubmitGuideExperience(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) GuideListSlots(c *gin.Context) {
	out, err := h.svc.ListGuideSlots(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Controller) GuideCreateSlot(c *gin.Context) {
	var req SlotRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.CreateGuideSlot(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Controller) GuideBulkSlots(c *gin.Context) {
	var req BulkSlotsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.BulkCreateGuideSlots(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"items": out})
}

func (h *Controller) GuideDeleteSlot(c *gin.Context) {
	if err := h.svc.DeleteGuideSlot(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id")); err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Controller) GuideListBookings(c *gin.Context) {
	out, err := h.svc.ListGuideBookings(c.Request.Context(), middleware.UserID(c), middleware.Role(c))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Controller) OperatorListExperiences(c *gin.Context) {
	out, err := h.svc.ListOperatorListings(c.Request.Context(), middleware.UserID(c), middleware.Role(c))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Controller) OperatorCreateExperience(c *gin.Context) {
	var req OperatorListingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.CreateOperatorListing(c.Request.Context(), middleware.UserID(c), middleware.Role(c), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Controller) OperatorGetExperience(c *gin.Context) {
	out, err := h.svc.GetOperatorListing(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) OperatorUpdateExperience(c *gin.Context) {
	var req OperatorListingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.UpdateOperatorListing(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) OperatorSubmitExperience(c *gin.Context) {
	out, err := h.svc.SubmitOperatorListing(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) OperatorListSlots(c *gin.Context) {
	out, err := h.svc.ListOperatorSlots(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Controller) OperatorCreateSlot(c *gin.Context) {
	var req SlotRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.CreateOperatorSlot(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Controller) OperatorBulkSlots(c *gin.Context) {
	var req BulkSlotsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	out, err := h.svc.BulkCreateOperatorSlots(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"items": out})
}
