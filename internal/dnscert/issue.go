package dnscert

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"
)

const accountCacheKey = "dns01_account+key"

func certCacheKey(domain string) string { return "dns01+" + domain }

// accountKey loads the CA account key of DNS certificates, making one on
// first use.
func (m *Manager) accountKey(ctx context.Context) (crypto.Signer, error) {
	if data, err := m.Cache.Get(ctx, accountCacheKey); err == nil {
		if b, _ := pem.Decode(data); b != nil {
			if k, err := x509.ParseECPrivateKey(b.Bytes); err == nil {
				return k, nil
			}
		}
	} else if !errors.Is(err, autocert.ErrCacheMiss) {
		return nil, err
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		return nil, err
	}
	return k, m.Cache.Put(ctx, accountCacheKey, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}))
}

// issue asks the CA for one certificate for the name and every name right
// under it (a wildcard), proving both through the TXT record.
func (m *Manager) issue(ctx context.Context, name string, p Provider) (*tls.Certificate, error) {
	key, err := m.accountKey(ctx)
	if err != nil {
		return nil, fmt.Errorf("account key: %w", err)
	}
	client := &acme.Client{Key: key, DirectoryURL: m.Directory, UserAgent: "capivaraflow", HTTPClient: m.HTTPClient}
	acct := &acme.Account{}
	if m.Email != "" {
		acct.Contact = []string{"mailto:" + m.Email}
	}
	// Turning this on is the administrator accepting the CA's subscriber
	// agreement, as with acme.enabled; docs/security.md says so.
	if _, err := client.Register(ctx, acct, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return nil, fmt.Errorf("CA account: %w", err)
	}
	names := []string{name, "*." + name}
	order, err := client.AuthorizeOrder(ctx, acme.DomainIDs(names...))
	if err != nil {
		return nil, fmt.Errorf("new order: %w", err)
	}
	// DuckDNS keeps a single TXT value per name, and both authorizations
	// (the name and its wildcard) use the same record, so they are proved
	// one after the other.
	for _, u := range order.AuthzURLs {
		if err := m.authorize(ctx, client, u, name, p); err != nil {
			return nil, err
		}
	}
	if order, err = client.WaitOrder(ctx, order.URI); err != nil {
		return nil, fmt.Errorf("order: %w", err)
	}
	certKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: names}, certKey)
	if err != nil {
		return nil, err
	}
	chain, _, err := client.CreateOrderCert(ctx, order.FinalizeURL, csr, true)
	if err != nil {
		return nil, fmt.Errorf("certificate: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(certKey)
	if err != nil {
		return nil, err
	}
	bundle := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	for _, der := range chain {
		bundle = append(bundle, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	}
	cert, err := parseBundle(bundle)
	if err != nil {
		return nil, err
	}
	if err := cert.Leaf.VerifyHostname(name); err != nil {
		return nil, fmt.Errorf("the CA's certificate is not for %s", name)
	}
	if err := m.Cache.Put(ctx, certCacheKey(name), bundle); err != nil {
		return nil, fmt.Errorf("keep the certificate: %w", err)
	}
	return cert, nil
}

func (m *Manager) authorize(ctx context.Context, client *acme.Client, authzURL, name string, p Provider) error {
	z, err := client.GetAuthorization(ctx, authzURL)
	if err != nil {
		return fmt.Errorf("authorization: %w", err)
	}
	if z.Status == acme.StatusValid {
		return nil
	}
	var chal *acme.Challenge
	for _, c := range z.Challenges {
		if c.Type == "dns-01" {
			chal = c
		}
	}
	if chal == nil {
		return errors.New("the CA offers no DNS challenge for this name")
	}
	value, err := client.DNS01ChallengeRecord(chal.Token)
	if err != nil {
		return err
	}
	if err := p.SetTXT(ctx, value); err != nil {
		return err
	}
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err := p.ClearTXT(cctx); err != nil {
			m.Log.Warn("dns certificate: the TXT record was left behind", "error", err)
		}
	}()
	if err := m.propagated(ctx, "_acme-challenge."+name, value); err != nil {
		return err
	}
	// Some services take a while to answer the same on every server.
	if s, ok := p.(interface{ settle() time.Duration }); ok {
		if err := sleep(ctx, s.settle()); err != nil {
			return err
		}
	}
	if _, err := client.Accept(ctx, chal); err != nil {
		return fmt.Errorf("challenge: %w", err)
	}
	if _, err := client.WaitAuthorization(ctx, z.URI); err != nil {
		return fmt.Errorf("the CA could not confirm the name: %w", err)
	}
	return nil
}

// parseBundle reads what issue stores: the private key, then the chain.
func parseBundle(data []byte) (*tls.Certificate, error) {
	kb, rest := pem.Decode(data)
	if kb == nil || !strings.Contains(kb.Type, "PRIVATE KEY") {
		return nil, errors.New("stored certificate: no private key")
	}
	cert, err := tls.X509KeyPair(rest, pem.EncodeToMemory(kb))
	if err != nil {
		return nil, err
	}
	if cert.Leaf == nil {
		if cert.Leaf, err = x509.ParseCertificate(cert.Certificate[0]); err != nil {
			return nil, err
		}
	}
	return &cert, nil
}

// waitTXT waits until the DNS service's own servers answer fqdn with value.
// The CA asks those servers directly, so nothing else needs to have seen the
// record. When none of them can be asked from here (a network that only
// lets DNS through its own resolver), it waits a little and lets the CA be
// the judge.
func waitTXT(ctx context.Context, fqdn, value string) error {
	servers := authoritative(ctx, fqdn)
	deadline := time.Now().Add(3 * time.Minute)
	blind := time.Now().Add(40 * time.Second)
	steady := 0
	for {
		seen, reached := 0, 0
		for _, ns := range servers {
			r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ns, "53"))
			}}
			qctx, cancel := context.WithTimeout(ctx, 6*time.Second)
			txts, err := r.LookupTXT(qctx, fqdn)
			cancel()
			var de *net.DNSError
			if err != nil && !(errors.As(err, &de) && de.IsNotFound) {
				continue // this server did not answer
			}
			reached++
			for _, t := range txts {
				if t == value {
					seen++
					break
				}
			}
		}
		// One answer is not enough: a service with several servers behind
		// one name can show the new value and then an old one again. The
		// value has to be there three times in a row.
		if reached > 0 && seen == reached {
			if steady++; steady >= 3 {
				return nil
			}
		} else {
			steady = 0
		}
		if (reached == 0 && time.Now().After(blind)) || time.Now().After(deadline) {
			return nil
		}
		if err := sleep(ctx, 5*time.Second); err != nil {
			return err
		}
	}
}

// authoritative finds the name servers of the zone fqdn is in.
func authoritative(ctx context.Context, fqdn string) []string {
	for zone := fqdn; strings.Contains(zone, "."); zone = zone[strings.Index(zone, ".")+1:] {
		qctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		ns, err := net.DefaultResolver.LookupNS(qctx, zone)
		cancel()
		if err == nil && len(ns) > 0 {
			out := make([]string, 0, len(ns))
			for _, n := range ns {
				out = append(out, strings.TrimSuffix(n.Host, "."))
			}
			return out
		}
	}
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
