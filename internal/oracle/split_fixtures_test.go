package oracle

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// The cases of testdata/split.json are shared with the splitter of the
// interface (frontend/src/db/console-split.test.ts), which must split the
// same way. "go" gives the statements of this side when they differ on
// purpose: the server side keeps the comments before and after a statement
// (sent with it), the interface starts and ends it at its code.
func TestSplitFixtures(t *testing.T) {
	data, err := os.ReadFile("testdata/split.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name       string   `json:"name"`
		Script     string   `json:"script"`
		Statements []string `json:"statements"`
		Go         []string `json:"go"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		want := c.Statements
		if c.Go != nil {
			want = c.Go
		}
		got := []string{}
		for _, st := range splitStatements(c.Script) {
			got = append(got, st.SQL)
			if c.Script[st.Offset:st.Offset+len(st.SQL)] != st.SQL {
				t.Errorf("%s: offset %d does not point to %q", c.Name, st.Offset, st.SQL)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", c.Name, got, want)
		}
	}
}
