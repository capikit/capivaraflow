// Package mailbox reads messages from a mailbox over IMAP: the newest ones,
// the unread ones, or those that arrived after a known one. The protocol is
// github.com/emersion/go-imap and the parsing github.com/emersion/go-message.
package mailbox

import (
	"capivaraflow/internal/netguard"
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	_ "github.com/emersion/go-message/charset" // old charsets in headers and bodies
	"github.com/emersion/go-message/mail"
)

// Account is how to reach a mailbox.
type Account struct {
	Host     string
	Port     int
	User     string
	Password string
	// Security is "tls" (the default, port 993), "starttls" or "none"
	// (plain, for a server on this machine or a private network).
	Security string
	// Insecure skips the certificate check (a self-signed server).
	Insecure bool
}

// Query says which messages to read.
type Query struct {
	Folder string // default INBOX
	Unread bool   // only messages not read yet
	// AfterUID reads only messages that arrived after this one (0: any).
	AfterUID uint32
	Limit    int  // at most (default 20, the newest ones)
	MarkRead bool // mark what is read as read
	// MaxText cuts each text and HTML body (default 200 kB).
	MaxText int
}

// Result is what a read found.
type Result struct {
	Messages []map[string]any // oldest first
	// Validity changes when the server renumbers the folder: UIDs kept from
	// before mean nothing then.
	Validity uint32
	// LastUID is the newest message of the folder, read or not.
	LastUID uint32
}

const (
	dialTimeout = 20 * time.Second
	maxBody     = 8 << 20 // per message, read from the server
)

func (a Account) security() string {
	return cmp.Or(strings.ToLower(strings.TrimSpace(a.Security)), "tls")
}

// port is the one the account names, or the usual one for its security.
func (a Account) port() int {
	switch {
	case a.Port > 0:
		return a.Port
	case a.security() == "tls":
		return 993
	}
	return 143
}

func (a Account) dial(ctx context.Context) (*client.Client, error) {
	if strings.TrimSpace(a.Host) == "" {
		return nil, errors.New("the connection has no host")
	}
	sec := a.security()
	addr := net.JoinHostPort(a.Host, strconv.Itoa(a.port()))
	conf := &tls.Config{ServerName: a.Host, InsecureSkipVerify: a.Insecure, MinVersion: tls.VersionTLS12}
	d := netguard.Dialer(dialTimeout) // the mail server comes from a connection: through the outbound guard
	var c *client.Client
	var err error
	switch sec {
	case "tls":
		c, err = client.DialWithDialerTLS(d, addr, conf)
	case "starttls":
		if c, err = client.DialWithDialer(d, addr); err == nil {
			if err = c.StartTLS(conf); err != nil {
				_ = c.Logout()
			}
		}
	case "none":
		c, err = client.DialWithDialer(d, addr)
	default:
		return nil, fmt.Errorf("security must be tls, starttls or none, not %q", sec)
	}
	if err != nil {
		return nil, fmt.Errorf("could not reach the mail server %s: %w", addr, err)
	}
	c.Timeout = time.Minute
	if dl, ok := ctx.Deadline(); ok {
		if left := time.Until(dl); left > 0 && left < c.Timeout {
			c.Timeout = left
		}
	}
	if err := c.Login(a.User, a.Password); err != nil {
		_ = c.Logout()
		return nil, fmt.Errorf("the mail server refused the sign-in: %w", err)
	}
	return c, nil
}

// Try signs in to an account and leaves.
func Try(ctx context.Context, a Account) error {
	c, err := a.dial(ctx)
	if err != nil {
		return err
	}
	return c.Logout()
}

