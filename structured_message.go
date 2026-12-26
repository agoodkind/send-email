package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/mail"
	"strings"

	"goodkind.io/send-email/mailer"
)

const structuredMediaType = "application/vnd.goodkind.io.send-email+json"

var errTrailingJSON = errors.New("structured message must contain one JSON object")

func decodeMessage(parsed *mail.Message) (mailer.Message, error) {
	mediaType, _, err := mediaTypeOf(parsed.Header.Get(contentType))
	if err != nil {
		return mailer.Message{}, err
	}

	body, err := decodeTextBody(
		parsed.Header.Get(contentType),
		parsed.Header.Get(transferEncoding),
		parsed.Body,
	)
	if err != nil {
		return mailer.Message{}, err
	}

	if mediaType != structuredMediaType {
		return mailer.Message{
			Content:     nil,
			Styles:      "",
			Preheader:   "",
			To:          "",
			Subject:     "",
			Body:        body,
			From:        "",
			Name:        "",
			Caller:      "",
			Tables:      nil,
			HTML:        "",
			Inlines:     nil,
			Attachments: nil,
		}, nil
	}

	var message *mailer.Message
	decoder := json.NewDecoder(strings.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&message); err != nil {
		slog.Error("structured message rejected", "err", err)

		return mailer.Message{}, fmt.Errorf("decode structured message: %w", err)
	}

	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return mailer.Message{}, errTrailingJSON
	}

	if message == nil {
		return mailer.Message{}, errTrailingJSON
	}

	return *message, nil
}
