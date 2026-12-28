package native

import (
	"context"
	"crypto/tls"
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
		},
		AgentHints: `Sends one message per input item: join a list into one item first (core.aggregate, or table.query with output "list"). A check run sends nothing, needs no connection and returns the message as it would go. Example: {"to":"team@example.com","subject":"{{ $json.count }} new orders","text":"{{ $json.rows.map(r => r.customer + ": " + r.total).join(\"\\n\") }}"}. Outputs {"sent", "to", "subject"}, not the item it received: read earlier data with {{ $("Step").item.json.x }}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		_, cred, err := c.Credential()
		if !c.Check() && (err != nil || cred == nil) {
			return nil, errors.New("select an SMTP credential for this node")
		}
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			var say [4]string
			for at, name := range []string{"to", "subject", "text", "html"} {
				if say[at], err = c.String(name, i); err != nil {
					return nil, err
				}
			}
			to, subject, text, html := say[0], say[1], say[2], say[3]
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
				return []domain.Item{{"changed": true, "action": "send an e-mail", "name": strings.Join(rcpt, ", "), "detail": subject,
					"sent": false, "to": rcpt, "subject": subject, "text": text, "html": html}}, nil
			}
			if err := sendMail(c.Ctx(), cred, rcpt, subject, text, html); err != nil {
				return nil, err
			}
			return []domain.Item{{"sent": true, "to": rcpt, "subject": subject}}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

// openMail connects to the server of an SMTP connection and signs in.
func openMail(ctx context.Context, cred map[string]any) (*smtp.Client, error) {
	host := credString(cred, "host")
	port, _ := strconv.Atoi(credString(cred, "port"))
	if port == 0 {
		port = 587
	}
	conn, err := netguard.DialTimeout(20*time.Second)(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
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

func sendMail(ctx context.Context, cred map[string]any, to []string, subject, text, html string) error {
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
	boundary := "capivaraflow-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	var b strings.Builder
	fmt.Fprintf(&b, "Date: %s\r\nFrom: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\n", time.Now().Format(time.RFC1123Z), from, strings.Join(to, ", "),
		mime.BEncoding.Encode("UTF-8", subject))
	fmt.Fprintf(&b, "Content-Type: multipart/alternative; boundary=%s\r\n\r\n", boundary)
	if text != "" || html == "" {
		fmt.Fprintf(&b, "--%s\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n", boundary, text)
	}
	if html != "" {
		fmt.Fprintf(&b, "--%s\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n%s\r\n", boundary, html)
	}
	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	if _, err := io.WriteString(w, b.String()); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return cl.Quit()
}
