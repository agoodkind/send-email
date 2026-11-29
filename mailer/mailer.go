// Package mailer sends mail via SMTP2GO HTTP or msmtp-compatible SMTP.
//
// The package exposes a [Mailer] that renders an HTML/text message and
// dispatches it through the configured [Transport].
package mailer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Transport selects how mail is sent when [MethodAuto].
type Transport string

const (
	// MethodAuto selects HTTP when an SMTP2GO key is present, otherwise
	// falls back to the local msmtp account.
	MethodAuto Transport = "auto"
	// MethodHTTP forces the SMTP2GO HTTP API transport.
	MethodHTTP Transport = "http"
	// MethodSendmail forces the msmtp-compatible SMTP transport.
	MethodSendmail Transport = "sendmail"
)

// Config configures Mailer construction.
type Config struct {
	SMTP2GOAPIKey string
	// SMTP2GOEndpoint overrides the HTTP API endpoint. Empty uses SMTP2GO's default.
	SMTP2GOEndpoint string
	MsmtprcPath     string
	// DefaultFromDomain used when [Message.From] is empty
	// (e.g. hostname-mailer@goodkind.io).
	DefaultFromDomain string
	// BindInterface is optional; HTTP transport only (outbound interface name).
	BindInterface string
	Transport     Transport
	// Now overrides the clock used for timestamps. Defaults to [SystemClock].
	Now Clock
}

// Table renders escaped headers and cells in HTML and a plain-text table.
type Table struct {
	Caption string     `json:"Caption,omitempty"`
	Headers []string   `json:"Headers,omitempty"`
	Rows    [][]string `json:"Rows,omitempty"`
}

// InlineImage is one image carried inside the message and referenced from
// [Message.HTML] as cid:Filename, so it renders in place rather than as a
// download.
//
// [ContentHTML] blocks can also reference inline image filenames.
type InlineImage struct {
	Filename string `json:"Filename"`
	MIMEType string `json:"MIMEType"`
	Data     []byte `json:"Data"`
}

// Attachment is a downloadable file included in an outbound message.
type Attachment struct {
	Filename string `json:"Filename"`
	MIMEType string `json:"MIMEType"`
	Data     []byte `json:"Data"`
	// Description appears beneath the filename in a report.
	Description string `json:"Description,omitempty"`
}

// Message is one outbound email.
type Message struct {
	// Report uses the compact status and table layout for operation reports.
	Report *Report `json:"Report,omitempty"`
	// Content defines the complete body order. It cannot be combined with Body,
	// HTML, or Tables. HTML blocks require an explicit plain-text fallback.
	Content []ContentBlock `json:"Content,omitempty"`
	// Preheader overrides the inbox preview. Empty uses the body preview.
	Preheader string  `json:"Preheader,omitempty"`
	To        string  `json:"To,omitempty"`
	Subject   string  `json:"Subject,omitempty"`
	Body      string  `json:"Body,omitempty"`
	From      string  `json:"From,omitempty"`
	Name      string  `json:"Name,omitempty"`
	Caller    string  `json:"Caller,omitempty"`
	Tables    []Table `json:"Tables,omitempty"`
	// HTML is inserted into the HTML part verbatim, after the body and before
	// the tables. The caller owns its correctness and its escaping; it is not
	// escaped here, so never build it from untrusted input. The plain text
	// part does not carry it.
	HTML string `json:"HTML,omitempty"`
	// Inlines are images referenced from HTML as cid:Filename.
	Inlines []InlineImage `json:"Inlines,omitempty"`
	// Attachments are downloadable files, separate from inline images.
	Attachments []Attachment `json:"Attachments,omitempty"`
}

// Mailer sends email via SMTP2GO HTTP or msmtp-compatible SMTP.
type Mailer struct {
	cfg Config
}

// New builds a [Mailer] from cfg. Empty path/key fields are resolved lazily.
func New(cfg Config) *Mailer {
	if cfg.DefaultFromDomain == "" {
		cfg.DefaultFromDomain = "goodkind.io"
	}

	if cfg.Transport == "" {
		cfg.Transport = MethodAuto
	}

	if cfg.Now == nil {
		cfg.Now = SystemClock
	}

	return &Mailer{cfg: cfg}
}

