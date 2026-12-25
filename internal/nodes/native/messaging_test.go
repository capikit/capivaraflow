package native

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/mail"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/netguard"
)

// mailServer accepts one message and hands over what it was given.
func mailServer(t *testing.T) (host, port string, got chan string) {
	t.Helper()
	t.Cleanup(netguard.Swap(netguard.Config{Allow: []string{"127.0.0.0/8"}}))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got = make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		var all strings.Builder
		in := bufio.NewReader(c)
		io.WriteString(c, "220 ready\r\n")
		for data := false; ; {
			line, err := in.ReadString('\n')
			if err != nil {
				return
			}
			all.WriteString(line)
			switch {
			case data && line == ".\r\n":
				data = false
				got <- all.String()
				io.WriteString(c, "250 taken\r\n")
			case data:
			case strings.HasPrefix(line, "EHLO"):
				io.WriteString(c, "250 hello\r\n")
			case strings.HasPrefix(line, "DATA"):
				data = true
				io.WriteString(c, "354 go on\r\n")
			case strings.HasPrefix(line, "QUIT"):
				io.WriteString(c, "221 bye\r\n")
				return
			default:
				io.WriteString(c, "250 ok\r\n")
			}
		}
	}()
	host, port, _ = net.SplitHostPort(l.Addr().String())
	return host, port, got
}

// mailCtx is the context of an e-mail step, in a check run or not.
type mailCtx struct {
	httpCtx
	check bool
	fails error // what every expression ends with
}

func (c mailCtx) Check() bool { return c.check }

func (c mailCtx) String(name string, i int) (string, error) {
	if c.fails != nil {
		return "", c.fails
	}
	return c.httpCtx.String(name, i)
}

func mailStep(cred map[string]any, params map[string]any) mailCtx {
	return mailCtx{httpCtx: httpCtx{fakeCtx: &fakeCtx{desc: emailSend().Descriptor(), params: params, in: []domain.Item{{"n": 3}}}, credType: "smtp", cred: cred}}
}

func TestEmailGoesOut(t *testing.T) {
	host, port, got := mailServer(t)
	c := mailStep(map[string]any{"host": host, "port": port, "from": "shop@example.com"},
		map[string]any{"to": "ana@example.com, , bia@example.com", "subject": "{{ $json.n }} pedidos à espera\nBcc: eva@example.com", "text": "Olá", "html": "<b>Olá</b>"})
	res, err := emailSend().Execute(c)
	if err != nil {
		t.Fatal(err)
	}
	if out := res["main"][0]; out["sent"] != true || len(out["to"].([]string)) != 2 {
		t.Errorf("%v", out)
	}
	raw := <-got
	if !strings.Contains(raw, "RCPT TO:<ana@example.com>") || !strings.Contains(raw, "RCPT TO:<bia@example.com>") || strings.Contains(raw, "\r\nBcc:") {
		t.Errorf("sent:\n%s", raw)
	}
	_, data, _ := strings.Cut(raw, "DATA\r\n")
	m, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if when, err := m.Header.Date(); err != nil || when.IsZero() {
		t.Errorf("date: %v %v", when, err)
	}
	if subject := m.Header.Get("Subject"); !strings.HasPrefix(subject, "=?UTF-8?") {
		t.Errorf("subject: %q", subject)
	}
	body, _ := io.ReadAll(m.Body)
	if !strings.Contains(string(body), "text/plain; charset=UTF-8\r\n\r\nOlá") || !strings.Contains(string(body), "<b>Olá</b>") {
		t.Errorf("body:\n%s", body)
	}
}

// A check run needs no connection, sends nothing and shows the message; a
// broken expression is an error in both kinds of run, never an empty text.
func TestEmailInACheckRun(t *testing.T) {
	params := map[string]any{"to": "ana@example.com", "subject": "{{ $json.n }} pedidos", "text": "Olá"}
	c := mailStep(nil, params)
	if _, err := emailSend().Execute(c); err == nil || !strings.Contains(err.Error(), "select an SMTP credential") {
		t.Errorf("for real, without a connection: %v", err)
	}
	c.check = true
	res, err := emailSend().Execute(c)
	if err != nil {
		t.Fatal(err)
	}
	out := res["main"][0]
	for k, want := range map[string]any{"changed": true, "action": "send an e-mail", "name": "ana@example.com", "detail": "3 pedidos", "sent": false, "text": "Olá"} {
		if out[k] != want {
			t.Errorf("%s = %v", k, out[k])
		}
	}
	c.fails = errors.New("rows is not defined")
	if _, err := emailSend().Execute(c); err == nil || !strings.Contains(err.Error(), "rows is not defined") {
		t.Errorf("a broken expression: %v", err)
	}
	c.fails = nil
	c.params["to"] = " , "
	if _, err := emailSend().Execute(c); err == nil || !strings.Contains(err.Error(), "no recipients") {
		t.Errorf("nobody to send to: %v", err)
	}
}
