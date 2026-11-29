package mailer

import (
	"strings"
	"testing"
	"time"
)

func TestReportsKeepSharedFooterAndEscapeContent(t *testing.T) {
	t.Parallel()
	now := func() time.Time { return time.Date(2026, time.November, 28, 3, 14, 0, 0, time.UTC) }
	si := SysInfo{
		UptimeHuman:   "12 days",
		LoadAverage:   "0.42 0.38 0.31",
		MemoryHuman:   "18G/64G",
		DiskRootHuman: "42G/120G",
		PublicIPv4:    "203.0.113.10",
		PublicIPv6:    "2001:db8::10",
		ISPIPv4:       "IPv4 provider",
		ISPIPv6:       "IPv6 provider",
		LocalIPv4Lines: []string{
			"eth0 192.0.2.10",
		},
		LocalIPv6Lines: []string{"eth0 2001:db8:1::10"},
	}
	legacy, err := RenderHTML("ordinary body", "caller", "host", si, now)
	if err != nil {
		t.Fatal(err)
	}

	_, footer, found := strings.Cut(legacy, `<div class="meta"`)
	if !found {
		t.Fatal("ordinary mail omitted the footer")
	}

	footer, _, _ = strings.Cut(footer, "</div>")

	for _, tone := range []ReportTone{ReportSuccess, ReportWarning, ReportError} {
		message := Message{
			Subject: "host: update <result>",
			Report: &Report{
				Status:      "status",
				Tone:        tone,
				Action:      "action",
				Instruction: "instruction",
				Diagnostic:  "patch <error> & details",
				Table: Table{
					Headers: []string{"Package", "Previous", "Proposed"},
					Rows:    [][]string{{"<package>", "1", "2"}},
				},
			},
			Attachments: []Attachment{
				{Filename: "update-log.txt", MIMEType: "text/plain", Data: []byte("full log")},
			},
		}
		plain, html, err := renderReport(message, "caller", "host", si, now)
		if err != nil {
			t.Fatal(err)
		}

		if !strings.Contains(html, footer) || strings.Count(html, `class="meta"`) != 1 {
			t.Fatal("report footer differs from ordinary mail")
		}

		if !strings.Contains(plain, "Caller: caller\nHost: host\nTime: 2026-11-28 03:14:00 UTC") {
			t.Fatal("plain text report omitted its footer")
		}

		_, callout, found := strings.Cut(html, "<blockquote")
		if !found {
			t.Fatal("report omitted its callout")
		}

		callout, _, _ = strings.Cut(callout, "</blockquote>")
		if !strings.Contains(callout, "patch &lt;error&gt; &amp; details") ||
			strings.Contains(html, "<package>") {
			t.Fatal("report did not escape the diagnostic inside the callout or the package name")
		}

		if strings.Index(html, "update-log.txt") > strings.Index(html, `class="meta"`) {
			t.Fatal("report footer precedes the attachment")
		}
	}
}
