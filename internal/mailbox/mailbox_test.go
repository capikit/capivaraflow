package mailbox

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/backend/memory"
	"github.com/emersion/go-imap/server"
)

// serve runs an in-memory IMAP server (user "username", password
// "password", one message in INBOX) and returns its account and the folder
// to add messages to.
func serve(t *testing.T) (Account, func(raw string)) {
	t.Helper()
	be := memory.New()
	s := server.New(be)
	s.AllowInsecureAuth = true
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = s.Serve(l) }()
	t.Cleanup(func() { _ = s.Close() })
	user, _ := be.Login(nil, "username", "password")
	box, _ := user.GetMailbox("INBOX")
	add := func(raw string) {
		if err := box.CreateMessage(nil, time.Now(), strings.NewReader(strings.ReplaceAll(raw, "\n", "\r\n"))); err != nil {
			t.Fatal(err)
		}
	}
	addr := l.Addr().(*net.TCPAddr)
	return Account{Host: "127.0.0.1", Port: addr.Port, User: "username", Password: "password", Security: "none"}, add
}

const order = `From: =?UTF-8?B?Sm/Do28gU2lsdmE=?= <joao@example.test>
To: shop@example.test, Other <other@example.test>
Subject: =?UTF-8?Q?Pedido_n=C2=BA_7?=
Date: Mon, 04 Jan 2027 10:00:00 -0300
Message-ID: <order-7@example.test>
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary=b1

--b1
Content-Type: multipart/alternative; boundary=b2

--b2
Content-Type: text/plain; charset=iso-8859-1
Content-Transfer-Encoding: quoted-printable

Ol=E1, quero 2 caf=E9s.
--b2
Content-Type: text/html; charset=utf-8

<p>Olá, quero 2 cafés.</p>
--b2--
--b1
Content-Type: application/pdf
Content-Disposition: attachment; filename="pedido.pdf"
Content-Transfer-Encoding: base64

JVBERi0xLjQK
--b1--
`

func TestReadMessages(t *testing.T) {
	acc, add := serve(t)
	ctx := context.Background()

	// The server starts with one message; ours is the second.
	add(order)
	res, err := Read(ctx, acc, Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Messages) != 2 || res.LastUID == 0 || res.Validity == 0 {
		t.Fatalf("messages %d, last %d, validity %d", len(res.Messages), res.LastUID, res.Validity)
	}
	m := res.Messages[1]
	want := map[string]any{"subject": "Pedido nº 7", "from": "João Silva <joao@example.test>", "fromAddress": "joao@example.test",
		"text": "Olá, quero 2 cafés.", "html": "<p>Olá, quero 2 cafés.</p>", "date": "2027-01-04T13:00:00Z", "id": "order-7@example.test", "folder": "INBOX"}
	for k, v := range want {
		if got, _ := m[k].(string); strings.TrimSpace(got) != v {
			t.Errorf("%s = %q, want %q", k, m[k], v)
		}
	}
	if to, _ := m["to"].([]any); len(to) != 2 || to[1] != "other@example.test" {
		t.Errorf("to = %v", m["to"])
	}
	files, _ := m["attachments"].([]any)
	if len(files) != 1 || files[0].(map[string]any)["name"] != "pedido.pdf" || files[0].(map[string]any)["type"] != "application/pdf" {
		t.Errorf("attachments = %v", m["attachments"])
	}

	// Only what arrived after a known message; nothing when there is none.
	last := res.LastUID
	if res, err = Read(ctx, acc, Query{AfterUID: last}); err != nil || len(res.Messages) != 0 {
		t.Fatalf("after the last: %d %v", len(res.Messages), err)
	}
	add(strings.Replace(order, "order-7@", "order-8@", 1))
	if res, err = Read(ctx, acc, Query{AfterUID: last}); err != nil || len(res.Messages) != 1 || res.Messages[0]["id"] != "order-8@example.test" {
		t.Fatalf("the new one: %v %v", res.Messages, err)
	}

	// Reading does not mark as read unless asked to (the server's own first
	// message starts as read).
	if res, err = Read(ctx, acc, Query{Unread: true}); err != nil || len(res.Messages) != 2 {
		t.Fatalf("unread before: %d %v", len(res.Messages), err)
	}
	if _, err = Read(ctx, acc, Query{Unread: true, MarkRead: true, Limit: 1}); err != nil {
		t.Fatal(err)
	}
	if res, err = Read(ctx, acc, Query{Unread: true}); err != nil || len(res.Messages) != 1 {
		t.Fatalf("unread after marking one: %d %v", len(res.Messages), err)
	}
}

func TestSignInRefused(t *testing.T) {
	acc, _ := serve(t)
	acc.Password = "wrong"
	if _, err := Read(context.Background(), acc, Query{}); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("err = %v", err)
	}
	if _, err := Read(context.Background(), acc, Query{Folder: "Nope"}); err == nil {
		t.Fatal("a missing folder passed")
	}
}

// The port left empty is the usual one for the security chosen.
func TestThePortLeftEmpty(t *testing.T) {
	for _, c := range []struct {
		security string
		port     int
		want     int
	}{{"", 0, 993}, {"TLS", 0, 993}, {"starttls", 0, 143}, {"none", 0, 143}, {"starttls", 1143, 1143}} {
		if got := (Account{Security: c.security, Port: c.port}).port(); got != c.want {
			t.Errorf("%q with port %d: %d, want %d", c.security, c.port, got, c.want)
		}
	}
}
