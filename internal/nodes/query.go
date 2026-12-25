package nodes

import (
	"fmt"
	"net/url"
	"strings"
)

// Query is the query of an address (what comes after the "?"), one parameter
// each, kept the way it was written. url.Values is not enough to call other
// people's APIs: it writes a space as +, puts the parameters in alphabetical
// order, gives an = to one that has no value (?wsdl) and drops the ones it
// cannot read, and some services refuse the address that comes out.
type Query []string

// QueryOf reads the query an address already has.
func QueryOf(u *url.URL) Query {
	if u.RawQuery == "" {
		return nil
	}
	return strings.Split(u.RawQuery, "&")
}

// Add puts a parameter at the end.
func (q *Query) Add(name, value string) {
	*q = append(*q, QueryEscape(name)+"="+QueryEscape(value))
}

// Set gives a parameter one value: it takes the place of those of that name.
func (q *Query) Set(name, value string) {
	var kept Query
	for _, p := range *q {
		n, _, _ := strings.Cut(p, "=")
		if plain, err := url.QueryUnescape(n); err == nil {
			n = plain
		}
		if n != name {
			kept = append(kept, p)
		}
	}
	*q = kept
	q.Add(name, value)
}

// Encode is the query to send. What was written stays, except for what a
// request cannot carry (a space, an accent, a quote, a % that starts no
// escape), which is escaped.
func (q Query) Encode() string {
	raw := strings.Join(q, "&")
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if inQuery(c) || c == '%' && i+2 < len(raw) && isHex(raw[i+1]) && isHex(raw[i+2]) {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// QueryEscape escapes a name or a value; a space becomes %20, which every
// service reads, and not +, which some take for a plus sign.
func QueryEscape(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

// inQuery reports whether RFC 3986 lets a character be in a query as it is.
func inQuery(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~!$&'()*+,;=:@/?", c) >= 0
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
