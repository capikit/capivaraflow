// Package dnscert gives capivaraflow a trusted HTTPS certificate on a private
// network. A server nobody can reach from the internet cannot answer the
// CA's HTTP or TLS challenges, so the name is proved through DNS instead
// (ACME DNS-01): capivaraflow writes a TXT record at a DNS service the
// administrator has an account on, and the CA reads it there. The name's
// address record points at the server's private address, which is all a
// browser on the same network needs.
package dnscert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// The DNS services capivaraflow can write to.
const (
	DuckDNS = "duckdns"
	DeSEC   = "desec"
)

// Provider writes the records of one name at a DNS service.
type Provider interface {
	// SetAddress points the name and every name right under it at ip.
	SetAddress(ctx context.Context, ip string) error
	// SetTXT publishes value at _acme-challenge.<name>; ClearTXT removes it.
	SetTXT(ctx context.Context, value string) error
	ClearTXT(ctx context.Context) error
}

var labelRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// NormalizeDomain turns what the administrator typed into the full name:
// "casa" at DuckDNS is casa.duckdns.org, at deSEC casa.dedyn.io.
func NormalizeDomain(provider, name string) (string, error) {
	name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	name = strings.TrimPrefix(strings.TrimPrefix(name, "https://"), "http://")
	if name == "" {
		return "", errors.New("the name is required")
	}
	switch provider {
	case DuckDNS:
		name = strings.TrimSuffix(name, ".duckdns.org")
		if !labelRE.MatchString(name) {
			return "", errors.New("the DuckDNS name has only letters, digits and hyphens, like my-home")
		}
		return name + ".duckdns.org", nil
	case DeSEC:
		if !strings.Contains(name, ".") {
			name += ".dedyn.io"
		}
		if len(name) > 253 {
			return "", errors.New("the name is too long")
		}
		for _, l := range strings.Split(name, ".") {
			if !labelRE.MatchString(l) {
				return "", errors.New("the name has only letters, digits, hyphens and dots, like my-home.dedyn.io")
			}
		}
		return name, nil
	}
	return "", fmt.Errorf("unknown DNS service %q: use duckdns or desec", provider)
}

// NewProvider builds the client of a DNS service for one name.
func NewProvider(set Settings, client *http.Client) (Provider, error) {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	switch set.Provider {
	case DuckDNS:
		return &duckDNS{base: "https://www.duckdns.org", name: strings.TrimSuffix(set.Domain, ".duckdns.org"), token: set.Token, c: client}, nil
	case DeSEC:
		return &deSEC{base: "https://desec.io", zone: set.Domain, token: set.Token, c: client}, nil
	}
	return nil, fmt.Errorf("unknown DNS service %q", set.Provider)
}

// netError describes a failed request without its address: DuckDNS takes
// the token in the query string, and it must not reach logs or the panel.
func netError(service string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("%s did not answer: %v", service, err)
}

// duckDNS speaks DuckDNS's update address. One name has one TXT record, and
// every name under it answers with the same address and TXT.
type duckDNS struct {
	base, name, token string
	c                 *http.Client
}

func (d *duckDNS) update(ctx context.Context, extra url.Values) error {
	q := url.Values{"domains": {d.name}, "token": {d.token}}
	for k, v := range extra {
		q[k] = v
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.base+"/update?"+q.Encode(), nil)
	if err != nil {
		return errors.New("DuckDNS: bad request")
	}
	res, err := d.c.Do(req)
	if err != nil {
		return netError("DuckDNS", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
	if res.StatusCode != http.StatusOK || !bytes.HasPrefix(bytes.TrimSpace(body), []byte("OK")) {
		if res.StatusCode >= 500 {
			return fmt.Errorf("DuckDNS is not working right now (status %d); try again later", res.StatusCode)
		}
		return errors.New("DuckDNS refused the change: check the name and the token of your account")
	}
	return nil
}

// settle is how long to wait after DuckDNS's servers show a new TXT value:
// they do not all change at once, and the CA asks from several places. The
// second proof of a certificate (the wildcard) replaces the value of the
// first, so an early question still finds the old one.
func (d *duckDNS) settle() time.Duration { return 45 * time.Second }

func (d *duckDNS) SetAddress(ctx context.Context, ip string) error {
	return d.update(ctx, url.Values{"ip": {ip}})
}
func (d *duckDNS) SetTXT(ctx context.Context, value string) error {
	return d.update(ctx, url.Values{"txt": {value}})
}
func (d *duckDNS) ClearTXT(ctx context.Context) error {
	return d.update(ctx, url.Values{"txt": {""}, "clear": {"true"}})
}

// deSEC speaks desec.io's REST API. The name is a domain of the account
// (dedyn.io names are free).
type deSEC struct {
	base, zone, token string
	c                 *http.Client
}

type rrset struct {
	Subname string   `json:"subname"`
	Type    string   `json:"type"`
	TTL     int      `json:"ttl"`
	Records []string `json:"records"`
}

func (d *deSEC) put(ctx context.Context, sets []rrset) error {
	body, _ := json.Marshal(sets)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, d.base+"/api/v1/domains/"+url.PathEscape(d.zone)+"/rrsets/", bytes.NewReader(body))
	if err != nil {
		return errors.New("deSEC: bad request")
	}
	req.Header.Set("Authorization", "Token "+d.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := d.c.Do(req)
	if err != nil {
		return netError("deSEC", err)
	}
	defer res.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(res.Body, 600))
	switch {
	case res.StatusCode < 300:
		return nil
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return errors.New("deSEC refused the token: create one on desec.io and paste it again")
	case res.StatusCode == http.StatusNotFound:
		return fmt.Errorf("deSEC has no domain %s on this account", d.zone)
	case res.StatusCode == http.StatusTooManyRequests:
		return errors.New("deSEC is limiting requests for this domain; try again in a few minutes")
	case res.StatusCode >= 500:
		return fmt.Errorf("deSEC is not working right now (status %d); try again later", res.StatusCode)
	}
	return fmt.Errorf("deSEC refused the change (status %d): %s", res.StatusCode, strings.TrimSpace(string(msg)))
}

// deSEC's smallest TTL depends on the domain; an hour is accepted by all.
// The CA asks deSEC's own servers, so the TTL does not delay a certificate.
const desecTTL = 3600

func (d *deSEC) SetAddress(ctx context.Context, ip string) error {
	return d.put(ctx, []rrset{{"", "A", desecTTL, []string{ip}}, {"*", "A", desecTTL, []string{ip}}})
}
func (d *deSEC) SetTXT(ctx context.Context, value string) error {
	return d.put(ctx, []rrset{{"_acme-challenge", "TXT", desecTTL, []string{`"` + value + `"`}}})
}
func (d *deSEC) ClearTXT(ctx context.Context) error {
	return d.put(ctx, []rrset{{"_acme-challenge", "TXT", desecTTL, []string{}}})
}
