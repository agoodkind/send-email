package mailer

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"strings"
)

// Report presents an operation's result, recovery action, and table.
// For example, a backup job can report a failed upload and its retry action.
type Report struct {
	Category    string     `json:"Category,omitempty"`
	Status      string     `json:"Status"`
	Tone        ReportTone `json:"Tone"`
	Summary     string     `json:"Summary,omitempty"`
	Action      string     `json:"Action,omitempty"`
	Instruction string     `json:"Instruction,omitempty"`
	Diagnostic  string     `json:"Diagnostic,omitempty"`
	Table       Table      `json:"Table,omitzero"`
}

// ReportTone selects the status and callout colors in a report.
type ReportTone string

const (
	// ReportSuccess marks a completed operation in green.
	ReportSuccess ReportTone = "success"
	// ReportWarning marks an operation that needs follow-up in yellow.
	ReportWarning ReportTone = "warning"
	// ReportError marks a blocked or failed operation in red.
	ReportError ReportTone = "error"
)

var (
	errReportContent = errors.New("Report cannot be combined with Body, HTML, Content, or Tables")
	errReportTone    = errors.New("unknown report tone")
)

//go:embed report.html.tmpl
var reportHTML string

type reportData struct {
	Report      *Report
	Subject     string
	Time        string
	Attachments []Attachment
	Footer      htmlEmailData
}

func renderReport(
	msg Message,
	caller string,
	host string,
	info SysInfo,
	now Clock,
) (string, string, error) {
	if msg.Body != "" || msg.HTML != "" || msg.Content != nil || len(msg.Tables) != 0 {
		return "", "", errReportContent
	}

	switch msg.Report.Tone {
	case ReportSuccess, ReportWarning, ReportError:
	default:
		return "", "", fmt.Errorf("%w %q", errReportTone, msg.Report.Tone)
	}

	tmpl, err := template.New("report").Parse(reportHTML + footerHTML)
	if err != nil {
		slog.Error("parse report template failed", "err", err)

		return "", "", fmt.Errorf("parse report template: %w", err)
	}

	var output bytes.Buffer
	err = tmpl.Execute(
		&output,
		reportData{
			Report:      msg.Report,
			Subject:     msg.Subject,
			Time:        now().Format("January 2 at 15:04 MST"),
			Attachments: msg.Attachments,
			Footer:      metadata(caller, host, info, now),
		},
	)
	if err != nil {
		slog.Error("render report failed", "err", err)

		return "", "", fmt.Errorf("render report: %w", err)
	}

	report := msg.Report

	parts := []string{msg.Subject, report.Status}
	for _, part := range []string{
		report.Summary,
		report.Action,
		report.Instruction,
		report.Diagnostic,
	} {
		if part != "" {
			parts = append(parts, part)
		}
	}

	if len(report.Table.Rows) > 0 {
		parts = append(parts, formatTextTables("", []Table{report.Table}))
	}

	for _, attachment := range msg.Attachments {
		parts = append(parts, "Attachment: "+attachment.Filename)
		if attachment.Description != "" {
			parts = append(parts, attachment.Description)
		}
	}

	return FormatTextBody(strings.Join(parts, "\n\n"), caller, host, now), output.String(), nil
}
