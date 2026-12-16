package native

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The HTTP step opens its connections through the step's dialer, so a URL
// whose host is an application's name reaches that application.
func TestDialTransportUsesStepDialer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello from "+r.Host)
	}))
	defer srv.Close()
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	var asked string
	dial := func(ctx context.Context, addr string) (net.Conn, error) {
		asked = addr
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}
	res, err := (&http.Client{Transport: dialTransport(dial)}).Get("http://myapp:8080/health")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if asked != "myapp:8080" || string(body) != "hello from myapp:8080" {
		t.Errorf("dialled %q, got %q", asked, body)
	}
}
