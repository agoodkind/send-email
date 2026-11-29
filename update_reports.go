package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"goodkind.io/send-email/mailer"
)

const versionNotReported = "Not reported"

var (
	updateSubject = regexp.MustCompile(
		`^(?:\[package on hold\])?(?:\[reboot required\])?\s*unattended-upgrades result for (.+): (SUCCESS|FAILURE)$`,
	)
	packageChange = regexp.MustCompile(
		`(?m)^([a-z0-9][a-z0-9+.:~-]*): (\S+) -> (\S+) \((.+)\)$`,
	)
	patchModule     = regexp.MustCompile(`(?:^|: )((?:[A-Za-z0-9_.-]+/)+[A-Za-z0-9_.-]+\.pm):`)
	unpackedPackage = regexp.MustCompile(
		`(?m)^Unpacking (\S+) \(([^\n)]+)\)(?: over \(([^\n)]+)\))?`,
	)
	configuredPackage = regexp.MustCompile(`(?m)^Setting up (\S+) \(([^\n)]+)\)`)
)

// packageReport recognizes the English reports submitted by unattended-upgrades
// and pve-overlay. Other messages keep their original body and subject.
func packageReport(subject, body string) mailer.Message {
	message := mailer.Message{Subject: subject, Body: body, Caller: sendmailName}
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	if match := updateSubject.FindStringSubmatch(subject); match != nil &&
		strings.HasPrefix(normalized, "Unattended upgrade result:") {
		return unattendedReport(message, normalized, match[1], match[2] == "SUCCESS")
	}

	const prefix = "Proxmox overlay blocked an update on "
	if host, ok := strings.CutPrefix(subject, prefix); ok &&
		strings.HasPrefix(normalized, "APT stopped before installing packages on ") {
		return overlayReport(message, normalized, host)
	}

	return message
}

func attachReport(
	message mailer.Message,
	report *mailer.Report,
	filename string,
	description string,
	caller string,
) mailer.Message {
	message.Report = report
	message.Attachments = []mailer.Attachment{
		{
			Filename:    filename,
			MIMEType:    textPlain,
			Data:        []byte(message.Body),
			Description: description,
		},
	}
	message.Body = ""
	message.Caller = caller

	return message
}

func overlayReport(message mailer.Message, body, host string) mailer.Message {
	_, diagnostic, _ := strings.Cut(body, "\n\n")
	report := &mailer.Report{
		Status:      "Update blocked",
		Tone:        "error",
		Summary:     "APT stopped before installing packages because the Proxmox overlay check failed.",
		Action:      "Resolve the Proxmox overlay check error",
		Instruction: "Correct the reported error and retry the package update.",
		Table:       mailer.Table{Headers: []string{"Package", "Installed", "Proposed"}},
	}

	changes := packageChange.FindAllStringSubmatch(diagnostic, -1)
	for _, change := range changes {
		report.Table.Rows = append(report.Table.Rows, []string{change[1], change[2], change[3]})
	}

	report.Diagnostic = strings.TrimSpace(packageChange.ReplaceAllString(diagnostic, ""))
	message.Subject = host + ": updates blocked by a Proxmox overlay check"
	if module := patchModule.FindStringSubmatch(report.Diagnostic); module != nil &&
		strings.Contains(report.Diagnostic, "does not apply") {
		message.Subject = host + ": updates blocked by an overlay conflict"
		report.Action = "Update the patch for " + module[1]
		report.Instruction = "Adapt the patch and retry the package update."
		patchPath, _, _ := strings.Cut(report.Diagnostic, ": ")
		patchName := strings.TrimPrefix(filepath.Base(patchPath), "pve-overlay-")

		for _, change := range changes {
			if patchName == change[1]+".patch" || strings.HasPrefix(patchName, change[1]+"-") {
				version := change[1] + " " + change[3]
				report.Summary = "APT stopped before installing packages because a Proxmox patch for " +
					module[1] + " conflicts with " + version + "."
				report.Instruction = "Adapt the patch to " + version + " and retry the package update."

				break
			}
		}
	}

	return attachReport(
		message,
		report,
		"overlay-conflict.txt",
		"The attachment contains the complete patch error and package transaction.",
		"pve-overlay",
	)
}

