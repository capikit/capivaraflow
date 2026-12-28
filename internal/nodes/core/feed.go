package core

import (
	"bytes"
	"capivaraflow/internal/netguard"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// Feeds: RSS 2.0, RSS 1.0 (RDF) and Atom, read with encoding/xml. Tags
// without a namespace in the structs match any namespace, so content:encoded,
// dc:creator and dc:date are read as encoded, creator and date.

type xmlLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Text string `xml:",chardata"`
}

type xmlText struct {
	Type  string `xml:"type,attr"`
	Inner string `xml:",innerxml"`
	Text  string `xml:",chardata"`
}

// String is the element's text, or its markup for Atom's type="xhtml".
func (t xmlText) String() string {
	if t.Type == "xhtml" {
		return strings.TrimSpace(t.Inner)
	}
	return strings.TrimSpace(t.Text)
}

type xmlItem struct {
	Title       xmlText   `xml:"title"`
	Links       []xmlLink `xml:"link"`
	GUID        string    `xml:"guid"`
	ID          string    `xml:"id"`
	About       string    `xml:"about,attr"`
	PubDate     string    `xml:"pubDate"`
	Published   string    `xml:"published"`
	Updated     string    `xml:"updated"`
	Date        string    `xml:"date"`
	Description xmlText   `xml:"description"`
	Summary     xmlText   `xml:"summary"`
	Content     xmlText   `xml:"content"`
	Encoded     string    `xml:"encoded"`
	Author      struct {
		Name string `xml:"name"`
		Text string `xml:",chardata"`
	} `xml:"author"`
	Creator    string `xml:"creator"`
	Categories []struct {
		Term string `xml:"term,attr"`
		Text string `xml:",chardata"`
	} `xml:"category"`
	Enclosures []struct {
		URL  string `xml:"url,attr"`
		Type string `xml:"type,attr"`
	} `xml:"enclosure"`
}

type xmlFeed struct {
	XMLName xml.Name
	Title   xmlText `xml:"title"`
	Channel struct {
		Title xmlText   `xml:"title"`
		Items []xmlItem `xml:"item"`
	} `xml:"channel"`
	Items   []xmlItem `xml:"item"`  // RSS 1.0 keeps items beside the channel
	Entries []xmlItem `xml:"entry"` // Atom
}

// Feed is a parsed feed.
type Feed struct {
	Title   string        `json:"title"`
	Entries []domain.Item `json:"entries"`
}

var dateLayouts = []string{time.RFC3339, time.RFC3339Nano, time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04:05 MST", "Mon, 02 Jan 2006 15:04 -0700", "2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 Z",
	"2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"}

// feedDate normalises a feed date to RFC 3339 in UTC (as given when it
// cannot be read).
func feedDate(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, l := range dateLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return s
}