// Read fetches the messages a query asks for.
func Read(ctx context.Context, a Account, q Query) (Result, error) {
	var res Result
	c, err := a.dial(ctx)
	if err != nil {
		return res, err
	}
	defer func() { _ = c.Logout() }()
	stop := context.AfterFunc(ctx, func() { _ = c.Terminate() })
	defer stop()

	folder := strings.TrimSpace(q.Folder)
	if folder == "" {
		folder = "INBOX"
	}
	box, err := c.Select(folder, !q.MarkRead)
	if err != nil {
		return res, fmt.Errorf("folder %q: %w", folder, err)
	}
	res.Validity = box.UidValidity
	if box.UidNext > 0 {
		res.LastUID = box.UidNext - 1
	}
	if box.Messages == 0 {
		return res, nil
	}
	crit := imap.NewSearchCriteria()
	if q.Unread {
		crit.WithoutFlags = []string{imap.SeenFlag}
	}
	if q.AfterUID > 0 {
		set := new(imap.SeqSet)
		set.AddRange(q.AfterUID+1, 0) // n:*
		crit.Uid = set
	}
	uids, err := c.UidSearch(crit)
	if err != nil {
		return res, fmt.Errorf("search: %w", err)
	}
	// "n:*" always matches the last message, even when it is not after n.
	kept := uids[:0]
	for _, u := range uids {
		if u > q.AfterUID {
			kept = append(kept, u)
		}
	}
	uids = kept
	sort.Slice(uids, func(i, j int) bool { return uids[i] < uids[j] })
	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	if len(uids) > limit {
		if q.AfterUID > 0 {
			uids = uids[:limit] // the oldest new ones first: the rest come next time
		} else {
			uids = uids[len(uids)-limit:]
		}
	}
	if len(uids) == 0 {
		return res, nil
	}
	set := new(imap.SeqSet)
	set.AddNum(uids...)
	section := &imap.BodySectionName{Peek: !q.MarkRead}
	ch := make(chan *imap.Message, len(uids))
	done := make(chan error, 1)
	go func() {
		done <- c.UidFetch(set, []imap.FetchItem{imap.FetchUid, imap.FetchFlags, imap.FetchInternalDate, imap.FetchRFC822Size, section.FetchItem()}, ch)
	}()
	maxText := q.MaxText
	if maxText <= 0 {
		maxText = 200_000
	}
	for m := range ch {
		item := map[string]any{"uid": float64(m.Uid), "folder": folder, "size": float64(m.Size), "read": hasFlag(m.Flags, imap.SeenFlag)}
		if !m.InternalDate.IsZero() {
			item["receivedAt"] = m.InternalDate.UTC().Format(time.RFC3339)
		}
		if body := m.GetBody(section); body != nil {
			parse(io.LimitReader(body, maxBody), item, maxText)
		}
		res.Messages = append(res.Messages, item)
	}
	if err := <-done; err != nil {
		return res, fmt.Errorf("fetch: %w", err)
	}
	if q.MarkRead {
		// Said outright: not every server marks a message when its body is read.
		flags := []any{imap.SeenFlag}
		if err := c.UidStore(set, imap.FormatFlagsOp(imap.AddFlags, true), flags, nil); err != nil {
			return res, fmt.Errorf("mark as read: %w", err)
		}
		for _, m := range res.Messages {
			m["read"] = true
		}
	}
	sort.Slice(res.Messages, func(i, j int) bool { return res.Messages[i]["uid"].(float64) < res.Messages[j]["uid"].(float64) })
	return res, nil
}

func hasFlag(flags []string, f string) bool {
	for _, x := range flags {
		if strings.EqualFold(x, f) {
			return true
		}
	}
	return false
}

func addresses(h mail.Header, key string) (string, []any) {
	list, err := h.AddressList(key)
	if err != nil || len(list) == 0 {
		return strings.TrimSpace(h.Get(key)), []any{}
	}
	var text []string
	out := make([]any, 0, len(list))
	for _, a := range list {
		out = append(out, a.Address)
		if a.Name != "" {
			text = append(text, a.Name+" <"+a.Address+">")
		} else {
			text = append(text, a.Address)
		}
	}
	return strings.Join(text, ", "), out
}

// parse fills item from a raw message: who, what, when, its text and the
// names of its attachments (their bytes are not kept).
func parse(r io.Reader, item map[string]any, maxText int) {
	item["text"], item["html"], item["attachments"] = "", "", []any{}
	mr, err := mail.CreateReader(r)
	if err != nil && mr == nil {
		item["error"] = "the message could not be read: " + err.Error()
		return
	}
	defer mr.Close()
	h := mr.Header
	if s, err := h.Subject(); err == nil {
		item["subject"] = s
	} else {
		item["subject"] = h.Get("Subject")
	}
	if d, err := h.Date(); err == nil && !d.IsZero() {
		item["date"] = d.UTC().Format(time.RFC3339)
	}
	if id, err := h.MessageID(); err == nil {
		item["id"] = id
	}
	from, fromList := addresses(h, "From")
	item["from"] = from
	item["fromAddress"] = ""
	if len(fromList) > 0 {
		item["fromAddress"] = fromList[0]
	}
	_, item["to"] = addresses(h, "To")
	_, item["cc"] = addresses(h, "Cc")
	if reply, list := addresses(h, "Reply-To"); len(list) > 0 {
		item["replyTo"] = reply
	}
	if refs, err := h.MsgIDList("In-Reply-To"); err == nil && len(refs) > 0 {
		item["inReplyTo"] = refs[0]
	}
	var files []any
	for {
		p, err := mr.NextPart()
		if err != nil {
			break // io.EOF, or a broken part: keep what was read
		}
		switch ph := p.Header.(type) {
		case *mail.InlineHeader:
			ct, _, _ := ph.ContentType()
			b, _ := io.ReadAll(io.LimitReader(p.Body, int64(maxText)))
			switch {
			case strings.HasPrefix(ct, "text/html"):
				if item["html"] == "" {
					item["html"] = string(b)
				}
			case strings.HasPrefix(ct, "text/") || ct == "":
				if item["text"] == "" {
					item["text"] = strings.TrimRight(string(b), "\r\n")
				}
			}
		case *mail.AttachmentHeader:
			name, _ := ph.Filename()
			ct, _, _ := ph.ContentType()
			n, _ := io.Copy(io.Discard, p.Body)
			files = append(files, map[string]any{"name": name, "type": ct, "size": float64(n)})
		}
	}
	if files != nil {
		item["attachments"] = files
	}
}
