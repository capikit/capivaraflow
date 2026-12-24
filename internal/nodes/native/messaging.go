package native

import (
	"capivaraflow/internal/netguard"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

func emailSend() nodes.Node {
	return define(nodes.Descriptor{
		Type: "email.send", DisplayName: "Send e-mail", Category: "communication", Icon: "mail", Risk: nodes.RiskWrite,
		Description: "Sends an e-mail through SMTP.",
		Credentials: []string{"smtp"},
		Params: []nodes.ParamSpec{
			{Name: "to", Label: "To", Type: nodes.TString, Required: true, Description: "Comma-separated addresses."},
			{Name: "subject", Label: "Subject", Type: nodes.TString, Required: true},
			{Name: "text", Label: "Text body", Type: nodes.TString, Multiline: true},
			{Name: "html", Label: "HTML body", Type: nodes.TString, Multiline: true},
		},
	}, func(c nodes.Context) (nodes.Result, error) {
		_, cred, err := c.Credential()
		if err != nil || cred == nil {
			return nil, errors.New("select an SMTP credential for this node")
		}
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			to, _ := c.String("to", i)
			subject, _ := c.String("subject", i)
			text, _ := c.String("text", i)
			html, _ := c.String("html", i)
			var rcpt []string
			for _, a := range strings.Split(to, ",") {
				if a = strings.TrimSpace(a); a != "" {
					rcpt = append(rcpt, a)
				}
			}
			if len(rcpt) == 0 {
				return nil, errors.New("no recipients")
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

func sendMail(ctx context.Context, cred map[string]any, to []string, subject, text, html string) error {
	host := credString(cred, "host")
	port, _ := strconv.Atoi(credString(cred, "port"))
	if port == 0 {
		port = 587
	}
	from := credString(cred, "from")
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	var conn net.Conn
	var err error
	conn, err = netguard.DialTimeout(20*time.Second)(ctx, "tcp", addr)
	if err == nil && credString(cred, "security") == "tls" {
		tc := tls.Client(conn, &tls.Config{ServerName: host})
		if err = tc.HandshakeContext(ctx); err != nil {
			conn.Close()
		}
		conn = tc
	}
	if err != nil {
		return err
	}
	cl, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer cl.Close()
	if credString(cred, "security") == "starttls" {
		if err := cl.StartTLS(&tls.Config{ServerName: host}); err != nil {
			return err
		}
	}
	if u := credString(cred, "username"); u != "" {
		if err := cl.Auth(smtp.PlainAuth("", u, credString(cred, "password"), host)); err != nil {
			return err
		}
	}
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
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: =?UTF-8?B?%s?=\r\nMIME-Version: 1.0\r\n", from, strings.Join(to, ", "),
		base64.StdEncoding.EncodeToString([]byte(subject)))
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