func unattendedReport(message mailer.Message, body, host string, success bool) mailer.Message {
	reboot := strings.Contains(message.Subject, "[reboot required]")
	summary, log, _ := strings.Cut(body, "Package installation log:\n")
	summary, _, _ = strings.Cut(summary, "Unattended-upgrades log:\n")
	log, _, _ = strings.Cut(log, "Unattended-upgrades log:\n")
	packageHeading := "Packages that were upgraded:"
	versionHeading := "Installed"
	if !success {
		packageHeading = "Packages that attempted to upgrade:"
		versionHeading = "Attempted"
	}

	packages := strings.Fields(reportSection(summary, packageHeading))
	report := &mailer.Report{
		Status: "Update completed",
		Tone:   "success",
		Table:  mailer.Table{Headers: []string{"Package", "Previous", versionHeading}},
	}
	versions := installationVersions(log)

	for _, name := range packages {
		version := findPackageVersions(versions, name)
		report.Table.Rows = append(
			report.Table.Rows,
			[]string{name, version.previous, version.proposed},
		)
	}

	report.Summary = updateNotes(summary)
	message.Subject = fmt.Sprintf("%s: %s updated", host, packageCount(len(packages)))
	if len(packages) == 0 {
		message.Subject = host + ": update run completed"
	}

	if reboot {
		report.Status = "Reboot needed"
		report.Tone = "warning"
		report.Action = "Reboot needed to complete updates"
		report.Instruction = "Schedule a reboot to complete the pending system changes."
		message.Subject = rebootSubject(host, len(packages))
	}

	if !success {
		report.Status = "Update failed"
		report.Tone = "error"
		report.Action = "Resolve the package update error"
		report.Instruction = "Review the attached update log and correct the reported error before retrying."
		report.Diagnostic = reportSection(summary, "Unattended upgrade result:")
		message.Subject = host + ": package updates failed"
	}

	return attachReport(
		message,
		report,
		"update-log.txt",
		"The attachment contains the complete update log.",
		"unattended-upgrade",
	)
}

func rebootSubject(host string, count int) string {
	if count == 0 {
		return host + ": reboot required to complete updates"
	}

	if count == 1 {
		return host + ": reboot required to finish 1 package update"
	}

	return fmt.Sprintf("%s: reboot required to finish %d package updates", host, count)
}

func packageCount(count int) string {
	if count == 1 {
		return "1 package"
	}

	return fmt.Sprintf("%d packages", count)
}

func reportSection(summary, heading string) string {
	_, section, ok := strings.Cut(summary, heading)
	if !ok {
		return ""
	}

	section, _, _ = strings.Cut(strings.TrimLeft(section, " \n"), "\n\n")

	return strings.TrimSpace(section)
}

func updateNotes(summary string) string {
	var notes []string

	for _, heading := range []string{
		"Packages with upgradable origin but kept back:",
		"Packages that were auto-removed:",
		"Packages that were kept from being auto-removed:",
	} {
		if section := reportSection(summary, heading); section != "" {
			notes = append(notes, heading+"\n"+section)
		}
	}

	return strings.Join(notes, "\n\n")
}

type packageVersions struct {
	previous string
	proposed string
}

func findPackageVersions(versions map[string]packageVersions, name string) packageVersions {
	if version, ok := versions[name]; ok {
		return version
	}

	unknown := packageVersions{previous: versionNotReported, proposed: versionNotReported}
	matched := unknown
	count := 0

	for qualified, version := range versions {
		if strings.HasPrefix(qualified, name+":") {
			matched = version
			count++
		}
	}

	if count == 1 {
		return matched
	}

	return unknown
}

// dpkg records old and new versions when unpacking an upgrade, for example
// "Unpacking curl (8.14.1-2) over (8.14.1-1) ...". A report without that
// line must not infer a previous version from the host's later package state.
func installationVersions(log string) map[string]packageVersions {
	versions := make(map[string]packageVersions)

	for _, match := range unpackedPackage.FindAllStringSubmatch(log, -1) {
		previous := match[3]
		if previous == "" {
			previous = "Not installed"
		}

		versions[match[1]] = packageVersions{previous: previous, proposed: match[2]}
	}

	for _, match := range configuredPackage.FindAllStringSubmatch(log, -1) {
		if _, exists := versions[match[1]]; !exists {
			versions[match[1]] = packageVersions{previous: versionNotReported, proposed: match[2]}
		}
	}

	return versions
}
