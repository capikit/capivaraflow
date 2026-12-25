package nodes

import (
	"net/url"
	"testing"
)

func TestQueryKeepsWhatWasWritten(t *testing.T) {
	cases := map[string]string{
		// The way it is written matters to the service that reads it.
		"$orderby=when%20desc&$top=1&$format=json": "$orderby=when%20desc&$top=1&$format=json",
		"q=a+b&z=1&a=2":                       "q=a+b&z=1&a=2",
		"wsdl":                                "wsdl",
		"a=1;b=2":                             "a=1;b=2",
		"@from='01-02-2026'&@to='01-31-2026'": "@from='01-02-2026'&@to='01-31-2026'",
		"next=https://example.com/a?b=c":      "next=https://example.com/a?b=c",
		"tag=%C3%A9&tag=x&":                   "tag=%C3%A9&tag=x&",
		"":                                    "",
		// What a request cannot carry is escaped.
		"q=São Paulo":     "q=S%C3%A3o%20Paulo",
		"off=10%":         "off=10%25",
		"off=10%&x=%zz":   "off=10%25&x=%25zz",
		`f={"a":[1]}`:     "f=%7B%22a%22:%5B1%5D%7D",
		"filter[name]=<x": "filter%5Bname%5D=%3Cx",
	}
	for in, want := range cases {
		if got := QueryOf(&url.URL{RawQuery: in}).Encode(); got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
	}
}

func TestQueryAddAndSet(t *testing.T) {
	q := QueryOf(&url.URL{RawQuery: "sort=when%20desc&api%5Fkey=old&page=1"})
	q.Add("q", "São Paulo & cia +1")
	q.Add("page", "2") // a list is the same name more than once
	q.Set("api_key", "new")
	want := "sort=when%20desc&page=1&q=S%C3%A3o%20Paulo%20%26%20cia%20%2B1&page=2&api_key=new"
	if got := q.Encode(); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// Whoever reads it finds the same values.
	v, err := url.ParseQuery(q.Encode())
	if err != nil || v.Get("q") != "São Paulo & cia +1" || v.Get("api_key") != "new" || len(v["page"]) != 2 {
		t.Errorf("read back: %v %v", v, err)
	}
	var none Query
	if none.Encode() != "" {
		t.Error("no parameters must stay no parameters")
	}
	none.Set("a", "")
	if got := none.Encode(); got != "a=" {
		t.Errorf("one empty parameter: %q", got)
	}
}
