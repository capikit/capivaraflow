package dnscert

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/acme/autocert"
)

// fakeProvider records what capivaraflow writes at the DNS service.
type fakeProvider struct {
	mu      sync.Mutex
	ip, txt string
	log     []string
	refuse  bool
}

func (p *fakeProvider) SetAddress(_ context.Context, ip string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.refuse {
		return errors.New("refused: check the name and the token")
	}
	p.ip = ip
	p.log = append(p.log, "A "+ip)
	return nil
}
func (p *fakeProvider) SetTXT(_ context.Context, v string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.txt = v
	p.log = append(p.log, "TXT")
	return nil
}
func (p *fakeProvider) ClearTXT(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.txt = ""
	p.log = append(p.log, "clear")
	return nil
}
func (p *fakeProvider) current() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.txt
}

// fakeCA is a tiny ACME server whose orders need a DNS challenge per name:
// a challenge is accepted only while the provider holds a TXT value, and
// each authorization must see a different one.
type fakeCA struct {
	srv    *httptest.Server
	dns    *fakeProvider
	caKey  *ecdsa.PrivateKey
	caCert *x509.Certificate
	mu     sync.Mutex
	valid  map[string]bool
	seen   map[string]bool
	issued []byte
	orders int
}

func newFakeCA(t *testing.T, dns *fakeProvider) *fakeCA {
	t.Helper()
	f := &fakeCA{dns: dns, valid: map[string]bool{}, seen: map[string]bool{}}
	f.caKey, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Fake Test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &f.caKey.PublicKey, f.caKey)
	if err != nil {
		t.Fatal(err)
	}
	f.caCert, _ = x509.ParseCertificate(der)
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeCA) serve(w http.ResponseWriter, r *http.Request) {
	base := f.srv.URL
	w.Header().Set("Replay-Nonce", base64.RawURLEncoding.EncodeToString([]byte(time.Now().String())))
	payload := func() []byte {
		var jws struct{ Payload string }
		_ = json.NewDecoder(r.Body).Decode(&jws)
		b, _ := base64.RawURLEncoding.DecodeString(jws.Payload)
		return b
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	orderJSON := func() string {
		status := "pending"
		if f.valid["1"] && f.valid["2"] {
			status = "ready"
		}
		return `{"status":"` + status + `","authorizations":["` + base + `/authz/1","` + base + `/authz/2"],"finalize":"` + base + `/finalize"}`
	}
	p := r.URL.Path
	switch {
	case p == "/dir":
		_ = json.NewEncoder(w).Encode(map[string]string{"newNonce": base + "/nonce", "newAccount": base + "/acct", "newOrder": base + "/order"})
	case p == "/nonce":
	case p == "/acct":
		w.Header().Set("Location", base+"/acct/1")
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"status":"valid"}`)
	case p == "/order":
		f.orders++
		f.valid = map[string]bool{}
		w.Header().Set("Location", base+"/order/1")
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, orderJSON())
	case p == "/order/1":
		io.WriteString(w, orderJSON())
	case strings.HasPrefix(p, "/authz/"):
		id := strings.TrimPrefix(p, "/authz/")
		status := "pending"
		if f.valid[id] {
			status = "valid"
		}
		fmt.Fprintf(w, `{"status":%q,"identifier":{"type":"dns","value":"home.example.org"},"wildcard":%t,"challenges":[{"type":"http-01","url":"%s/x","token":"h"},{"type":"dns-01","url":"%s/chal/%s","token":"tok%s","status":%q}]}`,
			status, id == "2", base, base, id, id, status)
	case strings.HasPrefix(p, "/chal/"):
		id := strings.TrimPrefix(p, "/chal/")
		txt := f.dns.current()
		if txt == "" || f.seen[txt] {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"type":"urn:ietf:params:acme:error:dns","detail":"no fresh TXT record"}`)
			return
		}
		f.seen[txt], f.valid[id] = true, true
		fmt.Fprintf(w, `{"type":"dns-01","url":"%s/chal/%s","token":"tok%s","status":"valid"}`, base, id, id)
	case p == "/finalize":
		var req struct{ CSR string }
		_ = json.Unmarshal(payload(), &req)
		der, _ := base64.RawURLEncoding.DecodeString(req.CSR)
		csr, err := x509.ParseCertificateRequest(der)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		leaf := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: csr.DNSNames[0]},
			DNSNames: csr.DNSNames, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(90 * 24 * time.Hour),
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
		ld, err := x509.CreateCertificate(rand.Reader, leaf, f.caCert, csr.PublicKey, f.caKey)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		f.issued = append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ld}),
			pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.caCert.Raw})...)
		w.Header().Set("Location", base+"/order/1")
		io.WriteString(w, `{"status":"valid","certificate":"`+base+`/cert"}`)
	case p == "/cert":
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		w.Write(f.issued)
	default:
		http.NotFound(w, r)
	}
}

