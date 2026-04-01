// Package handler contains HTTP handler functions for the Go service.
package handler

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/school-mgmt/go-service/internal/client"
	"github.com/school-mgmt/go-service/internal/pdf"
)

// ReportHandler holds the dependencies required to serve the report endpoint.
type ReportHandler struct {
	backendClient *client.BackendClient
	logger        *slog.Logger
}

// NewReportHandler creates a new ReportHandler.
func NewReportHandler(bc *client.BackendClient, logger *slog.Logger) *ReportHandler {
	return &ReportHandler{
		backendClient: bc,
		logger:        logger,
	}
}

// GetStudentReport handles GET /api/v1/students/{id}/report.
//
// By default it fetches student data from the Node.js backend and streams a
// PDF report back to the caller as a file download.
//
// Accepted query parameters:
//
//	format=pdf  (default) – streams the report as a PDF attachment.
//	format=json           – returns the raw student data as JSON; useful for
//	                        programmatic consumers that want the data without
//	                        the rendering overhead.
func (h *ReportHandler) GetStudentReport(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		http.Error(w, `{"error":"student id is required"}`, http.StatusBadRequest)
		return
	}

	format := strings.ToLower(r.URL.Query().Get("format"))
	if format == "" {
		format = "pdf"
	}
	if format != "pdf" && format != "json" {
		http.Error(w, `{"error":"unsupported format; use 'pdf' or 'json'"}`, http.StatusBadRequest)
		return
	}

	h.logger.Info("generating student report", "student_id", id, "format", format)

	student, err := h.backendClient.GetStudent(id)
	if err != nil {
		h.logger.Error("failed to fetch student from backend", "student_id", id, "error", err)
		status, msg := mapBackendError(err)
		http.Error(w, fmt.Sprintf(`{"error":%q}`, msg), status)
		return
	}

	// ── JSON format ──────────────────────────────────────────────────────────
	if format == "json" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if err := json.NewEncoder(w).Encode(student); err != nil {
			h.logger.Error("failed to encode student JSON", "student_id", id, "error", err)
		}
		h.logger.Info("student report (JSON) served successfully", "student_id", id)
		return
	}

	// ── PDF format (default) ─────────────────────────────────────────────────
	filename := fmt.Sprintf("student_%s_report.pdf", id)
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if err := pdf.GenerateStudentReport(w, student); err != nil {
		// Headers are already sent at this point; all we can do is log.
		h.logger.Error("failed to generate PDF", "student_id", id, "error", err)
		return
	}

	h.logger.Info("student report (PDF) generated successfully", "student_id", id)
}

// mapBackendError maps errors returned by the backend client to HTTP status codes.
func mapBackendError(err error) (int, string) {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "HTTP 404"):
		return http.StatusNotFound, "student not found"
	case strings.Contains(msg, "HTTP 401"), strings.Contains(msg, "authentication"):
		return http.StatusUnauthorized, "unable to authenticate with the backend service"
	default:
		return http.StatusInternalServerError, "failed to generate report"
	}
}

