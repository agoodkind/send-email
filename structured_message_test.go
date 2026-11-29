package main

import (
	"encoding/base64"
	"net/mail"
	"strings"
	"testing"
)

func TestStructuredMessageDecodesReportAndAttachment(t *testing.T) {
	t.Parallel()
	payload := `{"Caller":"backup","Report":{"Category":"Backups","Status":"Upload failed","Tone":"error","Diagnostic":"remote <error>","Table":{"Headers":["Archive","Size"],"Rows":[["database","420 MB"]]}},"Attachments":[{"Filename":"backup.log","MIMEType":"text/plain","Data":"ZnVsbCBsb2c=","Description":"Complete log"}]}`
	raw := "Content-Type: " + structuredMediaType + "\nContent-Transfer-Encoding: base64\n\n" +
		base64.StdEncoding.EncodeToString([]byte(payload))
	parsed, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}

	message, err := decodeMessage(parsed)
	if err != nil {
		t.Fatal(err)
	}

	if message.Report == nil || message.Report.Category != "Backups" ||
		message.Report.Diagnostic != "remote <error>" || message.Caller != "backup" {
		t.Fatalf("unexpected report: %+v", message)
	}

	if message.Report.Table.Rows[0][1] != "420 MB" ||
		len(message.Attachments) != 1 || string(message.Attachments[0].Data) != "full log" {
		t.Fatal("structured message changed the table or attachment")
	}
}

func TestStructuredMessageRejectsInvalidJSON(t *testing.T) {
	t.Parallel()

	for _, payload := range []string{`{`, `{"Unknown":true}`, `{} {}`, `null`} {
		parsed, err := mail.ReadMessage(
			strings.NewReader("Content-Type: " + structuredMediaType + "\n\n" + payload),
		)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := decodeMessage(parsed); err == nil {
			t.Fatalf("accepted invalid structured message %q", payload)
		}
	}
}

func TestOrdinaryMessageDoesNotInterpretJSON(t *testing.T) {
	t.Parallel()
	const body = `{"Report":{"Status":"Backup completed"}}`
	parsed, err := mail.ReadMessage(strings.NewReader("Content-Type: text/plain\n\n" + body))
	if err != nil {
		t.Fatal(err)
	}

	message, err := decodeMessage(parsed)
	if err != nil {
		t.Fatal(err)
	}

	if message.Body != body || message.Report != nil {
		t.Fatal("ordinary message content changed")
	}
}
