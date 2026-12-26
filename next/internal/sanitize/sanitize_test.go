package sanitize_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sntns/nemo/next/internal/sanitize"
)

func TestText(t *testing.T) {
	for text, expectedText := range map[string]string{
		"shop_api 0/2 running":                        "shop_api 0/2 running",
		"line one\n\tline two":                        "line one\n\tline two",
		"\x1b[31mFailed\x1b[0m":                       "Failed",
		"title\x1b]0;pwned\x07 after":                 "title after",
		"bell\x07 and \x9b c1":                        "bell\uFFFD and \uFFFD c1",
		"csi\u009b31mred":                             "csi\uFFFD31mred",
		"cursor\x1b[2J\x1b[Hhome":                     "cursorhome",
		"user\u202Eexe.txt":                           "user\uFFFDexe.txt",
		"fake\u2028line":                              "fake\uFFFDline",
		string([]byte{'b', 'a', 'd', 0xff, 'u', 't'}): "bad\uFFFDut",
	} {
		cleanedText := sanitize.Text(text)
		if cleanedText != expectedText {
			t.Errorf("Text(%q): expected %q, got %q", text, expectedText, cleanedText)
		}
	}
}

func TestValue(t *testing.T) {
	type name string
	type item struct {
		Name  name
		Notes map[string][]string
		Next  *item
		Err   error
		Any   any
	}
	itemError := errors.New("\x1b[31mkind")
	givenItem := item{
		Name:  "\x1b[31ma",
		Notes: map[string][]string{"\x1b[31mk": {"\x1b[31mv"}},
		Next:  &item{Name: "\x1b[31mb"},
		Err:   itemError,
		Any:   []any{"\x1b[31mc", 1},
	}
	expectedItem := item{
		Name:  "a",
		Notes: map[string][]string{"k": {"v"}},
		Next:  &item{Name: "b"},
		Err:   itemError,
		Any:   []any{"c", 1},
	}

	cleanedItem := sanitize.Value(givenItem, sanitize.Text)
	if !reflect.DeepEqual(cleanedItem, expectedItem) {
		t.Errorf("expected %+v, got %+v", expectedItem, cleanedItem)
	}
	if givenItem.Next.Name == "b" || givenItem.Notes["k"] != nil {
		t.Errorf("expected the given value not to change, got %+v", givenItem)
	}
}