func first(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// latin1 reads ISO-8859-1 (and, approximately, Windows-1252) feeds.
func charsetReader(charset string, in io.Reader) (io.Reader, error) {
	switch strings.ToLower(charset) {
	case "iso-8859-1", "latin1", "iso8859-1", "windows-1252", "cp1252", "us-ascii":
		b, err := io.ReadAll(in)
		if err != nil {
			return nil, err
		}
		var out bytes.Buffer
		for _, c := range b {
			out.WriteRune(rune(c))
		}
		return &out, nil
	}
	return nil, fmt.Errorf("the feed uses the %s character set, which is not supported (use UTF-8)", charset)
}

// ParseFeed reads an RSS or Atom document.
func ParseFeed(data []byte) (Feed, error) {
	var x xmlFeed
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.CharsetReader = charsetReader
	dec.Strict = false
	if err := dec.Decode(&x); err != nil {
		return Feed{}, fmt.Errorf("not an RSS or Atom feed: %v", err)
	}
	f := Feed{Entries: []domain.Item{}}
	items := x.Entries
	switch strings.ToLower(x.XMLName.Local) {
	case "rss":
		f.Title, items = x.Channel.Title.String(), x.Channel.Items
	case "rdf":
		f.Title, items = x.Channel.Title.String(), x.Items
	case "feed":
		f.Title = x.Title.String()
	default:
		return Feed{}, fmt.Errorf("not an RSS or Atom feed (the document starts with <%s>)", x.XMLName.Local)
	}
	for _, it := range items {
		link := ""
		for _, l := range it.Links {
			if l.Href != "" && (l.Rel == "" || l.Rel == "alternate") {
				link = l.Href
				break
			}
			if l.Href == "" && strings.TrimSpace(l.Text) != "" {
				link = strings.TrimSpace(l.Text)
				break
			}
		}
		published := feedDate(first(it.Published, it.PubDate, it.Date, it.Updated))
		e := domain.Item{
			"title":     it.Title.String(),
			"link":      link,
			"published": published,
			"updated":   feedDate(first(it.Updated, it.Published, it.PubDate, it.Date)),
			"summary":   first(it.Summary.String(), it.Description.String()),
			"content":   first(it.Encoded, it.Content.String(), it.Description.String(), it.Summary.String()),
			"author":    first(it.Author.Name, it.Creator, it.Author.Text),
		}
		e["id"] = first(it.GUID, it.ID, it.About, link, it.Title.String()+"|"+published)
		cats := []any{}
		for _, c := range it.Categories {
			if v := first(c.Term, c.Text); v != "" {
				cats = append(cats, v)
			}
		}
		e["categories"] = cats
		if len(it.Enclosures) > 0 && it.Enclosures[0].URL != "" {
			e["enclosure"] = map[string]any{"url": it.Enclosures[0].URL, "type": it.Enclosures[0].Type}
		}
		f.Entries = append(f.Entries, e)
	}
	return f, nil
}

// feedClient goes through the outbound guard: feed addresses come from
// workflows, and a feed may redirect.
var feedClient = netguard.Client(30 * time.Second)

// FetchFeed downloads and parses a feed.
func FetchFeed(ctx context.Context, url string) (Feed, error) {
	url = strings.TrimSpace(url)
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return Feed{}, fmt.Errorf("the feed address must start with http:// or https:// (got %q)", url)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Feed{}, err
	}
	req.Header.Set("User-Agent", "capivaraflow feed reader")
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml, text/xml;q=0.9, */*;q=0.5")
	res, err := feedClient.Do(req)
	if err != nil {
		return Feed{}, fmt.Errorf("fetch feed: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return Feed{}, fmt.Errorf("fetch feed: the server answered %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 10<<20))
	if err != nil {
		return Feed{}, fmt.Errorf("fetch feed: %w", err)
	}
	if !utf8.Valid(data) && !bytes.Contains(data[:min(len(data), 200)], []byte("encoding=")) {
		return Feed{}, errors.New("the feed is not valid UTF-8 and names no character set")
	}
	return ParseFeed(data)
}

func withFeed(e domain.Item, f Feed, url string) domain.Item {
	m := copyItem(e)
	m["feed"] = map[string]any{"title": f.Title, "url": url}
	return m
}

func feedNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.feed", DisplayName: "Read a news feed", Category: "http", Icon: "rss", Kind: nodes.KindAction,
		Description: "Reads an RSS or Atom feed and outputs one item per entry.",
		Params: []nodes.ParamSpec{
			{Name: "url", Label: "Feed address", Type: nodes.TString, Required: true, Placeholder: "https://example.com/feed.xml"},
			{Name: "limit", Label: "Most entries", Type: nodes.TNumber, Default: 0, Description: "0 reads every entry."},
			{Name: "since", Advanced: true, Label: "Only entries published after", Type: nodes.TString, Placeholder: "{{ new Date(Date.now() - 86400000).toISOString() }}",
				Description: "Optional date and time; entries without a date are kept."},
		},
		AgentHints: `Reads RSS 2.0, RSS 1.0 and Atom. Runs once per incoming item (the url may use {{ }}). Output item per entry: ` +
			`{"id","title","link","published" (ISO, UTC),"updated","summary","content","author","categories":[...],"enclosure":{"url","type"},"feed":{"title","url"}}. ` +
			`To run only for new entries on a schedule, use the trigger "trigger.feed" instead. Example: {"url":"https://go.dev/blog/feed.atom","limit":5}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		in := c.Input()
		if len(in) == 0 {
			in = []domain.Item{{}}
		}
		out := []domain.Item{}
		for i := range in {
			url, err := c.String("url", i)
			if err != nil {
				return nil, err
			}
			f, err := FetchFeed(c.Ctx(), url)
			if err != nil {
				return nil, err
			}
			limit, _ := c.Number("limit", i)
			since, _ := c.String("since", i)
			var after time.Time
			if strings.TrimSpace(since) != "" {
				if after, err = ParseWhen(since, time.UTC); err != nil {
					return nil, err
				}
			}
			n := 0
			for _, e := range f.Entries {
				if !after.IsZero() {
					if t, err := time.Parse(time.RFC3339, fmt.Sprint(e["published"])); err == nil && !t.After(after) {
						continue
					}
				}
				if limit > 0 && n >= int(limit) {
					break
				}
				entry := withFeed(e, f, url)
				nodes.From(c, entry, in[i])
				out = append(out, entry)
				n++
			}
			c.Log("%s: %d entries", url, n)
		}
		return nodes.Main(out), nil
	})
}

func feedTrigger() nodes.Node {
	return define(nodes.Descriptor{
		Type: "trigger.feed", DisplayName: "On new feed entries", Category: "trigger", Icon: "rss", Kind: nodes.KindTrigger,
		Description: "Checks an RSS or Atom feed every few minutes and starts the workflow with the entries it has not seen before.",
		Params: []nodes.ParamSpec{
			{Name: "url", Label: "Feed address", Type: nodes.TString, Required: true, Placeholder: "https://example.com/feed.xml", NoExpr: true},
			{Name: "minutes", Label: "Check every (minutes)", Type: nodes.TNumber, Default: 15, NoExpr: true},
			{Name: "firstCheck", Advanced: true, Label: "On the first check", Type: nodes.TOptions, Default: "skip", NoExpr: true, Options: []nodes.Option{
				{Value: "skip", Label: "Only remember what is there"}, {Value: "emit", Label: "Start with every entry there"}}},
			{Name: "maxPerCheck", Advanced: true, Label: "Most entries per run", Type: nodes.TNumber, Default: 20, NoExpr: true},
		},
		AgentHints: `Polls the published + active workflow's feed and remembers the ids it saw (per step), so each entry starts at most one run. ` +
			`One run per check with new entries; the step outputs one item per new entry (same fields as core.feed, oldest first). ` +
			`A test run reads the newest entries without remembering them. Example: {"url":"https://go.dev/blog/feed.atom","minutes":30,"firstCheck":"skip"}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		in := c.Input()
		if len(in) == 1 {
			if list, ok := in[0]["entries"].([]any); ok {
				out := make([]domain.Item, 0, len(list))
				for _, e := range list {
					if m, ok := e.(map[string]any); ok {
						out = append(out, m)
					}
				}
				return nodes.Main(out), nil
			}
		}
		url, _ := c.Raw("url").(string)
		f, err := FetchFeed(c.Ctx(), url)
		if err != nil {
			return nil, err
		}
		max := int(numberOf(c.Raw("maxPerCheck")))
		if max <= 0 {
			max = 20
		}
		out := []domain.Item{}
		for _, e := range f.Entries {
			if len(out) >= max {
				break
			}
			out = append(out, withFeed(e, f, url))
		}
		c.Log("test run: the newest %d entries (nothing is remembered)", len(out))
		return nodes.Main(out), nil
	})
}

// NewFeedEntries picks the entries of f whose ids are not in seen (oldest
// first, at most max) and returns them with the ids to remember.
func NewFeedEntries(f Feed, url string, seen []string, max int) ([]domain.Item, []string) {
	known := map[string]bool{}
	for _, id := range seen {
		known[id] = true
	}
	var fresh []domain.Item
	ids := []string{}
	for _, e := range f.Entries {
		id := fmt.Sprint(e["id"])
		ids = append(ids, id)
		if !known[id] {
			fresh = append(fresh, withFeed(e, f, url))
		}
	}
	// Feeds list the newest first; runs get the oldest first.
	for i, j := 0, len(fresh)-1; i < j; i, j = i+1, j-1 {
		fresh[i], fresh[j] = fresh[j], fresh[i]
	}
	if max > 0 && len(fresh) > max {
		fresh = fresh[len(fresh)-max:]
	}
	// Remember what the feed holds now plus older ids, up to a bound.
	remember := append([]string{}, ids...)
	in := map[string]bool{}
	for _, id := range ids {
		in[id] = true
	}
	for _, id := range seen {
		if !in[id] && len(remember) < 1000 {
			remember = append(remember, id)
		}
	}
	return fresh, remember
}
