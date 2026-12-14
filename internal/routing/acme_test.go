package routing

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
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/acme/autocert"
)

// fakeCA is a tiny ACME server for tests: every order is already authorized
// (status ready), so no challenge is needed, and finalize signs the CSR with
// a throwaway CA. Nothing leaves the machine.
type fakeCA struct {
	srv      *httptest.Server
	requests atomic.Int32
	orders   atomic.Int32
	fail     bool // answer new orders with an error
	caKey    *ecdsa.PrivateKey
	caCert   *x509.Certificate
	mu       sync.Mutex
	issued   []byte
}

func newFakeCA(t *testing.T, fail bool) *fakeCA {
	t.Helper()
	f := &fakeCA{fail: fail}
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
	f.requests.Add(1)
	base := f.srv.URL
	w.Header().Set("Replay-Nonce", base64.RawURLEncoding.EncodeToString([]byte(time.Now().String())))
	payload := func() []byte {
		var jws struct{ Payload string }
		_ = json.NewDecoder(r.Body).Decode(&jws)
		b, _ := base64.RawURLEncoding.DecodeString(jws.Payload)
		return b
	}
	switch r.URL.Path {
	case "/dir":
		_ = json.NewEncoder(w).Encode(map[string]string{"newNonce": base + "/nonce", "newAccount": base + "/acct", "newOrder": base + "/order"})
	case "/nonce":
		w.WriteHeader(http.StatusOK)
	case "/acct":
		w.Header().Set("Location", base+"/acct/1")
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"status":"valid"}`)
	case "/order":
		f.orders.Add(1)
		if f.fail {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"type":"urn:ietf:params:acme:error:rejectedIdentifier","detail":"the test CA refuses this name"}`)
			return
		}
		w.Header().Set("Location", base+"/order/1")
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"status":"ready","authorizations":[],"finalize":"`+base+`/finalize"}`)
	case "/finalize":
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
		f.mu.Lock()
		f.issued = append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ld}),
			pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.caCert.Raw})...)
		f.mu.Unlock()
		w.Header().Set("Location", base+"/order/1")
		io.WriteString(w, `{"status":"valid","certificate":"`+base+`/cert"}`)
	case "/cert":
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		w.Write(f.issued)
	default:
		http.NotFound(w, r)
	}
}

// memCache is an in-memory autocert.Cache.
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
	if c.m == nil {
		c.m = map[string][]byte{}
	}
	c.m[k] = v
	return nil
}

func (c *memCache) Delete(_ context.Context, k string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, k)
	return nil
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func ecdsaHello(name string) *tls.ClientHelloInfo {
	return &tls.ClientHelloInfo{ServerName: name, CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256}}
}

func TestCertsIssueOnlyForAllowedHosts(t *testing.T) {
	ca := newFakeCA(t, false)
	cache := &memCache{}
	c := NewCerts(ACMEConfig{Directory: ca.srv.URL + "/dir", Cache: cache, Log: quietLog(), HTTPClient: ca.srv.Client()})
	c.SetHosts([]string{"Shop.Example.com."})

	if _, err := c.GetCertificate(ecdsaHello("evil.example.com")); err == nil {
		t.Fatal("a host without a route must get no certificate")
	}
	if n := ca.requests.Load(); n != 0 {
		t.Fatalf("the CA was contacted %d times for a host without a route", n)
	}
	if st, _ := c.Status("shop.example.com"); st.State != "pending" {
		t.Fatalf("before issuing: %+v", st)
	}

	c.pass() // the background request, ahead of the first visitor
	st, ok := c.Status("shop.example.com")
	if !ok || st.State != "issued" || st.Issuer != "Fake Test CA" || st.NotAfter == nil || st.NotAfter.Before(time.Now().Add(80*24*time.Hour)) {
		t.Fatalf("after issuing: %+v", st)
	}
	cert, err := c.GetCertificate(ecdsaHello("shop.example.com"))
	if err != nil || cert.Leaf.VerifyHostname("shop.example.com") != nil {
		t.Fatalf("handshake: %v", err)
	}
	if ca.orders.Load() != 1 {
		t.Fatalf("orders: %d, want 1 (the second handshake uses the cached certificate)", ca.orders.Load())
	}
	if _, err := cache.Get(context.Background(), "shop.example.com"); err != nil {
		t.Fatalf("the certificate should be cached: %v", err)
	}

	// A host taken off the list loses its policy, even with a cached certificate.
	c.SetHosts(nil)
	if _, err := c.GetCertificate(ecdsaHello("shop.example.com")); err == nil {
		t.Fatal("a removed host must get no certificate")
	}
}

func TestCertsBackOffAfterFailure(t *testing.T) {
	ca := newFakeCA(t, true)
	c := NewCerts(ACMEConfig{Directory: ca.srv.URL + "/dir", Cache: &memCache{}, Log: quietLog(), HTTPClient: ca.srv.Client()})
	c.SetHosts([]string{"shop.example.com"})
	c.pass()
	st, _ := c.Status("shop.example.com")
	if st.State != "error" || !strings.Contains(st.Error, "refuses") || st.NextTry == nil || time.Until(*st.NextTry) < 4*time.Minute {
		t.Fatalf("status after a failure: %+v", st)
	}
	orders := ca.orders.Load()
	// Visitors during the back-off do not hit the CA again.
	for range 3 {
		if _, err := c.GetCertificate(ecdsaHello("shop.example.com")); err == nil {
			t.Fatal("expected the remembered error")
		}
	}
	if ca.orders.Load() != orders {
		t.Fatalf("the CA was asked again during the back-off: %d orders", ca.orders.Load())
	}
	// The delay doubles.
	c.mu.Lock()
	c.status["shop.example.com"].next = time.Time{}
	c.mu.Unlock()
	c.pass()
	st, _ = c.Status("shop.example.com")
	if time.Until(*st.NextTry) < 9*time.Minute {
		t.Fatalf("second failure should wait about 10 minutes: %+v", st)
	}
}

func TestChallengeHandshakeBypassesRouting(t *testing.T) {
	c := NewCerts(ACMEConfig{Directory: "http://127.0.0.1:1/dir", Cache: &memCache{}, Log: quietLog()})
	c.SetHosts([]string{"shop.example.com"})
	hello := &tls.ClientHelloInfo{ServerName: "shop.example.com", SupportedProtos: []string{"acme-tls/1"}}
	_, err := c.GetCertificate(hello)
	if err == nil || !strings.Contains(err.Error(), "token cert") {
		t.Fatalf("a TLS-ALPN-01 handshake goes to autocert's token certificates: %v", err)
	}
	if st, _ := c.Status("shop.example.com"); st.State != "pending" {
		t.Fatalf("a challenge handshake must not change the status: %+v", st)
	}
}
