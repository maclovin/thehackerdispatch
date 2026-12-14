package publish

import (
	"errors"
	"strings"
	"testing"
)

func TestSubmissionClean(t *testing.T) {
	ok := Submission{URL: " https://news.example/a?b=1 ", Title: "  A \n title\t", SectionID: 1}
	got, err := ok.Clean()
	if err != nil || got.URL != "https://news.example/a?b=1" || got.Title != "A title" {
		t.Fatalf("Clean = %+v, %v", got, err)
	}

	tests := []struct {
		name string
		in   Submission
		want error
	}{
		{"javascript link", Submission{URL: "javascript:alert(1)", Title: "x", SectionID: 1}, ErrBadURL},
		{"no host", Submission{URL: "https:///path", Title: "x", SectionID: 1}, ErrBadURL},
		{"relative", Submission{URL: "/s/1", Title: "x", SectionID: 1}, ErrBadURL},
		{"credentials", Submission{URL: "https://bank.example@evil.example/", Title: "x", SectionID: 1}, ErrBadURL},
		{"long link", Submission{URL: "https://news.example/" + strings.Repeat("a", MaxURLChars), Title: "x", SectionID: 1}, ErrBadURL},
		{"blank title", Submission{URL: "https://news.example/", Title: " \n ", SectionID: 1}, ErrBadTitle},
		{"long title", Submission{URL: "https://news.example/", Title: strings.Repeat("é", MaxTitleChars+1), SectionID: 1}, ErrBadTitle},
		{"long text", Submission{URL: "https://news.example/", Title: "x", Text: strings.Repeat("a", MaxTextChars+1), SectionID: 1}, ErrLongText},
		{"no section", Submission{URL: "https://news.example/", Title: "x"}, ErrNoSection},
	}
	for _, tt := range tests {
		if _, err := tt.in.Clean(); !errors.Is(err, tt.want) {
			t.Errorf("%s: err = %v, want %v", tt.name, err, tt.want)
		}
	}
}
