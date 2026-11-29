package main

import (
	"reflect"
	"strings"
	"testing"
)

const updateBody = `Unattended upgrade result: All upgrades installed

Packages that were upgraded:
 curl libcurl4

Package installation log:
Unpacking curl (8.14.1-2) over (8.14.1-1) ...
Unpacking libcurl4:amd64 (8.14.1-2) over (8.14.1-1) ...
Setting up curl (8.14.1-2) ...

Unattended-upgrades log:
All upgrades installed
`

func TestUnattendedReports(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, subject, body, wantSubject, status, tone, diagnostic string
	}{
		{
			"completed",
			"unattended-upgrades result for Vault: SUCCESS",
			updateBody,
			"Vault: 2 packages updated",
			"Update completed",
			"success",
			"",
		},
		{
			"reboot",
			"[reboot required] unattended-upgrades result for Vault: SUCCESS",
			updateBody,
			"Vault: reboot required to finish 2 package updates",
			"Reboot needed",
			"warning",
			"",
		},
		{
			"failed with reboot pending",
			"[reboot required] unattended-upgrades result for Vault: FAILURE",
			strings.ReplaceAll(
				strings.ReplaceAll(updateBody, "All upgrades installed", "dpkg failed <details>"),
				"Packages that were upgraded:",
				"Packages that attempted to upgrade:",
			),
			"Vault: package updates failed",
			"Update failed",
			"error",
			"dpkg failed <details>",
		},
	} {
		t.Run(
			test.name,
			func(t *testing.T) {
				t.Parallel()
				message := packageReport(test.subject, test.body)
				if message.Report == nil {
					t.Fatal("report was not recognized")
				}

				report := message.Report
				if message.Subject != test.wantSubject || report.Status != test.status ||
					string(report.Tone) != test.tone {
					t.Fatalf("subject=%q report=%+v", message.Subject, report)
				}

				if report.Diagnostic != test.diagnostic {
					t.Fatalf("diagnostic=%q", report.Diagnostic)
				}

				want := [][]string{
					{"curl", "8.14.1-1", "8.14.1-2"},
					{"libcurl4", "8.14.1-1", "8.14.1-2"},
				}
				if !reflect.DeepEqual(report.Table.Rows, want) {
					t.Fatalf("versions=%v", report.Table.Rows)
				}

				if report.Tone == "error" && report.Table.Headers[2] != "Attempted" {
					t.Fatal("failed update claimed successful installation")
				}

				if len(
					message.Attachments,
				) != 1 || string(message.Attachments[0].Data) != test.body {
					t.Fatal("original report attachment changed")
				}
			},
		)
	}
}

func TestUpdateReportWithoutVersionsPreservesNotes(t *testing.T) {
	t.Parallel()
	body := `Unattended upgrade result: All upgrades installed

Packages that were upgraded:
 curl

Packages with upgradable origin but kept back:
 Debian:
  openssl

Packages that were auto-removed:
 old-kernel

Packages that were kept from being auto-removed:
 libkeep

Unattended-upgrades log:
Unpacking curl (unrelated-log-version) over (unrelated-old-version) ...
`
	message := packageReport("[package on hold] unattended-upgrades result for host: SUCCESS", body)
	if message.Report == nil {
		t.Fatal("report was not recognized")
	}

	if !reflect.DeepEqual(
		message.Report.Table.Rows,
		[][]string{{"curl", "Not reported", "Not reported"}},
	) {
		t.Fatal("report inferred versions without an installation log")
	}

	for _, name := range []string{"openssl", "old-kernel", "libkeep"} {
		if !strings.Contains(message.Report.Summary, name) {
			t.Fatalf("report omitted %s", name)
		}
	}
}

func TestOverlayReports(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ diagnostic, subject, action string }{
		{
			"/usr/local/share/pve-overlay-pve-container-40-hostnic.patch: PVE/API2/LXC.pm: the hunk at line 18 does not apply",
			"Vault: updates blocked by an overlay conflict",
			"Update the patch for PVE/API2/LXC.pm",
		},
		{
			"dpkg-deb failed: could not extract <package>",
			"Vault: updates blocked by a Proxmox overlay check",
			"Resolve the Proxmox overlay check error",
		},
	} {
		body := "APT stopped before installing packages on Vault.\n\n" + test.diagnostic +
			"\npve-container: 6.1.28 -> 6.1.29 (/var/cache/apt/archives/pve-container.deb)\n"
		message := packageReport("Proxmox overlay blocked an update on Vault", body)
		if message.Report == nil {
			t.Fatal("report was not recognized")
		}

		if message.Subject != test.subject || message.Report.Action != test.action ||
			message.Report.Diagnostic != test.diagnostic || message.Report.Tone != "error" {
			t.Fatalf("unexpected report: %+v", message.Report)
		}

		if !reflect.DeepEqual(
			message.Report.Table.Rows,
			[][]string{{"pve-container", "6.1.28", "6.1.29"}},
		) {
			t.Fatal("report changed proposed package versions")
		}

		if strings.Contains(test.subject, "conflict") &&
			!strings.Contains(message.Report.Instruction, "pve-container 6.1.29") {
			t.Fatal("conflict omitted the affected package version")
		}

		if len(message.Attachments) != 1 || string(message.Attachments[0].Data) != body {
			t.Fatal("report did not preserve the original alert")
		}
	}
}

func TestUnrecognizedMailKeepsOriginalContent(t *testing.T) {
	t.Parallel()

	for _, subject := range []string{
		"ordinary mail",
		"unattended-upgrades result for host: SUCCESS",
	} {
		message := packageReport(subject, "Unrecognized or translated content")
		if message.Report != nil || message.Subject != subject ||
			message.Body != "Unrecognized or translated content" {
			t.Fatal("unrecognized report changed")
		}
	}
}
