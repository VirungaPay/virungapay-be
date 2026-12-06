package impact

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

// Controller is the HTTP edge for impact receipts.
type Controller struct {
	svc *Service
}

// NewController builds the impact controller.
func NewController(svc *Service) *Controller {
	return &Controller{svc: svc}
}

// Mount registers tourist and public impact routes.
func (h *Controller) Mount(r *gin.Engine, authenticate gin.HandlerFunc) {
	v1 := r.Group("/v1")
	v1.GET("/share/:token", h.PublicShare)

	authed := v1.Group("")
	authed.Use(authenticate)
	authed.GET("/receipts", h.ListReceipts)
	authed.GET("/receipts/:id", h.GetReceipt)
	authed.GET("/impact/summary", h.Summary)
	authed.GET("/impact/projects", h.ListProjects)
	authed.POST("/donations", h.CreateDonation)
	authed.POST("/impact/share", h.CreateShare)
	authed.DELETE("/impact/share/:id", h.RevokeShare)
}

// MountAdmin registers staff impact admin routes.
func (h *Controller) MountAdmin(r *gin.Engine, authenticate gin.HandlerFunc) {
	staff := r.Group("/admin/v1")
	staff.Use(authenticate)
	staff.Use(middleware.RequireRoles(auth.RoleVAOps, auth.RoleVAFinance, auth.RoleVASuperadmin))

	staff.GET("/impact/projects", h.AdminListProjects)
	staff.POST("/impact/projects", h.CreateProject)
	staff.PUT("/impact/projects/:id", h.UpdateProject)
	staff.DELETE("/impact/projects/:id", h.DeleteProject)
	staff.POST("/impact/projects/:id/updates", h.AddProjectUpdate)

	staff.GET("/donations/report", h.DonationsReport)
	staff.POST("/donations/:id/payout-status", h.SetDonationPayout)
	staff.GET("/receipts/by-reference/:reference", h.GetReceiptByReference)
	staff.POST("/receipts/:id/void", h.VoidReceipt)
	staff.GET("/audit", h.ListAudit)
}

func (h *Controller) ListReceipts(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	page, err := h.svc.ListReceipts(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Query("cursor"), limit)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

func (h *Controller) GetReceipt(c *gin.Context) {
	receipt, err := h.svc.GetReceipt(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, receipt)
}

func (h *Controller) Summary(c *gin.Context) {
	from, to, err := parseRange(c.Query("from"), c.Query("to"))
	if err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "from/to must be RFC3339 timestamps"))
		return
	}
	sum, err := h.svc.Summary(c.Request.Context(), middleware.UserID(c), middleware.Role(c), from, to)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, sum)
}

func (h *Controller) ListProjects(c *gin.Context) {
	projects, err := h.svc.ListProjects(c.Request.Context())
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": projects})
}

func (h *Controller) CreateDonation(c *gin.Context) {
	var req CreateDonationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	donation, err := h.svc.CreateDonation(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.GetHeader("Idempotency-Key"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, donation)
}

func (h *Controller) CreateShare(c *gin.Context) {
	var req CreateShareRequest
	_ = c.ShouldBindJSON(&req)
	link, err := h.svc.CreateShare(c.Request.Context(), middleware.UserID(c), middleware.Role(c), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, link)
}

func (h *Controller) RevokeShare(c *gin.Context) {
	if err := h.svc.RevokeShare(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id")); err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Controller) PublicShare(c *gin.Context) {
	out, err := h.svc.PublicShare(c.Request.Context(), c.Param("token"), c.ClientIP())
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Controller) AdminListProjects(c *gin.Context) {
	projects, err := h.svc.AdminListProjects(c.Request.Context(), middleware.Role(c))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": projects})
}

func (h *Controller) CreateProject(c *gin.Context) {
	var req ProjectWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	project, err := h.svc.CreateProject(c.Request.Context(), middleware.UserID(c), middleware.Role(c), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, project)
}

func (h *Controller) UpdateProject(c *gin.Context) {
	var req ProjectWriteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	project, err := h.svc.UpdateProject(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, project)
}

func (h *Controller) DeleteProject(c *gin.Context) {
	if err := h.svc.DeleteProject(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id")); err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Controller) AddProjectUpdate(c *gin.Context) {
	var req ProjectUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	update, err := h.svc.AddProjectUpdate(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, update)
}

func (h *Controller) DonationsReport(c *gin.Context) {
	from, to, err := parseRange(c.Query("from"), c.Query("to"))
	if err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "from/to must be RFC3339 timestamps"))
		return
	}
	rows, err := h.svc.DonationsReport(c.Request.Context(), middleware.Role(c), c.Query("project_id"), from, to)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	if strings.EqualFold(c.Query("format"), "csv") {
		c.Header("Content-Type", "text/csv; charset=utf-8")
		c.Header("Content-Disposition", `attachment; filename="donations-report.csv"`)
		w := csv.NewWriter(c.Writer)
		_ = w.Write([]string{"id", "user_id", "project_id", "amount_minor", "currency", "is_roundup", "status", "payout_status", "created_at"})
		for _, row := range rows {
			_ = w.Write([]string{
				row.ID, row.UserID, row.ProjectID,
				fmt.Sprintf("%d", row.AmountMinor), row.Currency,
				strconv.FormatBool(row.IsRoundup), row.Status, row.PayoutStatus,
				row.CreatedAt.Format(time.RFC3339Nano),
			})
		}
		w.Flush()
		return
	}
	var total int64
	for _, row := range rows {
		total += row.AmountMinor
	}
	c.JSON(http.StatusOK, gin.H{"items": rows, "total_minor": total, "count": len(rows)})
}

func (h *Controller) SetDonationPayout(c *gin.Context) {
	var req SetDonationPayoutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	donation, err := h.svc.SetDonationPayout(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req.PayoutStatus)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, donation)
}

func (h *Controller) ListAudit(c *gin.Context) {
	rows, err := h.svc.ListAudit(c.Request.Context(), middleware.Role(c), c.Query("entity_type"), c.Query("entity_id"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": rows})
}

func (h *Controller) GetReceiptByReference(c *gin.Context) {
	receipt, err := h.svc.GetReceiptByReference(c.Request.Context(), middleware.Role(c), c.Param("reference"))
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, receipt)
}

func (h *Controller) VoidReceipt(c *gin.Context) {
	var req VoidReceiptRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.WriteError(c, middleware.Invalid("invalid_request", "request body is invalid"))
		return
	}
	receipt, err := h.svc.VoidReceipt(c.Request.Context(), middleware.UserID(c), middleware.Role(c), c.Param("id"), req.Reason)
	if err != nil {
		middleware.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, receipt)
}

func parseRange(fromRaw, toRaw string) (time.Time, time.Time, error) {
	var from, to time.Time
	var err error
	if strings.TrimSpace(fromRaw) != "" {
		from, err = time.Parse(time.RFC3339, fromRaw)
		if err != nil {
			from, err = time.Parse(time.RFC3339Nano, fromRaw)
		}
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	if strings.TrimSpace(toRaw) != "" {
		to, err = time.Parse(time.RFC3339, toRaw)
		if err != nil {
			to, err = time.Parse(time.RFC3339Nano, toRaw)
		}
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	return from, to, nil
}