// Send renders rich HTML/text and delivers using the configured transport.
func (m *Mailer) Send(ctx context.Context, msg Message) error {
	if err := validateContent(msg); err != nil {
		return err
	}

	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}

	from, name, caller := m.resolveIdentity(ctx, msg, host)

	textBody, htmlBody, err := m.renderMessage(ctx, msg, caller, host)
	if err != nil {
		return err
	}

	msg.Inlines = validInlines(ctx, msg.Inlines)
	if err := validateAttachments(ctx, msg.Attachments); err != nil {
		return err
	}

	method := m.resolveMethod()
	slog.InfoContext(
		ctx,
		"send-email dispatch",
		"transport",
		string(method),
		"from",
		from,
		"to",
		msg.To,
		"caller",
		caller,
	)
	switch method {
	case MethodHTTP:
		return m.sendHTTP(ctx, from, name, msg, textBody, htmlBody)
	case MethodSendmail:
		return m.sendSMTP(ctx, from, name, msg, textBody, htmlBody)
	case MethodAuto:
		err := errors.New("auto transport not resolved")
		slog.ErrorContext(ctx, "send-email auto unresolved", "err", err)

		return err
	default:
		err := fmt.Errorf("unknown transport %q", method)
		slog.ErrorContext(ctx, "send-email unknown transport", "err", err)

		return err
	}
}

func (m *Mailer) resolveIdentity(
	ctx context.Context,
	msg Message,
	host string,
) (from, name, caller string) {
	from = strings.TrimSpace(msg.From)
	if from == "" {
		label := strings.ReplaceAll(fullyQualifiedName(ctx, host), ".", "-")
		from = fmt.Sprintf("%s-mailer@%s", label, m.cfg.DefaultFromDomain)
	}

	name = strings.TrimSpace(msg.Name)
	if name == "" {
		name = host
	}

	caller = strings.TrimSpace(msg.Caller)
	if caller == "" {
		caller = "send-email"
	}

	return from, name, caller
}

func fullyQualifiedName(ctx context.Context, host string) string {
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		slog.ErrorContext(ctx, "send-email host lookup failed", "err", err, "host", host)

		return host
	}

	for _, addr := range addrs {
		names, lookupErr := net.DefaultResolver.LookupAddr(ctx, addr.IP.String())
		if lookupErr != nil {
			slog.ErrorContext(
				ctx,
				"send-email reverse lookup failed",
				"err",
				lookupErr,
				"addr",
				addr.IP.String(),
			)

			continue
		}

		if len(names) > 0 {
			return strings.TrimSuffix(names[0], ".")
		}
	}

	slog.ErrorContext(
		ctx,
		"send-email host lookup returned no name",
		"err",
		errNoHostName,
		"host",
		host,
	)

	return host
}

func (m *Mailer) resolveMethod() Transport {
	method := m.cfg.Transport
	if method != MethodAuto {
		return method
	}

	if m.apiKey() != "" {
		return MethodHTTP
	}

	return MethodSendmail
}

func (m *Mailer) apiKey() string {
	key := strings.TrimSpace(m.cfg.SMTP2GOAPIKey)
	if key == "" {
		key = strings.TrimSpace(os.Getenv("SMTP2GO_API_KEY"))
	}

	return key
}

func (m *Mailer) sendHTTP(
	ctx context.Context,
	from string,
	name string,
	msg Message,
	textBody string,
	htmlBody string,
) error {
	key := m.apiKey()
	if key == "" {
		err := errors.New("SMTP2GO_API_KEY required for HTTP transport")
		slog.ErrorContext(ctx, "send-email missing api key", "err", err)

		return err
	}

	bind := m.cfg.BindInterface
	endpoint := m.cfg.SMTP2GOEndpoint
	if endpoint == "" {
		endpoint = smtp2goSendURL
	}

	return sendSMTP2GOHTTP(
		ctx,
		endpoint,
		key,
		from,
		msg.To,
		msg.Subject,
		textBody,
		htmlBody,
		name,
		msg.Inlines,
		msg.Attachments,
		bind,
	)
}

func (m *Mailer) sendSMTP(
	ctx context.Context,
	from string,
	name string,
	msg Message,
	textBody string,
	htmlBody string,
) error {
	path := m.cfg.MsmtprcPath
	if path == "" {
		path = "/etc/msmtprc"
	}

	acc, err := LoadMsmtprc(path)
	if err != nil {
		slog.ErrorContext(ctx, "send-email msmtprc load failed", "err", err, "path", path)
		return fmt.Errorf("msmtprc: %w", err)
	}

	boundary := fmt.Sprintf("----=_Part_%d_%d", m.cfg.Now().Unix(), os.Getpid())
	mime := buildMIMEMessage(
		name,
		from,
		msg.To,
		msg.Subject,
		boundary,
		textBody,
		htmlBody,
		msg.Inlines,
		msg.Attachments,
	)

	return sendSMTPMSMTPCfg(ctx, acc, from, msg.To, mime)
}

// Method returns the resolved transport name after auto-detect (for logging).
func (m *Mailer) Method() string {
	if m.cfg.Transport != MethodAuto && m.cfg.Transport != "" {
		return string(m.cfg.Transport)
	}

	if m.apiKey() != "" {
		return string(MethodHTTP)
	}

	return string(MethodSendmail)
}

