package collect

import (
	"net/url"
	"testing"
)

func TestPathOf(t *testing.T) {
	cases := map[string]string{
		// Adressen till en fil.
		"https://x.sharepoint.com/sites/Ekonomi/Shared%20Documents/Budget.docx": "/sites/Ekonomi/Shared Documents/Budget.docx",
		// Mappvyn i webbläsaren har mappen i ?id=.
		"https://x.sharepoint.com/sites/Ekonomi/Shared%20Documents/Forms/AllItems.aspx?id=%2Fsites%2FEkonomi%2FShared%20Documents%2FL%C3%B6ner&viewid=abc": "/sites/Ekonomi/Shared Documents/Löner",
		// Bibliotekets startvy.
		"https://x.sharepoint.com/sites/Ekonomi/Shared%20Documents/Forms/AllItems.aspx": "/sites/Ekonomi/Shared Documents",
		// Webbplatsens startsida.
		"https://x.sharepoint.com/sites/Ekonomi/SitePages/Home.aspx": "/sites/Ekonomi",
		"https://x.sharepoint.com/sites/Ekonomi/":                    "/sites/Ekonomi",
	}
	for in, want := range cases {
		u, err := url.Parse(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := pathOf(u); got != want {
			t.Errorf("%s\n got  %q\n want %q", in, got, want)
		}
	}
}