type memCache struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (c *memCache) Get(_ context.Context, k string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.m[k]; ok {
		return v, nil
	}
	return nil, autocert.ErrCacheMiss
}
func (c *memCache) Put(_ context.Context, k string, v []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[k] = v
	return nil
}
func (c *memCache) Delete(_ context.Context, k string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, k)
	return nil
}

func testManager(t *testing.T, dns *fakeProvider, cache *memCache) (*Manager, *fakeCA, *[]*Settings) {
	ca := newFakeCA(t, dns)
	var saved []*Settings
	m := &Manager{Cache: cache, Directory: ca.srv.URL + "/dir", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Persist:    func(_ context.Context, s *Settings) error { saved = append(saved, s); return nil },
		provider:   func(Settings) (Provider, error) { return dns, nil },
		propagated: func(context.Context, string, string) error { return nil },
		localIP:    func() (string, error) { return "192.168.0.50", nil },
		resolve:    func(context.Context, string) ([]string, error) { return []string{"192.168.0.50"}, nil },
	}
	return m, ca, &saved
}

func TestIssueThroughDNS(t *testing.T) {
	ctx := context.Background()
	dns, cache := &fakeProvider{}, &memCache{m: map[string][]byte{}}
	m, ca, saved := testManager(t, dns, cache)
	if err := m.Configure(ctx, Settings{Provider: DuckDNS, Domain: "Home.Example", Token: "x"}); err == nil {
		t.Fatal("a dotted DuckDNS name was accepted")
	}
	if err := m.Configure(ctx, Settings{Provider: DuckDNS, Domain: "my-home", Token: " secret "}); err != nil {
		t.Fatal(err)
	}
	if len(*saved) != 1 || (*saved)[0].Domain != "my-home.duckdns.org" || (*saved)[0].Token != "secret" || dns.ip != "192.168.0.50" {
		t.Fatalf("saved %+v, address %q", *saved, dns.ip)
	}
	if st := m.Status(); st.State != "pending" || !st.AutoIP || st.IP != "192.168.0.50" {
		t.Fatalf("status before: %+v", st)
	}
	if _, err := m.GetCertificate(&tls.ClientHelloInfo{ServerName: "my-home.duckdns.org"}); err == nil {
		t.Fatal("a certificate before one was issued")
	}
	m.pass(ctx)
	st := m.Status()
	if st.State != "issued" || st.Issuer != "Fake Test CA" || st.Resolves == nil || !*st.Resolves {
		t.Fatalf("status after: %+v", st)
	}
	// Both names were proved one after the other, each with its own value,
	// and the record was removed after each.
	if got := strings.Join(dns.log, ","); got != "A 192.168.0.50,TXT,clear,TXT,clear" {
		t.Fatalf("DNS changes: %s", got)
	}
	for _, name := range []string{"my-home.duckdns.org", "shop.my-home.duckdns.org"} {
		c, err := m.GetCertificate(&tls.ClientHelloInfo{ServerName: name})
		if err != nil || c.Leaf.VerifyHostname(name) != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"a.b.my-home.duckdns.org", "other.duckdns.org", "xmy-home.duckdns.org"} {
		if m.Covers(name) {
			t.Fatalf("%s is covered", name)
		}
	}
	// Nothing is requested again while the certificate is fresh.
	m.pass(ctx)
	if ca.orders != 1 {
		t.Fatalf("orders: %d", ca.orders)
	}
	// A restart finds the certificate in the cache.
	m2, _, _ := testManager(t, dns, cache)
	m2.Load(ctx, &Settings{Provider: DuckDNS, Domain: "my-home.duckdns.org", Token: "secret"})
	if !m2.Ready() {
		t.Fatal("the stored certificate was not loaded")
	}
	// An empty token keeps the saved one; turning it off forgets everything.
	if err := m.Configure(ctx, Settings{Provider: DuckDNS, Domain: "my-home", IP: "10.0.0.7"}); err != nil {
		t.Fatal(err)
	}
	if last := (*saved)[len(*saved)-1]; last.Token != "secret" || last.IP != "10.0.0.7" || dns.ip != "10.0.0.7" || !m.Ready() {
		t.Fatalf("after the address change: %+v, ready %v", last, m.Ready())
	}
	if err := m.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if (*saved)[len(*saved)-1] != nil || m.Ready() || m.Covers("my-home.duckdns.org") || m.Status().State != "off" {
		t.Fatal("still on after Disable")
	}
	if _, err := cache.Get(ctx, certCacheKey("my-home.duckdns.org")); err == nil {
		t.Fatal("the certificate was kept")
	}
}

