package main

import (
	"encoding/base64"
	"net/mail"
	"strings"
	"testing"

	"goodkind.io/send-email/mailer"
)

func TestStructuredMessageDecodesContentStylesAndAttachment(t *testing.T) {
	t.Parallel()
	payload := `{"Caller":"backup","Preheader":"Upload failed","Styles":".badge{font-family:monospace;}","Content":[{"Kind":"html","Text":"Upload failed","HTML":"<div class=\"badge\">Upload failed</div>"},{"Kind":"table","Table":{"Headers":["Archive","Size"],"Rows":[["database","420 MB"]]}}],"Attachments":[{"Filename":"backup.log","MIMEType":"text/plain","Data":"ZnVsbCBsb2c="}]}`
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

	if message.Caller != "backup" || message.Preheader != "Upload failed" ||
		message.Styles != ".badge{font-family:monospace;}" {
		t.Fatalf("unexpected metadata: %+v", message)
	}

	if len(message.Content) != 2 || message.Content[0].Kind != mailer.ContentHTML ||
		message.Content[1].Kind != mailer.ContentTable ||
		message.Content[1].Table.Rows[0][1] != "420 MB" {
		t.Fatalf("unexpected content blocks: %+v", message.Content)
	}

	if len(message.Attachments) != 1 || string(message.Attachments[0].Data) != "full log" {
		t.Fatal("structured message changed the attachment")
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
	const body = `{"Styles":".x{color:red;}"}`
	parsed, err := mail.ReadMessage(strings.NewReader("Content-Type: text/plain\n\n" + body))
	if err != nil {
		t.Fatal(err)
	}

	message, err := decodeMessage(parsed)
	if err != nil {
		t.Fatal(err)
	}

	if message.Body != body || message.Styles != "" || len(message.Content) != 0 {
		t.Fatal("ordinary message content changed")
	}
}
