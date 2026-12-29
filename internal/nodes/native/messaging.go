package native

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/netguard"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
)

func emailSend() nodes.Node {
	return define(nodes.Descriptor{
		Type: "email.send", DisplayName: "Send e-mail", Category: "communication", Icon: "mail", Risk: nodes.RiskWrite,
		Description: "Sends an e-mail through SMTP.",
		Check:       true,
		Credentials: []string{"smtp"},
		Params: []nodes.ParamSpec{
			{Name: "to", Label: "To", Type: nodes.TString, Required: true, Description: "Comma-separated addresses."},
			{Name: "subject", Label: "Subject", Type: nodes.TString, Required: true},
			{Name: "text", Label: "Text body", Type: nodes.TString, Multiline: true},
			{Name: "html", Label: "HTML body", Type: nodes.TString, Multiline: true},
			{Name: "attachments", Label: "Files to attach", Type: nodes.TString, NoExpr: true, Placeholder: "file",
				Description: "The field that holds the file, as Make a file gives it. For more than one, separate the fields with commas."},
		},
		AgentHints: `Sends one message per input item: join a list into one item first (core.aggregate, or table.query with output "list"). A check run sends nothing, needs no connection and returns the message as it would go. Example: {"to":"team@example.com","subject":"{{ $json.count }} new orders","text":"{{ $json.rows.map(r => r.customer + ": " + r.total).join(\"\\n\") }}"}. To attach a file, make it first (core.fileMake) and name its field: {"attachments":"file"}. Outputs {"sent", "to", "subject"}, not the item it received: read earlier data with {{ $("Step").item.json.x }}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		_, cred, err := c.Credential()
		if !c.Check() && (err != nil || cred == nil) {
			return nil, errors.New("select an e-mail connection for this step")
		}
		out, err := perItem(c, 1, func(i int, it domain.Item) ([]domain.Item, error) {
			var say [4]string
			for at, name := range []string{"to", "subject", "text", "html"} {
				if say[at], err = c.String(name, i); err != nil {
					return nil, err
				}
			}
			to, subject, text, html := say[0], say[1], say[2], say[3]
			files, err := attached(c, it)
			if err != nil {
				return nil, err
			}
			var rcpt []string
			for _, a := range strings.Split(to, ",") {
				if a = strings.TrimSpace(a); a != "" {
					rcpt = append(rcpt, a)
				}
			}
			if len(rcpt) == 0 {
				return nil, errors.New("no recipients")
			}
			if c.Check() {
				plan := domain.Item{"changed": true, "action": "send an e-mail", "name": strings.Join(rcpt, ", "), "detail": subject,
					"sent": false, "to": rcpt, "subject": subject, "text": text, "html": html}
				if len(files) > 0 {
					plan["attachments"] = fileNames(files)
				}
				return []domain.Item{plan}, nil
			}
			if err := sendMail(c.Ctx(), cred, rcpt, subject, text, html, files); err != nil {
				return nil, err
			}
			sent := domain.Item{"sent": true, "to": rcpt, "subject": subject}
			if len(files) > 0 {
				sent["attachments"] = fileNames(files)
			}
			return []domain.Item{sent}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

// attachment is a file that goes with a message.
type attachment struct {
	name, mimeType string
	data           []byte
}

func fileNames(files []attachment) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.name
	}
	return out
}

// attached reads the files of an item that go with its message. A message that
// speaks of a file and goes without it is worse than none: a field with no
// file in it is an error.
func attached(c nodes.Context, it domain.Item) ([]attachment, error) {
	fields, _ := c.Raw("attachments").(string)
	var out []attachment
	total := 0
	for _, field := range strings.Split(fields, ",") {
		if field = strings.TrimSpace(field); field == "" {
			continue
		}
		v := core.GetPath(it, field)
		list, many := v.([]any)
		if !many {
			list = []any{v}
		}
		for _, one := range list {
			data, name, mimeType, err := core.ReadFile(one)
			if err != nil {
				return nil, fmt.Errorf("there is no file to attach in the field %q (%w): make it in a step before this one, with Make a file", field, err)
			}
			if total += len(data); total > core.FileMaxBytes {
				return nil, fmt.Errorf("the files to attach are larger than %d MB together", core.FileMaxBytes>>20)
			}
			if name == "" {
				name = "file"
			}
			if kind, params, err := mime.ParseMediaType(mimeType); err != nil || mime.FormatMediaType(kind, params) == "" {
				mimeType = "application/octet-stream"
			} else {
				mimeType = mime.FormatMediaType(kind, params)
			}
			out = append(out, attachment{name, mimeType, data})
		}
	}
	return out, nil
}

// message writes an e-mail: its text and its HTML as two ways to read the same
// thing, and the files after them.
func message(from string, to []string, subject, text, html string, files []attachment) string {
	mark := strconv.FormatInt(time.Now().UnixNano(), 36)
	body, all := "capivaraflow-"+mark, "capivaraflow-files-"+mark
	var b strings.Builder
	fmt.Fprintf(&b, "Date: %s\r\nFrom: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\n", time.Now().Format(time.RFC1123Z), from, strings.Join(to, ", "),
		mime.BEncoding.Encode("UTF-8", subject))
	if len(files) > 0 {
		fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=%s\r\n\r\n--%s\r\n", all, all)
	}
	fmt.Fprintf(&b, "Content-Type: multipart/alternative; boundary=%s\r\n\r\n", body)
	if text != "" || html == "" {
		fmt.Fprintf(&b, "--%s\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n", body, text)
	}
	if html != "" {
		fmt.Fprintf(&b, "--%s\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n%s\r\n", body, html)
	}
	fmt.Fprintf(&b, "--%s--\r\n", body)
	if len(files) == 0 {
		return b.String()
	}
	for _, f := range files {
		fmt.Fprintf(&b, "--%s\r\nContent-Type: %s\r\nContent-Transfer-Encoding: base64\r\nContent-Disposition: %s\r\n\r\n", all, f.mimeType,
			mime.FormatMediaType("attachment", map[string]string{"filename": f.name}))
		for s := base64.StdEncoding.EncodeToString(f.data); s != ""; {
			line := s[:min(76, len(s))]
			b.WriteString(line + "\r\n")
			s = s[len(line):]
		}
	}
	fmt.Fprintf(&b, "--%s--\r\n", all)
	return b.String()
}

// smtpPort is the port of an SMTP connection: the one it names, or the usual
// one for its security.
func smtpPort(cred map[string]any) string {
	if n, _ := strconv.Atoi(credString(cred, "port")); n > 0 {
		return strconv.Itoa(n)
	}
	if credString(cred, "security") == "tls" {
		return "465"
	}
	return "587"
}

// openMail connects to the server of an SMTP connection and signs in.
func openMail(ctx context.Context, cred map[string]any) (*smtp.Client, error) {
	host := credString(cred, "host")
	conn, err := netguard.DialTimeout(20*time.Second)(ctx, "tcp", net.JoinHostPort(host, smtpPort(cred)))
	if err != nil {
		return nil, err
	}
	if credString(cred, "security") == "tls" {
		tc := tls.Client(conn, &tls.Config{ServerName: host})
		if err := tc.HandshakeContext(ctx); err != nil {
			conn.Close()
			return nil, err
		}
		conn = tc
	}
	if until, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(until) // a server that takes the call and says nothing
	}
	cl, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return nil, err
	}
	// Saved without a choice, it is encrypted when the server offers to.
	offers, _ := cl.Extension("STARTTLS")
	if sec := credString(cred, "security"); sec == "starttls" || sec == "" && offers {
		if err := cl.StartTLS(&tls.Config{ServerName: host}); err != nil {
			cl.Close()
			return nil, err
		}
	}
	if u := credString(cred, "username"); u != "" {
		if err := cl.Auth(smtp.PlainAuth("", u, credString(cred, "password"), host)); err != nil {
			cl.Close()
			return nil, err
		}
	}
	return cl, nil
}

func sendMail(ctx context.Context, cred map[string]any, to []string, subject, text, html string, files []attachment) error {
	from := credString(cred, "from")
	cl, err := openMail(ctx, cred)
	if err != nil {
		return err
	}
	defer cl.Close()
	if err := cl.Mail(from); err != nil {
		return err
	}
	for _, r := range to {
		if err := cl.Rcpt(r); err != nil {
			return err
		}
	}
	w, err := cl.Data()
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, message(from, to, subject, text, html, files)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return cl.Quit()
}