func TestConfigureRefusedSavesNothing(t *testing.T) {
	dns := &fakeProvider{refuse: true}
	m, _, saved := testManager(t, dns, &memCache{m: map[string][]byte{}})
	err := m.Configure(context.Background(), Settings{Provider: DeSEC, Domain: "my-home", Token: "bad"})
	if err == nil || len(*saved) != 0 || m.Domain() != "" {
		t.Fatalf("err %v, saved %d", err, len(*saved))
	}
	if err := m.Configure(context.Background(), Settings{Provider: DuckDNS, Domain: "my-home"}); err == nil {
		t.Fatal("no token was accepted")
	}
}

func TestFailureBacksOff(t *testing.T) {
	ctx := context.Background()
	dns := &fakeProvider{}
	m, ca, _ := testManager(t, dns, &memCache{m: map[string][]byte{}})
	// The record never reaches the CA: SetTXT is undone before it looks.
	m.propagated = func(context.Context, string, string) error { return dns.ClearTXT(ctx) }
	if err := m.Configure(ctx, Settings{Provider: DeSEC, Domain: "my-home", Token: "x"}); err != nil {
		t.Fatal(err)
	}
	m.pass(ctx)
	st := m.Status()
	if st.State != "error" || st.NextTry == nil || !strings.Contains(st.Error, "TXT") || st.Domain != "my-home.dedyn.io" {
		t.Fatalf("status: %+v", st)
	}
	m.pass(ctx)
	if ca.orders != 1 {
		t.Fatalf("retried at once: %d orders", ca.orders)
	}
	if err := m.Renew(); err != nil {
		t.Fatal(err)
	}
	m.propagated = func(context.Context, string, string) error { return nil }
	m.pass(ctx)
	if st := m.Status(); st.State != "issued" || st.Error != "" {
		t.Fatalf("after renew: %+v", st)
	}
}

func TestProviders(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery+" "+r.Header.Get("Authorization")+" "+string(body))
		if strings.Contains(r.URL.RawQuery, "token=bad") {
			io.WriteString(w, "KO")
			return
		}
		if r.Header.Get("Authorization") == "Token bad" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		io.WriteString(w, "OK")
	}))
	defer srv.Close()
	ctx := context.Background()
	d := &duckDNS{base: srv.URL, name: "my-home", token: "tk", c: srv.Client()}
	if err := errors.Join(d.SetAddress(ctx, "10.0.0.2"), d.SetTXT(ctx, "val"), d.ClearTXT(ctx)); err != nil {
		t.Fatal(err)
	}
	if got[0] != "GET /update?domains=my-home&ip=10.0.0.2&token=tk  " || !strings.Contains(got[1], "txt=val") || !strings.Contains(got[2], "clear=true") {
		t.Fatalf("DuckDNS requests: %q", got)
	}
	d.token = "bad"
	if err := d.SetAddress(ctx, "10.0.0.2"); err == nil || strings.Contains(err.Error(), "bad") {
		t.Fatalf("a refused token: %v", err)
	}
	// A request that fails never shows the address, which holds the token.
	d.base, d.token = "http://127.0.0.1:1", "s3cret"
	if err := d.SetAddress(ctx, "10.0.0.2"); err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("network error: %v", err)
	}
	got = nil
	s := &deSEC{base: srv.URL, zone: "my-home.dedyn.io", token: "tk", c: srv.Client()}
	if err := errors.Join(s.SetAddress(ctx, "10.0.0.2"), s.SetTXT(ctx, "val"), s.ClearTXT(ctx)); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got[0], "PUT /api/v1/domains/my-home.dedyn.io/rrsets/? Token tk ") || !strings.Contains(got[0], `"subname":"*"`) ||
		!strings.Contains(got[1], `"records":["\"val\""]`) || !strings.Contains(got[2], `"records":[]`) {
		t.Fatalf("deSEC requests: %q", got)
	}
	s.token = "bad"
	if err := s.SetAddress(ctx, "10.0.0.2"); err == nil || !strings.Contains(err.Error(), "token") {
		t.Fatalf("a refused token: %v", err)
	}
}