func (m *Mailer) renderMessage(
	ctx context.Context,
	msg Message,
	caller string,
	host string,
) (string, string, error) {
	si := CollectSysInfo(ctx)
	if msg.Report != nil {
		return renderReport(msg, caller, host, si, m.cfg.Now)
	}

	textMessage := msg.Body
	if msg.Content != nil {
		textMessage = renderContentText(msg.Content)
	} else if len(msg.Tables) > 0 {
		textMessage = formatTextTables(textMessage, msg.Tables)
	}

	textBody := FormatTextBody(textMessage, caller, host, m.cfg.Now)
	preheader := msg.Preheader
	if preheader == "" {
		preheader = msg.Body
		if len(msg.Content) > 0 {
			preheader = renderContentText(msg.Content[:1])
		}
	}

	htmlBody, err := renderHTML(
		msg.Body,
		msg.Tables,
		msg.HTML,
		msg.Content,
		normalizePreheader(preheader),
		caller,
		host,
		si,
		m.cfg.Now,
	)
	if err != nil {
		slog.ErrorContext(ctx, "render email failed", "err", err)
		return "", "", fmt.Errorf("render html: %w", err)
	}

	return textBody, htmlBody, nil
}

// LoadAPIKeyFromEnvFiles tries SMTP2GO_API_KEY from shell-style env files.
// It returns the first non-empty value found in paths.
func LoadAPIKeyFromEnvFiles(paths []string) string {
	for _, p := range paths {
		k, err := parseEnvFileKey(p, "SMTP2GO_API_KEY")
		if err == nil && k != "" {
			return k
		}
	}

	return ""
}

func parseEnvFileKey(path, key string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("read env file")
	}

	prefix := key + "="

	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			continue
		}

		if rest, ok := strings.CutPrefix(line, prefix); ok {
			val := strings.TrimSpace(rest)
			val = strings.Trim(val, `"`)

			return val, nil
		}
	}

	return "", errors.New("key not found")
}

// ParseBoolEnv returns true if v is "1", "true", or "yes" (case insensitive).
func ParseBoolEnv(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return v == "1" || v == "true" || v == "yes"
}

// AtoiDefault parses value as an int. It returns def when value is empty or
// invalid.
func AtoiDefault(value string, def int) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return def
	}

	n, err := strconv.Atoi(value)
	if err != nil {
		return def
	}

	return n
}

// errInlineFilename and errInlineMIMEType name why an inline image was left
// out, so the log line carries a cause rather than only the offending value.
var (
	errInlineFilename = errors.New(
		"inline filename must be letters, digits, dot, dash, or underscore",
	)
	errInlineMIMEType     = errors.New("inline mimetype must be one type/subtype pair")
	errAttachmentFilename = errors.New(
		"attachment filename must be letters, digits, dot, dash, or underscore",
	)
	errAttachmentMIMEType = errors.New("attachment mimetype must be one type/subtype pair")
)

var errNoHostName = errors.New("reverse lookup returned no host name")

// inlineFilename matches the names a Content-ID and a cid: reference can carry
// safely: letters, digits, dot, dash, and underscore.
var inlineFilename = regexp.MustCompile(`^[A-Za-z0-9._-]{1,120}$`)

// inlineMIMEType matches one RFC 2045 type/subtype pair of tokens.
var inlineMIMEType = regexp.MustCompile(
	`^[A-Za-z0-9!#$%&'*+.^_` + "`" + `|~-]+/[A-Za-z0-9!#$%&'*+.^_` + "`" + `|~-]+$`,
)

// validInlines drops any image whose name or media type could break out of a
// MIME header, since both reach header lines verbatim on the SMTP path.
func validInlines(ctx context.Context, images []InlineImage) []InlineImage {
	kept := make([]InlineImage, 0, len(images))
	for _, image := range images {
		if !inlineFilename.MatchString(image.Filename) {
			slog.ErrorContext(
				ctx,
				"send-email inline filename rejected",
				"err",
				errInlineFilename,
				"filename",
				image.Filename,
			)
			continue
		}

		if !inlineMIMEType.MatchString(image.MIMEType) {
			slog.ErrorContext(
				ctx,
				"send-email inline mimetype rejected",
				"err",
				errInlineMIMEType,
				"mimetype",
				image.MIMEType,
			)
			continue
		}

		kept = append(kept, image)
	}

	return kept
}

func validateAttachments(ctx context.Context, attachments []Attachment) error {
	for _, attachment := range attachments {
		if !inlineFilename.MatchString(attachment.Filename) {
			err := fmt.Errorf(
				"attachment filename %q: %w",
				attachment.Filename,
				errAttachmentFilename,
			)
			slog.ErrorContext(ctx, "send-email attachment rejected", "err", err)

			return err
		}

		if !inlineMIMEType.MatchString(attachment.MIMEType) {
			err := fmt.Errorf(
				"attachment %q mimetype %q: %w",
				attachment.Filename,
				attachment.MIMEType,
				errAttachmentMIMEType,
			)
			slog.ErrorContext(ctx, "send-email attachment rejected", "err", err)

			return err
		}
	}

	return nil
}
