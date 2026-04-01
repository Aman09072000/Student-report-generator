// Package pdf provides functionality for generating student PDF reports.
package pdf

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jung-kurt/gofpdf"
	"github.com/school-mgmt/go-service/internal/models"
)

const (
	pageMargin  = 15.0
	pageWidth   = 210.0 // A4 width in mm
	contentWidth = pageWidth - 2*pageMargin
	lineHeight  = 7.0
	labelWidth  = 55.0
)

// GenerateStudentReport writes a PDF report for the given student to w.
func GenerateStudentReport(w io.Writer, s *models.Student) error {
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(pageMargin, pageMargin, pageMargin)
	pdf.AddPage()

	addHeader(pdf, s)
	addSectionTitle(pdf, "Personal Information")
	addRow(pdf, "Full Name", s.Name)
	addRow(pdf, "Email", s.Email)
	addRow(pdf, "Gender", deref(s.Gender))
	addRow(pdf, "Date of Birth", formatDate(deref(s.DOB)))
	addRow(pdf, "Phone", deref(s.Phone))
	addRow(pdf, "System Access", boolLabel(s.SystemAccess))

	addSectionTitle(pdf, "Academic Information")
	addRow(pdf, "Class", deref(s.Class))
	addRow(pdf, "Section", deref(s.Section))
	addRow(pdf, "Roll Number", rollStr(s.Roll))
	addRow(pdf, "Admission Date", formatDate(deref(s.AdmissionDate)))
	addRow(pdf, "Class Teacher", deref(s.ReporterName))

	addSectionTitle(pdf, "Address Information")
	addRow(pdf, "Current Address", deref(s.CurrentAddress))
	addRow(pdf, "Permanent Address", deref(s.PermanentAddress))

	addSectionTitle(pdf, "Parent / Guardian Information")
	addRow(pdf, "Father Name", deref(s.FatherName))
	addRow(pdf, "Father Phone", deref(s.FatherPhone))
	addRow(pdf, "Mother Name", deref(s.MotherName))
	addRow(pdf, "Mother Phone", deref(s.MotherPhone))
	addRow(pdf, "Guardian Name", deref(s.GuardianName))
	addRow(pdf, "Guardian Phone", deref(s.GuardianPhone))
	addRow(pdf, "Relation of Guardian", deref(s.RelationOfGuardian))

	addFooter(pdf)

	return pdf.Output(w)
}

// addHeader renders the report header with school name and report title.
func addHeader(pdf *gofpdf.Fpdf, s *models.Student) {
	// School name / logo placeholder
	pdf.SetFont("Arial", "B", 20)
	pdf.SetTextColor(33, 97, 140)
	pdf.CellFormat(contentWidth, 12, "School Management System", "", 1, "C", false, 0, "")

	pdf.SetFont("Arial", "I", 11)
	pdf.SetTextColor(80, 80, 80)
	pdf.CellFormat(contentWidth, 7, "Student Academic Report", "", 1, "C", false, 0, "")

	// Horizontal rule
	pdf.SetDrawColor(33, 97, 140)
	pdf.SetLineWidth(0.5)
	pdf.Line(pageMargin, pdf.GetY()+2, pageWidth-pageMargin, pdf.GetY()+2)
	pdf.Ln(6)

	// Student ID badge
	pdf.SetFont("Arial", "B", 10)
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFillColor(33, 97, 140)
	pdf.CellFormat(contentWidth, 8, fmt.Sprintf("  Student ID: %d  |  %s", s.ID, s.Name), "", 1, "L", true, 0, "")
	pdf.Ln(4)

	pdf.SetDrawColor(200, 200, 200)
	pdf.SetLineWidth(0.2)
}

// addSectionTitle renders a styled section title.
func addSectionTitle(pdf *gofpdf.Fpdf, title string) {
	pdf.Ln(3)
	pdf.SetFont("Arial", "B", 11)
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFillColor(52, 73, 94)
	pdf.CellFormat(contentWidth, 8, "  "+title, "", 1, "L", true, 0, "")
	pdf.Ln(1)
	pdf.SetTextColor(0, 0, 0)
}

// addRow renders a single label-value row with alternating background colours.
func addRow(pdf *gofpdf.Fpdf, label, value string) {
	// Alternating row colour
	y := pdf.GetY()
	rowIndex := int(y / lineHeight)
	if rowIndex%2 == 0 {
		pdf.SetFillColor(245, 248, 250)
	} else {
		pdf.SetFillColor(255, 255, 255)
	}

	pdf.SetFont("Arial", "B", 9)
	pdf.SetTextColor(44, 62, 80)
	pdf.CellFormat(labelWidth, lineHeight, label+":", "B", 0, "L", true, 0, "")

	pdf.SetFont("Arial", "", 9)
	pdf.SetTextColor(60, 60, 60)
	pdf.CellFormat(contentWidth-labelWidth, lineHeight, value, "B", 1, "L", true, 0, "")
}

// addFooter renders the page footer with a timestamp and page number.
func addFooter(pdf *gofpdf.Fpdf) {
	pdf.Ln(8)
	pdf.SetFont("Arial", "I", 8)
	pdf.SetTextColor(150, 150, 150)
	generated := "Report generated on " + time.Now().Format("02 Jan 2006 at 15:04:05 MST")
	pdf.CellFormat(contentWidth, 6, generated, "", 1, "C", false, 0, "")
}

// deref safely dereferences a *string, returning an empty string for nil pointers.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// rollStr converts a *int roll number to a human-readable string.
func rollStr(r *int) string {
	if r == nil {
		return ""
	}
	return fmt.Sprintf("%d", *r)
}

// boolLabel returns a human-readable label for a boolean flag.
func boolLabel(b bool) string {
	if b {
		return "Active"
	}
	return "Inactive"
}

// formatDate formats an ISO date string (YYYY-MM-DD or RFC3339) into "02 Jan 2006".
func formatDate(raw string) string {
	if raw == "" {
		return ""
	}
	// Trim trailing time portion if present (e.g. "2005-03-15T00:00:00.000Z")
	if idx := strings.Index(raw, "T"); idx != -1 {
		raw = raw[:idx]
	}
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return raw
	}
	return t.Format("02 Jan 2006")
}

