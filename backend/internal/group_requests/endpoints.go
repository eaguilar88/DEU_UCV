package group_requests

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/eaguilar88/deu/internal/entities"
	"github.com/eaguilar88/deu/internal/facultyscope"
	"github.com/eaguilar88/deu/internal/httperrors"
	"github.com/labstack/echo/v4"
	"go.uber.org/zap"
)

type Service interface {
	ApproveGroupRequest(ctx context.Context, reqID string) error
	RejectGroupRequest(ctx context.Context, reqID, reason string) error
	GetGroupRequestsByFaculty(ctx context.Context, faculty entities.Faculty, status string, pageScope entities.PageScope) ([]entities.GroupRequest, entities.PageScope, int, error)
	GetGroupRequestByID(ctx context.Context, reqID string) (entities.GroupRequest, error)
	GetPendingGroupRequestsCounts(ctx context.Context, faculty entities.Faculty) ([]entities.FacultyPendingCount, error)
}

type Handler struct {
	svc Service
	log *zap.Logger
}

func NewHandler(svc Service, log *zap.Logger) *Handler {
	return &Handler{
		svc: svc,
		log: log,
	}
}

func (h *Handler) RegisterGroupRequestAdminEndpoints(g *echo.Group) {
	gr := g.Group("/group-requests")
	gr.GET("", h.GetGroupRequestsByFaculty)
	gr.GET("/pending-counts", h.GetPendingGroupRequestsCounts)
	gr.GET("/:id", h.GetGroupRequestByID)
	gr.POST("/:id/approve", h.ApproveGroupRequest)
	gr.POST("/:id/reject", h.RejectGroupRequest)
}

func (h *Handler) ApproveGroupRequest(c echo.Context) error {
	ctx := c.Request().Context()
	reqID := c.Param("id")
	if reqID == "" {
		return httperrors.NewBadRequest("request ID is required")
	}

	if err := h.svc.ApproveGroupRequest(ctx, reqID); err != nil {
		switch {
		case errors.Is(err, ErrGroupRequestNotFound):
			return httperrors.NewNotFound("group request not found")
		case errors.Is(err, ErrGroupContactEmailMissing):
			return httperrors.NewConflict("el grupo no tiene correo de contacto; debe agregar uno para poder aprobarlo")
		case errors.Is(err, ErrGroupContactEmailInUse):
			return httperrors.NewConflict("el correo de contacto del grupo ya pertenece a un usuario registrado; el grupo debe agregar otro correo de contacto")
		}
		return httperrors.NewInternal(err)
	}

	return c.NoContent(http.StatusAccepted)
}

func (h *Handler) RejectGroupRequest(c echo.Context) error {
	ctx := c.Request().Context()
	reqID := c.Param("id")
	if reqID == "" {
		return httperrors.NewBadRequest("request ID is required")
	}

	var req RejectGroupRequestRequest
	if err := c.Bind(&req); err != nil {
		return httperrors.NewBadRequest("invalid request body")
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" {
		return httperrors.NewBadRequest("razon es requerida")
	}

	if err := h.svc.RejectGroupRequest(ctx, reqID, req.Reason); err != nil {
		if errors.Is(err, ErrGroupRequestNotFound) {
			return httperrors.NewNotFound("group request not found")
		}
		return httperrors.NewInternal(err)
	}

	return c.NoContent(http.StatusAccepted)
}

func (h *Handler) GetPendingGroupRequestsCounts(c echo.Context) error {
	ctx := c.Request().Context()
	faculty, err := facultyscope.ResolveOptional(c, c.QueryParam("faculty"))
	if err != nil {
		return httperrors.NewBadRequest("invalid faculty")
	}
	counts, err := h.svc.GetPendingGroupRequestsCounts(ctx, faculty)
	if err != nil {
		return httperrors.NewInternal(err)
	}

	return c.JSON(http.StatusOK, PendingCountsResponse{
		Counts: counts,
	})
}

func (h *Handler) GetGroupRequestsByFaculty(c echo.Context) error {
	ctx := c.Request().Context()
	faculty, err := facultyscope.Resolve(c, c.QueryParam("faculty"))
	if err != nil {
		return httperrors.NewBadRequest("invalid faculty")
	}

	statusFilter := c.QueryParam("status")

	var pageScope entities.PageScope
	if err := pageScope.GetPageFromVars(c.QueryParam("page")); err != nil {
		return httperrors.NewBadRequest("invalid page number")
	}

	if err := pageScope.GetPerPageFromVars(c.QueryParam("pageSize")); err != nil {
		return httperrors.NewBadRequest("invalid page size")
	}

	requests, resultScope, pendingCount, err := h.svc.GetGroupRequestsByFaculty(ctx, faculty, statusFilter, pageScope)
	if err != nil {
		return httperrors.NewInternal(err)
	}

	response := GetGroupRequestsResponse{
		Requests:     make([]GetGroupRequestResponse, 0, len(requests)),
		Pages:        resultScope,
		PendingCount: pendingCount,
	}

	for _, req := range requests {
		response.Requests = append(response.Requests, GetGroupRequestResponse{
			ID:        req.ID,
			GroupID:   req.GroupID,
			GroupName: req.GroupName,
			Comments:  req.Comments,
			Status:    string(req.Status),
			Faculty:   string(req.Faculty),
			CreatedAt: req.CreatedAt,
			UpdatedAt: req.UpdatedAt,
			IsRenewal: req.RenewalID != "",
			Approvals: toApprovals(req.Approvals),
		})
	}

	return c.JSON(http.StatusOK, response)
}

func (h *Handler) GetGroupRequestByID(c echo.Context) error {
	ctx := c.Request().Context()
	reqID := c.Param("id")
	if reqID == "" {
		return httperrors.NewBadRequest("request ID is required")
	}

	req, err := h.svc.GetGroupRequestByID(ctx, reqID)
	if err != nil {
		if errors.Is(err, ErrGroupRequestNotFound) {
			return httperrors.NewNotFound("group request not found")
		}
		return httperrors.NewInternal(err)
	}

	response := GetGroupRequestResponse{
		ID:        reqID,
		GroupID:   req.GroupID,
		GroupName: req.GroupName,
		Comments:  req.Comments,
		Status:    string(req.Status),
		Faculty:   string(req.Faculty),
		CreatedAt: req.CreatedAt,
		UpdatedAt: req.UpdatedAt,
		IsRenewal: req.RenewalID != "",
		Approvals: toApprovals(req.Approvals),
		Renewal:   toRenewalProposal(req.Renewal),
	}

	return c.JSON(http.StatusOK, response)
}
