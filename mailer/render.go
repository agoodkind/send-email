package mailer

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"log/slog"
	"strings"
)

//go:embed email.html.tmpl
var emailHTMLTmpl string

//go:embed footer.html.tmpl
var footerHTML string

// RenderPlain expands escape sequences in msg the same way echo -e would
// for simple "\n" pairs.
func RenderPlain(msg string) string {
	return strings.ReplaceAll(msg, `\n`, "\n")
}

type ipRow struct {
	Iface string
	IP    string
}

type htmlEmailData struct {
	Content   []htmlContentBlock
	Styles    template.CSS
	Preheader string
	BodyLines []string
	Tables    []Table
	HTMLBlock template.HTML
	Caller    string
	TimeStr   string
	Hostname  string
	Uptime    string
	Load      string
	Memory    string
	Disk      string
	Pub4      string
	Pub6      string
	ISP4      string
	ISP6      string
	Local4    []ipRow
	Local6    []ipRow
}

// RenderHTML builds the HTML body with a metadata footer.
//
// now defaults to [SystemClock] when nil; callers may inject a clock for
// deterministic tests.
func RenderHTML(msg, caller, hostname string, si SysInfo, now Clock) (string, error) {
	return renderHTML(msg, nil, "", "", nil, normalizePreheader(msg), caller, hostname, si, now)
}

// renderHTML builds the HTML body with a metadata footer. rawHTML and styles
// come from [Message.HTML] and [Message.Styles] and reach the template
// unescaped, so only a caller that owns those strings may set them.
func renderHTML(
	msg string,
	tables []Table,
	rawHTML string,
	styles string,
	content []ContentBlock,
	preheader string,
	caller string,
	hostname string,
	si SysInfo,
	now Clock,
) (string, error) {
	if now == nil {
		now = SystemClock
	}

	data := metadata(caller, hostname, si, now)
	data.Content = contentHTMLBlocks(content)
	// #nosec G203 -- Message.Styles is trusted caller-owned CSS.
	data.Styles = template.CSS(styles)
	data.Preheader = preheader
	data.BodyLines = strings.Split(RenderPlain(msg), "\n")
	data.Tables = tables
	// #nosec G203 -- Message.HTML is the caller's own markup, documented as
	// trusted and never built from network input.
	data.HTMLBlock = template.HTML(rawHTML)
	tmpl, err := template.New("email").Parse(emailHTMLTmpl + footerHTML)
	if err != nil {
		wrapped := fmt.Errorf("parse email template: %w", err)
		slog.Error("email template parse failed", "err", wrapped)

		return "", wrapped
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		wrapped := fmt.Errorf("execute email template: %w", err)
		slog.Error("email template execute failed", "err", wrapped)

		return "", wrapped
	}

	return buf.String(), nil
}

func metadata(caller, hostname string, si SysInfo, now Clock) htmlEmailData {
	ispIPv4 := si.ISPIPv4
	ispIPv6 := si.ISPIPv6
	if ispIPv4 == "" && ispIPv6 == "" && si.ISP != "" {
		ispIPv4 = si.ISP
		ispIPv6 = si.ISP
	}

	return htmlEmailData{
		Content:   nil,
		Styles:    "",
		Preheader: "",
		BodyLines: nil,
		Tables:    nil,
		HTMLBlock: "",
		Caller:    caller,
		TimeStr:   now().Format("2006-01-02 15:04:05 MST"),
		Hostname:  hostname,
		Uptime:    si.UptimeHuman,
		Load:      si.LoadAverage,
		Memory:    si.MemoryHuman,
		Disk:      si.DiskRootHuman,
		Pub4:      si.PublicIPv4,
		Pub6:      si.PublicIPv6,
		ISP4:      displayISP(ispIPv4),
		ISP6:      displayISP(ispIPv6),
		Local4:    parseIPRows(si.LocalIPv4Lines),
		Local6:    parseIPRows(si.LocalIPv6Lines),
	}
}

func normalizePreheader(text string) string {
	return strings.ReplaceAll(strings.TrimSpace(RenderPlain(text)), "\n", " ")
}

func displayISP(familyISP string) string {
	if familyISP != "" {
		return familyISP
	}

	return notAvailable
}

func parseIPRows(lines []string) []ipRow {
	var rows []ipRow

	for _, line := range lines {
		parts := strings.Fields(line)
		if len(parts) >= 2 {
			rows = append(
				rows,
				ipRow{
					Iface: parts[0],
					IP:    strings.Join(parts[1:], " "),
				},
			)
		}
	}

	return rows
}

// FormatTextBody appends a caller/host/time footer to the plain text body
// (matches the legacy bash send-email behavior).
//
// now defaults to [SystemClock] when nil.
func FormatTextBody(msg, caller, hostname string, now Clock) string {
	if now == nil {
		now = SystemClock
	}

	plain := RenderPlain(msg)

	return fmt.Sprintf(
		"%s\n\nCaller: %s\nHost: %s\nTime: %s",
		plain,
		caller,
		hostname,
		now().Format("2006-01-02 15:04:05 MST"),
	)
}

func formatTextTables(body string, tables []Table) string {
	lines := []string{body}

	for _, table := range tables {
		lines = append(lines, "")
		if table.Caption != "" {
			lines = append(lines, table.Caption)
		}

		if len(table.Headers) > 0 {
			lines = append(lines, strings.Join(table.Headers, " | "))
		}

		for _, row := range table.Rows {
			lines = append(lines, strings.Join(row, " | "))
		}
	}

	return strings.Join(lines, "\n")
}
