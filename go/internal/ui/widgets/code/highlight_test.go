package code

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestCommon(t *testing.T) {
	b, e := os.ReadFile("corpus.json")
	if e != nil {
		t.Fatal(e)
	}
	var cases []struct {
		Language string
		Tokens   []Token
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 199 {
		t.Fatal(len(cases))
	}
	for _, c := range cases {
		t.Run(c.Language, func(t *testing.T) {
			var source strings.Builder
			for _, token := range c.Tokens {
				source.WriteString(token.Text)
			}
			got := Highlight(c.Language, source.String())
			if err := languages()[c.Language].err; err != nil {
				t.Error(err)
			}
			if !reflect.DeepEqual(got, c.Tokens) {
				t.Errorf("%v want %v", got, c.Tokens)
			}
		})
	}
}
