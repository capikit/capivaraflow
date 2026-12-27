package core

import (
	"testing"
	"time"
)

const rss = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/">
<channel><title>News</title>
<item><title>Second</title><link>https://x.test/2</link><guid>id-2</guid><pubDate>Tue, 15 Dec 2026 10:00:00 +0000</pubDate>
<description>short</description><content:encoded><![CDATA[<p>long</p>]]></content:encoded><dc:creator>Ana</dc:creator><category>go</category></item>
<item><title>First</title><link>https://x.test/1</link><pubDate>Mon, 14 Dec 2026 10:00:00 GMT</pubDate></item>
</channel></rss>`

const atom = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom"><title>Blog</title>
<entry><id>urn:1</id><title type="html">Hello &amp; welcome</title><link rel="alternate" href="https://b.test/1"/>
<link rel="edit" href="https://b.test/edit/1"/><published>2026-12-01T08:00:00-03:00</published><updated>2026-12-02T08:00:00Z</updated>
<summary>Sum</summary><author><name>Bia</name></author><category term="news"/></entry>
</feed>`

const rdf = `<?xml version="1.0"?>
<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns="http://purl.org/rss/1.0/" xmlns:dc="http://purl.org/dc/elements/1.1/">
<channel rdf:about="https://r.test"><title>Old</title></channel>
<item rdf:about="https://r.test/a"><title>A</title><link>https://r.test/a</link><dc:date>2026-11-30T12:00:00Z</dc:date></item>
</rdf:RDF>`

func TestParseFeeds(t *testing.T) {
	f, err := ParseFeed([]byte(rss))
	if err != nil {
		t.Fatal(err)
	}
	e := f.Entries[0]
	if f.Title != "News" || len(f.Entries) != 2 || e["id"] != "id-2" || e["content"] != "<p>long</p>" || e["summary"] != "short" ||
		e["author"] != "Ana" || e["published"] != "2026-12-15T10:00:00Z" || e["categories"].([]any)[0] != "go" {
		t.Fatalf("rss: %#v", f)
	}
	if f.Entries[1]["id"] != "https://x.test/1" {
		t.Fatalf("an entry without guid takes its link as id: %#v", f.Entries[1])
	}
	f, err = ParseFeed([]byte(atom))
	if err != nil {
		t.Fatal(err)
	}
	e = f.Entries[0]
	if f.Title != "Blog" || e["id"] != "urn:1" || e["title"] != "Hello & welcome" || e["link"] != "https://b.test/1" ||
		e["published"] != "2026-12-01T11:00:00Z" || e["author"] != "Bia" || e["categories"].([]any)[0] != "news" {
		t.Fatalf("atom: %#v", e)
	}
	f, err = ParseFeed([]byte(rdf))
	if err != nil {
		t.Fatal(err)
	}
	if f.Title != "Old" || len(f.Entries) != 1 || f.Entries[0]["id"] != "https://r.test/a" || f.Entries[0]["published"] != "2026-11-30T12:00:00Z" {
		t.Fatalf("rdf: %#v", f)
	}
	if _, err := ParseFeed([]byte("<html><body/></html>")); err == nil {
		t.Fatal("an HTML page is not a feed")
	}
}

func TestNewFeedEntries(t *testing.T) {
	f, _ := ParseFeed([]byte(rss))
	fresh, remember := NewFeedEntries(f, "u", nil, 10)
	if len(fresh) != 2 || fresh[0]["title"] != "First" || len(remember) != 2 {
		t.Fatalf("first: %d %v", len(fresh), remember)
	}
	fresh, remember = NewFeedEntries(f, "u", []string{"https://x.test/1", "old"}, 10)
	if len(fresh) != 1 || fresh[0]["id"] != "id-2" || len(remember) != 3 {
		t.Fatalf("second: %#v %v", fresh, remember)
	}
	if fresh, _ = NewFeedEntries(f, "u", remember, 10); len(fresh) != 0 {
		t.Fatalf("nothing new: %#v", fresh)
	}
}

func TestFormCheck(t *testing.T) {
	f := FormFrom(map[string]any{"title": "Contact", "fields": []any{
		map[string]any{"label": "Your name", "required": true},
		map[string]any{"label": "E-mail", "name": "email", "type": "email"},
		map[string]any{"label": "Age", "type": "number"},
		map[string]any{"label": "Topic", "type": "select", "options": "Sales\nSupport"},
		map[string]any{"label": "Terms", "type": "checkbox", "required": true},
		map[string]any{"label": "Day", "type": "date"},
	}})
	if f.Fields[0].Name != "your_name" || len(f.Fields[3].Options) != 2 {
		t.Fatalf("fields: %#v", f.Fields)
	}
	item, probs := f.Check(map[string]any{"your_name": "Ana", "email": "ana@x.test", "age": "31,5", "topic": "Support", "terms": "on", "day": "2026-12-14"})
	if len(probs) != 0 || item["age"] != 31.5 || item["terms"] != true || item["topic"] != "Support" {
		t.Fatalf("valid answers: %#v %#v", item, probs)
	}
	for typed, want := range map[string]any{"1.234,50": 1234.5, "1,234.50": 1234.5, "12": 12.0, "-3,5": -3.5, "": nil} {
		if item, probs := f.Check(map[string]any{"your_name": "Ana", "terms": "on", "age": typed}); len(probs) != 0 || item["age"] != want {
			t.Errorf("%q was read as %v %v", typed, item["age"], probs)
		}
	}
	for _, typed := range []string{"inf", "NaN", "1e400", "12 apples"} { // nothing could keep them
		if _, probs := f.Check(map[string]any{"your_name": "Ana", "terms": "on", "age": typed}); probs["age"] == "" {
			t.Errorf("%q passed for a number", typed)
		}
	}
	_, probs = f.Check(map[string]any{"email": "nope", "age": "x", "topic": "Other", "day": "14/12"})
	for _, k := range []string{"your_name", "email", "age", "topic", "terms", "day"} {
		if probs[k] == "" {
			t.Fatalf("no problem for %s: %#v", k, probs)
		}
	}
}

func TestParseWhen(t *testing.T) {
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	at, err := ParseWhen("2026-12-31 18:00", loc)
	if err != nil || at.UTC().Format(time.RFC3339) != "2026-12-31T21:00:00Z" {
		t.Fatalf("%v %v", at, err)
	}
	if _, err := ParseWhen("tomorrow", loc); err == nil {
		t.Fatal("tomorrow is not a date")
	}
}

// The answers a field offers come as a list, one per line or, on a single
// line, between commas; models write the line break as two characters.
func TestChoices(t *testing.T) {
	for _, v := range []any{"Site\nShop, online", `Site\nShop, online`, []any{"Site", " Shop, online "}, []any{`Site\nShop, online`}} {
		if got := Choices(v); len(got) != 2 || got[0] != "Site" || got[1] != "Shop, online" {
			t.Errorf("%q: %q", v, got)
		}
	}
	if got := Choices("Site, Shop"); len(got) != 2 {
		t.Errorf("between commas: %q", got)
	}
	if got := Choices(nil); len(got) != 0 {
		t.Errorf("nothing: %q", got)
	}
}
