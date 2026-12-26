# send-email

Go CLI and library for sending email through **msmtp-compatible SMTP** (default) or the **SMTP2GO HTTP API**. It replaces the bash `send-email` helper used on homelab hosts and deploys to `/opt/scripts/send-email`.

## Requirements

- Go 1.22 or newer (to build)

## Build

```bash
make build
```

`make build` refreshes the shared `go-makefile` include at parse time, runs the shared non-test build checks, and then builds `./send-email`.

## Install

```bash
./install.sh
```

This compiles the binary and installs it to `/opt/scripts/send-email` (uses `sudo` when the directory is not writable).

## Usage

```text
send-email -t TO -s SUBJECT -m MSG [OPTIONS]
```

- `-t`: Recipient
- `-s`: Subject
- `-m`: Body (`\n` in the string becomes a newline)
- `-f`: From address (default: `$(hostname)-mailer@goodkind.io`)
- `-n`: Sender display name (default: hostname)
- `-c`: Caller label in metadata (default: `send-email`)
- `--http`: Force SMTP2GO HTTP API
- `-k`: SMTP2GO API key (optional if `SMTP2GO_API_KEY` env or env files below)
- `-i`: Outbound interface name (HTTP mode only)

API key resolution for HTTP mode: `-k`, then `SMTP2GO_API_KEY` in the environment, then `/etc/mwan-watchdog/watchdog.env`, then `/etc/mwan/mwan.env`.

## Structured messages

Submit an email with `Content-Type: application/vnd.goodkind.io.send-email+json`
to `sendmail -oi -t`. Its JSON body uses the library's `Message` fields.
The email headers supply the subject, sender, and recipients. Producers own
their markup, styles, and fields through `Content` blocks (`text`, `html`, and
`table`), optional `Styles` CSS, `Preheader`, and `Attachments`. Each `html`
block requires an explicit `Text` plain-text alternative. The renderer always
appends the required system information footer.

```text
To: root
Subject: Storage: backup completed
Content-Type: application/vnd.goodkind.io.send-email+json

{
  "Caller": "backup",
  "Preheader": "Backup completed",
  "Styles": ".card{font-family:ui-monospace,monospace;}",
  "Content": [
    {
      "Kind": "html",
      "Text": "Backup completed",
      "HTML": "<div class=\"card\"><strong>Backup completed</strong></div>"
    },
    {
      "Kind": "table",
      "Table": {
        "Headers": ["Archive", "Size"],
        "Rows": [["database", "420 MB"]]
      }
    }
  ]
}
```

Attachments use `Filename`, `MIMEType`, and base64-encoded `Data`. `Content`
cannot be combined with `Body`, `HTML`, or `Tables`. Ordinary emails retain
their subject and body.

## Library

Import `github.com/agoodkind/send-email/mailer` and use `mailer.New`, `Mailer.Send`, and helpers such as `mailer.ParseMsmtprc` / `mailer.LoadMsmtprc` if you need lower-level access.

## Tests

```bash
make test
```
